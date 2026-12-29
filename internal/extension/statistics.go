package extension

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/tomatemozzarella/spoolman-connect/internal/httpapi"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/tomatemozzarella/spoolman-connect/internal/usage"
)

type filamentProfile struct {
	gramsPerMM float64
	material   string
	color      string
}

type usageTotals = usage.Totals
type usageDay = usage.Day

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
	return fmt.Sprintf("statistics-%x.json", sha256.Sum256([]byte(s.seed())))
}

func (s *spoolman) loadStatisticsGeneration() error {
	return s.loadStatisticsGenerationContext(context.Background())
}
func (s *spoolman) loadStatisticsGenerationContext(ctx context.Context) error {
	data, err := readMetadataContext(ctx, s.database, s.directory, s.statisticsKey())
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

func addUsageDay(a *assignment, now time.Time, profile filamentProfile, retention int) {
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
	day.Total = day.Total.Add(delta)
	materials, colors := make(map[string]usageTotals), make(map[string]usageTotals)
	maps.Copy(materials, day.Materials)
	maps.Copy(colors, day.Colors)
	usage.AddCategory(materials, strings.TrimSpace(profile.material), delta)
	usage.AddCategory(colors, profile.color, delta)
	day.Materials, day.Colors = materials, colors
	days[today] = day
	a.UsageDays = days
}

type printerUsage struct {
	ID   string              `json:"id"`
	Name string              `json:"name"`
	Days map[string]usageDay `json:"days"`
}

func (m *module) usageStatistics(w http.ResponseWriter, r *http.Request) {
	m.writeUsageStatistics(w, r, false)
}

func (m *module) printerUsageStatistics(w http.ResponseWriter, r *http.Request) {
	m.writeUsageStatistics(w, r, true)
}

func (m *module) writeUsageStatistics(w http.ResponseWriter, r *http.Request, grouped bool) {
	principal := routesapi.PrincipalOf(r)
	if principal == "" {
		httpapi.Problem(w, http.StatusForbidden, "Sign-in is required to view usage statistics.")
		return
	}
	offset, paged, ok := httpapi.ReadPageOffset(w, r)
	if !ok {
		return
	}
	result := make(map[string]usageDay)
	printers := []printerUsage{}
	respond := func() {
		var legacy any = result
		if grouped {
			legacy = struct {
				Total    map[string]usageDay `json:"total"`
				Printers []printerUsage      `json:"printers"`
			}{result, printers}
		}
		httpapi.WriteReadPage(w, r, legacy, offset, paged, func(yield func(usagePageItem) bool) {
			if !eachUsagePageItem(printerUsage{Days: result}, yield) {
				return
			}
			slices.SortFunc(printers, func(a, b printerUsage) int { return cmp.Compare(a.ID, b.ID) })
			for _, printer := range printers {
				if !eachUsagePageItem(printer, yield) {
					return
				}
			}
		})
	}
	s := m.spool.Load()
	if s == nil || s.invalid || s.statsMode != "" {
		respond()
		return
	}
	devices, err := m.devices(r.Context(), principal)
	if err != nil {
		logFailure("device_list_failed", err, "source=statistics")
		httpapi.Problem(w, 503, "The printers could not be loaded.")
		return
	}
	cutoff := statisticsCutoff(time.Now(), s.statsRetention)
	generation := s.statsGeneration.Load()
	if s.database != nil {
		groups := make(map[string]string)
		for _, d := range devices {
			group := ""
			if grouped {
				group = d.ID
				printers = append(printers, printerUsage{d.ID, d.Name, make(map[string]usageDay)})
			}
			for _, tool := range positions(d) {
				groups[assignmentKey(s, d.ID, string(tool.ID))] = group
			}
		}
		series, err := s.database.UsageByGroup(r.Context(), groups, generation, cutoff)
		if err != nil {
			httpapi.Problem(w, 503, "Usage statistics could not be loaded.")
			return
		}
		for i := range printers {
			if days := series[printers[i].ID]; days != nil {
				printers[i].Days = days
			}
		}
		for _, days := range series {
			for date, day := range days {
				result[date] = result[date].Add(day)
			}
		}
		respond()
		return
	}
	for _, d := range devices {
		var days map[string]usageDay
		if grouped {
			days = make(map[string]usageDay)
			printers = append(printers, printerUsage{d.ID, d.Name, days})
		}
		for _, tool := range positions(d) {
			a, err := s.loadParts(r.Context(), assignmentKey(s, d.ID, string(tool.ID)), false, true)
			if err != nil {
				httpapi.Problem(w, 503, "Usage statistics could not be loaded.")
				return
			}
			if a.StatsGeneration != generation {
				continue
			}
			for date, usage := range a.UsageDays {
				if date < cutoff {
					continue
				}
				result[date] = result[date].Add(usage)
				if grouped {
					days[date] = days[date].Add(usage)
				}
			}
		}
	}
	respond()
}

type usagePageItem struct {
	ID    string    `json:"id,omitempty"`
	Name  string    `json:"name,omitempty"`
	Date  string    `json:"date,omitempty"`
	Usage *usageDay `json:"usage,omitempty"`
}

// Split a day when it has many distinct materials or colors. Each part carries
// the same day total, so the client merges category maps without double counting.
func eachUsagePageItem(series printerUsage, yield func(usagePageItem) bool) bool {
	item := usagePageItem{ID: series.ID, Name: series.Name}
	if len(series.Days) == 0 && series.ID != "" {
		return yield(item)
	}
	for _, date := range slices.Sorted(maps.Keys(series.Days)) {
		day := series.Days[date]
		item.Date = date
		item.Usage = &day
		if len(day.Materials)+len(day.Colors) <= 64 {
			if !yield(item) {
				return false
			}
			continue
		}
		for _, categories := range []struct {
			items   map[string]usageTotals
			isColor bool
		}{{day.Materials, false}, {day.Colors, true}} {
			for keys := range slices.Chunk(slices.Sorted(maps.Keys(categories.items)), 64) {
				part := usageDay{Total: day.Total}
				values := make(map[string]usageTotals, len(keys))
				for _, key := range keys {
					values[key] = categories.items[key]
				}
				if categories.isColor {
					part.Colors = values
				} else {
					part.Materials = values
				}
				item.Usage = &part
				if !yield(item) {
					return false
				}
			}
		}
	}
	return true
}

func (m *module) resetUsageStatistics(w http.ResponseWriter, r *http.Request) {
	if !m.canEditInventory(r) {
		httpapi.Problem(w, http.StatusForbidden, "Permission to reset usage statistics is required.")
		return
	}
	m.writes.Lock()
	defer m.writes.Unlock()
	s := m.spool.Load()
	if s == nil || s.invalid {
		httpapi.Problem(w, http.StatusConflict, "Spoolman is not configured.")
		return
	}
	generation := max(time.Now().UnixNano(), s.statsGeneration.Load()+1)
	if err := updateMetadataContext(r.Context(), s.database, s.directory, s.statisticsKey(), generation); err != nil {
		logFailure("statistics_failed", err, "stage=reset")
		httpapi.Problem(w, http.StatusServiceUnavailable, "Usage statistics could not be reset.")
		return
	}
	s.statsGeneration.Store(generation)
	httpapi.JSONResponse(w, map[string]bool{"saved": true})
}
