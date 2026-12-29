package extension

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

func inventoryEndpoint(t *testing.T, rows string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/spool" || r.URL.Query().Get("allow_archived") != "true" {
			t.Errorf("unexpected access to the migration inventory: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(rows))
	}))
	t.Cleanup(server.Close)
	return server
}

func TestSpoolmanAddressMigrationPreservesStateAcrossRestarts(t *testing.T) {
	old := inventoryEndpoint(t, `[{"id":58,"registered":"2026-03-01T10:00:00Z"},{"id":7,"registered":"2025-09-10T00:00:00Z","archived":true}]`)
	moved := inventoryEndpoint(t, `[{"id":7,"registered":"2025-09-10T00:00:00Z","archived":true},{"id":90,"registered":"2026-11-03T22:00:00Z"},{"id":58,"registered":"2026-03-01T11:00:00+01:00","remaining_weight":299}]`)
	different := inventoryEndpoint(t, `[{"id":7,"registered":"2025-09-10T00:00:00Z","archived":true},{"id":58,"registered":"2026-03-02T10:00:00Z"}]`)
	grants := wirerpc.Grants{Data: t.TempDir()}
	start := func(address string) *module {
		t.Helper()
		m := &module{}
		if err := m.configure(t.Context(), settings{URL: address}, grants); err != nil {
			t.Fatal(err)
		}
		return m
	}

	m := start(old.URL)
	s := m.spool.Load()
	// The retired printer does not have to be listed at the time of the move.
	key := assignmentKey(s, "unavailable-printer", "0.1")
	a := assignment{SpoolID: 58, Pending: 15, PendingSpool: 58, PendingReason: "offline", Unassigned: 60,
		Version: 22, Revision: 3, StatsGeneration: 4, Baseline: &reading{MM: 100, Epoch: 1},
		History: []bookedUsage{{SpoolID: 58, MM: 40}}, UsageDays: map[string]usageDay{"2026-12-01": {Total: usageTotals{MM: 40}}}}
	if err := s.save(key, a); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(s.directory, s.statisticsKey(), 4); err != nil {
		t.Fatal(err)
	}
	mark, err := s.inventoryIdentity(t.Context())
	if err != nil || len(mark) != 2 {
		t.Fatalf("inventory proof: %v, %v", mark, err)
	}
	if err = m.rememberInventory(s, mark); err != nil {
		t.Fatal(err)
	}
	old.Close()

	m = start(moved.URL)
	s = m.spool.Load()
	if s.base != moved.URL || assignmentKey(s, "unavailable-printer", "0.1") != key || s.statsGeneration.Load() != 4 {
		t.Fatal("the address change did not retain the old assignment or statistics scope")
	}
	got, err := s.load(key)
	if err != nil || got.SpoolID != 58 || got.Pending != 15 || got.PendingReason != "unconfirmed" || got.Baseline == nil || got.Baseline.MM != 100 ||
		len(got.History) != 1 || got.Unassigned != 60 || got.UsageDays["2026-12-01"].Total.MM != 40 || got.Version != 22 || got.Revision != 3 {
		t.Fatalf("unexpected migrated state: %+v, %v", got, err)
	}
	if err := s.recoverBooking(t.Context(), key, got, "unavailable-printer", "0.1"); err != nil {
		t.Fatal(err)
	}
	exported, err := m.collectBackup(nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(exported)
	if err != nil || strings.Contains(string(raw), old.URL) || strings.Contains(string(raw), moved.URL) {
		t.Fatalf("backup includes a Spoolman address: %v", err)
	}

	isolated := start(different.URL).spool.Load()
	if isolated.seed() != different.URL || assignmentKey(isolated, "unavailable-printer", "0.1") == key {
		t.Fatal("a different inventory reused the same assignment scope")
	}
	s = start(moved.URL).spool.Load()
	if assignmentKey(s, "unavailable-printer", "0.1") != key {
		t.Fatal("the migrated scope was lost after restart")
	}
}

func TestUnavailableSpoolmanAddressDoesNotCommitNewBinding(t *testing.T) {
	old := inventoryEndpoint(t, `[{"id":1,"registered":"2026-03-01T10:00:00Z"}]`)
	unavailable := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(unavailable.Close)
	grants := wirerpc.Grants{Data: t.TempDir()}
	m := &module{}
	if err := m.configure(t.Context(), settings{URL: old.URL}, grants); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(filepath.Join(grants.Data, endpointFile))
	if err != nil {
		t.Fatal(err)
	}
	if err = m.configure(t.Context(), settings{URL: unavailable.URL}, grants); err == nil {
		t.Fatal("unavailable destination was treated as a verified inventory")
	}
	after, err := os.ReadFile(filepath.Join(grants.Data, endpointFile))
	if err != nil || string(original) != string(after) {
		t.Fatalf("registry changed after probe failure: %v", err)
	}
}

func TestSpoolmanMoveDoesNotAdoptUnverifiedAssignment(t *testing.T) {
	old := inventoryEndpoint(t, `[{"id":58,"registered":"2026-03-01T10:00:00Z"}]`)
	newAddress := inventoryEndpoint(t, `[{"id":58,"registered":"2026-03-01T10:00:00Z"},{"id":90,"registered":"2026-12-01T22:00:00Z"}]`)
	grants := wirerpc.Grants{Data: t.TempDir()}
	m := &module{}
	if err := m.configure(t.Context(), settings{URL: old.URL}, grants); err != nil {
		t.Fatal(err)
	}
	s := m.spool.Load()
	mark, err := s.inventoryIdentity(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err = m.rememberInventory(s, mark); err != nil {
		t.Fatal(err)
	}
	key := assignmentKey(s, "printer", "0")
	// The checkpoint predates spool 90, so the new spool 90 cannot be verified.
	if err = s.save(key, assignment{SpoolID: 90, Pending: 10, PendingReason: "offline"}); err != nil {
		t.Fatal(err)
	}
	if err = m.configure(t.Context(), settings{URL: newAddress.URL}, grants); err != nil {
		t.Fatal(err)
	}
	s = m.spool.Load()
	a, err := s.load(assignmentKey(s, "printer", "0"))
	if err != nil || a.SpoolID != 0 || a.Pending != 0 {
		t.Fatalf("unverified assignment leaked across addresses: %+v, %v", a, err)
	}
	previous, err := s.load(key)
	if err != nil || previous.SpoolID != 90 || previous.Pending != 10 {
		t.Fatalf("original assignment was lost: %+v, %v", previous, err)
	}
}

func TestSpoolmanMoveAllowsDeletedUnassignedSpool(t *testing.T) {
	old := inventoryEndpoint(t, `[{"id":58,"registered":"2026-03-01T10:00:00Z"},{"id":7,"registered":"2025-09-10T00:00:00Z"}]`)
	moved := inventoryEndpoint(t, `[{"id":58,"registered":"2026-03-01T10:00:00Z"}]`)
	for _, assigned := range []int{58, 7} {
		m := &module{}
		grants := wirerpc.Grants{Data: t.TempDir()}
		if err := m.configure(t.Context(), settings{URL: old.URL}, grants); err != nil {
			t.Fatal(err)
		}
		original := m.spool.Load()
		known, err := original.inventoryIdentity(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if err := m.rememberInventory(original, known); err != nil {
			t.Fatal(err)
		}
		key := assignmentKey(original, "printer", "0")
		if err := original.save(key, assignment{SpoolID: assigned}); err != nil {
			t.Fatal(err)
		}
		if err := m.configure(t.Context(), settings{URL: moved.URL}, grants); err != nil {
			t.Fatal(err)
		}
		changed := m.spool.Load()
		migrated := assignmentKey(changed, "printer", "0") == key
		if migrated != (assigned == 58) {
			t.Fatalf("migration with spool %d assigned: %t", assigned, migrated)
		}
		saved, err := original.load(key)
		if err != nil || saved.SpoolID != assigned {
			t.Fatalf("lost original assignment: %+v (%v)", saved, err)
		}
	}
}
