package storage

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"embed"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "github.com/lib/pq"
	"github.com/prusa3d/prusa-connect/sdk/moduledb"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
	_ "modernc.org/sqlite"
)

//go:embed migrations/*/*.sql
var migrations embed.FS

type Store struct {
	db         *sql.DB
	engine     wirerpc.DatabaseEngine
	writer     chan struct{}
	writerConn *sql.Conn
	closed     bool
}

func Open(ctx context.Context, grant wirerpc.DatabaseGrant) (*Store, *wirerpc.DatabaseState, error) {
	// Older writers would merge different sections and drop measurements
	// waiting for a live spool selection when they next save the position.
	db, report, err := moduledb.Open(ctx, grant, moduledb.Schema{Migrations: migrations, Floor: "20261228T000000_booking_sections.sql"})
	if err != nil {
		return nil, nil, err
	}
	// The host opens SQLite in WAL mode. Allow a short backup snapshot to
	// coexist with position writes on separate connections.
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	return &Store{db: db, engine: grant.Engine, writer: make(chan struct{}, 1)}, report.State(), nil
}

func (s *Store) Close() error {
	if s.engine != wirerpc.DatabaseSQLite {
		return s.db.Close()
	}
	s.writer <- struct{}{}
	if s.closed {
		<-s.writer
		return nil
	}
	s.closed = true
	var err error
	if s.writerConn != nil {
		err = s.writerConn.Close()
		s.writerConn = nil
	}
	<-s.writer
	return errors.Join(err, s.db.Close())
}

type Position struct {
	ScopeID, DeviceID, ToolID string
	SpoolID, PendingSpoolID   int
	PendingMM                 float64
	Generation                int64
	Body                      string
	History                   []string
	Days                      map[string]string
}

type Write struct {
	ctx context.Context
	tx  *sql.Tx
}

// Update makes every write durable before callers can act on its result.
func (s *Store) Update(ctx context.Context, apply func(*Write) error) (err error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	if s.engine == wirerpc.DatabaseSQLite {
		select {
		case s.writer <- struct{}{}:
			defer func() { <-s.writer }()
		case <-ctx.Done():
			return ctx.Err()
		}
		if s.closed {
			return sql.ErrConnDone
		}
		if s.writerConn == nil {
			conn, err := s.db.Conn(ctx)
			if err != nil {
				return err
			}
			// The SDK opens SQLite connections using NORMAL. Configure the
			// dedicated durable writer once; readers use the remaining WAL pool.
			if _, err := conn.ExecContext(ctx, "PRAGMA synchronous = FULL"); err != nil {
				conn.Close()
				return err
			}
			s.writerConn = conn
		}
		defer func() {
			if errors.Is(err, sql.ErrConnDone) || errors.Is(err, driver.ErrBadConn) {
				_ = s.writerConn.Close()
				s.writerConn = nil
			}
		}()
		return writeTransaction(ctx, s.writerConn, false, apply)
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	return writeTransaction(ctx, conn, true, apply)
}

func writeTransaction(ctx context.Context, conn *sql.Conn, postgres bool, apply func(*Write) error) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if postgres {
		if _, err := tx.ExecContext(ctx, "SET LOCAL synchronous_commit = on"); err != nil {
			return err
		}
	}
	if err := apply(&Write{ctx, tx}); err != nil {
		return err
	}
	return tx.Commit()
}

type querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func metadata(ctx context.Context, q querier, key string) (string, error) {
	var value string
	err := q.QueryRowContext(ctx, "SELECT value FROM spoolman_metadata WHERE key = $1", key).Scan(&value)
	return value, err
}
func (s *Store) Metadata(ctx context.Context, key string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return metadata(ctx, s.db, key)
}
func (s *Store) MetadataValues(ctx context.Context, keys []string) (map[string]string, error) {
	values := make(map[string]string)
	if len(keys) == 0 {
		return values, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	args := make([]any, len(keys))
	params := make([]string, len(keys))
	for i, key := range keys {
		args[i] = key
		params[i] = fmt.Sprintf("$%d", i+1)
	}
	rows, err := s.db.QueryContext(ctx, "SELECT key,value FROM spoolman_metadata WHERE key IN ("+strings.Join(params, ",")+")", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		values[key] = value
	}
	return values, rows.Err()
}
func (s *Store) SetMetadata(ctx context.Context, key, value string) error {
	return s.Update(ctx, func(w *Write) error { return w.SetMetadata(key, value) })
}
func (w *Write) Metadata(key string) (string, error) {
	return metadata(w.ctx, w.tx, key)
}

func (w *Write) SetMetadata(key, value string) error {
	_, err := w.tx.ExecContext(w.ctx, `INSERT INTO spoolman_metadata (key,value) VALUES ($1,$2)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

func (s *Store) Heads(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	rows, err := s.db.QueryContext(ctx, "SELECT body FROM spoolman_positions")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var bodies []string
	for rows.Next() {
		var body string
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		bodies = append(bodies, body)
	}
	return bodies, rows.Err()
}

func (s *Store) Position(ctx context.Context, key string, limit int64) (Position, int64, error) {
	return s.PositionParts(ctx, key, limit, true, true)
}

// PositionParts only touches the requested cold tables.
func (s *Store) PositionParts(ctx context.Context, key string, limit int64, withHistory, withDays bool) (Position, int64, error) {
	var p Position
	var size int64
	err := s.Snapshot(ctx, func(snapshot *Snapshot) error {
		var err error
		p, size, err = snapshot.PositionParts(key, limit, withHistory, withDays)
		return err
	})
	return p, size, err
}

type Snapshot struct {
	ctx context.Context
	tx  *sql.Tx
}

// Snapshot keeps all selected data on the same committed view.
func (s *Store) Snapshot(ctx context.Context, read func(*Snapshot) error) error {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	return read(&Snapshot{ctx, tx})
}

func (s *Snapshot) Metadata(key string) (string, error) {
	return metadata(s.ctx, s.tx, key)
}

func (s *Snapshot) Position(key string, limit int64) (Position, int64, error) {
	return s.PositionParts(key, limit, true, true)
}
func (s *Snapshot) PositionParts(key string, limit int64, withHistory, withDays bool) (Position, int64, error) {
	ctx, tx := s.ctx, s.tx
	p := Position{Days: make(map[string]string)}
	err := tx.QueryRowContext(ctx, "SELECT body,scope_id,device_id,tool_id FROM spoolman_positions WHERE key=$1", key).Scan(&p.Body, &p.ScopeID, &p.DeviceID, &p.ToolID)
	if err != nil {
		return Position{}, 0, err
	}
	size := int64(len(p.Body))
	check := func(next string) error {
		size += int64(len(next))
		if limit > 0 && size > limit {
			return ErrLimit
		}
		return nil
	}
	if limit > 0 && size > limit {
		return Position{}, 0, ErrLimit
	}
	if withHistory {
		rows, err := tx.QueryContext(ctx, "SELECT body FROM spoolman_history WHERE position=$1 ORDER BY id", key)
		if err != nil {
			return Position{}, 0, err
		}
		for rows.Next() {
			var body string
			if err = rows.Scan(&body); err == nil {
				err = check(body)
			}
			if err != nil {
				rows.Close()
				return Position{}, 0, err
			}
			p.History = append(p.History, body)
		}
		if err = errors.Join(rows.Err(), rows.Close()); err != nil {
			return Position{}, 0, err
		}
	}
	if !withDays {
		return p, size, nil
	}
	rows, err := tx.QueryContext(ctx, "SELECT day,body FROM spoolman_usage_days WHERE position=$1", key)
	if err != nil {
		return Position{}, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var day, body string
		if err = rows.Scan(&day, &body); err == nil {
			err = check(body)
		}
		if err != nil {
			return Position{}, 0, err
		}
		p.Days[day] = body
	}
	return p, size, rows.Err()
}

var ErrLimit = errors.New("position exceeds read limit")

func (w *Write) SaveHead(key string, p Position) error {
	_, err := w.tx.ExecContext(w.ctx, `INSERT INTO spoolman_positions (key,body,spool_id,pending_spool_id,pending_mm,stats_generation,scope_id,device_id,tool_id) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (key) DO UPDATE SET body=excluded.body,spool_id=excluded.spool_id,pending_spool_id=excluded.pending_spool_id,pending_mm=excluded.pending_mm,stats_generation=excluded.stats_generation,
		scope_id=CASE WHEN excluded.device_id<>'' THEN excluded.scope_id ELSE spoolman_positions.scope_id END,
		device_id=CASE WHEN excluded.device_id<>'' THEN excluded.device_id ELSE spoolman_positions.device_id END,
		tool_id=CASE WHEN excluded.device_id<>'' THEN excluded.tool_id ELSE spoolman_positions.tool_id END`,
		key, p.Body, p.SpoolID, p.PendingSpoolID, p.PendingMM, p.Generation, p.ScopeID, p.DeviceID, p.ToolID)
	return err
}

func (s *Store) SpoolInUse(ctx context.Context, id int) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var found bool
	// Unsent sections can still reference a spool after its tag changes.
	measured := `json_extract(p.body,'$.pending_correction.from_spool_id')=$1 OR json_extract(p.body,'$.pending_correction.spool_id')=$1 OR
		EXISTS(SELECT 1 FROM json_each(p.body,'$.measured') m WHERE json_extract(m.value,'$.spool_id')=$1)`
	if s.engine == wirerpc.DatabasePostgres {
		measured = `(p.body::jsonb->'pending_correction'->>'from_spool_id')::bigint=$1 OR (p.body::jsonb->'pending_correction'->>'spool_id')::bigint=$1 OR
			EXISTS(SELECT 1 FROM jsonb_array_elements(p.body::jsonb->'measured') m WHERE (m->>'spool_id')::bigint=$1)`
	}
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM spoolman_positions p WHERE spool_id=$1 OR (pending_spool_id=$1 AND pending_mm>0) OR `+measured+`)`, id).Scan(&found)
	return found, err
}

func (w *Write) SavePosition(key string, p Position) error {
	if err := w.SaveHead(key, p); err != nil {
		return err
	}
	// Keep stable existing IDs for the retained subsequence, then append new rows.
	// This makes retention deletes independent of the number of surviving entries.
	rows, err := w.tx.QueryContext(w.ctx, "SELECT id,body FROM spoolman_history WHERE position=$1 ORDER BY id", key)
	if err != nil {
		return err
	}
	type historyRow struct {
		id   int64
		body string
	}
	var previous []historyRow
	var last int64
	for rows.Next() {
		var row historyRow
		if err := rows.Scan(&row.id, &row.body); err != nil {
			rows.Close()
			return err
		}
		previous = append(previous, row)
		last = max(last, row.id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	matched := 0
	for _, row := range previous {
		if matched < len(p.History) && p.History[matched] == row.body {
			matched++
			continue
		}
		if _, err := w.tx.ExecContext(w.ctx, "DELETE FROM spoolman_history WHERE position=$1 AND id=$2", key, row.id); err != nil {
			return err
		}
	}
	for _, body := range p.History[matched:] {
		last++
		if err := w.insertHistory(key, last, body); err != nil {
			return err
		}
	}
	days, err := readRows[string](w.ctx, w.tx, "SELECT day,body FROM spoolman_usage_days WHERE position=$1", key)
	if err != nil {
		return err
	}
	for day, body := range p.Days {
		if previous := days[day]; previous != body {
			if err = w.saveUsageJSON(key, day, body); err != nil {
				return err
			}
		}
		delete(days, day)
	}
	for day := range days {
		if _, err = w.tx.ExecContext(w.ctx, "DELETE FROM spoolman_usage_days WHERE position=$1 AND day=$2", key, day); err != nil {
			return err
		}
	}
	return nil
}

func readRows[K comparable](ctx context.Context, q querier, query, key string) (map[K]string, error) {
	rows, err := q.QueryContext(ctx, query, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[K]string)
	for rows.Next() {
		var id K
		var body string
		if err = rows.Scan(&id, &body); err != nil {
			return nil, fmt.Errorf("read usage row: %w", err)
		}
		result[id] = body
	}
	return result, rows.Err()
}
