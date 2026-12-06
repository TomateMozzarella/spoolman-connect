package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
)

type reading struct {
	MM    float64       `json:"mm"`
	Epoch int64         `json:"epoch"`
	Tag   string        `json:"tag,omitempty"`
	Job   *printReading `json:"job,omitempty"`
}

type printReading struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Active  bool   `json:"active"`
	Started int64  `json:"started,omitempty"`
}

type openUsage struct {
	Name string  `json:"name"`
	MM   float64 `json:"mm"`
}

type assignment struct {
	SpoolID       int                  `json:"spool_id"`
	Baseline      *reading             `json:"baseline,omitempty"`
	Pending       float64              `json:"pending_mm,omitempty"`
	PendingSpool  int                  `json:"pending_spool_id,omitempty"`
	PendingReason string               `json:"pending_reason,omitempty"`
	Unassigned    float64              `json:"unassigned_mm,omitempty"`
	Prints        map[string]openUsage `json:"prints,omitempty"`
	LastPrint     int64                `json:"last_print,omitempty"`
	Assigned      int64                `json:"assigned_unix_nano,omitempty"`
	Version       uint64               `json:"version"`
	Revision      uint64               `json:"assignment_version"`
}

func jobReading(d deviceapi.Device, tool *connectorapi.Tool) *reading {
	r := readingFor(tool)
	id := string(d.State[connectorapi.JobIDPath])
	if r == nil || id == "" || id == "null" || id == `""` {
		return r
	}
	var state string
	_ = json.Unmarshal(d.State[connectorapi.JobStatePath], &state)
	var name string
	_ = json.Unmarshal(d.State[connectorapi.JobDisplayPath], &name)
	if name == "" {
		_ = json.Unmarshal(d.State[connectorapi.JobPathPath], &name)
		name = name[strings.LastIndexByte(name, '/')+1:]
	}
	var deviceState string
	_ = json.Unmarshal(d.State["/state"], &deviceState)
	r.Job = &printReading{ID: id, Name: name, Active: activeJobState(state) || activeJobState(deviceState)}
	return r
}

func switchAssignment(a assignment, nextSpool int, current *reading, assignedAt int64) assignment {
	if current != nil {
		oldSpool := a.SpoolID
		if previous := a.Baseline; previous != nil && previous.Epoch == current.Epoch && previous.Tag == current.Tag {
			current.MM = max(current.MM, previous.MM)
		}
		a, _ = advance(a, current)
		if a.Pending > 0 {
			a.PendingSpool = oldSpool
		}
	}
	a.SpoolID, a.Baseline, a.Assigned = nextSpool, current, assignedAt
	a.Revision++
	return a
}

func activeJobState(state string) bool {
	switch strings.ToUpper(state) {
	case "PRINTING", "PAUSED", "PAUSING", "RESUMING":
		return true
	}
	return false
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
			if r := jobReading(d, tool); r != nil {
				if err := m.track(ctx, s, d.ID, string(tool.ID), r, started); err != nil {
					log.Printf("Spoolman event=tracking_failed device=%q tool=%q error=%q", d.ID, tool.ID, err)
				}
			}
		}
	}
}

func advance(a assignment, r *reading) (assignment, bool) {
	if a.Pending > 0 {
		return a, false
	}
	previous := a.Baseline
	var printKey string
	if r.Job != nil {
		if previous != nil && previous.Job != nil && previous.Job.Active && previous.Job.Started > 0 &&
			previous.Job.ID == r.Job.ID {
			r.Job.Started = previous.Job.Started
			printKey = strconv.FormatInt(r.Job.Started, 10)
		} else if r.Job.Active {
			a.LastPrint = max(time.Now().UnixNano(), a.LastPrint+1)
			r.Job.Started = a.LastPrint
		}
	}
	if previous == nil || previous.Epoch != r.Epoch || previous.Tag != r.Tag {
		// A different identified spool needs an explicit assignment.
		if previous != nil && previous.Tag != r.Tag {
			if previous.Epoch == r.Epoch {
				a.Unassigned += max(0, r.MM-previous.MM)
			}
			if a.SpoolID > 0 {
				a.Revision++
			}
			a.SpoolID = 0
		}
		a.Baseline = r
		return a, true
	}
	if r.MM <= previous.MM {
		if !samePrint(previous.Job, r.Job) {
			// Record a job boundary without moving the extrusion baseline backwards.
			r.MM = previous.MM
			a.Baseline = r
			return a, true
		}
		return a, false
	}
	a.Baseline = r
	if a.SpoolID == 0 {
		if printKey == "" || printKey == "0" {
			a.Unassigned += r.MM - previous.MM
		} else {
			if a.Prints == nil {
				a.Prints = make(map[string]openUsage)
			}
			entry := a.Prints[printKey]
			entry.Name = r.Job.Name
			if entry.Name == "" {
				entry.Name = previous.Job.Name
			}
			entry.MM += r.MM - previous.MM
			a.Prints[printKey] = entry
		}
		return a, true
	}
	a.Pending = r.MM - previous.MM
	return a, true
}

func samePrint(a, b *printReading) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.ID == b.ID && a.Active == b.Active && a.Name == b.Name
}

func (m *module) track(ctx context.Context, s *spoolman, device, tool string, r *reading, started int64) error {
	m.writes.Lock()
	defer m.writes.Unlock()
	if m.spool.Load() != s {
		return nil
	}
	key := assignmentKey(s, device, tool)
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
	if err != nil {
		return err
	}
	if next.SpoolID != a.SpoolID {
		log.Printf("Spoolman event=tag_changed device=%q tool=%q old_spool=%d unassigned_mm=%.2f",
			device, tool, a.SpoolID, next.Unassigned-a.Unassigned)
	} else if next.SpoolID == 0 && a.Baseline != nil && a.Baseline.Epoch == r.Epoch &&
		a.Baseline.Tag == r.Tag && r.MM > a.Baseline.MM {
		log.Printf("Spoolman event=unassigned_usage device=%q tool=%q mm=%.2f", device, tool, r.MM-a.Baseline.MM)
	}
	if next.Pending == 0 {
		return nil
	}
	if err := s.finishBooking(ctx, key, next); err != nil {
		return fmt.Errorf("booking pending spool=%d mm=%.2f: %w", next.SpoolID, next.Pending, err)
	}
	log.Printf("Spoolman event=automatic_booking device=%q tool=%q spool=%d mm=%.2f", device, tool, next.SpoolID, next.Pending)
	return nil
}

// The caller holds the write lock and has already persisted the debit intent.
func (s *spoolman) finishBooking(ctx context.Context, key string, a assignment) error {
	target := a.PendingSpool
	if target == 0 {
		target = a.SpoolID
	}
	if err := s.use(ctx, target, a.Pending); err != nil {
		a.PendingReason = "unconfirmed"
		switch {
		case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
			a.PendingReason = "connection_interrupted"
		case errors.Is(err, context.DeadlineExceeded):
			a.PendingReason = "timeout"
		}
		if saveErr := s.save(key, a); saveErr != nil {
			return errors.Join(err, fmt.Errorf("save booking reason: %w", saveErr))
		}
		return err
	}
	resolved := a
	resolved.Pending, resolved.PendingSpool, resolved.PendingReason = 0, 0, ""
	resolved.Version++
	if err := s.save(key, resolved); err != nil {
		a.PendingReason = "local_save"
		if saveErr := s.save(key, a); saveErr != nil {
			return errors.Join(err, fmt.Errorf("save booking reason: %w", saveErr))
		}
		return err
	}
	return nil
}
