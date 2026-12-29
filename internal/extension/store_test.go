package extension

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAssignmentStoreMovesLegacyUsageAndReusesSnapshotForCounterWrites(t *testing.T) {
	directory := t.TempDir()
	s := &spoolman{directory: directory}
	key := strings.Repeat("a", 64) + ".json"
	legacy := assignment{SpoolID: 8, Baseline: &reading{MM: 100},
		History:   []bookedUsage{{SpoolID: 8, MM: 12, State: "assumed", Retried: true, Reason: "legacy"}},
		UsageDays: map[string]usageDay{"2026-12-01": {Total: usageTotals{MM: 12}}},
	}
	if err := writeJSON(directory, key, legacy); err != nil {
		t.Fatal(err)
	}
	a, err := s.load(key)
	if err != nil || len(a.History) != 1 || a.History[0].Reason != "legacy" {
		t.Fatalf("legacy data was not read: %+v, %v", a, err)
	}
	a.Baseline.MM = 115
	if err := s.save(key, a); err != nil {
		t.Fatal(err)
	}
	readRaw := func() storedAssignment {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(directory, key))
		if err != nil {
			t.Fatal(err)
		}
		var raw storedAssignment
		if err := json.Unmarshal(data, &raw); err != nil {
			t.Fatal(err)
		}
		return raw
	}
	raw := readRaw()
	if raw.UsageRef == "" || raw.History != nil || raw.UsageDays != nil || raw.SchemaVersion != dataSchemaVersion {
		t.Fatalf("usage was not separated from the counter state: %+v", raw)
	}
	a.Baseline.MM++
	if err := s.save(key, a); err != nil {
		t.Fatal(err)
	}
	if got := readRaw(); got.UsageRef != raw.UsageRef || got.Baseline.MM != 116 {
		t.Fatalf("counter-only write changed the usage snapshot: %+v", got)
	}
	old := filepath.Join(directory, usageSnapshotName(key, raw.UsageRef))
	a.History = append(a.History, bookedUsage{SpoolID: 8, MM: 5, State: "confirmed"})
	if err := s.save(key, a); err != nil {
		t.Fatal(err)
	}
	updated, err := s.load(key)
	if err != nil || len(updated.History) != 2 || updated.UsageDays["2026-12-01"].Total.MM != 12 {
		t.Fatalf("usage snapshot was not loaded: %+v, %v", updated, err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("old usage snapshot was retained: %v", err)
	}
	snapshot := filepath.Join(directory, usageSnapshotName(key, readRaw().UsageRef))
	if err := os.Remove(snapshot); err != nil {
		t.Fatal(err)
	}
	if _, err := s.load(key); err == nil {
		t.Fatal("broken snapshot reference was mistaken for a new position")
	}
}

func TestSpoolInUseReadsOnlyAssignmentState(t *testing.T) {
	s := &spoolman{directory: t.TempDir(), storeLocks: &assignmentStoreLocks{}}
	key := strings.Repeat("b", 64) + ".json"
	if err := s.save(key, assignment{SpoolID: 8, PendingSpool: 9, Pending: 10, History: []bookedUsage{{SpoolID: 8, MM: 10}}}); err != nil {
		t.Fatal(err)
	}
	stored, _, err := readStoredAssignment(s.directory, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(s.directory, usageSnapshotName(key, stored.UsageRef))); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{8, 9, 10} {
		inUse, err := s.spoolInUse(id)
		if err != nil || inUse != (id != 10) {
			t.Fatalf("spool %d in use: %t, %v", id, inUse, err)
		}
	}
}

func TestStartupCleanupPreservesReferencedUsage(t *testing.T) {
	dir := t.TempDir()
	key := strings.Repeat("a", 64) + ".json"
	if err := writeAssignment(dir, key, assignment{History: []bookedUsage{{SpoolID: 1, MM: 1}}}); err != nil {
		t.Fatal(err)
	}
	orphan := usageSnapshotName(key, strings.Repeat("b", 64))
	for _, name := range []string{orphan, ".assignment-123", "notes.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := cleanupAssignmentFiles(dir); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readAssignment(dir, key, 0); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{orphan, ".assignment-123"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("orphan %s retained: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "notes.json")); err != nil {
		t.Fatal(err)
	}
}
