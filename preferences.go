package main

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"time"
)

const preferencesFile = "preferences.json"

type storedPreferences struct {
	Version string   `json:"version"`
	Values  settings `json:"values"`
}

func nextPreferenceVersion(current string) string {
	previous, _ := strconv.ParseInt(current, 10, 64)
	return strconv.FormatInt(max(time.Now().UnixNano(), previous+1), 10)
}

func (m *module) preferences(w http.ResponseWriter, r *http.Request) {
	if !m.canEditInventory(r) {
		problem(w, http.StatusForbidden, "Für die Erweiterungseinstellungen fehlt die Berechtigung.")
		return
	}
	m.writes.Lock()
	defer m.writes.Unlock()
	if m.dataDirectory == "" {
		problem(w, http.StatusServiceUnavailable, "Das Datenverzeichnis ist noch nicht verfügbar.")
		return
	}
	if r.Method == http.MethodGet {
		current := m.configured
		current.URL = ""
		jsonResponse(w, storedPreferences{Version: m.preferenceVersion, Values: current})
		return
	}
	var next storedPreferences
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&next); err != nil || decoder.Decode(new(any)) != io.EOF || !validPreferences(next.Values) {
		problem(w, http.StatusBadRequest, "Ungültige Einstellungen.")
		return
	}
	if next.Version != m.preferenceVersion {
		problem(w, http.StatusPreconditionFailed, "Die Einstellungen wurden in der Zwischenzeit geändert.")
		return
	}
	next.Version = nextPreferenceVersion(m.preferenceVersion)
	cfg := next.Values
	cfg.URL = m.configured.URL
	if cfg.BackupEnabled {
		root, err := openBackupRoot(m.dataDirectory, cfg.BackupFolder)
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
			codedProblem(w, 422, "BACKUP_FOLDER", "Der Backup-Ordner ist nicht verfügbar.")
			return
		}
	}
	active := m.activeData
	if active == "" {
		active = m.dataDirectory
	}
	s, policy, err := runtimeSettings(cfg, filepath.Join(active, "assignments"))
	if err != nil {
		logFailure("preferences_failed", err, "stage=prepare")
		problem(w, http.StatusServiceUnavailable, "Die Einstellungen konnten nicht vorbereitet werden.")
		return
	}
	if err := writeJSON(active, preferencesFile, next); err != nil {
		logFailure("preferences_failed", err, "stage=save")
		problem(w, http.StatusServiceUnavailable, "Die Einstellungen konnten nicht gespeichert werden.")
		return
	}
	m.preferenceVersion = next.Version
	m.publishSettings(cfg, s, policy)
	jsonResponse(w, next)
}

func validPreferences(cfg settings) bool {
	return cfg.URL == "" &&
		validBackupPreferences(cfg) &&
		slices.Contains([]string{"g", "mm"}, cfg.UsageUnit) &&
		slices.Contains([]string{"30", "90", "180", "unlimited"}, cfg.HistoryRetention) &&
		slices.Contains([]string{"30", "90", "365", "unlimited"}, cfg.StatsRetention) &&
		slices.Contains([]string{"visible", "hidden", "paused"}, cfg.StatsMode)
}
