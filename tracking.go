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
	"strings"
	"sync"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	positionstate "github.com/tomatemozzarella/spoolman-connect/internal/position"
)

type reading = positionstate.Reading
type printReading = positionstate.PrintReading
type openUsage = positionstate.OpenUsage
type measuredUsage = positionstate.Measured
type assignment = positionstate.Assignment

var errBookingQueued = errors.New("waiting for Spoolman connection")

func printerJob(d deviceapi.Device) *printReading {
	id := string(d.State[connectorapi.JobIDPath])
	if !d.Connected || id == "" || id == "null" || id == `""` {
		return nil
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
	// ATTENTION can cover a running print even when /job/state is missing.
	attention := strings.EqualFold(deviceState, "ATTENTION")
	active := activeJobState(state) || activeJobState(deviceState) ||
		(attention && (state == "" || strings.EqualFold(state, "ATTENTION")))
	print := &printReading{ID: id, Name: name, Active: active}
	if active {
		if deviceState == "" {
			deviceState = state
		}
		print.Paused = attention || strings.EqualFold(deviceState, "PAUSED") || strings.EqualFold(deviceState, "PAUSING")
		print.Replacement = replacementDialog(d)
	}
	return print
}

func jobReading(tool *connectorapi.Tool, print *printReading) *reading {
	r := readingFor(tool)
	if r == nil && print != nil && print.Replacement != "" {
		r = &reading{Missing: true}
	}
	if r != nil && print != nil {
		// Each tool advances its own baseline and local start time.
		job := *print
		r.Job = &job
	}
	return r
}

func switchAssignment(a assignment, nextSpool int, current *reading, assignedAt int64) assignment {
	return positionstate.SwitchAssignment(a, nextSpool, current, assignedAt, time.Now)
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
		print := printerJob(d)
		for _, tool := range positions(d) {
			select {
			case parallel <- struct{}{}:
			case <-ctx.Done():
				return
			}
			var r *reading
			if d.Connected {
				r = jobReading(tool, print)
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
	return positionstate.Advance(a, r, time.Now)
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
	a, exists, err := s.loadPartsExisting(ctx, key, false, false)
	if err != nil || a.Assigned > started {
		return err
	}
	if !exists && r == nil {
		return nil
	}
	needsIdentity := exists && a.DeviceID == "" && s.database != nil
	a.ScopeID, a.DeviceID, a.ToolID = endpointID(s.seed()), device, tool
	pending := a.Pending > 0
	changed := pruneOpenUsage(&a, time.Now(), s.historyRetention)
	next := a
	if r != nil {
		if r.Job != nil && r.Job.Active {
			r.Job.Started = started
		}
		var advanced bool
		next, advanced = advance(a, r)
		changed = changed || advanced
	}
	if !changed && !needsIdentity {
		if pending {
			return s.recoverBooking(ctx, key, a, device, tool)
		}
		return nil
	}
	// Persist intent and the new baseline before sending a non-idempotent debit.
	next.Version++
	err = s.saveContext(ctx, key, next, true)
	if err != nil {
		return err
	}
	if pending {
		return s.recoverBooking(ctx, key, next, device, tool)
	}
	if next.SpoolID != a.SpoolID {
		log.Printf("Spoolman event=tag_changed device=%q tool=%q old_spool=%d unassigned=%q",
			device, tool, a.SpoolID, s.usageLabel(0, next.Unassigned-a.Unassigned))
	} else if r != nil && !s.quietUnassigned && next.SpoolID == 0 && a.Baseline != nil && a.Baseline.Epoch == r.Epoch &&
		a.Baseline.Tag == r.Tag && r.MM > a.Baseline.MM {
		log.Printf("Spoolman event=unassigned_usage device=%q tool=%q usage=%q", device, tool, s.usageLabel(0, r.MM-a.Baseline.MM))
	}
	if next.Pending == 0 {
		return nil
	}
	if err := s.finishBooking(ctx, key, next); err != nil {
		return fmt.Errorf("booking pending spool=%d usage=%q: %w", next.DebitSpool(), s.usageLabel(next.DebitSpool(), next.Pending), err)
	}
	if !s.quietBookings {
		log.Printf("Spoolman event=automatic_booking device=%q tool=%q spool=%d usage=%q", device, tool,
			next.DebitSpool(), s.usageLabel(next.DebitSpool(), next.Pending))
	}
	return nil
}

// The caller holds the write lock and has already persisted the debit intent.
func (s *spoolman) finishBooking(ctx context.Context, key string, a assignment) error {
	target := a.DebitSpool()
	if s.checkBookingHints {
		roll, err := s.debitRoll(ctx, target)
		if err != nil {
			logFailure("booking_reference_unavailable", err, "assignment=%q spool=%d", key, target)
		}
		a.Attempt = &debitAttempt{At: time.Now(), LastUsed: roll.LastUsed}
		if err := s.saveContext(context.WithoutCancel(ctx), key, a, true); err != nil {
			return err
		}
	}
	return s.sendBooking(ctx, key, a)
}

func (s *spoolman) sendBooking(ctx context.Context, key string, a assignment) error {
	target := a.DebitSpool()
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
		if saveErr := s.saveContext(context.WithoutCancel(ctx), key, a, true); saveErr != nil {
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
	// The debit has been sent. Preserve its outcome even if the request was canceled.
	ctx = context.WithoutCancel(ctx)
	if err := s.completeAndSaveBooking(ctx, key, a, "confirmed"); err != nil {
		logFailure("booking_confirmed_save_failed", err, "assignment=%q spool=%d usage=%q job=%q",
			key, target, s.usageLabel(target, a.Pending), a.PendingPrint.Job)
		a.PendingReason = "local_save"
		if saveErr := s.saveContext(context.WithoutCancel(ctx), key, a, true); saveErr != nil {
			return errors.Join(err, fmt.Errorf("save booking reason: %w", saveErr))
		}
		return err
	}
	return nil
}
