package main

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

func TestAssignmentsKeepSeparateCountersAndDoNotReplay(t *testing.T) {
	received := map[string]float64{}
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	m := &module{}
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
		if err := m.track(ctx, s, key, r, sampleTime); (err != nil) != (tc.spool == 33) {
			t.Fatalf("unexpected booking error for spool %d: %v", tc.spool, err)
		}
		restarted := &module{}
		if err := restarted.track(ctx, s, key, r, sampleTime); err != nil {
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
		rec := httptest.NewRecorder()
		m.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/spools", nil))
		if rec.Code != want {
			t.Fatalf("unexpected status for %q: %d", raw, rec.Code)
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
		{"measured delta", base, reading{125, 3, "tag-a"}, true, 5, 25},
		{"duplicate telemetry", base, reading{100, 3, "tag-a"}, false, 5, 0},
		{"stale telemetry", base, reading{85, 3, "tag-a"}, false, 5, 0},
		{"printer counter reset", base, reading{200, 4, "tag-a"}, true, 5, 0},
		{"tag switch", base, reading{125, 3, "tag-b"}, true, 0, 0},
		{"unassigned", assignment{}, reading{125, 3, ""}, false, 0, 0},
		{"ambiguous debit", assignment{SpoolID: 5, Pending: 25}, reading{150, 3, "tag-a"}, false, 5, 25},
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
