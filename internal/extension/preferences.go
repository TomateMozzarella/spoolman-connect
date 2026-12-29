package extension

import (
	"github.com/tomatemozzarella/spoolman-connect/internal/httpapi"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"time"
)

const preferencesFile = "preferences.json"

type storedPreferences struct {
	SchemaVersion int      `json:"schema_version,omitempty"`
	Version       string   `json:"version"`
	Values        settings `json:"values"`
}

func nextPreferenceVersion(current string) string {
	previous, _ := strconv.ParseInt(current, 10, 64)
	return strconv.FormatInt(max(time.Now().UnixNano(), previous+1), 10)
}

func (m *module) preferences(w http.ResponseWriter, r *http.Request) {
	if !m.canEditInventory(r) {
		httpapi.Problem(w, http.StatusForbidden, "Permission to configure the extension is required.")
		return
	}
	if r.Method == http.MethodGet {
		m.writes.RLock()
		current, version, directory := m.configured, m.preferenceVersion, m.dataDirectory
		m.writes.RUnlock()
		if directory == "" {
			httpapi.Problem(w, http.StatusServiceUnavailable, "The data directory is not available yet.")
			return
		}
		current.URL = ""
		httpapi.JSONResponse(w, storedPreferences{Version: version, Values: current})
		return
	}
	var next storedPreferences
	if !httpapi.DecodeJSON(w, r, 4096, &next) || !validPreferences(next.Values) ||
		(next.SchemaVersion != 0 && next.SchemaVersion != dataSchemaVersion) {
		httpapi.Problem(w, http.StatusBadRequest, "Invalid settings.")
		return
	}
	m.writes.Lock()
	defer m.writes.Unlock()
	if m.dataDirectory == "" {
		httpapi.Problem(w, http.StatusServiceUnavailable, "The data directory is not available yet.")
		return
	}
	if next.Version != m.preferenceVersion {
		httpapi.Problem(w, http.StatusPreconditionFailed, "The settings were changed. Reload them before saving.")
		return
	}
	next.Version = nextPreferenceVersion(m.preferenceVersion)
	next.SchemaVersion = dataSchemaVersion
	cfg := next.Values
	cfg.URL = m.configured.URL
	if cfg.BackupEnabled {
		root, err := openBackupRoot(m.dataDirectory)
		if err == nil {
			probe, name, createErr := createTempAt(root, ".write-check-")
			err = createErr
			if createErr == nil {
				err = probe.Close()
				if removeErr := root.Remove(name); err == nil {
					err = removeErr
				}
			}
			_ = root.Close()
		}
		if err != nil {
			logFailure("backup_failed", err, "stage=folder")
			httpapi.CodedProblem(w, 422, "BACKUP_FOLDER", "The backup folder is unavailable.")
			return
		}
	}
	active := m.activeData
	if active == "" {
		active = m.dataDirectory
	}
	s, policy, err := runtimeSettings(cfg, filepath.Join(active, "assignments"))
	if previous := m.spool.Load(); err == nil && previous != nil && s != nil && !s.invalid {
		s.keySeed, s.connectionID = previous.keySeed, previous.connectionID
		s.database = m.database
		err = s.loadStatisticsGenerationContext(r.Context())
	}
	if err != nil {
		logFailure("preferences_failed", err, "stage=prepare")
		httpapi.Problem(w, http.StatusServiceUnavailable, "The settings could not be prepared.")
		return
	}
	if err := updateMetadataContext(r.Context(), m.database, active, preferencesFile, next); err != nil {
		logFailure("preferences_failed", err, "stage=save")
		httpapi.Problem(w, http.StatusServiceUnavailable, "The settings could not be saved.")
		return
	}
	m.preferenceVersion = next.Version
	m.publishSettings(cfg, s, policy)
	httpapi.JSONResponse(w, next)
}

func validPreferences(cfg settings) bool {
	return cfg.URL == "" &&
		validBackupPreferences(cfg) &&
		slices.Contains([]string{"g", "mm"}, cfg.UsageUnit) &&
		slices.Contains([]string{"30", "90", "180", "unlimited"}, cfg.HistoryRetention) &&
		slices.Contains([]string{"30", "90", "365", "unlimited"}, cfg.StatsRetention) &&
		slices.Contains([]string{"visible", "hidden", "paused"}, cfg.StatsMode)
}
