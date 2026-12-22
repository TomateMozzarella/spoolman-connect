package storage

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

func TestSQLiteWriteIsDurableAndRollbackIsAtomic(t *testing.T) {
	db, _, err := Open(t.Context(), wirerpc.DatabaseGrant{
		Engine: wirerpc.DatabaseSQLite, DSN: filepath.Join(t.TempDir(), "state.db"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	failure := errors.New("stop before commit")
	if err := db.Update(t.Context(), func(write *Write) error {
		var synchronous int
		if err := write.tx.QueryRow("PRAGMA synchronous").Scan(&synchronous); err != nil {
			return err
		}
		if synchronous < 2 {
			t.Fatalf("booking connection uses synchronous=%d", synchronous)
		}
		if err := write.SavePosition("position", Position{Body: "{}", History: []string{"{}"}}); err != nil {
			return err
		}
		if err := write.SetMetadata("settings", "{}"); err != nil {
			return err
		}
		return failure
	}); !errors.Is(err, failure) {
		t.Fatalf("unexpected rollback: %v", err)
	}
	if _, _, err := db.Position(t.Context(), "position", 0); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("rolled-back position survived: %v", err)
	}
	if _, err := db.Metadata(t.Context(), "settings"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("rolled-back metadata survived: %v", err)
	}
}

func TestSQLiteBackupSnapshotCoexistsWithAWrite(t *testing.T) {
	db, _, err := Open(t.Context(), wirerpc.DatabaseGrant{Engine: wirerpc.DatabaseSQLite, DSN: filepath.Join(t.TempDir(), "state.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	set := func(value string) error {
		return db.Update(t.Context(), func(w *Write) error {
			return w.SavePosition("position", Position{Body: value, History: []string{"{}"}})
		})
	}
	if err := set("old"); err != nil {
		t.Fatal(err)
	}
	if err := db.Snapshot(t.Context(), func(snapshot *Snapshot) error {
		if _, _, err := snapshot.Position("position", 0); err != nil {
			return err
		}
		if err := set("new"); err != nil {
			return err
		}
		record, _, err := snapshot.Position("position", 0)
		if err != nil {
			return err
		}
		if record.Body != "old" || len(record.History) != 1 || record.History[0] != "{}" {
			t.Fatalf("snapshot unexpectedly changed: %+v", record)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	record, _, err := db.Position(t.Context(), "position", 0)
	if err != nil || record.Body != "new" {
		t.Fatalf("new booking did not commit: %+v %v", record, err)
	}
}

func TestSQLiteConcurrentReadModifyWrite(t *testing.T) {
	db, _, err := Open(t.Context(), wirerpc.DatabaseGrant{Engine: wirerpc.DatabaseSQLite, DSN: filepath.Join(t.TempDir(), "state.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Update(t.Context(), func(w *Write) error { return w.SetMetadata("counter", "0") }); err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	for range 8 {
		workers.Go(func() {
			if err := db.Update(t.Context(), func(w *Write) error {
				raw, err := w.Metadata("counter")
				if err != nil {
					return err
				}
				count, err := strconv.Atoi(raw)
				if err != nil {
					return err
				}
				return w.SetMetadata("counter", strconv.Itoa(count+1))
			}); err != nil {
				t.Error(err)
			}
		})
	}
	workers.Wait()
	if value, err := db.Metadata(t.Context(), "counter"); err != nil || value != "8" {
		t.Fatalf("counter=%q error=%v", value, err)
	}
}
