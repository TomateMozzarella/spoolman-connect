package extension

import (
	"context"
	"encoding/json"
	"errors"
	"hash/maphash"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
	"github.com/tomatemozzarella/spoolman-connect/internal/storage"
)

func TestAssignmentsKeepSeparateCountersAndDoNotReplay(t *testing.T) {
	t.Run("legacy JSON", func(t *testing.T) { checkAssignmentsKeepSeparateCountersAndDoNotReplay(t, nil) })
	t.Run("SQLite", func(t *testing.T) {
		checkAssignmentsKeepSeparateCountersAndDoNotReplay(t, sqliteGrants(t.TempDir()).Database)
	})
	t.Run("PostgreSQL", func(t *testing.T) {
		checkAssignmentsKeepSeparateCountersAndDoNotReplay(t, postgresGrants(t, t.TempDir()).Database)
	})
}

func checkAssignmentsKeepSeparateCountersAndDoNotReplay(t *testing.T, grant *wirerpc.DatabaseGrant) {
	received := map[string]float64{}
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			http.NotFound(w, r)
			return
		}
		var body struct {
			Length float64 `json:"use_length"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		requests++
		received[r.URL.Path] += body.Length
		if r.URL.Path == "/api/v1/spool/33/use" {
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer server.Close()
	s := &spoolman{base: server.URL, directory: t.TempDir(), client: server.Client()}
	if grant != nil {
		db, _, err := storage.Open(t.Context(), *grant)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		s.database = db
	}
	m := &module{}
	m.spool.Store(s)
	ctx := context.Background()
	sampleTime := time.Now().UnixNano()
	for _, tc := range []struct {
		device, tool string
		spool        int
		length       float64
	}{
		{"printer-a", "0", 11, 75},
		{"printer-b", "0.0", 22, 124.5},
		{"printer-b", "0.1", 33, 36},
	} {
		key := assignmentKey(s, tc.device, tc.tool)
		if err := s.save(key, assignment{SpoolID: tc.spool, Baseline: &reading{MM: 100, Epoch: 2}}); err != nil {
			t.Fatal(err)
		}
		r := &reading{MM: 100 + tc.length, Epoch: 2}
		if err := m.track(ctx, s, tc.device, tc.tool, r, sampleTime); (err != nil) != (tc.spool == 33) {
			t.Fatalf("unexpected booking error for spool %d: %v", tc.spool, err)
		}
		restarted := &module{}
		restarted.spool.Store(s)
		if err := restarted.track(ctx, s, tc.device, tc.tool, r, sampleTime); err != nil {
			t.Fatal(err)
		}
		saved, err := s.load(key)
		if err != nil || (saved.Pending > 0) != (tc.spool == 33) {
			t.Fatalf("unexpected saved record %+v, error %v", saved, err)
		}
	}
	if want := map[string]float64{
		"/api/v1/spool/11/use": 75, "/api/v1/spool/22/use": 124.5, "/api/v1/spool/33/use": 36,
	}; requests != 3 || !maps.Equal(received, want) {
		t.Fatalf("got %d requests, bookings %v, want %v", requests, received, want)
	}
}

func TestSlowDebitDoesNotBlockAnotherPrinter(t *testing.T) {
	started := make(chan struct{})
	unblock := make(chan struct{})
	defer close(unblock)
	s := &spoolman{base: "http://spoolman", directory: t.TempDir(), client: &http.Client{
		Transport: testTransport(func(req *http.Request) (*http.Response, error) {
			if strings.Contains(req.URL.Path, "/11/") {
				close(started)
				select {
				case <-unblock:
				case <-req.Context().Done():
					return nil, req.Context().Err()
				}
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(""))}, nil
		}),
	}}
	m := &module{}
	m.publishSettings(settings{}, s, &printPreferences{})
	first := "primary"
	second := "secondary"
	shard := func(device string) uint64 {
		return maphash.String(positionLockSeed, assignmentKey(s, device, "0")) % uint64(len(m.positionWrites))
	}
	for shard(second) == shard(first) {
		second += "x"
	}
	for device, id := range map[string]int{first: 11, second: 22} {
		if err := s.save(assignmentKey(s, device, "0"), assignment{SpoolID: id, Baseline: &reading{MM: 100, Epoch: 1}}); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	firstDone := make(chan error, 1)
	go func() { firstDone <- m.track(ctx, s, first, "0", &reading{MM: 110, Epoch: 1}, time.Now().UnixNano()) }()
	defer func() { cancel(); <-firstDone }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("first debit did not start")
	}
	if err := m.track(ctx, s, second, "0", &reading{MM: 115, Epoch: 1}, time.Now().UnixNano()); err != nil {
		t.Fatalf("second printer waited for the blocked debit: %v", err)
	}
	other, err := s.load(assignmentKey(s, second, "0"))
	if err != nil || len(other.History) != 1 || other.History[0].MM != 15 {
		t.Fatalf("second printer did not finish its booking: %+v, %v", other, err)
	}
}

func TestFeederReportsSlotsInsteadOfParent(t *testing.T) {
	tools := positions(deviceapi.Device{State: map[string]json.RawMessage{
		connectorapi.ToolPath("0", connectorapi.FeederSlotCount): json.RawMessage("2"),
		connectorapi.ToolPath("0", connectorapi.OdometerE):       json.RawMessage("95"),
		connectorapi.ToolPath("0.0", connectorapi.OdometerE):     json.RawMessage("15"),
		connectorapi.ToolPath("0.1", connectorapi.OdometerE):     json.RawMessage("80"),
	}})
	if len(tools) != 2 || tools[0].ID != "0.0" || tools[1].ID != "0.1" {
		t.Fatalf("expected the two slots without their parent: %#v", tools)
	}
}

func TestPrintCancellationPreservesFinalExtrusion(t *testing.T) {
	before := assignment{SpoolID: 58, Baseline: &reading{MM: 100, Epoch: 1,
		Job: &printReading{ID: "test", Active: true, Started: 1}}}
	after, changed := advance(before, &reading{MM: 107, Epoch: 1,
		Job: &printReading{ID: "test", Active: false}})
	if !changed || after.Pending != 7 || after.DebitSpool() != 58 || after.Baseline.MM != 107 {
		t.Fatalf("final measured extrusion was lost: %+v", after)
	}
}

func TestQueuedPrintsKeepMeasuredUsageSeparate(t *testing.T) {
	for _, spoolID := range []int{0, 58} {
		s := &spoolman{}
		var a assignment
		a.SpoolID = spoolID
		for i, job := range []string{"queued-first", "queued-second"} {
			start := float64(i) * 40
			a, _ = advance(a, &reading{MM: start, Epoch: 1, Job: &printReading{ID: job, Name: "Part", Active: true, Started: int64(i + 1)}})
			a, _ = advance(a, &reading{MM: start + 40, Epoch: 1, Job: &printReading{ID: job, Name: "Part", Active: false}})
			if spoolID != 0 {
				if a.Pending != 40 {
					t.Fatalf("expected 40 measured millimetres for %s, got %+v", job, a)
				}
				a = s.completeBooking(a, "confirmed")
			}
			if _, changed := advance(a, &reading{MM: start + 40, Epoch: 1, Job: &printReading{ID: job, Name: "Part", Active: false}}); changed {
				t.Fatal("duplicate observation changed the booking")
			}
		}
		if spoolID == 0 && (len(a.Prints) != 2 || a.Prints["1"].MM != 40 || a.Prints["2"].MM != 40) {
			t.Fatalf("lost unassigned usage for two queued jobs: %+v", a.Prints)
		}
		if spoolID != 0 && (len(a.History) != 2 || a.History[0].Job == a.History[1].Job) {
			t.Fatalf("queued jobs were not recorded separately: %+v", a.History)
		}
	}
}

func TestPendingDebitPreservesLaterContinuousExtrusion(t *testing.T) {
	var sent []float64
	client := &http.Client{Transport: testTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodGet {
			return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, nil
		}
		var payload struct {
			Length float64 `json:"use_length"`
		}
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			return nil, err
		}
		sent = append(sent, payload.Length)
		if len(sent) == 2 {
			return nil, io.EOF
		}
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
	})}
	s := &spoolman{base: "http://spoolman", directory: t.TempDir(), client: client}
	m := &module{}
	m.spool.Store(s)
	key := assignmentKey(s, "printer", "0")
	if err := s.save(key, assignment{SpoolID: 8, Baseline: &reading{MM: 100, Epoch: 1}}); err != nil {
		t.Fatal(err)
	}
	track := func(mm float64) error {
		return m.track(context.Background(), s, "printer", "0", &reading{MM: mm, Epoch: 1}, time.Now().UnixNano())
	}
	if err := track(120); err != nil {
		t.Fatal(err)
	}
	if err := track(140); !errors.Is(err, io.EOF) {
		t.Fatalf("expected a pending debit, got %v", err)
	}
	if err := track(170); err != nil {
		t.Fatal(err)
	}
	pending, err := s.load(key)
	if err != nil || pending.Pending != 20 || pending.Baseline.MM != 140 || len(sent) != 2 {
		t.Fatalf("unexpected paused state: %+v, requests %v, error %v", pending, sent, err)
	}
	if err := s.save(key, s.completeBooking(pending, "reviewed")); err != nil {
		t.Fatal(err)
	}
	if err := track(170); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sent, []float64{20, 20, 30}) {
		t.Fatalf("expected only the new extrusion after review, got %v", sent)
	}
}

func TestGCodeToolsRespectsFeederAndExplicitMapping(t *testing.T) {
	tree := connectorapi.ReadTools(map[string]json.RawMessage{
		connectorapi.ToolPath("0", connectorapi.FeederSlotCount): json.RawMessage("2"),
		connectorapi.ToolPath("0.0", connectorapi.OdometerE):     json.RawMessage("15"),
		connectorapi.ToolPath("0.1", connectorapi.OdometerE):     json.RawMessage("80"),
	})
	if got := gcodeTools(tree, "0.1"); !slices.Equal(got, []int{1}) {
		t.Fatalf("default feeder slot: got %v, want [1]", got)
	}
	tree.GCodeToolMap = map[int]connectorapi.ToolID{1: "0.0", 4: "0.1"}
	if got := gcodeTools(tree, "0.1"); !slices.Equal(got, []int{4}) {
		t.Fatalf("overridden feeder slot: got %v, want [4]", got)
	}
}

func TestConfigureSpoolmanAddress(t *testing.T) {
	m := &module{}
	grants := wirerpc.Grants{Data: t.TempDir()}
	for _, raw := range []string{"192.0.2.55:8000/", " http://192.0.2.55:8000/ ", "http://192.0.2.55:8000"} {
		if err := m.configure(context.Background(), settings{URL: raw}, grants); err != nil {
			t.Fatal(err)
		}
		if s := m.spool.Load(); s == nil || s.invalid || s.base != "http://192.0.2.55:8000" {
			t.Fatalf("invalid normalization for %q: %+v", raw, s)
		}
	}
	for raw, want := range map[string]int{"": 409, "ftp://spoolman": 422} {
		if err := m.configure(context.Background(), settings{URL: raw}, grants); err != nil {
			t.Fatal(err)
		}
		response := serveViewer(t, m, "/spools")
		if response.Status != want {
			t.Fatalf("unexpected status for %q: %d", raw, response.Status)
		}
	}
}

func TestAdvance(t *testing.T) {
	base := assignment{SpoolID: 5, Baseline: &reading{MM: 100, Epoch: 3, Tag: "tag-a"}}
	cases := []struct {
		name    string
		start   assignment
		sample  reading
		changed bool
		spool   int
		pending float64
	}{
		{"measured delta", base, reading{MM: 125, Epoch: 3, Tag: "tag-a"}, true, 5, 25},
		{"duplicate telemetry", base, reading{MM: 100, Epoch: 3, Tag: "tag-a"}, false, 5, 0},
		{"stale telemetry", base, reading{MM: 85, Epoch: 3, Tag: "tag-a"}, false, 5, 0},
		{"printer counter reset", base, reading{MM: 200, Epoch: 4, Tag: "tag-a"}, true, 5, 0},
		{"tag switch", base, reading{MM: 125, Epoch: 3, Tag: "tag-b"}, true, 0, 0},
		{"unassigned starts its baseline", assignment{}, reading{MM: 125, Epoch: 3, Tag: ""}, true, 0, 0},
		{"ambiguous debit", assignment{SpoolID: 5, Pending: 25}, reading{MM: 150, Epoch: 3, Tag: "tag-a"}, false, 5, 25},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			next, changed := advance(tc.start, &tc.sample)
			if changed != tc.changed || next.SpoolID != tc.spool || next.Pending != tc.pending {
				t.Fatalf("advance returned %+v, changed=%v", next, changed)
			}
		})
	}
}

func TestUnassignedUsageSurvivesRestartAndCounterReset(t *testing.T) {
	s := &spoolman{base: "http://spoolman", directory: t.TempDir()}
	key := assignmentKey(s, "printer", "0")
	for _, sample := range []reading{
		{MM: 100, Epoch: 1}, {MM: 175, Epoch: 1}, {MM: 175, Epoch: 1},
		{MM: 10, Epoch: 2}, {MM: 35, Epoch: 2},
	} {
		m := &module{}
		m.spool.Store(s)
		if err := m.track(context.Background(), s, "printer", "0", &sample, time.Now().UnixNano()); err != nil {
			t.Fatal(err)
		}
	}
	a, err := s.load(key)
	if err != nil || a.Unassigned != 100 || a.Pending != 0 || a.SpoolID != 0 {
		t.Fatalf("got %+v, error %v; want 100 mm for later booking", a, err)
	}
}

func TestOpenUsageSeparatesPrintsAndUnclearIntervals(t *testing.T) {
	a := assignment{}
	for _, r := range []reading{
		{MM: 100}, {MM: 105, Job: &printReading{ID: "1", Name: "holder.gcode", Active: true}},
		{MM: 125, Job: &printReading{ID: "1", Name: "holder.gcode", Active: true}},
		{MM: 130, Job: &printReading{ID: "1"}},
		{MM: 140, Job: &printReading{ID: "2", Name: "lid.gcode", Active: true}},
		{MM: 155, Job: &printReading{ID: "2", Name: "lid.gcode", Active: true}},
	} {
		a, _ = advance(a, &r)
	}
	got := map[string]float64{}
	for _, entry := range a.Prints {
		got[entry.Name] = entry.MM
	}
	if len(a.Prints) != 2 || !maps.Equal(got, map[string]float64{"holder.gcode": 25, "lid.gcode": 15}) || a.Unassigned != 15 {
		t.Fatalf("got print usage %v and %.2f mm unclassified", got, a.Unassigned)
	}
}

func TestTagChangeKeepsAmbiguousUsageForReview(t *testing.T) {
	a := assignment{SpoolID: 5, Baseline: &reading{MM: 100, Epoch: 1, Tag: "old"}}
	next, changed := advance(a, &reading{MM: 134, Epoch: 1, Tag: "new"})
	if !changed || next.SpoolID != 0 || next.Pending != 0 || next.Unassigned != 34 {
		t.Fatalf("unexpected state after tag change: %+v", next)
	}
}

func TestTrackingIgnoresAnOutdatedSpoolmanConfiguration(t *testing.T) {
	s := &spoolman{base: "http://previous", directory: t.TempDir()}
	m := &module{}
	m.spool.Store(&spoolman{base: "http://current"})
	key := assignmentKey(s, "printer", "0")
	if err := m.track(context.Background(), s, "printer", "0", &reading{MM: 100}, time.Now().UnixNano()); err != nil {
		t.Fatal(err)
	}
	a, err := s.load(key)
	if err != nil || a.Baseline != nil {
		t.Fatalf("outdated sample saved %+v (%v)", a, err)
	}
}

func TestSwitchPreservesOldAndNewSpoolConsumption(t *testing.T) {
	a := assignment{SpoolID: 3, Baseline: &reading{MM: 100, Epoch: 1}}
	changed := switchAssignment(a, 9, &reading{MM: 122, Epoch: 1}, 42)
	if changed.SpoolID != 9 || changed.PendingSpool != 3 || changed.Pending != 22 || changed.Revision != 1 {
		t.Fatalf("switch saved %+v", changed)
	}
	changed.Pending, changed.PendingSpool = 0, 0
	next, ok := advance(changed, &reading{MM: 138, Epoch: 1})
	if !ok || next.SpoolID != 9 || next.Pending != 16 {
		t.Fatalf("next tracking sample saved %+v", next)
	}
}

func TestArchiveProtectsAssignedAndPendingSpools(t *testing.T) {
	s := &spoolman{base: "http://spoolman", directory: t.TempDir()}
	if err := s.save(assignmentKey(s, "printer", "0"), assignment{SpoolID: 4, PendingSpool: 7, Pending: 25}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[int]bool{4: true, 7: true, 9: false} {
		if got, err := s.spoolInUse(id); err != nil || got != want {
			t.Fatalf("spool %d in use = %v (%v), want %v", id, got, err, want)
		}
	}
}

func TestInventoryRoutesRequirePermissionAndPublish(t *testing.T) {
	document, err := os.ReadFile("../../openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := routesapi.ParseFragment(document); err != nil {
		t.Fatal(err)
	}
	module := &module{}
	rec := httptest.NewRecorder()
	module.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodPatch, "/spools/4", strings.NewReader(`{"archived":true}`)))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("anonymous inventory mutation returned %d", rec.Code)
	}
}

func TestSpoolmanTransportErrorDoesNotExposeURLPath(t *testing.T) {
	s := &spoolman{
		base: "http://spoolman/private-proxy-path",
		client: &http.Client{Transport: testTransport(func(*http.Request) (*http.Response, error) {
			return nil, context.DeadlineExceeded
		})},
	}
	err := s.request(context.Background(), http.MethodGet, "", nil, nil)
	if !errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "private-proxy-path") {
		t.Fatalf("unexpected transport error: %v", err)
	}
}

func TestPreflightPreferencesCanBeDisabledIndependently(t *testing.T) {
	m := &module{}
	grants := wirerpc.Grants{Data: t.TempDir()}
	off := false
	for _, tc := range []struct {
		cfg  settings
		want printPreferences
	}{
		{settings{}, printPreferences{Confirm: true, MaterialWarning: true, SpoolSuggestions: true, UsageUnit: "g"}},
		{settings{MaterialWarning: &off}, printPreferences{Confirm: true, SpoolSuggestions: true, UsageUnit: "g"}},
		{settings{SpoolSuggestions: &off}, printPreferences{Confirm: true, MaterialWarning: true, UsageUnit: "g"}},
		{settings{MaterialWarning: &off, SpoolSuggestions: &off}, printPreferences{Confirm: true, UsageUnit: "g"}},
		{settings{Confirm: &off}, printPreferences{MaterialWarning: true, SpoolSuggestions: true, UsageUnit: "g"}},
		{settings{UsageUnit: " MM "}, printPreferences{Confirm: true, MaterialWarning: true, SpoolSuggestions: true, UsageUnit: "mm"}},
	} {
		if err := m.configure(context.Background(), tc.cfg, grants); err != nil {
			t.Fatal(err)
		}
		response := serveViewer(t, m, "/print-policy")
		var got printPreferences
		if err := json.Unmarshal(response.Body, &got); err != nil || got != tc.want {
			t.Fatalf("got %+v (%v), want %+v", got, err, tc.want)
		}
	}
}

func serveViewer(t *testing.T, m *module, path string) routesapi.Response {
	t.Helper()
	params, err := json.Marshal(routesapi.Request{Method: http.MethodGet, Path: path, Principal: "test-viewer"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := routesapi.Serve(m.routes())(t.Context(), wirerpc.Call{Params: params})
	if err != nil {
		t.Fatal(err)
	}
	return result.(routesapi.Response)
}

type testTransport func(*http.Request) (*http.Response, error)

func (transport testTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return transport(r)
}

func TestManualBookingKeepsCurrentSpoolAndLeavesUncertainDebitForReview(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusBadGateway} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var requests int
			client := &http.Client{Transport: testTransport(func(r *http.Request) (*http.Response, error) {
				requests++
				var body map[string]float64
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["use_length"] != 75 ||
					r.Method != http.MethodPut || r.URL.Path != "/api/v1/spool/17/use" {
					t.Errorf("unexpected debit: %s %s %v (%v)", r.Method, r.URL.Path, body, err)
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"id":17,"filament":{"material":"PLA","diameter":1.75,"density":1.24}}`))}, nil
			})}
			s := &spoolman{base: "http://spoolman", directory: t.TempDir(), client: client}
			key := assignmentKey(s, "printer", "0")
			intent := assignment{SpoolID: 5, PendingSpool: 17, Pending: 75, Version: 1}
			if err := s.save(key, intent); err != nil {
				t.Fatal(err)
			}
			if err := s.finishBooking(context.Background(), key, intent); (err != nil) != (status != http.StatusOK) {
				t.Fatalf("unexpected booking error: %v", err)
			}
			got, err := s.load(key)
			want := intent
			want.SchemaVersion = dataSchemaVersion
			if status == http.StatusOK {
				want.Pending, want.PendingSpool, want.Version = 0, 0, 2
				if len(got.History) != 1 || got.History[0].SpoolID != 17 || got.History[0].MM != 75 ||
					got.History[0].State != "confirmed" || got.History[0].At.IsZero() {
					t.Fatalf("unexpected history: %+v", got.History)
				}
				got.History = nil
				var measured float64
				for _, day := range got.UsageDays {
					measured += day.Total.MM
				}
				if measured != 75 {
					t.Fatalf("unexpected daily totals: %+v", got.UsageDays)
				}
				got.UsageDays = nil
			} else {
				want.PendingReason = "unconfirmed"
			}
			if err != nil || !reflect.DeepEqual(got, want) || requests != 1 {
				t.Fatalf("got %+v and %d requests (%v), want %+v and 1 request", got, requests, err, want)
			}
		})
	}
}

func TestInterruptedBookingRecordsReasonWithoutRepeatingDebit(t *testing.T) {
	requests := 0
	s := &spoolman{
		base: "http://spoolman", directory: t.TempDir(),
		client: &http.Client{Transport: testTransport(func(*http.Request) (*http.Response, error) {
			requests++
			return nil, io.EOF
		})},
	}
	key := assignmentKey(s, "printer", "0")
	intent := assignment{SpoolID: 58, Pending: 19, Version: 1}
	if err := s.save(key, intent); err != nil {
		t.Fatal(err)
	}
	if err := s.finishBooking(context.Background(), key, intent); !errors.Is(err, io.EOF) {
		t.Fatalf("got %v, want EOF", err)
	}
	got, err := s.load(key)
	if err != nil || got.Pending != 19 || got.PendingReason != "connection_interrupted" || got.Version != 1 || requests != 1 {
		t.Fatalf("unexpected pending booking %+v, requests=%d, error=%v", got, requests, err)
	}
}

func TestSpoolmanReceivesLengthInMillimetres(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/api/v1/spool/5/use" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("unexpected request: %s %s (%s)", r.Method, r.URL.Path, r.Header.Get("Content-Type"))
		}
		var body map[string]float64
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body) != 1 || body["use_length"] != 12.5 {
			t.Errorf("unexpected payload: %v, %v", body, err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	s := &spoolman{base: server.URL, client: server.Client()}
	if err := s.use(context.Background(), 5, 12.5); err != nil {
		t.Fatal(err)
	}
}

func TestReadMultipleTools(t *testing.T) {
	state := map[string]json.RawMessage{
		"/tools/0/odometer_e":  json.RawMessage("142.5"),
		"/tools/0/odometer_id": json.RawMessage("4"),
		"/tools/1/odometer_e":  json.RawMessage("64"),
		"/tools/1/odometer_id": json.RawMessage("8"),
	}
	tools := positions(deviceapi.Device{State: state})
	if len(tools) != 2 || readingFor(tools[0]).MM != 142.5 || readingFor(tools[1]).Epoch != 8 {
		t.Fatalf("unexpected tool list: %#v", tools)
	}
}

func TestConfirmedDebitRecoversMissingProfileAfterRestart(t *testing.T) {
	var methods []string
	s := &spoolman{base: "http://spoolman", directory: t.TempDir(), client: &http.Client{
		Transport: testTransport(func(req *http.Request) (*http.Response, error) {
			methods = append(methods, req.Method)
			if req.Method == http.MethodPut {
				return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(
				`{"id":28,"filament":{"material":"PLA","color_hex":"FF0000","diameter":1.75,"density":1.24}}`))}, nil
		}),
	}}
	key := assignmentKey(s, "printer", "0")
	a := assignment{SpoolID: 28, Pending: 100}
	if err := s.save(key, a); err != nil {
		t.Fatal(err)
	}
	if err := s.finishBooking(t.Context(), key, a); err != nil {
		t.Fatal(err)
	}
	a, err := s.load(key)
	if err != nil || len(a.History) != 1 || a.History[0].Grams <= 0 ||
		strings.Join(methods, ",") != "PUT,GET" || s.usageProfile(28).material != "PLA" {
		t.Fatalf("profile was not recovered: %+v, %v, %v", a, methods, err)
	}
}
