package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/routesapi"
)

type filamentProfile struct {
	gramsPerMM float64
	material   string
	color      string
}

type usageTotals struct {
	MM        float64 `json:"mm"`
	Grams     float64 `json:"grams"`
	UnknownMM float64 `json:"unknown_mm,omitempty"`
}

func (t usageTotals) plus(other usageTotals) usageTotals {
	return usageTotals{t.MM + other.MM, t.Grams + other.Grams, t.UnknownMM + other.UnknownMM}
}

func (t usageTotals) nonnegative() bool {
	return t.MM >= 0 && t.Grams >= 0 && t.UnknownMM >= 0
}

type usageDay struct {
	Total     usageTotals            `json:"total"`
	Materials map[string]usageTotals `json:"materials,omitempty"`
	Colors    map[string]usageTotals `json:"colors,omitempty"`
}

func (d usageDay) plus(other usageDay) usageDay {
	d.Total = d.Total.plus(other.Total)
	if len(other.Materials) > 0 && d.Materials == nil {
		d.Materials = make(map[string]usageTotals, len(other.Materials))
	}
	if len(other.Colors) > 0 && d.Colors == nil {
		d.Colors = make(map[string]usageTotals, len(other.Colors))
	}
	for key, value := range other.Materials {
		addCategory(d.Materials, key, value)
	}
	for key, value := range other.Colors {
		addCategory(d.Colors, key, value)
	}
	return d
}

func addCategory(totals map[string]usageTotals, key string, usage usageTotals) {
	totals[key] = totals[key].plus(usage)
}

func statisticsRetention(setting string) int {
	switch setting {
	case "30":
		return 30
	case "90":
		return 90
	case "unlimited":
		return -1
	}
	return 365
}

func statisticsCutoff(now time.Time, retention int) string {
	if retention < 0 {
		return ""
	}
	if retention == 0 {
		retention = 365
	}
	return now.UTC().AddDate(0, 0, 1-retention).Format(time.DateOnly)
}

func (s *spoolman) statisticsKey() string {
	return fmt.Sprintf("statistics-%x.json", sha256.Sum256([]byte(s.base)))
}

func (s *spoolman) loadStatisticsGeneration() error {
	data, err := os.ReadFile(filepath.Join(s.directory, s.statisticsKey()))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var generation int64
	if err := json.Unmarshal(data, &generation); err != nil {
		return err
	}
	s.statsGeneration.Store(generation)
	return nil
}

func (a *assignment) addUsageDay(now time.Time, profile filamentProfile, retention int) {
	today := now.UTC().Format(time.DateOnly)
	days := maps.Clone(a.UsageDays)
	if days == nil {
		days = make(map[string]usageDay)
	}
	cutoff := statisticsCutoff(now, retention)
	for date := range days {
		if date < cutoff {
			delete(days, date)
		}
	}
	day := days[today]
	delta := usageTotals{MM: a.Pending, Grams: profile.gramsPerMM * a.Pending}
	if delta.Grams == 0 {
		delta.UnknownMM = delta.MM
	}
	day.Total = day.Total.plus(delta)
	materials, colors := make(map[string]usageTotals), make(map[string]usageTotals)
	maps.Copy(materials, day.Materials)
	maps.Copy(colors, day.Colors)
	addCategory(materials, strings.TrimSpace(profile.material), delta)
	addCategory(colors, profile.color, delta)
	day.Materials, day.Colors = materials, colors
	days[today] = day
	a.UsageDays = days
}

func (m *module) usageStatistics(w http.ResponseWriter, r *http.Request) {
	principal := routesapi.PrincipalOf(r)
	if principal == "" {
		problem(w, http.StatusForbidden, "Für die Verbrauchsstatistik ist eine Anmeldung erforderlich.")
		return
	}
	result := make(map[string]usageDay)
	s := m.spool.Load()
	if s == nil || s.invalid || s.statsMode != "" {
		jsonResponse(w, result)
		return
	}
	devices, err := m.devices(r.Context(), principal)
	if err != nil {
		logFailure("device_list_failed", err, "source=statistics")
		problem(w, 503, "Drucker konnten nicht geladen werden.")
		return
	}
	cutoff := statisticsCutoff(time.Now(), s.statsRetention)
	generation := s.statsGeneration.Load()
	for _, d := range devices {
		for _, tool := range positions(d) {
			a, err := s.load(assignmentKey(s, d.ID, string(tool.ID)))
			if err != nil {
				problem(w, 503, "Verbrauchsstatistik konnte nicht geladen werden.")
				return
			}
			if a.StatsGeneration != generation {
				continue
			}
			for date, usage := range a.UsageDays {
				if date < cutoff {
					continue
				}
				result[date] = result[date].plus(usage)
			}
		}
	}
	jsonResponse(w, result)
}

func (m *module) resetUsageStatistics(w http.ResponseWriter, r *http.Request) {
	if !m.canEditInventory(r) {
		problem(w, http.StatusForbidden, "Für das Zurücksetzen fehlt die Berechtigung.")
		return
	}
	m.writes.Lock()
	defer m.writes.Unlock()
	s := m.spool.Load()
	if s == nil || s.invalid {
		problem(w, http.StatusConflict, "Spoolman ist nicht konfiguriert.")
		return
	}
	generation := max(time.Now().UnixNano(), s.statsGeneration.Load()+1)
	if err := writeJSON(s.directory, s.statisticsKey(), generation); err != nil {
		logFailure("statistics_failed", err, "stage=reset")
		problem(w, http.StatusServiceUnavailable, "Die Statistik konnte nicht zurückgesetzt werden.")
		return
	}
	s.statsGeneration.Store(generation)
	jsonResponse(w, map[string]bool{"saved": true})
}
