package extension

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/prusa3d/prusa-connect/sdk/accessapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

type backupPermissionHost struct {
	printers  []deviceapi.Device
	operate   bool
	onOperate func()
}

func (h *backupPermissionHost) Call(_ context.Context, method wirerpc.Method, params any) (json.RawMessage, error) {
	switch method {
	case deviceapi.MethodList:
		p := params.(deviceapi.ListParams)
		printers := h.printers
		if p.Principal == "limited" {
			printers = printers[:2]
		}
		return json.Marshal(deviceapi.Page{Items: printers, Total: len(printers)})
	case accessapi.MethodCheck:
		p := params.(accessapi.CheckParams)
		if p.Action == "operate" && h.onOperate != nil {
			h.onOperate()
		}
		allowed := p.Subject == "limited" && (p.Action == "configure_resource" ||
			p.Action == "operate" && p.ObjectID == "editable" && h.operate)
		return json.Marshal(accessapi.Decision{Allowed: allowed})
	default:
		return nil, fmt.Errorf("unexpected method %s", method)
	}
}

func TestBackupRoutesRespectPrinterScope(t *testing.T) {
	t.Run("legacy JSON", func(t *testing.T) { checkBackupRoutesRespectPrinterScope(t, wirerpc.Grants{Data: t.TempDir()}) })
	t.Run("SQLite", func(t *testing.T) { checkBackupRoutesRespectPrinterScope(t, sqliteGrants(t.TempDir())) })
	t.Run("PostgreSQL", func(t *testing.T) { checkBackupRoutesRespectPrinterScope(t, postgresGrants(t, t.TempDir())) })
}

func checkBackupRoutesRespectPrinterScope(t *testing.T, grants wirerpc.Grants) {
	host := &backupPermissionHost{operate: true}
	for _, id := range []string{"editable", "visible", "hidden"} {
		host.printers = append(host.printers, deviceapi.Device{
			ID: id, State: map[string]json.RawMessage{"/tools/0/odometer_e": json.RawMessage("50")},
		})
	}
	m := &module{fleet: deviceapi.NewClient(host), access: accessapi.NewClient(host)}
	cfg := settings{URL: "spoolman:7912"}
	if err := m.configure(t.Context(), cfg, grants); err != nil {
		t.Fatal(err)
	}
	if m.database != nil {
		defer m.database.Close()
	}
	checkUnlocked := func() {
		if !m.writes.TryLock() {
			t.Fatal("operate check held the write lock")
		}
		m.writes.Unlock()
	}
	host.onOperate = checkUnlocked
	s := m.spool.Load()
	keys := make(map[string]string)
	for i, d := range host.printers {
		key := assignmentKey(s, d.ID, "0")
		keys[d.ID] = key
		a := assignment{SpoolID: i + 1, Version: 7, StatsGeneration: 123,
			History:   []bookedUsage{{SpoolID: i + 1, MM: 12, State: "confirmed"}},
			UsageDays: map[string]usageDay{"2026-12-01": {Total: usageTotals{MM: 12}}}}
		if err := s.save(key, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := updateMetadata(s.database, s.directory, s.statisticsKey(), int64(123)); err != nil {
		t.Fatal(err)
	}
	if err := s.loadStatisticsGeneration(); err != nil {
		t.Fatal(err)
	}
	call := func(method, path string, body any) routesapi.Response {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		params, err := json.Marshal(routesapi.Request{Method: method, Path: path, Principal: "limited", Body: raw})
		if err != nil {
			t.Fatal(err)
		}
		result, err := routesapi.Serve(m.routes())(t.Context(), wirerpc.Call{Params: params})
		if err != nil {
			t.Fatal(err)
		}
		return result.(routesapi.Response)
	}
	dataResponse := call(http.MethodGet, "/data-backup", nil)
	var exported map[string]string
	if dataResponse.Status != http.StatusOK || json.Unmarshal(dataResponse.Body, &exported) != nil {
		t.Fatalf("export failed: %d %s", dataResponse.Status, dataResponse.Body)
	}
	backup, err := decodeBackup(exported["data"])
	if err != nil || len(backup.Assignments) != 2 || backup.Assignments[keys["editable"]].State.SpoolID != 1 ||
		backup.Assignments[keys["visible"]].State.SpoolID != 2 {
		t.Fatalf("unexpected records in limited export: %+v, %v", backup.Assignments, err)
	}

	encode := func(records map[string]backupRecord) string {
		t.Helper()
		backup.Assignments = records
		backup.Statistics[backup.ActiveStatistics] = 456
		var compressed bytes.Buffer
		writer := gzip.NewWriter(&compressed)
		if err := json.NewEncoder(writer).Encode(backup); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(compressed.Bytes())
	}

	editable := backup.Assignments[keys["editable"]]
	visible := backup.Assignments[keys["visible"]]
	hiddenPosition := backupRecord{Position: &backupPosition{Device: "hidden", Tool: "0"}}
	for _, test := range []struct {
		name, key string
		record    backupRecord
		status    int
	}{
		{"visible without operate", keys["visible"], visible, http.StatusForbidden},
		{"hidden position", keys["hidden"], hiddenPosition, http.StatusConflict},
		{"opaque hidden key", keys["hidden"], backupRecord{}, http.StatusConflict},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := encode(map[string]backupRecord{test.key: test.record})
			for _, path := range []string{"/data-backup/preview", "/data-backup/restore"} {
				response := call(http.MethodPost, path, backupRequest{Data: data})
				if response.Status != test.status {
					t.Fatalf("%s returned %d: %s", path, response.Status, response.Body)
				}
			}
		})
	}

	editable.State.SpoolID = 30
	editable.State.StatsGeneration = 456
	data := encode(map[string]backupRecord{keys["editable"]: editable})
	response := call(http.MethodPost, "/data-backup/preview", backupRequest{Data: data})
	var preview backupPreview
	if response.Status != http.StatusOK || json.Unmarshal(response.Body, &preview) != nil || preview.Existing != 1 {
		t.Fatalf("preview failed: %d %s", response.Status, response.Body)
	}
	request := backupRequest{Data: data, Token: preview.Token}
	host.operate = false
	response = call(http.MethodPost, "/data-backup/restore", request)
	if response.Status != http.StatusForbidden || m.spool.Load() != s {
		t.Fatalf("revoked permission was ignored: %d %s", response.Status, response.Body)
	}
	host.operate = true
	host.onOperate = func() {
		checkUnlocked()
		if err := m.configure(t.Context(), cfg, grants); err != nil {
			t.Fatal(err)
		}
	}
	response = call(http.MethodPost, "/data-backup/restore", request)
	if response.Status != http.StatusConflict || !bytes.Contains(response.Body, []byte("BACKUP_CHANGED")) ||
		m.spool.Load().directory != s.directory {
		t.Fatalf("restore applied after the runtime changed: %d %s", response.Status, response.Body)
	}
	host.onOperate = checkUnlocked
	response = call(http.MethodPost, "/data-backup/restore", request)
	if response.Status != http.StatusOK {
		t.Fatalf("restore failed: %d %s", response.Status, response.Body)
	}
	s = m.spool.Load()
	if generation := s.statsGeneration.Load(); generation != 123 {
		t.Fatalf("restore overwrote the destination statistics generation: %d", generation)
	}
	for id, expected := range map[string]int{"editable": 30, "visible": 2, "hidden": 3} {
		a, err := s.load(keys[id])
		if err != nil || a.SpoolID != expected || a.StatsGeneration != 123 || len(a.UsageDays) != 1 || len(a.History) != 1 ||
			(id != "editable" && a.Version != 7) {
			t.Fatalf("incorrect state for %s: %+v, %v", id, a, err)
		}
	}
}
