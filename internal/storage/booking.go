package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/tomatemozzarella/spoolman-connect/internal/booking"
	"github.com/tomatemozzarella/spoolman-connect/internal/usage"
)

func retryFlag(retried bool) int {
	if retried {
		return 1
	}
	return 0
}

func (w *Write) insertHistory(key string, id int64, raw string) error {
	var entry booking.Entry
	if err := json.Unmarshal([]byte(raw), &entry); err != nil {
		return err
	}
	_, err := w.tx.ExecContext(w.ctx, `INSERT INTO spoolman_history(position,id,body,job,spool_id,state,retried,reason,at_epoch,section)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, key, id, raw, entry.Job, entry.SpoolID, entry.State, retryFlag(entry.Retried), entry.Reason, entry.At.Unix(), entry.Section)
	return err
}

// AppendBooking uses the same merge rules as the legacy booking store,
// but queries only a matching entry; a retained history never needs a full rewrite.
func (w *Write) AppendBooking(key string, entry booking.Entry, cutoff *int64) error {
	var last int64
	if err := w.tx.QueryRowContext(w.ctx, "SELECT COALESCE(MAX(id),0) FROM spoolman_history WHERE position=$1", key).Scan(&last); err != nil {
		return err
	}
	if entry.Job != "" {
		var id int64
		var raw string
		err := w.tx.QueryRowContext(w.ctx, `SELECT id,body FROM spoolman_history WHERE position=$1 AND job=$2 AND spool_id=$3 AND state=$4 AND retried=$5 AND reason=$6 AND section=$7 ORDER BY id LIMIT 1`,
			key, entry.Job, entry.SpoolID, entry.State, retryFlag(entry.Retried), entry.Reason, entry.Section).Scan(&id, &raw)
		if err == nil {
			var previous booking.Entry
			if err := json.Unmarshal([]byte(raw), &previous); err != nil {
				return err
			}
			entry = booking.Merge([]booking.Entry{previous}, entry)[0]
			if _, err := w.tx.ExecContext(w.ctx, "DELETE FROM spoolman_history WHERE position=$1 AND id=$2", key, id); err != nil {
				return err
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	if err := w.insertHistory(key, last+1, string(raw)); err != nil {
		return err
	}
	if cutoff != nil {
		_, err = w.tx.ExecContext(w.ctx, "DELETE FROM spoolman_history WHERE position=$1 AND at_epoch<$2", key, *cutoff)
	}
	return err
}

func (w *Write) UsageDay(key, day string) (usage.Day, error) {
	var raw string
	var result usage.Day
	err := w.tx.QueryRowContext(w.ctx, "SELECT body FROM spoolman_usage_days WHERE position=$1 AND day=$2", key, day).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	err = json.Unmarshal([]byte(raw), &result)
	return result, err
}

func (w *Write) ResetUsage(key string) error {
	_, err := w.tx.ExecContext(w.ctx, "DELETE FROM spoolman_usage_days WHERE position=$1", key)
	return err
}

func (w *Write) PutUsageDay(key, day string, value usage.Day, cutoff string) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err := w.saveUsageJSON(key, day, string(raw)); err != nil {
		return err
	}
	if cutoff != "" {
		_, err = w.tx.ExecContext(w.ctx, "DELETE FROM spoolman_usage_days WHERE position=$1 AND day<$2", key, cutoff)
	}
	return err
}

type Profile struct {
	ID              int
	GramsPerMM      float64
	Material, Color string
}

func (s *Store) Profiles(ctx context.Context, scope string) ([]Profile, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT spool_id,grams_per_mm,material,color FROM spoolman_profiles WHERE scope=$1", scope)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Profile
	for rows.Next() {
		var profile Profile
		if err := rows.Scan(&profile.ID, &profile.GramsPerMM, &profile.Material, &profile.Color); err != nil {
			return nil, err
		}
		list = append(list, profile)
	}
	return list, rows.Err()
}

func (w *Write) SaveProfile(scope string, p Profile) error {
	_, err := w.tx.ExecContext(w.ctx, `INSERT INTO spoolman_profiles(scope,spool_id,grams_per_mm,material,color) VALUES($1,$2,$3,$4,$5)
	ON CONFLICT(scope,spool_id) DO UPDATE SET grams_per_mm=excluded.grams_per_mm,material=excluded.material,color=excluded.color
	WHERE spoolman_profiles.grams_per_mm<>excluded.grams_per_mm OR spoolman_profiles.material<>excluded.material OR spoolman_profiles.color<>excluded.color`,
		scope, p.ID, p.GramsPerMM, p.Material, p.Color)
	return err
}
