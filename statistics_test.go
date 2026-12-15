package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

type testPrinterService struct {
	printers []deviceapi.Device
}

func (s testPrinterService) List(_ context.Context, args deviceapi.ListParams) (deviceapi.Page, error) {
	printers := s.printers
	if args.Principal == "limited" {
		printers = printers[:1]
	}
	return deviceapi.Page{Items: printers, Total: len(printers)}, nil
}

func (s testPrinterService) Get(_ context.Context, args deviceapi.GetParams) (deviceapi.Device, error) {
	for _, printer := range s.printers {
		if printer.ID == args.ID {
			return printer, nil
		}
	}
	return deviceapi.Device{}, nil
}

func TestStatisticsByPrinterUsesVisiblePrintersAndSeparateTotals(t *testing.T) {
	m := &module{fleet: testPrinterService{printers: []deviceapi.Device{
		{ID: "one", Name: "One", State: map[string]json.RawMessage{"/tools/0/odometer_e": json.RawMessage("50")}},
		{ID: "two", Name: "Two", State: map[string]json.RawMessage{"/tools/0/odometer_e": json.RawMessage("60")}},
	}}}
	s := &spoolman{base: "http://spoolman", directory: t.TempDir()}
	m.spool.Store(s)
	date := time.Now().UTC().Format(time.DateOnly)
	for id, mm := range map[string]float64{"one": 50, "two": 60} {
		if err := s.save(assignmentKey(s, id, "0"), assignment{UsageDays: map[string]usageDay{
			date: {Total: usageTotals{MM: mm}, Materials: map[string]usageTotals{"PLA": {MM: mm}}},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	response := serveViewer(t, m, "/usage-statistics/by-printer")
	var got struct {
		Total    map[string]usageDay
		Printers []printerUsage
	}
	if response.Status != http.StatusOK || json.Unmarshal(response.Body, &got) != nil ||
		got.Total[date].Total.MM != 110 || len(got.Printers) != 2 ||
		got.Printers[0].Days[date].Total.MM != 50 || got.Printers[1].Days[date].Total.MM != 60 {
		t.Fatalf("unexpected grouped response: %s", response.Body)
	}
	params, err := json.Marshal(routesapi.Request{Method: http.MethodGet, Path: "/usage-statistics/by-printer", Principal: "limited"})
	if err != nil {
		t.Fatal(err)
	}
	value, err := routesapi.Serve(m.routes())(t.Context(), wirerpc.Call{Params: params})
	if err != nil {
		t.Fatal(err)
	}
	response = value.(routesapi.Response)
	if response.Status != http.StatusOK || json.Unmarshal(response.Body, &got) != nil ||
		got.Total[date].Total.MM != 50 || len(got.Printers) != 1 || got.Printers[0].ID != "one" {
		t.Fatalf("unexpected scoped response: %s", response.Body)
	}
}

func TestUsageDayAggregationWithMissingCategories(t *testing.T) {
	first := usageDay{Total: usageTotals{MM: 10, UnknownMM: 10}}
	second := usageDay{Total: usageTotals{MM: 20, Grams: 2},
		Materials: map[string]usageTotals{"PLA": {MM: 20, Grams: 2}},
		Colors:    map[string]usageTotals{"aabbcc": {MM: 20, Grams: 2}},
	}
	var sum usageDay
	sum = sum.plus(first).plus(second).plus(second)
	if sum.Total.MM != 50 || sum.Materials["PLA"].Grams != 4 ||
		sum.Colors["aabbcc"].Grams != 4 || second.Materials["PLA"].Grams != 2 {
		t.Fatalf("incorrect aggregate: %+v; source: %+v", sum, second)
	}
}
