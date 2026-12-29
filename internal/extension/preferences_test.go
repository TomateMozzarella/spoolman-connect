package extension

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

func TestSavedPreferencesKeepHostAddress(t *testing.T) {
	dir := t.TempDir()
	saved := storedPreferences{Version: "1", Values: settings{
		UsageUnit: "mm", HistoryRetention: "180", StatsRetention: "30", StatsMode: "paused",
	}}
	if err := writeJSON(dir, preferencesFile, saved); err != nil {
		t.Fatal(err)
	}
	m := &module{}
	if err := m.configure(context.Background(), settings{URL: "spoolman:7912"}, wirerpc.Grants{Data: dir}); err != nil {
		t.Fatal(err)
	}
	if s := m.spool.Load(); s.base != "http://spoolman:7912" || s.historyRetention != 180 ||
		s.statsRetention != 30 || s.usageUnit != "mm" || s.statsMode != "paused" || m.preferenceVersion != "1" {
		t.Fatalf("unexpected runtime: %+v", s)
	}
}

func TestPreferencesRejectAddressAndAnonymousRequests(t *testing.T) {
	values := settings{URL: "other.example", UsageUnit: "g", HistoryRetention: "90", StatsRetention: "365", StatsMode: "visible"}
	if validPreferences(values) {
		t.Fatal("URL must be configured through the host")
	}
	values.URL = ""
	if !validPreferences(values) {
		t.Fatal("valid non-URL preferences rejected")
	}
	m := &module{}
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		response := httptest.NewRecorder()
		m.routes().ServeHTTP(response, httptest.NewRequest(method, "/preferences", nil))
		if response.Code != http.StatusForbidden {
			t.Errorf("%s returned %d for an unnamed principal", method, response.Code)
		}
	}
}

func TestSettingsRefreshPreservesOnlyMatchingSpoolmanProfiles(t *testing.T) {
	dir := t.TempDir()
	m := &module{}
	old := &spoolman{base: "http://spoolman:7912", directory: dir}
	old.profiles.Store(58, filamentProfile{material: "PLA"})
	m.spool.Store(old)
	same := &spoolman{base: old.base, directory: dir}
	m.publishSettings(settings{}, same, &printPreferences{})
	if same.usageProfile(58).material != "PLA" {
		t.Fatal("profile was lost when refreshing settings")
	}
	different := &spoolman{base: "http://other:7912", directory: dir}
	m.publishSettings(settings{}, different, &printPreferences{})
	if different.usageProfile(58).material != "" {
		t.Fatal("profile leaked to a different Spoolman instance")
	}
}
