// Package spoolmanapi implements the HTTP boundary to Spoolman.
package spoolmanapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Spool struct {
	ID         int        `json:"id"`
	Registered time.Time  `json:"registered,omitzero"`
	Archived   bool       `json:"archived"`
	Remaining  *float64   `json:"remaining_weight"`
	Initial    *float64   `json:"initial_weight"`
	Location   string     `json:"location"`
	Comment    string     `json:"comment"`
	FirstUsed  *time.Time `json:"first_used,omitempty"`
	LastUsed   *time.Time `json:"last_used,omitempty"`
	Filament   struct {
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

type HTTPError struct {
	Status int
}

func (e HTTPError) Error() string {
	return fmt.Sprintf("Spoolman returned HTTP %d", e.Status)
}

type DecodeError struct{ Err error }

func (e DecodeError) Error() string { return e.Err.Error() }
func (e DecodeError) Unwrap() error { return e.Err }

func Request(ctx context.Context, client *http.Client, base, method, path string, body io.Reader, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, base+"/api/v1/spool"+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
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
		return HTTPError{Status: resp.StatusCode}
	}
	if out != nil {
		if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out); err != nil {
			return DecodeError{err}
		}
	}
	return nil
}

// Use sends a single consumption increment and returns any confirmed spool details.
func Use(ctx context.Context, client *http.Client, base string, id int, mm float64) (Spool, error) {
	// Wrapping the reader prevents net/http from creating a replayable request body.
	body := struct{ io.Reader }{strings.NewReader(fmt.Sprintf(`{"use_length":%g}`, mm))}
	var spool Spool
	err := Request(ctx, client, base, http.MethodPut, fmt.Sprintf("/%d/use", id), body, &spool)
	// A successful HTTP status confirms the debit even if its spool body is absent or unreadable.
	if _, ok := errors.AsType[DecodeError](err); ok {
		return Spool{}, nil
	}
	return spool, err
}
