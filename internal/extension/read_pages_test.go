package extension

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/tomatemozzarella/spoolman-connect/internal/httpapi"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

func serveReadPage(t *testing.T, m *module, path, query string) routesapi.Response {
	t.Helper()
	params, err := json.Marshal(routesapi.Request{Method: http.MethodGet, Path: path, Query: query, Principal: "limited"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := routesapi.Serve(m.routes())(t.Context(), wirerpc.Call{Params: params})
	if err != nil {
		t.Fatal(err)
	}
	return result.(routesapi.Response)
}

func assertLargeReadPages[T any](t *testing.T, m *module, path string) []T {
	t.Helper()
	var got []T
	offset := 0
	query := ""
	for {
		response := serveReadPage(t, m, path, query)
		if response.Status != http.StatusOK || len(response.Body) >= routesapi.MaxModuleBody {
			t.Fatalf("status %d, response body %d bytes", response.Status, len(response.Body))
		}
		var page struct {
			Items      []T  `json:"items"`
			NextOffset *int `json:"next_offset"`
		}
		if err := json.Unmarshal(response.Body, &page); err != nil || len(page.Items) == 0 {
			t.Fatalf("expected a nonempty page, decoding error %v", err)
		}
		got = append(got, page.Items...)
		if page.NextOffset == nil {
			if offset == 0 {
				t.Fatal("fixture did not require multiple pages")
			}
			return got
		}
		if *page.NextOffset != len(got) || *page.NextOffset <= offset {
			t.Fatalf("invalid next offset %d", *page.NextOffset)
		}
		offset = *page.NextOffset
		query = "offset=" + strconv.Itoa(offset)
	}
}

func TestLargePrinterReadsStayBelowHostLimit(t *testing.T) {
	state := map[string]json.RawMessage{"/tools/0/odometer_e": json.RawMessage("50")}
	m := &module{fleet: testPrinterService{printers: []deviceapi.Device{
		{ID: "one", Name: "Visible", State: state},
		{ID: "two", Name: "Hidden", State: state},
	}}}
	s := &spoolman{base: "http://spoolman", directory: t.TempDir(), historyRetention: -1, statsRetention: -1}
	m.spool.Store(s)
	now := time.Now().UTC()
	a := assignment{SpoolID: 7, History: make([]bookedUsage, 5000), Prints: map[string]openUsage{
		"open": {Name: "Unbooked print", MM: 12},
	}, UsageDays: make(map[string]usageDay)}
	for i := range a.History {
		a.History[i] = bookedUsage{Job: strconv.Itoa(i), At: now, State: "booked",
			SpoolID: 7, MM: 50, Name: strings.Repeat("Long job name ", 16)}
	}
	materials := make(map[string]usageTotals, 115)
	for i := range 115 {
		materials[fmt.Sprintf("Material %d %s", i, strings.Repeat("x", 170))] = usageTotals{MM: 1}
	}
	for i := range 100 {
		a.UsageDays[now.AddDate(0, 0, -i).Format(time.DateOnly)] = usageDay{
			Total: usageTotals{MM: 115}, Materials: materials, Colors: map[string]usageTotals{"ff0000": {MM: 115}},
		}
	}
	if err := s.save(assignmentKey(s, "one", "0"), a); err != nil {
		t.Fatal(err)
	}

	t.Run("positions", func(t *testing.T) {
		rows := assertLargeReadPages[position](t, m, "/positions")
		i, prints := 0, 0
		for _, row := range rows {
			if row.Device != "one" || row.SpoolID != 7 {
				t.Fatalf("wrong position %s/%s", row.Device, row.Tool)
			}
			for _, entry := range row.History {
				if entry.Job != strconv.Itoa(i) {
					t.Fatalf("booking %d had job %s", i, entry.Job)
				}
				i++
			}
			prints += len(row.Prints)
		}
		if i != len(a.History) || prints != len(a.Prints) {
			t.Fatalf("received %d bookings and %d open prints", i, prints)
		}
	})
	for _, path := range []string{"/usage-statistics", "/usage-statistics/by-printer"} {
		t.Run(path, func(t *testing.T) {
			parts := assertLargeReadPages[usagePageItem](t, m, path)
			type key struct{ id, date string }
			days := make(map[key]usageDay)
			for _, part := range parts {
				if part.ID != "" && part.ID != "one" {
					t.Fatalf("unexpected printer %q", part.ID)
				}
				if part.Usage == nil || part.Usage.Total.MM != 115 {
					t.Fatalf("wrong daily total for %+v", part)
				}
				k := key{part.ID, part.Date}
				day := days[k]
				day = usageDay{Materials: day.Materials, Colors: day.Colors}
				days[k] = dayForPageTest(day, *part.Usage)
			}
			expectedDays := len(a.UsageDays)
			if path == "/usage-statistics/by-printer" {
				expectedDays *= 2
			}
			if len(days) != expectedDays {
				t.Fatalf("received %d of %d days", len(days), expectedDays)
			}
			for k, day := range days {
				if len(day.Materials) != len(materials) || day.Colors["ff0000"].MM != 115 {
					t.Fatalf("missing usage categories for %+v", k)
				}
				for name := range materials {
					if day.Materials[name].MM != 1 {
						t.Fatalf("missing or repeated usage for %q", name)
					}
				}
			}
		})
	}
	for _, path := range []string{"/positions", "/usage-statistics", "/usage-statistics/by-printer"} {
		if response := serveReadPage(t, m, path, "offset=-1"); response.Status != http.StatusBadRequest {
			t.Fatalf("%s accepted a negative offset: status %d", path, response.Status)
		}
	}
}

func dayForPageTest(day, fragment usageDay) usageDay {
	return day.Add(fragment)
}

func TestReadPagePrefixRejectsChangedEarlierData(t *testing.T) {
	rows := []string{strings.Repeat("a", 400000), strings.Repeat("b", 400000), strings.Repeat("c", 400000)}
	serve := func(query string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/test?"+query, nil)
		offset, paged, ok := httpapi.ReadPageOffset(w, r)
		if ok {
			httpapi.WriteReadPage(w, r, rows, offset, paged, func(yield func(string) bool) {
				for _, row := range rows {
					if !yield(row) {
						return
					}
				}
			})
		}
		return w
	}
	page := serve("offset=0")
	var first httpapi.ReadPage
	if err := json.Unmarshal(page.Body.Bytes(), &first); err != nil || first.NextOffset == nil || first.Prefix == "" {
		t.Fatalf("invalid first page: %v", err)
	}
	query := fmt.Sprintf("offset=%d&prefix=%s", *first.NextOffset, first.Prefix)
	if response := serve(query); response.Code != 200 {
		t.Fatalf("unchanged page returned %d", response.Code)
	}
	rows[0] = "changed"
	if response := serve(query); response.Code != 409 {
		t.Fatalf("changed prefix returned %d", response.Code)
	}
}

func TestLargeSpoolInventoryUsesHostPages(t *testing.T) {
	rows := make([]map[string]any, 2500)
	for i := range rows {
		rows[i] = map[string]any{"id": i + 1, "filament": map[string]string{"name": strings.Repeat("Long filament name ", 30)}}
	}
	data, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	m := new(module)
	s := &spoolman{base: "http://spoolman", client: &http.Client{Transport: testTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data))}, nil
	})}}
	m.spool.Store(s)
	got := assertLargeReadPages[spool](t, m, "/spools")
	if len(got) != len(rows) || got[0].ID != 1 || got[len(got)-1].ID != len(rows) {
		t.Fatalf("inventory pages returned %d rows", len(got))
	}
}
