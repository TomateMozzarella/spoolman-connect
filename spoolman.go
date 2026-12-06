package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
)

type spoolman struct {
	base        string
	directory   string
	client      *http.Client
	invalid     bool
	inventoryOK atomic.Bool
}

type spool struct {
	ID        int      `json:"id"`
	Archived  bool     `json:"archived"`
	Remaining *float64 `json:"remaining_weight"`
	Initial   *float64 `json:"initial_weight"`
	Location  string   `json:"location"`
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
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Spoolman antwortet mit HTTP %d", resp.StatusCode)
	}
	if out != nil {
		return json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out)
	}
	return nil
}

func (s *spoolman) use(ctx context.Context, id int, mm float64) error {
	// Spoolman's PUT increments consumption. Disable automatic HTTP replays.
	reqBody := struct{ io.Reader }{strings.NewReader(fmt.Sprintf(`{"use_length":%g}`, mm))}
	return s.request(ctx, http.MethodPut, fmt.Sprintf("/%d/use", id), reqBody, nil)
}
