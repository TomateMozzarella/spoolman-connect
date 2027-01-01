package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"path"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
	"github.com/tomatemozzarella/spoolman-connect/internal/booking"
)

const (
	firstJob  = "7/100"
	secondJob = "7/200"
)

func TestSectionCorrection(t *testing.T) {
	t.Run("SQLite", func(t *testing.T) { checkCorrection(t, sqliteGrants(t.TempDir())) })
	t.Run("PostgreSQL", func(t *testing.T) { checkCorrection(t, postgresGrants(t, t.TempDir())) })
	t.Run("legacy", func(t *testing.T) { checkCorrection(t, wirerpc.Grants{Data: t.TempDir()}) })
}

func checkCorrection(t *testing.T, grants wirerpc.Grants) {
	ctx := t.Context()
	m := &module{access: allowPrinterOperation{}}
	if err := m.configure(ctx, settings{URL: "http://spoolman"}, grants); err != nil {
		t.Fatal(err)
	}
	if m.database != nil {
		defer m.database.Close()
	}
	s := m.spool.Load()
	key := assignmentKey(s, "xl", "0")
	load := func() assignment {
		t.Helper()
		a, err := s.load(key)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	save := func(a assignment) {
		t.Helper()
		if err := s.save(key, a); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	source := filamentProfile{gramsPerMM: math.Pi / 1000, material: "PLA", color: "ff0000"}
	s.profiles.Store(9, source)
	a := assignment{SpoolID: 17, Revision: 7, Assigned: 32, Baseline: &reading{MM: 5800, Epoch: 1}}
	for _, part := range []struct {
		section int
		mm      float64
	}{{2, 1200}, {3, 700}, {3, 300}} {
		a.Pending, a.PendingSpool, a.PendingPrint = part.mm, 9, openUsage{Section: part.section, Job: firstJob, Name: "Test"}
		save(a)
		if err := s.completeAndSaveBooking(ctx, key, a, "confirmed"); err != nil {
			t.Fatal(err)
		}
		a = load()
	}
	initial := a
	if len(a.History) != 2 || a.History[1].Details == nil || len(a.History[1].Details.Shares) != 1 {
		t.Fatalf("merged history %+v", a.History)
	}
	var calls []string
	fail, used, density, archived := "", 20., 1., false
	s.client.Transport = testTransport(func(req *http.Request) (*http.Response, error) {
		id := path.Base(req.URL.Path)
		if req.Method == http.MethodPut {
			id = path.Base(path.Dir(req.URL.Path))
			raw, err := io.ReadAll(req.Body)
			if err != nil {
				t.Fatal(err)
			}
			calls = append(calls, id+" "+string(raw))
			pending := load()
			if pending.Correction == nil || !validCorrection(pending) || fmt.Sprint(pending.PendingSpool) != id ||
				pending.Pending != 1000 || pending.History[1].SpoolID != 9 || !reflect.DeepEqual(pending.UsageDays, initial.UsageDays) {
				t.Fatalf("intent before %s: %+v", raw, pending)
			}
			if fail == "save-"+id {
				// The next save cannot create files below a regular file.
				s.directory = path.Join(s.directory, key)
			}
			if fail == id {
				return nil, io.ErrUnexpectedEOF
			}
		}
		body := fmt.Sprintf(`{"id":9,"used_weight":%g,"filament":{"diameter":2,"density":%g,"material":"PLA","color_hex":"ff0000"}}`, used, density)
		if id == "5" {
			body = fmt.Sprintf(`{"id":5,"archived":%t,"filament":{"diameter":2,"density":2,"material":"PETG","color_hex":"00ff00"}}`, archived)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	post := func(route, principal, body string, want int) {
		t.Helper()
		params, err := json.Marshal(routesapi.Request{Method: "POST", Path: "/positions/" + route, Principal: principal, Body: []byte(body)})
		if err != nil {
			t.Fatal(err)
		}
		response, err := routesapi.Serve(m.routes())(ctx, wirerpc.Call{Params: params})
		if err != nil {
			t.Fatal(err)
		}
		if got := response.(routesapi.Response); got.Status != want {
			t.Fatalf("%s got %d want %d: %s", route, got.Status, want, got.Body)
		}
	}
	request := fmt.Sprintf(`{"device":"xl","tool":"0","version":%d,"job":"%s","section":3,"from_spool_id":9,"spool_id":5}`, a.Version, firstJob)
	review := func() string { return fmt.Sprintf(`{"device":"xl","tool":"0","version":%d}`, load().Version) }
	live := initial
	live.Baseline = &reading{Job: &printReading{Active: true, ID: "7", Started: 100, Section: 3}}
	save(live)
	post("corrections", "operator", request, 409)
	live.Baseline = initial.Baseline
	live.Measured = []measuredUsage{{OpenUsage: openUsage{Job: firstJob, Section: 3, MM: 1}, SpoolID: 9}}
	save(live)
	post("corrections", "operator", request, 409)
	save(initial)
	post("corrections", "viewer", request, 403)
	post("corrections", "operator", strings.Replace(request, "}", `,"mm":20}`, 1), 400)
	post("corrections", "operator", strings.Replace(request, firstJob, "", 1), 400)
	post("corrections", "operator", strings.Replace(request, firstJob, secondJob, 1), 409)
	post("corrections", "operator", strings.Replace(request, `"from_spool_id":9`, `"from_spool_id":5`, 1), 400)
	used = .1
	post("corrections", "operator", request, 422)
	used, archived = 20, true
	post("corrections", "operator", request, 422)
	archived = false
	if len(calls) != 0 || load().Correction != nil {
		t.Fatalf("invalid correction wrote to inventory: %v", calls)
	}
	check := func(want ...string) {
		t.Helper()
		v := load()
		if !reflect.DeepEqual(calls, want) || v.Pending > 0 || v.Correction != nil || v.SpoolID != 17 || v.Revision != 7 || v.Assigned != 32 ||
			!reflect.DeepEqual(v.Baseline, initial.Baseline) || len(v.History) != 2 || !reflect.DeepEqual(v.History[0], initial.History[0]) {
			t.Fatalf("calls %v position %+v", calls, v)
		}
		e := v.History[1]
		if e.SpoolID != 5 || e.MM != 1000 || math.Abs(e.Grams-2*math.Pi) > 1e-8 || !e.At.Equal(initial.History[1].At) || len(e.Details.Transfers) != 1 || e.Details.Transfers[0].From != 9 {
			t.Fatalf("settled %+v", e)
		}
		day := v.UsageDays[now.Format(time.DateOnly)]
		if day.Total.MM != 2200 || math.Abs(day.Total.Grams-3.2*math.Pi) > 1e-8 || day.Materials["PLA"].MM != 1200 || day.Colors["00ff00"].MM != 1000 {
			t.Fatalf("double counted usage %+v", day)
		}
	}
	const credit, debit = `9 {"use_length":-1000}`, `5 {"use_length":1000}`
	post("corrections", "operator", request, 200)
	post("corrections", "operator", request, 409)
	check(credit, debit)
	for _, phase := range []string{"credit", "debit"} {

		save(initial)
		calls, fail = nil, map[string]string{"credit": "9", "debit": "5"}[phase]
		post("corrections", "operator", request, 502)
		pending := load()
		if pending.Correction.Phase != phase {
			t.Fatalf("expected %s, got %+v", phase, pending)
		}
		for _, id := range []int{5, 9} {
			if busy, err := s.spoolInUse(id); err != nil || !busy {
				t.Fatalf("spool %d unprotected: %v", id, err)
			}
		}
		if err := s.recoverBooking(ctx, key, pending, "xl", "0"); err != nil {
			t.Fatal(err)
		}
		post("corrections", "operator", request, 409)
		fail = ""
		body := review()
		post("pending/retry", "operator", body, 409)
		post("pending/acknowledge", "viewer", body, 403)
		post("pending/acknowledge", "operator", body, 200)
		post("pending/acknowledge", "operator", body, 409)
		if phase == "credit" {
			check(credit)
		} else {
			check(credit, debit)
		}
	}
	if s.database == nil {
		for _, id := range []string{"9", "5"} {
			save(initial)
			dir := s.directory
			calls, fail = nil, "save-"+id
			post("corrections", "operator", request, 502)
			s.directory, fail = dir, ""
			// A failure saving the debit intent leaves the credit for
			// review. A failure saving history leaves only the debit.
			if got := load().PendingSpool; fmt.Sprint(got) != id {
				t.Fatalf("reviewing spool %d after save failure on %s", got, id)
			}
			post("pending/acknowledge", "operator", review(), 200)
			if id == "9" {
				check(credit)
			} else {
				check(credit, debit)
			}
		}
	}
	save(initial)
	calls, density = nil, 1.5
	post("corrections", "operator", request, 200)
	check(fmt.Sprintf(`9 {"use_weight":%g}`, -initial.History[1].Grams), debit)
}

func TestCorrectionAcrossMidnightAndRestore(t *testing.T) {
	s := &spoolman{}
	day := time.Date(2026, 12, 25, 23, 59, 0, 0, time.UTC)
	source := filamentProfile{gramsPerMM: .003, material: "PLA", color: "red"}
	target := booking.Profile{GramsPerMM: .002, Material: "PETG", Color: "blue"}
	a := assignment{StatsGeneration: 1}
	for i, mm := range []float64{200, 300, 500} {
		a.PendingPrint = openUsage{Job: firstJob, Section: 2}
		a.PendingSpool, a.Pending = 9, mm
		at := day.Add(time.Duration(i) * time.Minute)
		if i < 2 {
			addUsageDay(&a, at, source, 90)
		} else {
			s.statsMode = "paused"
		}
		a = s.recordUsage(a, "confirmed", source, at)
	}
	if len(a.History) != 1 || len(a.History[0].Details.Shares) != 2 {
		t.Fatalf("shares: %+v", a.History)
	}
	a.Correction = &booking.Correction{Phase: "debit", From: 9, To: 5, Target: target}
	a.Pending, a.PendingSpool, a.PendingPrint = 1000, 5, openUsage{Job: firstJob, Section: 2}
	if !validCorrection(a) {
		t.Fatal("valid correction rejected")
	}
	b := backupData{Assignments: map[string]backupRecord{"from": {State: a}}, Statistics: map[string]int64{"stats": 1}, ActiveStatistics: "stats"}
	current := backupData{Statistics: map[string]int64{"stats": 2}, ActiveStatistics: "stats"}
	m := &module{}
	positions, preview, err := m.prepareRestore(b, current, map[string]string{"from": "to"})
	if err != nil || preview.Pending != 1 {
		t.Fatalf("restore: %+v %v", preview, err)
	}
	restored := positions["to"]
	s.statsGeneration.Store(2)
	if !validCorrection(restored) || restored.PendingReason != "unconfirmed" || a.History[0].Details.Shares[0].Generation != 1 {
		t.Fatal("lost pending correction or mutated backup")
	}
	s.settleCorrection(&restored, day.Add(48*time.Hour))
	if len(restored.UsageDays) != 2 || restored.History[0].Grams != 2 {
		t.Fatalf("restored: %+v", restored)
	}
	for date, want := range map[string]float64{"2026-12-25": 200, "2026-12-26": 300} {
		got := restored.UsageDays[date]
		if got.Total.MM != want || got.Total.Grams != want*.002 || got.Materials["PETG"].MM != want || got.Colors["blue"].MM != want || len(got.Colors) != 1 {
			t.Fatalf("usage %s: %+v", date, got)
		}
	}
}
