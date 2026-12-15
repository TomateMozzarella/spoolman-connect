// Package jsonstore persists JSON via same-directory atomic replacement.
package jsonstore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
)

// Write reports a directory sync failure separately because the rename has already taken effect.
func Write(directory, key string, value any) (syncErr, writeErr error) {
	file, err := os.CreateTemp(directory, ".assignment-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(file.Name())
	if err := json.NewEncoder(file).Encode(value); err != nil {
		_ = file.Close()
		return nil, err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	if err := os.Rename(file.Name(), filepath.Join(directory, key)); err != nil {
		return nil, err
	}
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		parent, err := os.Open(directory)
		if err == nil {
			err = parent.Sync()
			_ = parent.Close()
		}
		// Once renamed, the new state is visible. Report a durability problem
		// without asking callers to replay a write that already took effect.
		if err != nil {
			return err, nil
		}
	}
	return nil, nil
}
