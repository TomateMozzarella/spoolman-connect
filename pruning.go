package main

import (
	"context"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	positionstate "github.com/tomatemozzarella/spoolman-connect/internal/position"
)

// Fold old unassigned print details into the still-bookable unassigned amount.
// Unknown legacy identifiers and the current print are preserved.
func pruneOpenUsage(a *assignment, now time.Time, retention int) bool {
	if retention < 0 {
		return false
	}
	if retention == 0 {
		retention = 90
	}
	cutoff := now.AddDate(0, 0, -retention).UnixNano()
	changed := false
	for key, entry := range a.Prints {
		started, _, _ := strings.Cut(key, "/")
		at, err := strconv.ParseInt(started, 10, 64)
		if err != nil || at <= 0 || at >= cutoff {
			continue
		}
		if a.Baseline != nil && a.Baseline.Job != nil && a.Baseline.Job.Active && a.Baseline.Job.Started == at {
			continue
		}
		a.Unassigned += entry.MM
		delete(a.Prints, key)
		changed = true
	}
	count := len(a.Checkpoints)
	a.Checkpoints = slices.DeleteFunc(a.Checkpoints, func(c positionstate.Checkpoint) bool {
		return c.At.UnixNano() < cutoff && (a.Baseline == nil || a.Baseline.Job == nil || !a.Baseline.Job.Active)
	})
	return changed || len(a.Checkpoints) != count
}

// Only an explicitly retired printer can have its retained records pruned.
// Unresolved consumption remains stored for review.
func (m *module) pruneRetiredPrinter(ctx context.Context, s *spoolman, device string) {
	if s.database == nil {
		return
	}
	m.writes.Lock()
	defer m.writes.Unlock()
	if m.spool.Load() != s {
		return
	}
	now := time.Now()
	var cutoff *int64
	if s.historyRetention >= 0 {
		days := s.historyRetention
		if days == 0 {
			days = 90
		}
		epoch := now.AddDate(0, 0, -days).Unix()
		cutoff = &epoch
	}
	count, err := s.database.PruneRetired(ctx, endpointID(s.seed()), device, cutoff, statisticsCutoff(now, s.statsRetention))
	if err != nil {
		logFailure("retired_cleanup_failed", err, "device=%q", device)
		return
	}
	if count > 0 {
		log.Printf("Spoolman event=retired_positions_pruned device=%q records=%d", device, count)
	}
}

// Recheck previously observed printer identities periodically in case a
// retirement occurred while the module was not connected to the event stream.
func (m *module) checkRetiredPrinters(ctx context.Context, s *spoolman, devices []deviceapi.Device) {
	if s.database == nil {
		return
	}
	now := time.Now().Unix()
	last := s.retirementSweep.Load()
	if now-last < int64(24*time.Hour/time.Second) || !s.retirementSweep.CompareAndSwap(last, now) {
		return
	}
	known, err := s.database.KnownPrinters(ctx, endpointID(s.seed()))
	if err != nil {
		s.retirementSweep.Store(last)
		logFailure("retired_cleanup_failed", err, "")
		return
	}
	visible := map[string]bool{}
	for _, device := range devices {
		visible[device.ID] = true
	}
	for _, id := range known {
		if visible[id] {
			continue
		}
		probe, cancel := context.WithTimeout(ctx, 2*time.Second)
		device, err := m.fleet.Get(probe, deviceapi.GetParams{ID: id})
		cancel()
		if ctx.Err() != nil {
			s.retirementSweep.Store(last)
			return
		}
		if err == nil && device.ID == id && device.Retired {
			m.pruneRetiredPrinter(ctx, s, id)
		}
	}
}
