package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"hash/maphash"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/tomatemozzarella/spoolman-connect/internal/jsonstore"
	"github.com/tomatemozzarella/spoolman-connect/internal/storage"
)

// Runtime snapshots can outlive settings changes and still reference the same files.
type assignmentStoreLocks struct {
	files  sync.RWMutex
	spools [64]sync.Mutex
}

var positionLockSeed = maphash.MakeSeed()

const dataSchemaVersion = 1

type storedAssignment struct {
	assignment
	UsageRef string `json:"usage_ref,omitempty"`
}

type assignmentUsage struct {
	History []bookedUsage       `json:"history,omitempty"`
	Days    map[string]usageDay `json:"usage_days,omitempty"`
}

// Different positions can operate concurrently. Global operations such as
// restore, reconfiguration, and archiving still require an exclusive snapshot.
func (m *module) lockPosition(key string) func() {
	m.writes.RLock()
	lock := &m.positionWrites[maphash.String(positionLockSeed, key)%uint64(len(m.positionWrites))]
	lock.Lock()
	return func() {
		lock.Unlock()
		m.writes.RUnlock()
	}
}

func (s *spoolman) lockSpool(id int) func() {
	if s.storeLocks == nil {
		return func() {}
	}
	lock := &s.storeLocks.spools[uint(id)%uint(len(s.storeLocks.spools))]
	lock.Lock()
	return lock.Unlock
}

// Lock stripes in a consistent order, even for opposite transfers.
func (s *spoolman) lockTransfer(from, to int) func() {
	if s.storeLocks == nil {
		return func() {}
	}
	n := len(s.storeLocks.spools)
	i, j := from%n, to%n
	if i == j {
		return s.lockSpool(i)
	}
	first, second := s.lockSpool(min(i, j)), s.lockSpool(max(i, j))
	return func() { second(); first() }
}

func (s *spoolman) load(key string) (assignment, error) {
	return s.loadParts(context.Background(), key, true, true)
}
func (s *spoolman) loadParts(ctx context.Context, key string, history, days bool) (assignment, error) {
	a, _, err := s.loadPartsExisting(ctx, key, history, days)
	return a, err
}
func (s *spoolman) loadPartsExisting(ctx context.Context, key string, history, days bool) (a assignment, exists bool, err error) {
	if s.storeLocks != nil && s.database == nil {
		s.storeLocks.files.RLock()
		defer s.storeLocks.files.RUnlock()
	}
	if s.database != nil {
		a, _, err = decodeDatabasePosition(s.database.PositionParts(ctx, key, 0, history, days))
	} else {
		a, _, err = s.readPosition(key, 0)
	}
	if errors.Is(err, os.ErrNotExist) {
		return a, false, nil
	}
	if err != nil {
		logFailure("assignment_read_failed", err, "assignment=%q", key)
		return a, false, err
	}
	if a.Pending > 0 && a.PendingReason == "offline" && s.connectionID != "" {
		source := a.ConnectionID
		if source == "" {
			source = endpointID(s.seed())
		}
		if source != s.connectionID {
			a.PendingReason = "unconfirmed"
			a.Attempt = nil
		}
	}
	return a, true, nil
}

func readStoredAssignment(directory, key string) (storedAssignment, int64, error) {
	raw, err := os.ReadFile(filepath.Join(directory, key))
	if err != nil {
		return storedAssignment{}, 0, err
	}
	var stored storedAssignment
	err = json.Unmarshal(raw, &stored)
	if err == nil && stored.SchemaVersion != 0 && stored.SchemaVersion != dataSchemaVersion {
		err = errors.New("unsupported assignment schema version")
	}
	if err == nil && (stored.SpoolID < 0 || stored.PendingSpool < 0) {
		err = errors.New("invalid stored spool ID")
	}
	return stored, int64(len(raw)), err
}

var assignmentTempName = regexp.MustCompile(`^\.assignment-[0-9]+$`)
var usageFileName = regexp.MustCompile(`^[a-f0-9]{64}\.usage-[a-f0-9]{64}\.json$`)

func cleanupAssignmentFiles(directory string) error {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return err
	}
	live := make(map[string]bool)
	for _, entry := range entries {
		if !assignmentFilename.MatchString(entry.Name()) {
			continue
		}
		regular, err := jsonstore.RegularFile(entry)
		if err != nil {
			return err
		}
		if !regular {
			return errors.New("invalid assignment file")
		}
		stored, _, err := readStoredAssignment(directory, entry.Name())
		if err != nil {
			return err
		}
		live[usageSnapshotName(entry.Name(), stored.UsageRef)] = true
	}
	for _, entry := range entries {
		name := entry.Name()
		if live[name] || !(assignmentTempName.MatchString(name) || usageFileName.MatchString(name)) {
			continue
		}
		regular, err := jsonstore.RegularFile(entry)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if regular {
			if err := os.Remove(filepath.Join(directory, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

func readAssignment(directory, key string, limit int64) (assignment, int64, error) {
	stored, size, err := readStoredAssignment(directory, key)
	if err != nil {
		return assignment{}, 0, err
	}
	a := stored.assignment
	if stored.UsageRef != "" {
		if !assignmentFilename.MatchString(stored.UsageRef + ".json") {
			return assignment{}, 0, errors.New("invalid assignment usage reference")
		}
		path := filepath.Join(directory, usageSnapshotName(key, stored.UsageRef))
		info, err := os.Lstat(path)
		if err != nil {
			return assignment{}, 0, fmt.Errorf("locate assignment usage snapshot: %v", err)
		}
		if !info.Mode().IsRegular() {
			return assignment{}, 0, errors.New("invalid assignment usage snapshot")
		}
		if limit > 0 && size+info.Size() > limit {
			return assignment{}, 0, errBackupLimit
		}
		cold, err := os.ReadFile(path)
		if err != nil {
			// A referenced snapshot is required. Only a missing assignment file
			// may be treated as a new, empty position.
			return assignment{}, 0, fmt.Errorf("read assignment usage snapshot: %v", err)
		}
		if fmt.Sprintf("%x", sha256.Sum256(bytes.TrimSpace(cold))) != stored.UsageRef {
			return assignment{}, 0, errors.New("assignment usage snapshot checksum mismatch")
		}
		var usage assignmentUsage
		if err := json.Unmarshal(cold, &usage); err != nil {
			return assignment{}, 0, err
		}
		a.History, a.UsageDays = usage.History, usage.Days
		size += int64(len(cold))
	}
	return a, size, nil
}

// The position lock serializes changes to this record. The file lock protects
// readers during replacement on systems that cannot rename an open file.
func (s *spoolman) save(key string, a assignment) error {
	return s.saveContext(context.Background(), key, a, false)
}

func (s *spoolman) saveContext(ctx context.Context, key string, a assignment, headOnly bool) (err error) {
	a.ConnectionID = s.connectionID
	defer func() {
		if err != nil {
			logFailure("assignment_write_failed", err, "assignment=%q version=%d spool=%d pending_spool=%d", key, a.Version, a.SpoolID, a.PendingSpool)
		}
	}()
	if s.database != nil {
		return s.database.Update(ctx, func(tx *storage.Write) error {
			if !headOnly {
				return saveDatabasePosition(tx, key, a)
			}
			head, err := databaseHead(a)
			if err != nil {
				return err
			}
			return tx.SaveHead(key, head)
		})
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.storeLocks != nil {
		s.storeLocks.files.Lock()
		defer s.storeLocks.files.Unlock()
	}
	return writeAssignment(s.directory, key, a)
}

func usageSnapshotName(key, ref string) string {
	return strings.TrimSuffix(key, ".json") + ".usage-" + ref + ".json"
}

func writeAssignment(directory, key string, a assignment) error {
	var previous struct {
		UsageRef string `json:"usage_ref"`
	}
	raw, err := os.ReadFile(filepath.Join(directory, key))
	if err == nil {
		if err := json.Unmarshal(raw, &previous); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	a.SchemaVersion = dataSchemaVersion
	usage := assignmentUsage{a.History, a.UsageDays}
	a.History, a.UsageDays = nil, nil
	next := storedAssignment{assignment: a}
	if len(usage.History) > 0 || len(usage.Days) > 0 {
		data, err := json.Marshal(usage)
		if err != nil {
			return err
		}
		next.UsageRef = fmt.Sprintf("%x", sha256.Sum256(data))
		if next.UsageRef != previous.UsageRef {
			durable, err := writeAtomicJSON(directory, usageSnapshotName(key, next.UsageRef), json.RawMessage(data))
			if err != nil {
				return err
			}
			if !durable {
				return errors.New("assignment usage snapshot could not be made durable")
			}
		}
	}
	durable, err := writeAtomicJSON(directory, key, next)
	if err != nil {
		return err
	}
	// The position now points to the durable new snapshot. Leave the prior
	// snapshot in place until the pointer replacement has succeeded.
	if durable && previous.UsageRef != next.UsageRef && assignmentFilename.MatchString(previous.UsageRef+".json") {
		if err := os.Remove(filepath.Join(directory, usageSnapshotName(key, previous.UsageRef))); err != nil && !errors.Is(err, os.ErrNotExist) {
			logFailure("usage_snapshot_cleanup_failed", err, "assignment=%q", key)
		}
	}
	return nil
}

func writeJSON(directory, key string, value any) error {
	_, err := writeAtomicJSON(directory, key, value)
	return err
}

func writeAtomicJSON(directory, key string, value any) (bool, error) {
	syncErr, err := jsonstore.Write(directory, key, value)
	if syncErr != nil {
		logFailure("directory_sync_failed", syncErr, "")
	}
	return syncErr == nil && err == nil, err
}

func createTempAt(root *os.Root, prefix string) (*os.File, string, error) {
	name := prefix + rand.Text()
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	return file, name, err
}
