package extension

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/accessapi"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

type allowPrinterOperation struct{}

func (allowPrinterOperation) Check(_ context.Context, args accessapi.CheckParams) (accessapi.Decision, error) {
	return accessapi.Decision{Allowed: args.Subject == "operator" && args.Action == "operate"}, nil
}

func TestExplicitPositionRoutesPreservePermissionsAndBookingSemantics(t *testing.T) {
	calls := 0
	s := &spoolman{base: "http://spoolman", directory: t.TempDir(), client: &http.Client{
		Transport: testTransport(func(req *http.Request) (*http.Response, error) {
			response := `{"id":58,"filament":{"id":12,"diameter":1.75,"density":1.24}}`
			if req.Method == http.MethodPut {
				calls++
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(response))}, nil
		}),
	}}
	m := &module{access: allowPrinterOperation{}}
	m.publishSettings(settings{}, s, &printPreferences{})
	key := assignmentKey(s, "printer", "0")
	if err := s.save(key, assignment{SpoolID: 58, Unassigned: 120, Version: 1}); err != nil {
		t.Fatal(err)
	}
	call := func(method, path, principal, body string) int {
		t.Helper()
		params, err := json.Marshal(routesapi.Request{Method: method, Path: path, Principal: principal, Body: []byte(body)})
		if err != nil {
			t.Fatal(err)
		}
		response, err := routesapi.Serve(m.routes())(t.Context(), wirerpc.Call{Params: params})
		if err != nil {
			t.Fatal(err)
		}
		return response.(routesapi.Response).Status
	}
	if got := call(http.MethodPut, "/positions/assignment", "operator", `{"device":"printer","tool":"0","version":1}`); got != http.StatusBadRequest {
		t.Fatalf("omitted spool_id was accepted as an unassignment: %d", got)
	}
	body := `{"device":"printer","tool":"0","spool_id":58,"version":1}`
	if got := call(http.MethodPost, "/positions/bookings", "viewer", body); got != http.StatusForbidden {
		t.Fatalf("unauthorized booking response: %d", got)
	}
	if got := call(http.MethodPost, "/positions/bookings", "operator", body); got != http.StatusOK {
		t.Fatalf("authorized booking response: %d", got)
	}
	if got := call(http.MethodPost, "/positions/bookings", "operator", body); got != http.StatusConflict {
		t.Fatalf("stale booking response: %d", got)
	}
	got, err := s.load(key)
	if err != nil || calls != 1 || got.Unassigned != 0 || got.Pending != 0 || len(got.History) != 1 || got.History[0].MM != 120 {
		t.Fatalf("unexpected result of explicit booking: %+v, requests %d, error %v", got, calls, err)
	}
}

func TestManualDebitSurvivesRequestCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var debits, profileReads int
	s := &spoolman{base: "http://spoolman", directory: t.TempDir(), client: &http.Client{
		Transport: testTransport(func(req *http.Request) (*http.Response, error) {
			if req.Method == http.MethodPut {
				debits++
				cancel()
				if err := req.Context().Err(); err != nil {
					return nil, err
				}
				return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
			}
			profileReads++
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(
				`{"id":58,"filament":{"material":"PLA","color_hex":"FF0000","diameter":1.75,"density":1.24}}`))}, nil
		}),
	}}
	m := &module{access: allowPrinterOperation{}}
	m.publishSettings(settings{}, s, &printPreferences{})
	key := assignmentKey(s, "printer", "0")
	if err := s.save(key, assignment{Unassigned: 120, Version: 1}); err != nil {
		t.Fatal(err)
	}
	params, err := json.Marshal(routesapi.Request{Method: http.MethodPost, Path: "/positions/bookings", Principal: "operator",
		Body: []byte(`{"device":"printer","tool":"0","version":1,"spool_id":58}`)})
	if err != nil {
		t.Fatal(err)
	}
	result, err := routesapi.Serve(m.routes())(ctx, wirerpc.Call{Params: params})
	if err != nil {
		t.Fatal(err)
	}
	if result.(routesapi.Response).Status != http.StatusOK {
		t.Fatalf("booking failed: %+v", result)
	}
	a, err := s.load(key)
	if err != nil || debits != 1 || profileReads != 1 || a.Pending != 0 || len(a.History) != 1 || a.History[0].Grams <= 0 {
		t.Fatalf("incorrect booking result: %+v, %d debits, %d profile reads, %v", a, debits, profileReads, err)
	}
}

func TestSlowArchiveDoesNotBlockAnotherSpool(t *testing.T) {
	patchStarted, finishPatch := make(chan struct{}), make(chan struct{})
	ctx := t.Context()
	release := sync.OnceFunc(func() { close(finishPatch) })
	defer release()
	s := &spoolman{base: "http://spoolman", directory: t.TempDir(), client: &http.Client{
		Transport: testTransport(func(req *http.Request) (*http.Response, error) {
			switch req.Method {
			case http.MethodPatch:
				close(patchStarted)
				<-finishPatch
				return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
			case http.MethodPut:
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(
					`{"id":58,"filament":{"material":"PLA","diameter":1.75,"density":1.24}}`))}, nil
			default:
				return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, nil
			}
		}),
	}}
	m := &module{access: testBackupAdmin{}}
	m.publishSettings(settings{}, s, &printPreferences{})
	key := assignmentKey(s, "printer", "0")
	if err := s.save(key, assignment{SpoolID: 58, Baseline: &reading{MM: 20, Epoch: 1}}); err != nil {
		t.Fatal(err)
	}
	params, err := json.Marshal(routesapi.Request{Method: http.MethodPatch, Path: "/spools/101", Principal: "operator", Body: []byte(`{"archived":true}`)})
	if err != nil {
		t.Fatal(err)
	}
	archiveDone := make(chan error, 1)
	go func() {
		result, err := routesapi.Serve(m.routes())(ctx, wirerpc.Call{Params: params})
		if err == nil && result.(routesapi.Response).Status != http.StatusOK {
			err = fmt.Errorf("archive response: %+v", result)
		}
		archiveDone <- err
	}()
	select {
	case <-patchStarted:
	case err := <-archiveDone:
		t.Fatalf("archive ended before its PATCH: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("archive did not start")
	}
	tracked := make(chan error, 1)
	go func() {
		tracked <- m.track(ctx, s, "printer", "0", &reading{MM: 30, Epoch: 1}, time.Now().UnixNano())
	}()
	select {
	case err := <-tracked:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("an unrelated spool was blocked by the archive")
	}
	release()
	if err := <-archiveDone; err != nil {
		t.Fatal(err)
	}
}

func TestPositionsExposeActualAndNominalTagWeight(t *testing.T) {
	state := func(actual, nominal string) map[string]json.RawMessage {
		return map[string]json.RawMessage{
			"/tools/0/odometer_e":                                json.RawMessage("50"),
			"/tools/0/" + connectorapi.MaterialFullWeight:        json.RawMessage(actual),
			"/tools/0/" + connectorapi.MaterialNominalFullWeight: json.RawMessage(nominal),
		}
	}
	m := &module{fleet: testPrinterService{printers: []deviceapi.Device{
		{ID: "nominal", State: state("null", "750")},
		{ID: "actual", State: state("720", "750")},
		{ID: "invalid", State: state("0", "-1")},
	}}}
	response := serveViewer(t, m, "/positions")
	var items []position
	if response.Status != 200 || json.Unmarshal(response.Body, &items) != nil || len(items) != 3 {
		t.Fatalf("unexpected response: %s", response.Body)
	}
	for _, row := range items {
		switch row.Device {
		case "nominal":
			if row.TagFullWeight == nil || *row.TagFullWeight != 750 || !row.TagNominal {
				t.Fatalf("nominal: %+v", row)
			}
		case "actual":
			if row.TagFullWeight == nil || *row.TagFullWeight != 720 || row.TagNominal {
				t.Fatalf("actual: %+v", row)
			}
		case "invalid":
			if row.TagFullWeight != nil || row.TagNominal {
				t.Fatalf("invalid weight: %+v", row)
			}
		}
	}
}
