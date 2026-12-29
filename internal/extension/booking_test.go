package extension

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRecoverUnconfirmedBooking(t *testing.T) {
	tests := []struct {
		name       string
		enabled    bool
		hasAttempt bool
		lastUsed   bool
		wantReads  int
		wantHint   bool
	}{
		{name: "disabled", hasAttempt: true},
		{name: "existing pending from upgrade", enabled: true},
		{name: "last used after restart", enabled: true, hasAttempt: true, lastUsed: true, wantReads: 1, wantHint: true},
		{name: "no timestamp evidence", enabled: true, hasAttempt: true, wantReads: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			now := time.Now()
			var reads, writes int
			server := &spoolman{base: "http://spoolman", directory: t.TempDir(), checkBookingHints: tt.enabled,
				client: &http.Client{Transport: testTransport(func(req *http.Request) (*http.Response, error) {
					if req.Method != http.MethodGet {
						writes++
						return nil, errors.New("unexpected debit replay")
					}
					reads++
					body := `{"id":58}`
					if tt.lastUsed {
						body = fmt.Sprintf(`{"id":58,"last_used":%q}`, now.Format(time.RFC3339Nano))
					}
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
				})}}
			key := assignmentKey(server, "printer", "0")
			pending := assignment{SpoolID: 58, Pending: 19, PendingReason: "connection_interrupted",
				PendingPrint: openUsage{Job: "job/123", Name: "case.gcode"}}
			if tt.hasAttempt {
				pending.Attempt = &debitAttempt{At: now.Add(-time.Minute)}
			}
			if err := server.save(key, pending); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				a, err := server.load(key)
				if err != nil {
					t.Fatal(err)
				}
				if err := server.recoverBooking(context.Background(), key, a, "printer", "0"); err != nil {
					t.Fatal(err)
				}
			}
			got, err := server.load(key)
			hint := got.Attempt != nil && got.Attempt.UsedSinceAttempt
			if err != nil || writes != 0 || reads != tt.wantReads || hint != tt.wantHint ||
				got.Pending != 19 || len(got.History) != 0 {
				t.Fatalf("got %d reads, %d writes, hint %t, state %+v, error %v", reads, writes, hint, got, err)
			}
		})
	}
}

func TestCompletedBookingKeepsBothSpoolsAndSeparatePrints(t *testing.T) {
	a := assignment{}
	for _, usage := range []struct {
		job string
		id  int
		mm  float64
	}{
		{"job/1", 5, 50}, {"job/1", 5, 20}, {"job/1", 7, 42}, {"job/2", 7, 25},
	} {
		a.Pending, a.PendingSpool = usage.mm, usage.id
		a.PendingPrint = openUsage{Job: usage.job, Name: "case.gcode"}
		a = a.RecordBooking("confirmed", 0, time.Now())
	}
	if len(a.History) != 3 || a.History[0].MM != 70 || a.History[1].MM != 42 ||
		a.History[1].SpoolID != 7 || a.History[2].Job != "job/2" || a.History[2].MM != 25 {
		t.Fatalf("unexpected history: %+v", a.History)
	}
}

func TestUsageMassFromSuccessfulDebit(t *testing.T) {
	s := &spoolman{base: "http://spoolman", directory: t.TempDir(), usageUnit: "g",
		client: &http.Client{Transport: testTransport(func(req *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(
				`{"id":58,"filament":{"id":12,"diameter":1.75,"density":1.24}}`))}, nil
		})}}
	if err := s.use(context.Background(), 58, 19); err != nil {
		t.Fatal(err)
	}
	if got := s.usageLabel(58, 19); got != "0.06 g" {
		t.Fatalf("got %q", got)
	}
	if got := s.usageLabel(0, 19); got != "19.00 mm" {
		t.Fatalf("unknown spool: got %q", got)
	}
	s.usageUnit = "mm"
	if got := s.usageLabel(58, 19); got != "19.00 mm" {
		t.Fatalf("explicit millimetres: got %q", got)
	}
}

func TestOfflineBookingResumesWithoutOptIn(t *testing.T) {
	for _, responseLost := range []bool{false, true} {
		name := "resume"
		if responseLost {
			name = "retry response lost"
		}
		t.Run(name, func(t *testing.T) {
			var requests int
			s := &spoolman{base: "http://spoolman", directory: t.TempDir(),
				client: &http.Client{Transport: testTransport(func(req *http.Request) (*http.Response, error) {
					requests++
					if requests == 1 {
						return nil, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
					}
					if responseLost {
						return nil, io.EOF
					}
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(
						`{"id":58,"filament":{"id":12,"diameter":1.75,"density":1.24,"material":"PLA","color_hex":"ff0000"}}`))}, nil
				})}}
			key := assignmentKey(s, "printer", "0")
			intent := assignment{SpoolID: 58, Pending: 19}
			if err := s.finishBooking(context.Background(), key, intent); !errors.Is(err, errBookingQueued) {
				t.Fatalf("expected a queued debit, got %v", err)
			}
			queued, err := s.load(key)
			if err != nil || queued.PendingReason != "offline" || queued.NextAttempt.IsZero() {
				t.Fatalf("expected persisted queue, got %+v (%v)", queued, err)
			}
			queued.NextAttempt = time.Now().Add(-time.Second)
			err = s.recoverBooking(context.Background(), key, queued, "printer", "0")
			if (err != nil) != responseLost {
				t.Fatalf("unexpected recovery error: %v", err)
			}
			a, err := s.load(key)
			if err != nil {
				t.Fatal(err)
			}
			if responseLost {
				if a.Pending != 19 || a.PendingReason != "connection_interrupted" {
					t.Fatalf("expected manual review after losing response: %+v", a)
				}
				if err := s.recoverBooking(context.Background(), key, a, "printer", "0"); err != nil {
					t.Fatal(err)
				}
			} else {
				var quantity usageTotals
				for _, day := range a.UsageDays {
					quantity = day.Materials["PLA"]
				}
				if a.Pending != 0 || quantity.MM != 19 || quantity.Grams <= 0 {
					t.Fatalf("expected exactly one recorded debit with material: %+v", a)
				}
			}
			if requests != 2 {
				t.Fatalf("expected only the first connection failure and its retry, got %d", requests)
			}
		})
	}
}

func TestUsageRoutesRequireViewerPrincipal(t *testing.T) {
	m := &module{}
	for _, path := range []string{"/positions", "/usage-statistics", "/spools", "/print-policy", "/inventory-policy"} {
		response := httptest.NewRecorder()
		m.routes().ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusForbidden {
			t.Errorf("%s returned %d for an unnamed principal", path, response.Code)
		}
	}
}

func TestOfflineBookingCapturesNewReferenceBeforeResume(t *testing.T) {
	var methods []string
	s := &spoolman{base: "http://spoolman", directory: t.TempDir(), checkBookingHints: true,
		client: &http.Client{Transport: testTransport(func(req *http.Request) (*http.Response, error) {
			methods = append(methods, req.Method)
			if req.Method == http.MethodPut {
				return nil, io.EOF
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(
				`{"id":58,"last_used":"2026-12-01T10:00:00Z"}`))}, nil
		})}}
	key := assignmentKey(s, "printer", "0")
	if err := s.recoverBooking(context.Background(), key, assignment{
		SpoolID: 58, Pending: 19, PendingReason: "offline",
	}, "printer", "0"); err == nil {
		t.Fatal("expected the interrupted debit to require review")
	}
	a, err := s.load(key)
	if err != nil || a.Pending != 19 || a.PendingReason != "connection_interrupted" ||
		a.Attempt == nil || a.Attempt.LastUsed == nil {
		t.Fatalf("missing debit reference or review state: %+v, %v", a, err)
	}
	if strings.Join(methods, ",") != "GET,PUT" {
		t.Fatalf("unexpected requests: %v", methods)
	}
}

func TestManualRetryDoesNotTriggerUnconfirmedAutomaticReplay(t *testing.T) {
	var puts int
	s := &spoolman{base: "http://spoolman", directory: t.TempDir(), checkBookingHints: true,
		client: &http.Client{Transport: testTransport(func(req *http.Request) (*http.Response, error) {
			if req.Method == http.MethodPut {
				puts++
				return nil, io.EOF
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"id":58}`))}, nil
		})}}
	key := assignmentKey(s, "printer", "0")
	a := assignment{SpoolID: 58, Pending: 19, PendingReason: "unconfirmed",
		Version: 5, Attempt: &debitAttempt{At: time.Now().Add(-time.Hour)}}
	if err := s.retryReviewedBooking(context.Background(), key, a); !errors.Is(err, io.EOF) {
		t.Fatalf("expected unconfirmed debit, got %v", err)
	}
	saved, err := s.load(key)
	if err != nil || saved.Pending != 19 || saved.Version != 6 || saved.Attempt == nil || !saved.Attempt.At.After(a.Attempt.At) {
		t.Fatalf("unexpected intent: %+v (%v)", saved, err)
	}
	if err := s.recoverBooking(context.Background(), key, saved, "printer", "0"); err != nil || puts != 1 {
		t.Fatalf("manual attempt was replayed, PUTs=%d (%v)", puts, err)
	}
	saved.Attempt.At = time.Now().Add(-time.Minute)
	if err := s.recoverBooking(context.Background(), key, saved, "printer", "0"); err != nil || puts != 1 {
		t.Fatalf("timestamp check replayed the manual attempt, PUTs=%d (%v)", puts, err)
	}
	checked, err := s.load(key)
	if err != nil || !checked.Attempt.Checked || checked.Pending != 19 {
		t.Fatalf("expected a pending debit with review hints: %+v (%v)", checked, err)
	}
}

func TestArchivedRollProfileCanBeUsedToConfirmExistingBooking(t *testing.T) {
	s := &spoolman{base: "http://spoolman",
		client: &http.Client{Transport: testTransport(func(req *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(
				`{"id":58,"archived":true,"filament":{"id":12,"diameter":1.75,"density":1.24,"material":"PLA","color_hex":"ff0000"}}`))}, nil
		})}}
	if _, err := s.bookingRoll(t.Context(), 58); err != nil {
		t.Fatal(err)
	}
	if _, err := s.debitRoll(t.Context(), 58); err == nil {
		t.Fatal("archived roll accepted for a manual debit retry")
	}
	result := s.completeBooking(assignment{SpoolID: 58, Pending: 19}, "reviewed")
	if len(result.History) != 1 || result.History[0].Grams <= 0 {
		t.Fatalf("archived spool mass was lost: %+v", result.History)
	}
}

func TestRetentionPreservesOpenDebitsAndSupportsUnlimited(t *testing.T) {
	now := time.Now()
	a := assignment{Pending: 19, SpoolID: 58,
		History:    []bookedUsage{{At: now.AddDate(0, 0, -181), MM: 12}, {At: now, MM: 11}},
		Unassigned: 33}
	for _, tc := range []struct{ days, want int }{{30, 2}, {90, 2}, {180, 2}, {-1, 3}} {
		s := &spoolman{historyRetention: tc.days}
		result := s.completeBooking(a, "reviewed")
		if len(result.History) != tc.want || result.Unassigned != 33 || len(a.History) != 2 || a.Pending != 19 {
			t.Errorf("unexpected history and open usage with retention %d: %+v", tc.days, result)
		}
	}
}

func TestStatisticsRetentionAndPauseAreIndependentOfBookings(t *testing.T) {
	now := time.Now()
	old := now.AddDate(0, 0, -40).UTC().Format(time.DateOnly)
	a := assignment{Pending: 19, SpoolID: 58, UsageDays: map[string]usageDay{old: {Total: usageTotals{MM: 12}}}}
	s := &spoolman{statsRetention: 30, statsMode: "hidden"}
	collected := s.completeBooking(a, "confirmed")
	if len(collected.UsageDays) != 1 || collected.UsageDays[now.UTC().Format(time.DateOnly)].Total.MM != 19 {
		t.Fatalf("hidden statistics were not collected or expired data remained: %+v", collected.UsageDays)
	}
	s.statsMode = "paused"
	paused := s.completeBooking(a, "confirmed")
	if len(paused.UsageDays) != 1 || paused.UsageDays[old].Total.MM != 12 || len(paused.History) != 1 {
		t.Fatalf("pausing statistics affected bookings or added data: %+v", paused)
	}
	s.statsGeneration.Store(1)
	reset := s.completeBooking(a, "confirmed")
	if len(reset.UsageDays) != 0 || reset.StatsGeneration != 1 || len(reset.History) != 1 {
		t.Fatalf("reset statistics leaked into subsequent bookings: %+v", reset)
	}
}
