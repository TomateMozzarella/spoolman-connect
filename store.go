package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

func (s *spoolman) load(key string) (a assignment, err error) {
	data, err := os.ReadFile(filepath.Join(s.directory, key))
	if errors.Is(err, os.ErrNotExist) {
		return a, nil
	}
	if err != nil {
		logFailure("assignment_read_failed", err, "assignment=%q", key)
		return a, err
	}
	err = json.Unmarshal(data, &a)
	if err != nil {
		logFailure("assignment_decode_failed", err, "assignment=%q", key)
	}
	return a, err
}

// The host runs one module process for this data directory. Writers hold the
// module lock and replace a complete record so readers see a full snapshot.
func (s *spoolman) save(key string, a assignment) error {
	err := writeJSON(s.directory, key, a)
	if err != nil {
		logFailure("assignment_write_failed", err, "assignment=%q version=%d spool=%d pending_spool=%d",
			key, a.Version, a.SpoolID, a.PendingSpool)
	}
	return err
}

func writeJSON(directory, key string, value any) error {
	file, err := os.CreateTemp(directory, ".assignment-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := json.NewEncoder(file).Encode(value); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(directory, key))
}
