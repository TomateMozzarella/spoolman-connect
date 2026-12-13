package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type spoolman struct {
	base              string
	directory         string
	client            *http.Client
	invalid           bool
	checkBookingHints bool
	historyRetention  int
	statsRetention    int
	statsMode         string
	statsGeneration   atomic.Int64
	usageUnit         string
	quietBookings     bool
	quietUnassigned   bool
	profiles          sync.Map
	inventoryOK       atomic.Bool
}

type spool struct {
	ID        int        `json:"id"`
	Archived  bool       `json:"archived"`
	Remaining *float64   `json:"remaining_weight"`
	Initial   *float64   `json:"initial_weight"`
	Location  string     `json:"location"`
	Comment   string     `json:"comment"`
	FirstUsed *time.Time `json:"first_used,omitempty"`
	LastUsed  *time.Time `json:"last_used,omitempty"`
	Filament  struct {
		ID       int      `json:"id"`
		Name     string   `json:"name"`
		Material string   `json:"material"`
		Color    string   `json:"color_hex"`
		Diameter *float64 `json:"diameter"`
		Density  *float64 `json:"density"`
		Nozzle   *int     `json:"settings_extruder_temp"`
		Bed      *int     `json:"settings_bed_temp"`
		Article  string   `json:"article_number"`
		Vendor   *struct {
			Name string `json:"name"`
		} `json:"vendor"`
	} `json:"filament"`
}

type spoolmanHTTPError struct {
	status int
}

func (e spoolmanHTTPError) Error() string {
	return fmt.Sprintf("Spoolman antwortet mit HTTP %d", e.status)
}

type spoolmanDecodeError struct{ error }

func (e spoolmanDecodeError) Unwrap() error { return e.error }

func (s *spoolman) request(ctx context.Context, method, path string, body io.Reader, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, s.base+"/api/v1/spool"+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.client.Do(req)
	if err != nil {
		if requestErr, ok := err.(*url.Error); ok {
			// A reverse proxy may put sensitive routing information in the base path.
			return fmt.Errorf("Spoolman %s: %w", method, requestErr.Err)
		}
		return err
	}
	defer resp.Body.Close()
	defer func() { _, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10)) }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return spoolmanHTTPError{status: resp.StatusCode}
	}
	if out != nil {
		err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out)
		if optional, ok := out.(*debitSpoolResponse); ok {
			if err != nil {
				*optional = debitSpoolResponse{}
			}
		} else if err != nil {
			return spoolmanDecodeError{err}
		}
	}
	return nil
}

func (s *spoolman) use(ctx context.Context, id int, mm float64) error {
	// Spoolman's PUT increments consumption. Disable automatic HTTP replays.
	reqBody := struct{ io.Reader }{strings.NewReader(fmt.Sprintf(`{"use_length":%g}`, mm))}
	var result debitSpoolResponse
	err := s.request(ctx, http.MethodPut, fmt.Sprintf("/%d/use", id), reqBody, &result)
	if err == nil && result.ID == id && (result.Filament.ID > 0 || result.Filament.Diameter != nil || result.Filament.Density != nil) {
		s.rememberMass(spool(result))
	}
	return err
}

// A successful HTTP status confirms the debit, even if its spool body is absent.
type debitSpoolResponse spool

func (s *spoolman) rememberMass(roll spool) {
	d, density := roll.Filament.Diameter, roll.Filament.Density
	profile := filamentProfile{material: roll.Filament.Material, color: roll.Filament.Color}
	if d != nil && density != nil && *d > 0 && *density > 0 {
		factor := math.Pi * (*d / 2) * (*d / 2) * *density / 1000
		if factor > 0 && !math.IsInf(factor, 0) {
			profile.gramsPerMM = factor
		}
	}
	s.profiles.Store(roll.ID, profile)
}

func (s *spoolman) usageProfile(id int) filamentProfile {
	profile, ok := s.profiles.Load(id)
	if !ok {
		return filamentProfile{}
	}
	return profile.(filamentProfile)
}

func (s *spoolman) grams(id int, mm float64) float64 {
	return s.usageProfile(id).gramsPerMM * mm
}

func (s *spoolman) usageLabel(id int, mm float64) string {
	if s.usageUnit != "mm" {
		if grams := s.grams(id, mm); grams > 0 {
			if grams < 0.01 {
				return "< 0.01 g"
			}
			return fmt.Sprintf("%.2f g", grams)
		}
	}
	return fmt.Sprintf("%.2f mm", mm)
}
