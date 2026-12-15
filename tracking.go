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
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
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

var errBookingQueued = errors.New("waiting for Spoolman connection")

type printReading struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Active  bool   `json:"active"`
	Started int64  `json:"started,omitempty"`
}

type openUsage struct {
	Name string  `json:"name"`
	MM   float64 `json:"mm"`
	Job  string  `json:"job,omitempty"`
}

type assignment struct {
	SchemaVersion   int                  `json:"schema_version,omitempty"`
	ConnectionID    string               `json:"connection_id,omitempty"`
	SpoolID         int                  `json:"spool_id"`
	Baseline        *reading             `json:"baseline,omitempty"`
	Pending         float64              `json:"pending_mm,omitempty"`
	PendingSpool    int                  `json:"pending_spool_id,omitempty"`
	PendingReason   string               `json:"pending_reason,omitempty"`
	PendingPrint    openUsage            `json:"pending_print,omitzero"`
	Attempt         *debitAttempt        `json:"attempt,omitempty"`
	DialFailures    int                  `json:"dial_failures,omitempty"`
	NextAttempt     time.Time            `json:"next_attempt,omitzero"`
	UsageDays       map[string]usageDay  `json:"usage_days,omitempty"`
	StatsGeneration int64                `json:"stats_generation,omitempty"`
	History         []bookedUsage        `json:"history,omitempty"`
	Unassigned      float64              `json:"unassigned_mm,omitempty"`
	Prints          map[string]openUsage `json:"prints,omitempty"`
	LastPrint       int64                `json:"last_print,omitempty"`
	Assigned        int64                `json:"assigned_unix_nano,omitempty"`
	Version         uint64               `json:"version"`
	Revision        uint64               `json:"assignment_version"`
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
	sum := sha256.Sum256([]byte(s.seed() + "\x00" + device + "\x00" + tool))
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

func (m *module) samplePositions(ctx context.Context, s *spoolman, devices []deviceapi.Device, started int64) {
	var workers sync.WaitGroup
	parallel := make(chan struct{}, 4)
	defer workers.Wait()
	for _, d := range devices {
		if d.Retired {
			continue
		}
		for _, tool := range positions(d) {
			select {
			case parallel <- struct{}{}:
			case <-ctx.Done():
				return
			}
			var r *reading
			if d.Connected {
				r = jobReading(d, tool)
			}
			workers.Go(func() {
				defer func() { <-parallel }()
				if err := m.track(ctx, s, d.ID, string(tool.ID), r, started); err != nil && !errors.Is(err, errBookingQueued) {
					logFailure("tracking_failed", err, "device=%q tool=%q assignment=%q", d.ID, tool.ID, assignmentKey(s, d.ID, string(tool.ID)))
				}
			})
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
			if r.Job.Started == 0 {
				r.Job.Started = time.Now().UnixNano()
			}
			a.LastPrint = max(r.Job.Started, a.LastPrint+1)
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
			entry.Job = r.Job.ID + "/" + printKey
			a.Prints[printKey] = entry
		}
		return a, true
	}
	a.Pending = r.MM - previous.MM
	if printKey != "" {
		a.PendingPrint = openUsage{Job: r.Job.ID + "/" + printKey, Name: r.Job.Name}
		if a.PendingPrint.Name == "" {
			a.PendingPrint.Name = previous.Job.Name
		}
	}
	return a, true
}

func samePrint(a, b *printReading) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.ID == b.ID && a.Active == b.Active && a.Name == b.Name
}

func (m *module) track(ctx context.Context, s *spoolman, device, tool string, r *reading, started int64) error {
	key := assignmentKey(s, device, tool)
	unlock := m.lockPosition(key)
	defer unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.spool.Load() != s {
		return nil
	}
	a, err := s.load(key)
	if err != nil || a.Assigned > started {
		return err
	}
	if a.Pending > 0 {
		return s.recoverBooking(ctx, key, a, device, tool)
	}
	if r == nil {
		return nil
	}
	if r.Job != nil && r.Job.Active {
		r.Job.Started = started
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
		log.Printf("Spoolman event=tag_changed device=%q tool=%q old_spool=%d unassigned=%q",
			device, tool, a.SpoolID, s.usageLabel(0, next.Unassigned-a.Unassigned))
	} else if !s.quietUnassigned && next.SpoolID == 0 && a.Baseline != nil && a.Baseline.Epoch == r.Epoch &&
		a.Baseline.Tag == r.Tag && r.MM > a.Baseline.MM {
		log.Printf("Spoolman event=unassigned_usage device=%q tool=%q usage=%q", device, tool, s.usageLabel(0, r.MM-a.Baseline.MM))
	}
	if next.Pending == 0 {
		return nil
	}
	if err := s.finishBooking(ctx, key, next); err != nil {
		return fmt.Errorf("booking pending spool=%d usage=%q: %w", next.debitSpool(), s.usageLabel(next.debitSpool(), next.Pending), err)
	}
	if !s.quietBookings {
		log.Printf("Spoolman event=automatic_booking device=%q tool=%q spool=%d usage=%q", device, tool,
			next.debitSpool(), s.usageLabel(next.debitSpool(), next.Pending))
	}
	return nil
}

// The caller holds the write lock and has already persisted the debit intent.
func (s *spoolman) finishBooking(ctx context.Context, key string, a assignment) error {
	target := a.debitSpool()
	if s.checkBookingHints {
		roll, err := s.debitRoll(ctx, target)
		if err != nil {
			logFailure("booking_reference_unavailable", err, "assignment=%q spool=%d", key, target)
		}
		a.Attempt = &debitAttempt{At: time.Now(), LastUsed: roll.LastUsed}
		if err := s.save(key, a); err != nil {
			return err
		}
	}
	return s.sendBooking(ctx, key, a)
}

func (s *spoolman) sendBooking(ctx context.Context, key string, a assignment) error {
	target := a.debitSpool()
	unlock := s.lockSpool(target)
	defer unlock()
	if err := s.use(ctx, target, a.Pending); err != nil {
		a.PendingReason = "unconfirmed"
		nextAttempt := ""
		var connectionError *net.OpError
		switch {
		case errors.As(err, &connectionError) && connectionError.Op == "dial":
			a.PendingReason = "offline"
			a.DialFailures = min(a.DialFailures+1, 5)
			a.NextAttempt = time.Now().Add(min(10*time.Second<<uint(a.DialFailures-1), 2*time.Minute))
			nextAttempt = a.NextAttempt.Format(time.RFC3339)
		case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
			a.PendingReason = "connection_interrupted"
		case errors.Is(err, context.DeadlineExceeded):
			a.PendingReason = "timeout"
		}
		logFailure("booking_send_failed", err, "assignment=%q spool=%d usage=%q job=%q outcome=%s next_attempt=%q",
			key, target, s.usageLabel(target, a.Pending), a.PendingPrint.Job, a.PendingReason, nextAttempt)
		if saveErr := s.save(key, a); saveErr != nil {
			return errors.Join(err, fmt.Errorf("save booking reason: %w", saveErr))
		}
		if a.PendingReason == "offline" {
			return errBookingQueued
		}
		return err
	}
	if _, cached := s.profiles.Load(target); !cached && s.statsMode != "paused" {
		if _, err := s.bookingRoll(ctx, target); err != nil {
			logFailure("booking_profile_unavailable", err, "spool=%d", target)
		}
	}
	resolved := s.completeBooking(a, "confirmed")
	if err := s.save(key, resolved); err != nil {
		logFailure("booking_confirmed_save_failed", err, "assignment=%q spool=%d usage=%q job=%q",
			key, target, s.usageLabel(target, a.Pending), a.PendingPrint.Job)
		a.PendingReason = "local_save"
		if saveErr := s.save(key, a); saveErr != nil {
			return errors.Join(err, fmt.Errorf("save booking reason: %w", saveErr))
		}
		return err
	}
	return nil
}
