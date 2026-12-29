package extension

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/tomatemozzarella/spoolman-connect/internal/jsonstore"
	"github.com/tomatemozzarella/spoolman-connect/internal/storage"
)

const importedLegacy = "imported-v05"

// Import only the active legacy directory. The old files remain available if
// the upgrade fails. The marker commits together with all imported records.
func importLegacy(ctx context.Context, db *storage.Store, root, active string) error {
	if _, err := db.Metadata(ctx, importedLegacy); !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return db.Update(ctx, func(tx *storage.Write) error {
		if _, err := tx.Metadata(importedLegacy); !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		for _, path := range []string{filepath.Join(root, endpointFile), filepath.Join(active, preferencesFile)} {
			info, err := os.Lstat(path)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return errors.New("invalid legacy metadata file")
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if filepath.Base(path) == preferencesFile {
				var saved storedPreferences
				if err := json.Unmarshal(raw, &saved); err != nil {
					return err
				}
				if saved.SchemaVersion != 0 && saved.SchemaVersion != dataSchemaVersion {
					return errors.New("unsupported legacy preferences schema version")
				}
			} else {
				var registry endpointRegistry
				if err := json.Unmarshal(raw, &registry); err != nil {
					return err
				}
				if registry.Scopes == nil || registry.Inventories == nil {
					return errors.New("invalid legacy endpoint registry")
				}
			}
			if err := tx.SetMetadata(filepath.Base(path), string(raw)); err != nil {
				return err
			}
		}
		directory := filepath.Join(active, "assignments")
		entries, err := os.ReadDir(directory)
		if errors.Is(err, os.ErrNotExist) {
			return tx.SetMetadata(importedLegacy, "1")
		}
		if err != nil {
			return err
		}
		for _, entry := range entries {
			key := entry.Name()
			if !assignmentFilename.MatchString(key) && !statisticsFilename(key) {
				continue
			}
			regular, err := jsonstore.RegularFile(entry)
			if err != nil {
				return err
			}
			if !regular {
				return errors.New("invalid legacy assignment file")
			}
			if statisticsFilename(key) {
				raw, err := os.ReadFile(filepath.Join(directory, key))
				if err != nil {
					return err
				}
				var generation int64
				if err := json.Unmarshal(raw, &generation); err != nil {
					return err
				}
				if err := tx.SetMetadata(key, string(raw)); err != nil {
					return err
				}
				continue
			}
			a, _, err := readAssignment(directory, key, 0)
			if err != nil {
				return fmt.Errorf("read legacy assignment: %w", err)
			}
			if err := saveDatabasePosition(tx, key, a); err != nil {
				return err
			}
		}
		return tx.SetMetadata(importedLegacy, "1")
	})
}

func readMetadata(db *storage.Store, directory, key string) ([]byte, error) {
	return readMetadataContext(context.Background(), db, directory, key)
}
func readMetadataContext(ctx context.Context, db *storage.Store, directory, key string) ([]byte, error) {
	if db == nil {
		return os.ReadFile(filepath.Join(directory, key))
	}
	raw, err := db.Metadata(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, os.ErrNotExist
	}
	return []byte(raw), err
}

func updateMetadata(db *storage.Store, directory, key string, value any) error {
	return updateMetadataContext(context.Background(), db, directory, key, value)
}
func updateMetadataContext(ctx context.Context, db *storage.Store, directory, key string, value any) error {
	if db == nil {
		return writeJSON(directory, key, value)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return db.Update(ctx, func(tx *storage.Write) error { return tx.SetMetadata(key, string(raw)) })
}

func databaseHead(a assignment) (storage.Position, error) {
	a.SchemaVersion = dataSchemaVersion
	a.History, a.UsageDays = nil, nil
	raw, err := json.Marshal(a)
	return storage.Position{Body: string(raw), SpoolID: a.SpoolID, PendingSpoolID: a.PendingSpool, PendingMM: a.Pending, Generation: a.StatsGeneration, ScopeID: a.ScopeID, DeviceID: a.DeviceID, ToolID: a.ToolID}, err
}

func saveDatabasePosition(tx *storage.Write, key string, a assignment) error {
	history, days := a.History, a.UsageDays
	record, err := databaseHead(a)
	if err != nil {
		return err
	}
	record.History = make([]string, 0, len(history))
	record.Days = make(map[string]string, len(days))
	for _, entry := range history {
		raw, err := json.Marshal(entry)
		if err != nil {
			return err
		}
		record.History = append(record.History, string(raw))
	}
	for day, entry := range days {
		raw, err := json.Marshal(entry)
		if err != nil {
			return err
		}
		record.Days[day] = string(raw)
	}
	return tx.SavePosition(key, record)
}

func (s *spoolman) readPosition(key string, limit int64) (assignment, int64, error) {
	if s.database == nil {
		return readAssignment(s.directory, key, limit)
	}
	return decodeDatabasePosition(s.database.Position(context.Background(), key, limit))
}

func decodeDatabasePosition(record storage.Position, size int64, err error) (assignment, int64, error) {
	if errors.Is(err, sql.ErrNoRows) {
		return assignment{}, 0, os.ErrNotExist
	}
	if errors.Is(err, storage.ErrLimit) {
		return assignment{}, 0, errBackupLimit
	}
	if err != nil {
		return assignment{}, 0, err
	}
	var a assignment
	if err := decodeDatabaseHead(record.Body, &a); err != nil {
		return a, 0, err
	}
	a.ScopeID, a.DeviceID, a.ToolID = record.ScopeID, record.DeviceID, record.ToolID
	if len(record.History) > 0 {
		a.History = make([]bookedUsage, len(record.History))
		for i, raw := range record.History {
			if err := json.Unmarshal([]byte(raw), &a.History[i]); err != nil {
				return a, 0, err
			}
		}
	}
	if len(record.Days) > 0 {
		a.UsageDays = make(map[string]usageDay, len(record.Days))
		for date, raw := range record.Days {
			var day usageDay
			if err := json.Unmarshal([]byte(raw), &day); err != nil {
				return a, 0, err
			}
			a.UsageDays[date] = day
		}
	}
	return a, size, nil
}

func decodeDatabaseHead(body string, a *assignment) error {
	if err := json.Unmarshal([]byte(body), a); err != nil {
		return err
	}
	if a.SchemaVersion != 0 && a.SchemaVersion != dataSchemaVersion {
		return errors.New("unsupported assignment schema version")
	}
	if a.SpoolID < 0 || a.PendingSpool < 0 {
		return errors.New("invalid stored spool ID")
	}
	return nil
}

// Head scans intentionally skip history and statistics.
func (s *spoolman) positionHeads(ctx context.Context) (heads []assignment, err error) {
	if s.database != nil {
		bodies, err := s.database.Heads(ctx)
		if err != nil {
			return nil, err
		}
		for _, body := range bodies {
			var a assignment
			if err := decodeDatabaseHead(body, &a); err != nil {
				return nil, err
			}
			heads = append(heads, a)
		}
		return heads, nil
	}
	entries, err := os.ReadDir(s.directory)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !assignmentFilename.MatchString(entry.Name()) {
			continue
		}
		regular, err := jsonstore.RegularFile(entry)
		if err != nil {
			return nil, err
		}
		if !regular {
			return nil, errors.New("invalid assignment file")
		}
		state, _, err := readStoredAssignment(s.directory, entry.Name())
		if err != nil {
			return nil, err
		}
		heads = append(heads, state.assignment)
	}
	return heads, nil
}
