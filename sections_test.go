package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/busapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/event"
	"github.com/prusa3d/prusa-connect/sdk/moduledb"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
	"github.com/tomatemozzarella/spoolman-connect/internal/storage"
)

func TestFilamentSections(t *testing.T) {
	t.Run("SQLite", func(t *testing.T) { checkSections(t, sqliteGrants(t.TempDir())) })
	t.Run("PostgreSQL", func(t *testing.T) { checkSections(t, postgresGrants(t, t.TempDir())) })
	t.Run("legacy", func(t *testing.T) { checkSections(t, wirerpc.Grants{Data: t.TempDir()}) })
}

func checkSections(t *testing.T, grants wirerpc.Grants) {
	ctx := t.Context()
	d := deviceapi.Device{ID: "xl", Connected: true, State: map[string]json.RawMessage{"/job/id": json.RawMessage("7")}}
	f := &testPrinterService{}
	m := &module{fleet: f, access: allowPrinterOperation{}}
	if err := m.configure(ctx, settings{URL: "http://spoolman"}, grants); err != nil {
		t.Fatal(err)
	}
	if m.database != nil {
		defer m.database.Close()
	}
	s := m.spool.Load()
	var mu sync.Mutex
	paid := map[string]float64{}
	s.client.Transport = testTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodPut {
			var v struct {
				Length float64 `json:"use_length"`
			}
			if err := json.NewDecoder(req.Body).Decode(&v); err != nil {
				t.Error(err)
			}
			mu.Lock()
			paid[req.URL.Path] += v.Length
			mu.Unlock()
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":9}`))}, nil
	})
	key := func(i int) string { return assignmentKey(s, d.ID, fmt.Sprint(i)) }
	load := func(i int) assignment {
		a, err := s.load(key(i))
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	for i, id := range []int{5, 12, 17} {
		if err := s.save(key(i), assignment{SpoolID: id}); err != nil {
			t.Fatal(err)
		}
	}
	sample := func(state string, dialog, active int, counters ...int) {
		d.State["/state"] = json.RawMessage(fmt.Sprintf("%q", state))
		d.Dialog = nil
		if dialog != 0 {
			d.Dialog = &deviceapi.Dialog{ID: json.RawMessage(fmt.Sprint(dialog)), Code: "31829"}
		}
		for i, mm := range counters {
			path := "/tools/" + fmt.Sprint(i)
			d.State[path+"/active"] = json.RawMessage(fmt.Sprint(i == active))
			d.State[path+"/odometer_e"] = json.RawMessage(fmt.Sprint(mm))
			d.State[path+"/odometer_id"] = json.RawMessage("1")
		}
		m.samplePositions(ctx, s, []deviceapi.Device{d}, time.Now().UnixNano())
	}
	sample("PRINTING", 0, 0, 0, 0, 0)
	sample("PAUSED", 0, 1, 200, 200, 0)
	sample("PRINTING", 0, 0, 500, 300, 0)
	sample("ATTENTION", 43, 0, 3600, 800, 0)
	a := load(0)
	if a.SpoolID != 5 || len(a.History) != 1 || a.History[0].MM != 3600 || a.History[0].Section != 1 {
		t.Fatalf("first replacement: %+v", a)
	}
	// The next counter arrives before the operator picks Coral. Neither it
	// nor a subsequent delta at selection time may go to Mint.
	sample("ATTENTION", 43, 0, 3625, 800, 0)
	if len(load(0).Measured) != 1 || paid["/api/v1/spool/5/use"] != 3600 {
		t.Fatal("debited before selection")
	}
	d.State["/tools/0/odometer_e"] = json.RawMessage("3640")
	f.printers = []deviceapi.Device{d}
	body := fmt.Sprintf(`{"device":"xl","tool":"0","spool_id":9,"version":%d}`, load(0).Version)
	params, err := json.Marshal(routesapi.Request{Method: http.MethodPut, Path: "/positions/assignment", Principal: "operator", Body: []byte(body)})
	if err != nil {
		t.Fatal(err)
	}
	call := func() int {
		res, err := routesapi.Serve(m.routes())(ctx, wirerpc.Call{Params: params})
		if err != nil {
			t.Fatal(err)
		}
		return res.(routesapi.Response).Status
	}
	if call() != http.StatusOK || call() != http.StatusConflict || paid["/api/v1/spool/9/use"] != 40 || paid["/api/v1/spool/5/use"] != 3600 {
		t.Fatalf("live selection: %+v %+v", load(0), paid)
	}

	sample("ATTENTION", 43, 1, 3599, 800, 0) // Duplicate after reconnect and a stale reading.
	sample("PRINTING", 0, 2, 4200, 1100, 500)
	sample("ATTENTION", 44, 0, 4800, 1200, 500)
	sample("ATTENTION", 44, 1, 4830, 1200, 500)
	sample("PRINTING", 0, 1, 5300, 1800, 500)
	sample("FINISHED", 0, 0, 5800, 2200, 500)
	a = load(0)
	// The operator forgot to update Coral. Both charges go to #9, but a
	// later correction can move exactly the last 1,000 mm without guessing.
	if len(a.History) != 3 || len(a.Prints) != 0 || a.SpoolID != 9 || a.History[1].SpoolID != 9 || a.History[1].MM != 1200 || a.History[2].SpoolID != 9 || a.History[2].MM != 1000 {
		t.Fatalf("missed assignment: %+v", a)
	}
	for i, entry := range a.History {
		if entry.Section != i+1 || entry.Job != a.Baseline.Job.BookingKey() {
			t.Fatalf("wrong section: %+v", entry)
		}
	}
	for i := 0; i < 3; i++ {
		points := load(i).Checkpoints
		if len(points) != 2 || points[0].Job != a.History[0].Job || points[1].Job != a.History[0].Job || points[0].Dialog != "43" || points[1].Dialog != "44" || points[0].MM != []float64{3600, 800, 0}[i] || points[1].MM != []float64{4800, 1200, 500}[i] {
			t.Fatalf("tool %d checkpoints: %+v", i, points)
		}
	}
	b, c := load(1), load(2)
	if b.SpoolID != 12 || len(b.History) != 3 || b.History[0].MM != 800 || b.History[1].MM != 400 || b.History[2].MM != 1000 ||
		c.SpoolID != 17 || len(c.History) != 1 || c.History[0].MM != 500 {
		t.Fatalf("other tools: %+v %+v", b, c)
	}
	held := load(0)
	held.SpoolID = 0
	if err := s.save(key(0), held); err != nil {
		t.Fatal(err)
	}
	if inUse, err := s.spoolInUse(9); err != nil || inUse {
		t.Fatalf("settled usage kept the spool busy: %t %v", inUse, err)
	}
	held.Measured = []measuredUsage{{OpenUsage: openUsage{Job: a.History[2].Job, Section: 3, MM: 1}, SpoolID: 9, Key: "1/3"}}
	if err := s.save(key(0), held); err != nil {
		t.Fatal(err)
	}
	if inUse, err := s.spoolInUse(9); err != nil || !inUse {
		t.Fatalf("unsent usage lost archive protection: %t %v", inUse, err)
	}
	for spool, want := range map[int]float64{5: 3600, 9: 2200, 12: 2200, 17: 500} {
		if paid[fmt.Sprintf("/api/v1/spool/%d/use", spool)] != want {
			t.Fatalf("wrong inventory deductions %v", paid)
		}
	}
}

func TestIssueChangeTriggersImmediateSample(t *testing.T) {
	signal := trackingWindow(busapi.Window{Events: []json.RawMessage{trackingFrame("xl", event.TypeDeviceIssuesChanged, "")}})
	if !signal.devices["xl"] {
		t.Fatal("dialog change didn't wake printer sampling")
	}
}

func TestSectionsWhileDebitNeedsReview(t *testing.T) {
	a := assignment{SpoolID: 5}
	take := func(mm float64, dialog string, epoch int64) {
		r := &reading{MM: mm, Epoch: epoch, Job: &printReading{ID: "7", Active: true, Paused: dialog != "", Replacement: dialog}}
		a, _ = advance(a, r)
	}
	take(500, "", 1)
	take(600, "", 1)
	a.PendingReason = "unconfirmed"
	take(650, "43", 1)
	take(700, "43", 1)
	take(800, "", 1)
	take(10, "", 2)
	take(40, "", 2)
	if a.Pending != 100 || a.PendingReason != "unconfirmed" || a.PendingPrint.Section != 1 || len(a.Measured) != 2 || a.Measured[0].MM != 50 || a.Measured[1].MM != 180 {
		t.Fatalf("pending debit or subsequent measurements changed: %+v", a)
	}
	a = a.RecordBooking("reviewed", 0, time.Now())
	for _, want := range []float64{50, 180} {
		take(40, "", 2)
		if a.Pending != want {
			t.Fatalf("next deduction: %+v", a)
		}
		a = a.RecordBooking("confirmed", 0, time.Now())
	}
	take(40, "", 2)
	if len(a.History) != 3 || a.History[0].State != "reviewed" || a.History[2].Section != 2 || a.Pending != 0 || len(a.Measured) != 0 {
		t.Fatalf("after review: %+v", a)
	}
}

func TestOpenSectionsShareTheOriginalJobKey(t *testing.T) {
	var a assignment
	for _, item := range []struct {
		mm     float64
		dialog string
	}{{100, ""}, {120, "43"}, {130, ""}, {135, "44"}, {143, ""}} {
		a, _ = advance(a, &reading{MM: item.mm, Job: &printReading{ID: "7", Active: true, Started: 1, Replacement: item.dialog}})
	}
	if len(a.Prints) != 3 || a.Prints["1"].MM != 20 || a.Prints["1/2"].MM != 15 || a.Prints["1/3"].MM != 8 {
		t.Fatalf("open sections: %+v", a.Prints)
	}
	for _, u := range a.Prints {
		if u.Job != "7/1" || u.Section == 0 {
			t.Fatalf("wrong job for usage %+v", u)
		}
	}
	for _, c := range a.Checkpoints {
		if c.Job != "7/1" {
			t.Fatalf("wrong job for checkpoint %+v", c)
		}
	}
}

func TestRepeatedPrinterJobAndDialogStartNewSections(t *testing.T) {
	var a assignment
	read := func(mm float64, started int64, active bool, dialog string) {
		a, _ = advance(a, &reading{MM: mm, Epoch: 1, Job: &printReading{
			ID: `"run/7"`, Active: active, Started: started, Replacement: dialog,
		}})
	}
	for _, start := range []int64{100, 200} {
		offset := float64(start)
		read(offset, start, true, "")
		read(offset+20, start+1, true, "43")
		read(offset+35, start+2, false, "")
	}
	if len(a.Checkpoints) != 2 || len(a.Prints) != 4 {
		t.Fatalf("reused IDs merged runs: %+v", a)
	}
	for _, key := range []string{"100", "200"} {
		job := `"run/7"/` + key
		first, second := a.Prints[key], a.Prints[key+"/2"]
		if first.Job != job || second.Job != job || first.Section != 1 || second.Section != 2 || first.MM != 20 || second.MM != 15 {
			t.Fatalf("wrong split for %q: %+v, %+v", job, first, second)
		}
	}
}

func TestSectionDialogRecognition(t *testing.T) {
	d := deviceapi.Device{Connected: true, State: map[string]json.RawMessage{"/job/id": json.RawMessage("7"), "/state": json.RawMessage(`"ATTENTION"`), "/dialog/id": json.RawMessage("43"), "/dialog/code": json.RawMessage(`"17829"`)}}
	if p := printerJob(d); !p.Active || p.Replacement != "43" {
		t.Fatalf("missed state tree dialog: %+v", p)
	}
	for _, code := range []string{"", "31830", "829", "ZZ829", "123829"} {
		d.Dialog = &deviceapi.Dialog{ID: json.RawMessage("44"), Title: "Replace filament", Code: code}
		if printerJob(d).Replacement != "" {
			t.Fatalf("unexpected split for code %q", code)
		}
	}
	d.Dialog = &deviceapi.Dialog{ID: json.RawMessage("44"), Code: "31829"}
	d.State["/state"] = json.RawMessage(`"IDLE"`)
	if printerJob(d).Replacement != "" {
		t.Fatal("split outside a print")
	}
}

func TestSectionWithMissingCounter(t *testing.T) {
	a := assignment{SpoolID: 9}
	for _, r := range []*reading{
		{MM: 100, Epoch: 1, Job: &printReading{ID: "7", Active: true}},
		{Missing: true, Job: &printReading{ID: "7", Active: true, Replacement: "43", Paused: true}},
		{MM: 150, Epoch: 1, Job: &printReading{ID: "7", Active: true}},
		{MM: 180, Epoch: 1, Job: &printReading{ID: "7", Active: true}},
	} {
		a, _ = advance(a, r)
	}
	if len(a.Checkpoints) != 1 || !a.Checkpoints[0].Missing || a.Unassigned != 50 || a.Pending != 30 || a.PendingPrint.Section != 2 {
		t.Fatalf("charged across a missing checkpoint: %+v", a)
	}
}

func TestSectionMigrationKeepsLegacyAggregates(t *testing.T) {
	for name, grant := range map[string]func(*testing.T, string) wirerpc.Grants{
		"sqlite":   func(_ *testing.T, dir string) wirerpc.Grants { return sqliteGrants(dir) },
		"postgres": postgresGrants,
	} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			dbGrant := grant(t, t.TempDir()).Database
			files := fstest.MapFS{}
			const floor = "20261216T030000_position_identity.sql"
			for _, engine := range []string{"sqlite", "postgres"} {
				dir := filepath.Join("migrations", engine)
				paths, err := filepath.Glob(filepath.Join("internal", "storage", dir, "*.sql"))
				if err != nil {
					t.Fatal(err)
				}
				for _, path := range paths {
					if filepath.Base(path) > floor {
						continue
					}
					raw, err := os.ReadFile(path)
					if err != nil {
						t.Fatal(err)
					}
					files[filepath.ToSlash(filepath.Join(dir, filepath.Base(path)))] = &fstest.MapFile{Data: raw}
				}
			}
			db, _, err := moduledb.Open(ctx, *dbGrant, moduledb.Schema{Migrations: files, Floor: floor})
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err = db.ExecContext(ctx, "INSERT INTO spoolman_positions(key,body) VALUES('tool','{}')"); err != nil {
				t.Fatal(err)
			}
			const body = `{"job":"legacy","spool_id":5,"mm":100,"state":"confirmed"}`
			if _, err = db.ExecContext(ctx, "INSERT INTO spoolman_history(position,id,body,job,spool_id,state) VALUES('tool',1,$1,'legacy',5,'confirmed')", body); err != nil {
				t.Fatal(err)
			}
			if err = db.Close(); err != nil {
				t.Fatal(err)
			}
			store, _, err := storage.Open(ctx, *dbGrant)
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			err = store.Update(ctx, func(w *storage.Write) error {
				return w.AppendBooking("tool", bookedUsage{Job: "legacy", SpoolID: 5, Section: 1, State: "confirmed", MM: 10, At: time.Now()}, nil)
			})
			if err != nil {
				t.Fatal(err)
			}
			got, _, err := store.Position(ctx, "tool", 0)
			if err != nil || len(got.History) != 2 || got.History[0] != body {
				t.Fatalf("legacy history changed: %v %v", got.History, err)
			}
		})
	}
}
