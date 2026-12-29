package extension

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/accessapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
	"github.com/tomatemozzarella/spoolman-connect/internal/backuptransfer"
)

type testBackupAdmin struct{}

func (testBackupAdmin) Check(_ context.Context, args accessapi.CheckParams) (accessapi.Decision, error) {
	return accessapi.Decision{Allowed: args.Action == "configure_resource" || args.Action == "operate"}, nil
}

func TestLargeBackupTransferAndRestoreAcrossSpoolmanAddresses(t *testing.T) {
	device := deviceapi.Device{ID: "printer", State: map[string]json.RawMessage{"/tools/0/odometer_e": json.RawMessage("50")}}
	newModule := func(url string) *module {
		t.Helper()
		m := &module{access: testBackupAdmin{}, fleet: testPrinterService{printers: []deviceapi.Device{device}}}
		if err := m.configure(t.Context(), settings{URL: url, HistoryRetention: "unlimited"}, wirerpc.Grants{Data: t.TempDir()}); err != nil {
			t.Fatal(err)
		}
		return m
	}
	call := func(m *module, method, path, owner string, body any) routesapi.Response {
		t.Helper()
		var raw []byte
		if body != nil {
			var err error
			raw, err = json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
		}
		route, query, _ := strings.Cut(path, "?")
		params, err := json.Marshal(routesapi.Request{Method: method, Path: route, Query: query, Principal: owner, Body: raw})
		if err != nil {
			t.Fatal(err)
		}
		result, err := routesapi.Serve(m.routes())(t.Context(), wirerpc.Call{Params: params})
		if err != nil {
			t.Fatal(err)
		}
		return result.(routesapi.Response)
	}
	decode := func(res routesapi.Response, output any) {
		t.Helper()
		if res.Status != http.StatusOK {
			t.Fatalf("status %d: %s", res.Status, res.Body)
		}
		if err := json.Unmarshal(res.Body, output); err != nil {
			t.Fatal(err)
		}
	}
	source, target := newModule("old:7912"), newModule("new:7912")
	history := make([]bookedUsage, 22000)
	random := rand.NewChaCha8([32]byte{1})
	var name [200]byte
	for i := range history {
		_, _ = random.Read(name[:])
		history[i] = bookedUsage{SpoolID: 8, At: time.Unix(int64(i), 0).UTC(), Name: hex.EncodeToString(name[:]), MM: 12, State: "confirmed"}
	}
	spool := source.spool.Load()
	if err := spool.save(assignmentKey(spool, device.ID, "0"), assignment{SpoolID: 8, Pending: 50, History: history}); err != nil {
		t.Fatal(err)
	}
	var download backupPart
	decode(call(source, "GET", "/data-backup", "owner", nil), &download)
	if download.Transfer == "" || download.Size <= backuptransfer.ChunkSize {
		t.Fatalf("expected chunked download, size %d", download.Size)
	}
	if res := call(source, "POST", "/data-backup/transfer", "other", backupPart{Transfer: download.Transfer}); res.Status != http.StatusConflict {
		t.Fatalf("another principal got a download part: %d", res.Status)
	}
	var upload backupPart
	decode(call(target, "POST", "/data-backup/uploads", "owner", backupPart{Size: download.Size}), &upload)
	req := backupRequest{Upload: upload.Transfer}
	if res := call(target, "POST", "/data-backup/preview", "owner", req); res.Status != http.StatusConflict {
		t.Fatalf("incomplete upload accepted: %d", res.Status)
	}
	var archive bytes.Buffer
	for offset := 0; offset < download.Size; {
		var part backupPart
		decode(call(source, "GET", fmt.Sprintf("/data-backup/downloads/%s?offset=%d", download.Transfer, offset), "owner", nil), &part)
		if len(part.Data) != min(backuptransfer.ChunkSize, download.Size-offset) {
			t.Fatal("incorrect chunk length")
		}
		archive.Write(part.Data)
		part.Transfer, part.Offset = "", offset
		var ack map[string]int
		decode(call(target, "PUT", "/data-backup/uploads/"+upload.Transfer, "owner", part), &ack)
		offset += len(part.Data)
		if ack["received"] != offset {
			t.Fatal("incorrect acknowledgement")
		}
	}
	backup, err := readBackup(bytes.NewReader(archive.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(backup)
	if err != nil || len(raw) <= 8<<20 {
		t.Fatalf("expected more than 8 MiB, got %d: %v", len(raw), err)
	}

	var preview backupPreview
	decode(call(target, "POST", "/data-backup/preview", "owner", req), &preview)
	if preview.Matched != 1 || preview.Pending != 1 {
		t.Fatalf("unexpected preview: %+v", preview)
	}
	req.Token = preview.Token
	var result map[string]bool
	decode(call(target, "POST", "/data-backup/restore", "owner", req), &result)
	if !result["saved"] {
		t.Fatal("restore did not save")
	}
	spool = target.spool.Load()
	restored, err := spool.load(assignmentKey(spool, device.ID, "0"))
	if err != nil || len(restored.History) != len(history) || restored.History[len(history)-1] != history[len(history)-1] ||
		restored.Pending != 50 || restored.PendingReason != "unconfirmed" {
		t.Fatalf("incorrect restored history or pending booking: %d records, %.1f pending (%s), %v",
			len(restored.History), restored.Pending, restored.PendingReason, err)
	}
}
