package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log"
	"math"
	"slices"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
)

type reading struct {
	MM    float64 `json:"mm"`
	Epoch int64   `json:"epoch"`
	Tag   string  `json:"tag,omitempty"`
}

type assignment struct {
	SpoolID  int      `json:"spool_id"`
	Baseline *reading `json:"baseline,omitempty"`
	Pending  float64  `json:"pending_mm,omitempty"`
	Assigned int64    `json:"assigned_unix_nano,omitempty"`
	Version  uint64   `json:"version"`
}

func readingFor(tool *connectorapi.Tool) *reading {
	if tool.OdometerE == nil || tool.OdometerID == nil ||
		math.IsNaN(*tool.OdometerE) || math.IsInf(*tool.OdometerE, 0) || *tool.OdometerE < 0 {
		return nil
	}
	r := &reading{MM: *tool.OdometerE, Epoch: *tool.OdometerID}
	if tool.Reported != nil {
		r.Tag = tool.Reported.InstanceUUID
	}
	return r
}

func assignmentKey(s *spoolman, device, tool string) string {
	sum := sha256.Sum256([]byte(s.base + "\x00" + device + "\x00" + tool))
	return fmt.Sprintf("%x.json", sum)
}

func (m *module) devices(ctx context.Context, principal string) ([]deviceapi.Device, error) {
	var devices []deviceapi.Device
	for {
		page, err := m.fleet.List(ctx, deviceapi.ListParams{Principal: principal, Limit: 100, Offset: len(devices)})
		if err != nil {
			return nil, err
		}
		devices = append(devices, page.Items...)
		if len(page.Items) == 0 || len(devices) >= page.Total {
			return devices, nil
		}
	}
}

func positions(d deviceapi.Device) []*connectorapi.Tool {
	tree := connectorapi.ReadTools(d.State)
	var tools []*connectorapi.Tool
	for id, tool := range tree.Tools {
		if tree.Live(id) && !tool.HasFeeder() {
			tools = append(tools, tool)
		}
	}
	slices.SortFunc(tools, func(a, b *connectorapi.Tool) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	return tools
}

func (m *module) follow(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if s := m.spool.Load(); s != nil && !s.invalid {
				m.sample(ctx, s)
			}
		}
	}
}

func (m *module) sample(ctx context.Context, s *spoolman) {
	started := time.Now().UnixNano()
	devices, err := m.devices(ctx, "")
	if err != nil {
		log.Print(err)
		return
	}
	for _, d := range devices {
		if !d.Connected {
			continue
		}
		for _, tool := range positions(d) {
			if r := readingFor(tool); r != nil {
				if err := m.track(ctx, s, assignmentKey(s, d.ID, string(tool.ID)), r, started); err != nil {
					log.Printf("Drucker %s, Position %s: %v", d.ID, tool.ID, err)
				}
			}
		}
	}
}

func advance(a assignment, r *reading) (assignment, bool) {
	if a.SpoolID == 0 || a.Pending > 0 {
		return a, false
	}
	previous := a.Baseline
	if previous == nil || previous.Epoch != r.Epoch || previous.Tag != r.Tag {
		// A different identified spool needs an explicit assignment.
		if previous != nil && previous.Tag != r.Tag {
			a.SpoolID = 0
		}
		a.Baseline = r
		return a, true
	}
	if r.MM <= previous.MM {
		return a, false
	}
	a.Baseline = r
	a.Pending = r.MM - previous.MM
	return a, true
}

func (m *module) track(ctx context.Context, s *spoolman, key string, r *reading, started int64) error {
	m.writes.Lock()
	defer m.writes.Unlock()
	a, err := s.load(key)
	if err != nil || a.Assigned > started {
		return err
	}
	next, changed := advance(a, r)
	if !changed {
		return nil
	}
	// Persist intent and the new baseline before sending a non-idempotent debit.
	next.Version++
	err = s.save(key, next)
	if err != nil || next.Pending == 0 {
		return err
	}
	if err := s.use(ctx, next.SpoolID, next.Pending); err != nil {
		return fmt.Errorf("Buchung über %.2f mm bleibt zur Prüfung offen: %w", next.Pending, err)
	}
	next.Pending = 0
	next.Version++
	if err := s.save(key, next); err != nil {
		return err
	}
	log.Printf("Spoolman: booked %.2f mm to spool #%d", next.Baseline.MM-a.Baseline.MM, next.SpoolID)
	return nil
}

