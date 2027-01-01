package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
	positionstate "github.com/tomatemozzarella/spoolman-connect/internal/position"
)

func TestBackupRestoreKeepsUsageAndDoesNotCarryPendingReplay(t *testing.T) {
	ctx := context.Background()
	source := &module{}
	if err := source.configure(ctx, settings{URL: "old:7912"}, wirerpc.Grants{Data: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	old := source.spool.Load()
	device := deviceapi.Device{ID: "previous", Serial: "TEST", Name: "Test", Model: "XL", State: map[string]json.RawMessage{
		"/tools/0/odometer_e": json.RawMessage("50"), "/tools/0/odometer_id": json.RawMessage("2"),
	}}
	key := assignmentKey(old, device.ID, "0")
	const generation = int64(1796799023276543291)
	pending := assignment{SpoolID: 8, Pending: 25, PendingReason: "offline", Baseline: &reading{MM: 20},
		Attempt: &debitAttempt{At: time.Now()}, Revision: 5, Version: 7, StatsGeneration: generation,
		UsageDays:    map[string]usageDay{"2026-12-01": {Total: usageTotals{MM: 37}}},
		PendingPrint: openUsage{Job: "7/1", Section: 2},
		Checkpoints:  []positionstate.Checkpoint{{Job: "7/1", Section: 2, Dialog: "43", MM: 37, At: time.Now()}},
		Measured:     []measuredUsage{{Key: "1/2", SpoolID: 8, OpenUsage: openUsage{Job: "7/1", Section: 2, MM: 40}}},
		History:      []bookedUsage{{SpoolID: 8, Job: "7/1", Section: 1, Name: "Test.bgcode", MM: 37, State: "confirmed"}},
	}
	if err := old.save(key, pending); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(old.directory, old.statisticsKey(), generation); err != nil {
		t.Fatal(err)
	}
	b, err := source.collectBackup([]deviceapi.Device{device})
	if err != nil {
		t.Fatal(err)
	}
	b.Created = time.Now()
	jsonBackup, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(jsonBackup), "old:7912") {
		t.Fatal("backup disclosed the source URL")
	}
	var zipped bytes.Buffer
	z := gzip.NewWriter(&zipped)
	_, _ = z.Write(jsonBackup)
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	b, err = decodeBackup(base64.StdEncoding.EncodeToString(zipped.Bytes()))
	if err != nil || !validBackup(b) {
		t.Fatalf("valid backup rejected: %v", err)
	}

	dir := t.TempDir()
	target := &module{}
	host := settings{URL: "new:7912", BackupKeep: 4}
	if err := target.configure(ctx, host, wirerpc.Grants{Data: dir}); err != nil {
		t.Fatal(err)
	}
	newSpool := target.spool.Load()
	device.ID, device.Name = "destination", "Renamed"
	targetKey := assignmentKey(newSpool, device.ID, "0")
	if err := newSpool.save(targetKey, assignment{Version: 18, Revision: 9}); err != nil {
		t.Fatal(err)
	}
	current, err := target.collectBackup([]deviceapi.Device{device})
	if err != nil {
		t.Fatal(err)
	}
	targets, _, ok := backupTargets(newSpool, b, []deviceapi.Device{device})
	if !ok {
		t.Fatal("backup target could not be matched")
	}
	records, preview, err := target.prepareRestore(b, current, targets)
	if err != nil || preview.Matched != 1 || preview.Pending != 1 || preview.Existing != 1 {
		t.Fatalf("preview %+v err %v", preview, err)
	}
	current.Assignments[targetKey] = backupRecord{State: assignment{Version: 19}}
	_, changed, err := target.prepareRestore(b, current, targets)
	if err != nil || changed.Token == preview.Token {
		t.Fatal("changed records accepted the old preview token")
	}
	if err := target.activateRestore(b, records); err != nil {
		t.Fatal(err)
	}
	restarted := &module{}
	if err := restarted.configure(ctx, host, wirerpc.Grants{Data: dir}); err != nil {
		t.Fatal(err)
	}
	s := restarted.spool.Load()
	a, err := s.load(targetKey)
	if err != nil || a.Baseline != nil || a.Attempt != nil || a.PendingReason != "unconfirmed" || a.Version != 19 ||
		a.Revision != 10 || a.Pending != 25 || len(a.History) != 1 || s.statsGeneration.Load() != 0 || a.StatsGeneration != 0 || len(a.UsageDays) != 1 ||
		a.History[0].Section != 1 || a.PendingPrint.Section != 2 || len(a.Checkpoints) != 1 || a.Checkpoints[0].Dialog != "43" ||
		len(a.Measured) > 0 || a.Prints["1/2"].Section != 2 || a.Prints["1/2"].MM != 40 ||
		s.base != "http://new:7912" || restarted.configured.BackupKeep != 4 {
		t.Fatalf("incorrect restored record: %+v, generation %d, error %v", a, s.statsGeneration.Load(), err)
	}
}

func TestBackupRoutesRequirePermissionAndRejectUnsafeData(t *testing.T) {
	m := &module{}
	for _, tc := range []struct{ method, path string }{
		{"GET", "/data-backup"}, {"POST", "/data-backup/preview"}, {"POST", "/data-backup/restore"},
	} {
		rec := httptest.NewRecorder()
		m.routes().ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s returned %d", tc.path, rec.Code)
		}
	}
	b := backupData{Format: 1, Preferences: portableSettings(settings{}), Statistics: map[string]int64{}, Assignments: map[string]backupRecord{
		"../preferences.json": {},
	}}
	if validBackup(b) {
		t.Fatal("unsafe assignment name accepted")
	}
	b.Assignments = map[string]backupRecord{}
	b.Preferences.BackupEnabled = true
	if validBackup(b) {
		t.Fatal("source backup settings accepted")
	}
}

func TestRestorePreservesTargetStatisticsGeneration(t *testing.T) {
	m := &module{}
	if err := m.configure(context.Background(), settings{URL: "spoolman:7912"}, wirerpc.Grants{Data: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	key := m.spool.Load().statisticsKey()
	if err := writeJSON(m.spool.Load().directory, key, int64(123)); err != nil {
		t.Fatal(err)
	}
	b := backupData{ActiveStatistics: key, Statistics: map[string]int64{key: 456}}
	if err := m.activateRestore(b, nil); err != nil {
		t.Fatal(err)
	}
	if got := m.spool.Load().statsGeneration.Load(); got != 123 {
		t.Fatalf("restored generation: %d", got)
	}
}

func TestBackupAcceptsMissingCategoriesAndRejectsInvalidUsage(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state assignment
		valid bool
	}{
		{"missing categories", assignment{UsageDays: map[string]usageDay{"2026-12-01": {}}}, true},
		{"bad date", assignment{UsageDays: map[string]usageDay{"2026-02-31": {}}}, false},
		{"negative category", assignment{UsageDays: map[string]usageDay{"2026-12-01": {
			Colors: map[string]usageTotals{"aabbcc": {MM: -1}},
		}}}, false},
		{"negative history", assignment{History: []bookedUsage{{Grams: -1}}}, false},
		{"negative history spool", assignment{History: []bookedUsage{{SpoolID: -1}}}, false},
		{"negative open print", assignment{Prints: map[string]openUsage{"job": {MM: -1}}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := backupData{Format: 1, Preferences: portableSettings(settings{}), Statistics: map[string]int64{},
				Assignments: map[string]backupRecord{strings.Repeat("a", 64) + ".json": {State: tc.state}}}
			if got := validBackup(b); got != tc.valid {
				t.Fatalf("validBackup = %t, want %t", got, tc.valid)
			}
		})
	}
}

func TestRestoreCleanupKeepsActiveAndTwoPreviousRestores(t *testing.T) {
	dir := t.TempDir()
	for version, name := range map[string]string{"10": "restore-10", "20": "restore-20",
		"30": "restore-30", "40": "restore-40", "50": "restore-50", "": "unrelated"} {
		target := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Join(target, "assignments"), 0700); err != nil {
			t.Fatal(err)
		}
		if version != "50" {
			if err := writeJSON(target, preferencesFile, storedPreferences{Version: version}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := pruneRestoreDirectories(dir, "restore-10"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"restore-10", "restore-30", "restore-40", "restore-50", "unrelated"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "restore-20")); !os.IsNotExist(err) {
		t.Fatalf("old completed restore was retained: %v", err)
	}
}

func TestBackupRetentionLeavesUnrelatedFiles(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	now := time.Date(2026, 12, 1, 1, 0, 0, 0, time.UTC)
	names := []string{}
	for i := range 3 {
		created := now.Add(time.Hour * time.Duration(i))
		name := "spoolman-connect-" + created.Format("20060102T150405.000000000Z") + ".json"
		if err := writeAutomaticBackup(root, name, backupData{Format: 1, Created: created}, backupLimit); err != nil {
			t.Fatal(err)
		}
		if !isAutomaticBackup(root, name) {
			t.Fatalf("complete backup not recognized: %s", name)
		}
		names = append(names, name)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	partial := "spoolman-connect-" + now.Add(24*time.Hour).Format("20060102T150405.000000000Z") + ".json"
	if err := root.WriteFile(partial, []byte(`{"format":1,"created":`), 0600); err != nil {
		t.Fatal(err)
	}
	if isAutomaticBackup(root, partial) {
		t.Fatal("incomplete backup accepted")
	}
	var verification backupVerification
	if !verification.valid(root, names[2]) || !verification.valid(root, names[2]) || verification.valid(root, partial) {
		t.Fatal("unexpected automatic backup verification")
	}
	if err := verification.prune(root, names, len(names), 2); err != nil {
		t.Fatal(err)
	}
	if _, err := root.Stat(names[0]); !os.IsNotExist(err) {
		t.Fatalf("old backup still present: %v", err)
	}
	for _, name := range append(names[1:], "notes.json") {
		if _, err := root.Stat(name); err != nil {
			t.Fatal(err)
		}
	}
	if err := verification.prune(root, []string{names[1], names[2], partial}, 1, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := root.Stat(names[1]); err != nil {
		t.Fatal("lost the most recent valid backup on the corrected clock", err)
	}
	if _, err := root.Stat(names[2]); !os.IsNotExist(err) {
		t.Fatalf("future backup used the only retention slot: %v", err)
	}
}

func TestAutomaticBackupDiscardsPartialStream(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	at := time.Date(2026, 12, 1, 1, 0, 0, 0, time.UTC)
	name := "spoolman-connect-" + at.Format("20060102T150405.000000000Z") + ".json"
	history := make([]bookedUsage, 1024)
	for i := range history {
		history[i] = bookedUsage{Name: strings.Repeat("x", 80)}
	}
	backup := backupData{Format: 1, Created: at, Assignments: map[string]backupRecord{
		"record": {State: assignment{History: history}},
	}}
	// Exceed the limit after the 32 KiB streaming buffer has flushed.
	if err := writeAutomaticBackup(root, name, backup, 48<<10); err != errBackupLimit {
		t.Fatalf("oversized backup returned %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("partial stream left files: %v, %v", entries, err)
	}
	if err := writeAutomaticBackup(root, name, backup, backupLimit); err != nil {
		t.Fatal(err)
	}
	if !isAutomaticBackup(root, name) {
		t.Fatal("retry did not publish a complete backup")
	}
}

func TestLegacyBackupFolderCannotRedirectWrites(t *testing.T) {
	directory, external := t.TempDir(), t.TempDir()
	cfg := portableSettings(settings{})
	cfg.BackupEnabled, cfg.BackupFolder = true, external
	if validPreferences(cfg) {
		t.Fatal("API accepted a custom backup folder")
	}
	if err := writeJSON(directory, preferencesFile, storedPreferences{Values: cfg}); err != nil {
		t.Fatal(err)
	}
	m := &module{}
	if err := m.configure(t.Context(), settings{URL: "localhost:7912"}, wirerpc.Grants{Data: directory}); err != nil {
		t.Fatal(err)
	}
	if !m.configured.BackupEnabled || m.configured.BackupFolder != "" {
		t.Fatalf("legacy backup settings not migrated: %+v", m.configured)
	}
	root, err := openBackupRoot(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, err := os.Stat(filepath.Join(external, "spoolman-connect-backups")); !os.IsNotExist(err) {
		t.Fatalf("legacy target was accessed: %v", err)
	}
}

func TestStreamedBackupPreservesWireFormatAndLimit(t *testing.T) {
	at := time.Now().UTC()
	b := backupData{
		Format: 1, Created: at, Preferences: portableSettings(settings{}), Statistics: map[string]int64{"statistics-test": 1},
		ActiveStatistics: "statistics-test", Assignments: map[string]backupRecord{
			"tool": {Position: &backupPosition{Device: "test", Tool: "0"}, State: assignment{
				SpoolID: 12, History: []bookedUsage{{SpoolID: 12, Name: "part\n<&>", MM: 30, At: at}},
				UsageDays: map[string]usageDay{"2026-12-01": {Total: usageTotals{MM: 30}}},
				Prints:    map[string]openUsage{"job": {Name: "open", MM: 5}},
			}},
			"empty": {},
		},
	}
	original, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	var stream bytes.Buffer
	if err := streamBackup(&stream, b, len(original)); err != nil {
		t.Fatal(err)
	}
	var restored backupData
	if err := json.Unmarshal(stream.Bytes(), &restored); err != nil {
		t.Fatal(err)
	}
	normalized, err := json.Marshal(restored)
	if err != nil || !bytes.Equal(normalized, original) {
		t.Fatalf("streamed JSON differs from the original: %s (%v)", normalized, err)
	}
	if err := streamBackup(io.Discard, b, len(original)-1); err != errBackupLimit {
		t.Fatalf("unexpected limit result: %v", err)
	}
}
