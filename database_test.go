package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

func sqliteGrants(dir string) wirerpc.Grants {
	return wirerpc.Grants{Data: dir, Database: &wirerpc.DatabaseGrant{
		Engine: wirerpc.DatabaseSQLite, DSN: filepath.Join(dir, "spoolman.db"),
	}}
}

func postgresGrants(t *testing.T, dir string) wirerpc.Grants {
	t.Helper()
	raw := os.Getenv("SPOOLMAN_TEST_POSTGRES_DSN")
	if raw == "" {
		t.Skip("set SPOOLMAN_TEST_POSTGRES_DSN for PostgreSQL integration tests")
	}
	dsn, err := url.Parse(raw)
	if err != nil || (dsn.Scheme != "postgres" && dsn.Scheme != "postgresql") {
		t.Fatal("expected a PostgreSQL test URL")
	}
	db, err := sql.Open("postgres", raw)
	if err != nil {
		t.Fatal("open PostgreSQL test database failed")
	}
	t.Cleanup(func() { _ = db.Close() })
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	schema := "spoolman_test_" + hex.EncodeToString(nonce[:])
	if _, err := db.ExecContext(t.Context(), "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := db.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	query := dsn.Query()
	query.Set("search_path", schema)
	dsn.RawQuery = query.Encode()
	return wirerpc.Grants{Data: dir, Database: &wirerpc.DatabaseGrant{Engine: wirerpc.DatabasePostgres, DSN: dsn.String()}}
}

func TestDatabaseUpgradePreservesLegacyState(t *testing.T) {
	t.Run("SQLite", func(t *testing.T) {
		checkDatabaseUpgradePreservesLegacyState(t, func(_ *testing.T, dir string) wirerpc.Grants { return sqliteGrants(dir) })
	})
	t.Run("PostgreSQL", func(t *testing.T) { checkDatabaseUpgradePreservesLegacyState(t, postgresGrants) })
}

func checkDatabaseUpgradePreservesLegacyState(t *testing.T, databaseGrants func(*testing.T, string) wirerpc.Grants) {
	for _, legacy := range []string{"0.4.1", "0.5.0"} {
		t.Run(legacy, func(t *testing.T) {
			dir := t.TempDir()
			cfg := settings{URL: "localhost:7912"}
			legacyModule := new(module)
			if err := legacyModule.configure(t.Context(), cfg, wirerpc.Grants{Data: dir}); err != nil {
				t.Fatal(err)
			}
			previous := legacyModule.spool.Load()
			key := assignmentKey(previous, "printer", "0")
			a := assignment{SpoolID: 7, Pending: 25, PendingReason: "unconfirmed", Version: 4,
				Baseline: &reading{MM: 140, Epoch: 1}, Attempt: &debitAttempt{}, StatsGeneration: 17,
				History:   []bookedUsage{{SpoolID: 7, MM: 120, State: "confirmed"}},
				UsageDays: map[string]usageDay{"2026-12-01": {Total: usageTotals{MM: 120}}},
				Prints:    map[string]openUsage{"job": {Name: "Housing", MM: 95}}}
			if legacy == "0.4.1" {
				// Old restores stored all of the assignment in one file.
				active := filepath.Join(dir, "restore-10")
				positions := filepath.Join(active, "assignments")
				if err := os.MkdirAll(positions, 0700); err != nil {
					t.Fatal(err)
				}
				if err := writeJSON(dir, activeDataFile, "restore-10"); err != nil {
					t.Fatal(err)
				}
				previous.directory = positions
				if err := writeJSON(positions, key, a); err != nil {
					t.Fatal(err)
				}
			} else if err := previous.save(key, a); err != nil {
				t.Fatal(err)
			}
			a, _, err := readAssignment(previous.directory, key, 0)
			if err != nil {
				t.Fatal(err)
			}
			if err := writeJSON(previous.directory, previous.statisticsKey(), int64(17)); err != nil {
				t.Fatal(err)
			}
			if err := writeJSON(filepath.Dir(previous.directory), preferencesFile, storedPreferences{Version: "old", Values: settings{UsageUnit: "mm"}}); err != nil {
				t.Fatal(err)
			}
			grants := databaseGrants(t, dir)
			m := new(module)
			report, err := m.configureReporting(t.Context(), cfg, grants)
			if err != nil || report.Database == nil {
				t.Fatalf("configure: %+v %v", report, err)
			}
			if m.preferenceVersion != "old" || m.configured.UsageUnit != "mm" || m.spool.Load().statsGeneration.Load() != 17 {
				t.Fatal("preferences or statistics were lost")
			}
			actual, err := m.spool.Load().load(key)
			a.SchemaVersion = dataSchemaVersion
			// Compare the portable representation, where time internals are immaterial.
			expected, _ := json.Marshal(a)
			got, _ := json.Marshal(actual)
			if err != nil || !reflect.DeepEqual(got, expected) {
				t.Fatalf("migrated assignment differs: %v\n%s\n%s", err, got, expected)
			}
			actual.SpoolID = 8
			if err := m.spool.Load().save(key, actual); err != nil {
				t.Fatal(err)
			}
			if err := m.database.Close(); err != nil {
				t.Fatal(err)
			}
			if legacy == "0.4.1" {
				// A database restart no longer depends on the legacy restore pointer.
				if err := writeJSON(dir, activeDataFile, "restore-99"); err != nil {
					t.Fatal(err)
				}
			}
			restart := new(module)
			if err := restart.configure(t.Context(), cfg, grants); err != nil {
				t.Fatal(err)
			}
			defer restart.database.Close()
			after, err := restart.spool.Load().load(key)
			if err != nil || after.SpoolID != 8 || len(after.History) != 1 {
				t.Fatalf("restart re-imported the old snapshot: %+v %v", after, err)
			}
			if _, err := os.Stat(filepath.Join(previous.directory, key)); err != nil {
				t.Fatal("legacy data was removed", err)
			}
		})
	}
}

func TestDatabaseIncrementalBookingAndUsage(t *testing.T) {
	for name, grant := range map[string]func(*testing.T, string) wirerpc.Grants{
		"SQLite":     func(_ *testing.T, dir string) wirerpc.Grants { return sqliteGrants(dir) },
		"PostgreSQL": postgresGrants,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			m := new(module)
			_, err := m.configureReporting(t.Context(), settings{URL: "localhost:7912"}, grant(t, dir))
			if err != nil {
				t.Fatal(err)
			}
			defer m.database.Close()
			s := m.spool.Load()
			s.profiles.Store(7, filamentProfile{gramsPerMM: .004, material: "PLA", color: "ff0000"})
			key := assignmentKey(s, "printer", "0")
			now := time.Now()
			a := assignment{ScopeID: endpointID(s.seed()), DeviceID: "printer", ToolID: "0", SpoolID: 7, Pending: 15,
				PendingPrint: openUsage{Job: "job/1", Name: "Bracket"}, History: []bookedUsage{{Job: "job/1", SpoolID: 7, At: now, State: "confirmed", MM: 10, Grams: .04}, {Job: "old", SpoolID: 8, At: now.AddDate(0, 0, -200), State: "confirmed", MM: 10}},
				UsageDays: map[string]usageDay{now.UTC().Format(time.DateOnly): {Total: usageTotals{MM: 10, Grams: .04}, Materials: map[string]usageTotals{"PLA": {MM: 10, Grams: .04}}}},
			}
			if err := s.save(key, a); err != nil {
				t.Fatal(err)
			}
			a, err = s.loadParts(t.Context(), key, false, false)
			if err != nil || len(a.History) != 0 || len(a.UsageDays) != 0 || a.DeviceID != "printer" {
				t.Fatalf("invalid head: %+v %v", a, err)
			}
			if err := s.completeAndSaveBooking(t.Context(), key, a, "confirmed"); err != nil {
				t.Fatal(err)
			}
			settled, err := s.load(key)
			if err != nil || settled.Pending != 0 || len(settled.History) != 1 || settled.History[0].MM != 25 {
				t.Fatalf("invalid settlement: %+v %v", settled, err)
			}
			date := now.UTC().Format(time.DateOnly)
			daily, err := s.database.UsageTotals(t.Context(), []string{key}, s.statsGeneration.Load(), "")
			if err != nil || daily[date].Total.MM != 25 || daily[date].Materials["PLA"].MM != 25 {
				t.Fatalf("invalid SQL statistics: %+v %v", daily, err)
			}
			profiles, err := s.database.Profiles(t.Context(), endpointID(s.seed()))
			if err != nil || len(profiles) != 1 || profiles[0].ID != 7 {
				t.Fatalf("invalid persisted profile: %+v %v", profiles, err)
			}
			if used, err := s.spoolInUseContext(t.Context(), 7); err != nil || !used {
				t.Fatalf("index missed assigned spool: %v %v", used, err)
			}
		})
	}
}

func TestRetiredPrinterRetainsUnresolvedConsumption(t *testing.T) {
	m := new(module)
	_, err := m.configureReporting(t.Context(), settings{URL: "localhost:7912", HistoryRetention: "30", StatsRetention: "30"}, sqliteGrants(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer m.database.Close()
	s := m.spool.Load()
	old := time.Now().AddDate(0, 0, -60)
	now := time.Now()
	for tool, a := range map[string]assignment{
		"0": {SpoolID: 7, History: []bookedUsage{{At: old, MM: 10}, {At: now, MM: 20}}},
		"1": {SpoolID: 8, Pending: 10, PendingSpool: 8},
		"2": {SpoolID: 9, History: []bookedUsage{{At: old, MM: 10}}},
	} {
		a.ScopeID, a.DeviceID, a.ToolID = endpointID(s.seed()), "retired", tool
		if err := s.save(assignmentKey(s, "retired", tool), a); err != nil {
			t.Fatal(err)
		}
	}
	m.pruneRetiredPrinter(t.Context(), s, "retired")
	kept, err := s.load(assignmentKey(s, "retired", "0"))
	if err != nil || kept.SpoolID != 0 || len(kept.History) != 1 || kept.History[0].MM != 20 {
		t.Fatalf("bad retained history: %+v %v", kept, err)
	}
	pending, err := s.load(assignmentKey(s, "retired", "1"))
	if err != nil || pending.Pending != 10 || pending.SpoolID != 8 {
		t.Fatalf("lost unresolved usage: %+v %v", pending, err)
	}
	gone, err := s.load(assignmentKey(s, "retired", "2"))
	if err != nil || gone.SpoolID != 0 || len(gone.History) != 0 {
		t.Fatalf("expired position not removed: %+v %v", gone, err)
	}
}

func TestOldOpenPrintsRemainBookable(t *testing.T) {
	now := time.Now()
	old := fmt.Sprint(now.AddDate(0, 0, -100).UnixNano())
	current := fmt.Sprint(now.UnixNano())
	a := assignment{Unassigned: 10, Prints: map[string]openUsage{old: {MM: 25}, current: {MM: 20}, "legacy": {MM: 9}}}
	if !pruneOpenUsage(&a, now, 90) || a.Unassigned != 35 || len(a.Prints) != 2 {
		t.Fatalf("unexpected pruning: %+v", a)
	}
}

func TestPersonalSettingsAreScopedToCaller(t *testing.T) {
	m := new(module)
	_, err := m.configureReporting(t.Context(), settings{}, sqliteGrants(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer m.database.Close()
	call := func(method, principal string, setting *personalSetting) routesapi.Response {
		var raw []byte
		if setting != nil {
			raw, _ = json.Marshal(setting)
		}
		params, _ := json.Marshal(routesapi.Request{Method: method, Path: "/personal-settings", Principal: principal, Body: raw})
		result, err := routesapi.Serve(m.routes())(t.Context(), wirerpc.Call{Params: params})
		if err != nil {
			t.Fatal(err)
		}
		return result.(routesapi.Response)
	}
	if res := call("PUT", "alice", &personalSetting{Key: "favorites", Value: "[7]"}); res.Status != 200 {
		t.Fatalf("write failed: %s", res.Body)
	}
	if res := call("PUT", "alice", &personalSetting{Key: "picker-layout", Value: `{"favorites":true,"recent":false,"first":"favorites"}`}); res.Status != 200 {
		t.Fatalf("valid picker layout rejected: %s", res.Body)
	}
	for _, value := range []string{
		`{"first":"favorites","unexpected":true}`,
		`{"first":"recent"} {}`,
	} {
		if res := call("PUT", "alice", &personalSetting{Key: "picker-layout", Value: value}); res.Status != 400 {
			t.Fatalf("invalid picker layout accepted: %s", res.Body)
		}
	}
	if res := call("GET", "bob", nil); res.Status != 200 || string(res.Body) != "{}\n" {
		t.Fatalf("other caller saw preferences: %s", res.Body)
	}
	if res := call("GET", "alice", nil); res.Status != 200 || !strings.Contains(string(res.Body), "[7]") || !strings.Contains(string(res.Body), "picker-layout") {
		t.Fatalf("preference unavailable: %s", res.Body)
	}
	if res := call("GET", "", nil); res.Status != 403 {
		t.Fatalf("anonymous access: %d", res.Status)
	}
}

func TestDatabaseTrackingCreatesOnlyObservedPositions(t *testing.T) {
	for name, grant := range map[string]func(*testing.T, string) wirerpc.Grants{
		"SQLite":     func(_ *testing.T, dir string) wirerpc.Grants { return sqliteGrants(dir) },
		"PostgreSQL": postgresGrants,
	} {
		t.Run(name, func(t *testing.T) {
			m := new(module)
			if _, err := m.configureReporting(t.Context(), settings{URL: "localhost:7912"}, grant(t, t.TempDir())); err != nil {
				t.Fatal(err)
			}
			defer m.database.Close()
			s := m.spool.Load()
			key := assignmentKey(s, "printer", "0")
			started := time.Now().UnixNano()
			if err := m.track(t.Context(), s, "printer", "0", nil, started); err != nil {
				t.Fatal(err)
			}
			if _, _, err := m.database.Position(t.Context(), key, 0); !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf("offline position created: %v", err)
			}
			if err := m.track(t.Context(), s, "printer", "0", &reading{MM: 100, Epoch: 1}, started); err != nil {
				t.Fatal(err)
			}
			a, err := s.load(key)
			if err != nil || a.DeviceID != "printer" || a.ToolID != "0" || a.Baseline == nil || a.Baseline.MM != 100 || a.Version != 1 {
				t.Fatalf("invalid initial observation: %+v %v", a, err)
			}
			legacyKey := assignmentKey(s, "legacy", "0")
			if err := s.save(legacyKey, assignment{SpoolID: 7}); err != nil {
				t.Fatal(err)
			}
			if err := m.track(t.Context(), s, "legacy", "0", nil, started); err != nil {
				t.Fatal(err)
			}
			a, err = s.load(legacyKey)
			if err != nil || a.DeviceID != "legacy" || a.SpoolID != 7 {
				t.Fatalf("lost legacy data: %+v %v", a, err)
			}
		})
	}
}

func TestUsageMigrationHandlesNullCategories(t *testing.T) {
	for name, grant := range map[string]func(*testing.T, string) wirerpc.Grants{
		"sqlite":   func(_ *testing.T, dir string) wirerpc.Grants { return sqliteGrants(dir) },
		"postgres": postgresGrants,
	} {
		t.Run(name, func(t *testing.T) {
			grants := grant(t, t.TempDir())
			db, err := sql.Open(name, grants.Database.DSN)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			migrations := filepath.Join("internal", "storage", "migrations", name)
			apply := func(file string) {
				t.Helper()
				raw, err := os.ReadFile(filepath.Join(migrations, file))
				if err != nil {
					t.Fatal(err)
				}
				if _, err := db.ExecContext(t.Context(), string(raw)); err != nil {
					t.Fatalf("%s: %v", file, err)
				}
			}
			apply("20261215T000000_spoolman_state.sql")
			apply("20261216T000000_spoolman_indexed.sql")
			apply("20261216T010000_booking_lookup.sql")
			if _, err := db.ExecContext(t.Context(), "INSERT INTO spoolman_positions(key,body) VALUES($1,$2)", "key", `{}`); err != nil {
				t.Fatal(err)
			}
			for day, body := range map[string]string{
				"2026-12-01": `{"total":{"mm":10},"materials":null,"colors":null}`,
				"2026-12-02": `{"total":{"mm":20},"materials":{"PLA":{"mm":20}},"colors":{}}`,
				"2026-12-03": `{"total":{"mm":30}}`,
			} {
				if _, err := db.ExecContext(t.Context(), "INSERT INTO spoolman_usage_days(position,day,body) VALUES($1,$2,$3)", "key", day, body); err != nil {
					t.Fatal(err)
				}
			}
			apply("20261216T020000_usage_index.sql")
			var count int
			var total float64
			if err := db.QueryRowContext(t.Context(), "SELECT COUNT(*), SUM(mm) FROM spoolman_usage_categories").Scan(&count, &total); err != nil || count != 1 || total != 20 {
				t.Fatalf("invalid migrated categories: %d %f %v", count, total, err)
			}
			if err := db.QueryRowContext(t.Context(), "SELECT SUM(mm) FROM spoolman_usage_days").Scan(&total); err != nil || total != 60 {
				t.Fatalf("invalid migrated totals: %f %v", total, err)
			}
		})
	}
}
