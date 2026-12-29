package extension

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/tomatemozzarella/spoolman-connect/internal/httpapi"
)

var personalKeys = []string{"favorites", "picker-layout", "page-size-inventory", "page-size-history", "hide-print-warning"}

type personalSetting struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

func validPersonalSetting(setting personalSetting) bool {
	switch setting.Key {
	case "favorites":
		var ids []int
		if json.Unmarshal([]byte(setting.Value), &ids) != nil || ids == nil {
			return false
		}
		for _, id := range ids {
			if id <= 0 {
				return false
			}
		}
		return true
	case "picker-layout":
		var layout struct {
			Favorites, Recent bool
			First             string
		}
		decoder := json.NewDecoder(strings.NewReader(setting.Value))
		decoder.DisallowUnknownFields()
		return decoder.Decode(&layout) == nil && decoder.Decode(new(any)) == io.EOF && slices.Contains([]string{"favorites", "recent"}, layout.First)
	case "page-size-inventory", "page-size-history":
		size, err := strconv.Atoi(setting.Value)
		return err == nil && slices.Contains([]int{0, 10, 25, 50, 100}, size)
	case "hide-print-warning":
		return setting.Value == "true" || setting.Value == "false"
	}
	return false
}

// A Connect host without a shared record backend cannot serve host.store.
// Keep these few personal UI records in the module's granted database instead.
// Each key is namespaced to the authenticated caller, never to a supplied user ID.
func (m *module) personalSettings(w http.ResponseWriter, r *http.Request) {
	principal := routesapi.PrincipalOf(r)
	if principal == "" {
		httpapi.Problem(w, 403, "Sign-in is required.")
		return
	}
	m.writes.RLock()
	defer m.writes.RUnlock()
	db := m.database
	if db == nil {
		httpapi.Problem(w, 503, "Personal settings are unavailable.")
		return
	}
	prefix := "personal-" + endpointID(principal) + "-"
	if r.Method == http.MethodGet {
		keys := make([]string, len(personalKeys))
		for i, key := range personalKeys {
			keys[i] = prefix + key
		}
		stored, err := db.MetadataValues(r.Context(), keys)
		if err != nil {
			httpapi.Problem(w, 503, "Personal settings could not be loaded.")
			return
		}
		values := make(map[string]string, len(stored))
		for _, key := range personalKeys {
			if value, ok := stored[prefix+key]; ok {
				values[key] = value
			}
		}
		httpapi.JSONResponse(w, values)
		return
	}
	var setting personalSetting
	if !httpapi.DecodeJSON(w, r, 128<<10, &setting) || len(setting.Value) > 64<<10 || !validPersonalSetting(setting) {
		httpapi.Problem(w, 400, "Invalid personal setting.")
		return
	}
	if err := db.SetMetadata(r.Context(), prefix+setting.Key, setting.Value); err != nil {
		logFailure("personal_settings_failed", err, "")
		httpapi.Problem(w, 503, "Personal settings could not be saved.")
		return
	}
	httpapi.JSONResponse(w, map[string]bool{"saved": true})
}
