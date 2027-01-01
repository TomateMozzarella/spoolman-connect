// Package position carries the spool and extrusion state for a printer tool.
package position

import (
	"strconv"
	"time"

	"github.com/tomatemozzarella/spoolman-connect/internal/booking"
	"github.com/tomatemozzarella/spoolman-connect/internal/usage"
)

type Reading struct {
	Missing    bool          `json:"missing,omitempty"`
	NoBaseline bool          `json:"no_baseline,omitempty"`
	MM         float64       `json:"mm"`
	Epoch      int64         `json:"epoch"`
	Tag        string        `json:"tag,omitempty"`
	Job        *PrintReading `json:"job,omitempty"`
}

type PrintReading struct {
	Section     int    `json:"section,omitempty"`
	Replacement string `json:"-"`
	Paused      bool   `json:"-"`
	Changing    bool   `json:"changing,omitempty"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	Active      bool   `json:"active"`
	Started     int64  `json:"started,omitempty"`
}

func (p *PrintReading) continues(previous *Reading) bool {
	if previous == nil || previous.Job == nil || !previous.Job.Active || previous.Job.Started <= 0 {
		return false
	}
	return p.ID == previous.Job.ID
}

// BookingKey identifies a run within a printer. Keep the original job key
// across spool changes and use the section number to distinguish intervals.
func (p *PrintReading) BookingKey() string {
	return p.ID + "/" + strconv.FormatInt(p.Started, 10)
}

type OpenUsage struct {
	Section int     `json:"section,omitempty"`
	Name    string  `json:"name"`
	MM      float64 `json:"mm"`
	Job     string  `json:"job,omitempty"`
}

type Assignment struct {
	Measured                  []Measured           `json:"measured,omitempty"`
	Checkpoints               []Checkpoint         `json:"checkpoints,omitempty"`
	ScopeID, DeviceID, ToolID string               `json:"-"`
	SchemaVersion             int                  `json:"schema_version,omitempty"`
	ConnectionID              string               `json:"connection_id,omitempty"`
	SpoolID                   int                  `json:"spool_id"`
	Baseline                  *Reading             `json:"baseline,omitempty"`
	Correction                *booking.Correction  `json:"pending_correction,omitempty"`
	Pending                   float64              `json:"pending_mm,omitempty"`
	PendingSpool              int                  `json:"pending_spool_id,omitempty"`
	PendingReason             string               `json:"pending_reason,omitempty"`
	PendingPrint              OpenUsage            `json:"pending_print,omitzero"`
	Attempt                   *booking.Attempt     `json:"attempt,omitempty"`
	DialFailures              int                  `json:"dial_failures,omitempty"`
	NextAttempt               time.Time            `json:"next_attempt,omitzero"`
	UsageDays                 map[string]usage.Day `json:"usage_days,omitempty"`
	StatsGeneration           int64                `json:"stats_generation,omitempty"`
	History                   []booking.Entry      `json:"history,omitempty"`
	Unassigned                float64              `json:"unassigned_mm,omitempty"`
	Prints                    map[string]OpenUsage `json:"prints,omitempty"`
	LastPrint                 int64                `json:"last_print,omitempty"`
	Assigned                  int64                `json:"assigned_unix_nano,omitempty"`
	Version                   uint64               `json:"version"`
	Revision                  uint64               `json:"assignment_version"`
}

func SwitchAssignment(a Assignment, nextSpool int, current *Reading, assignedAt int64, now func() time.Time) Assignment {
	if current != nil {
		if previous := a.Baseline; previous != nil && previous.Epoch == current.Epoch && previous.Tag == current.Tag {
			current.MM = max(current.MM, previous.MM)
		}
		a, _ = Advance(a, current, now)
		if a.Pending > 0 {
			a.PendingSpool = a.DebitSpool()
		}
		// A reading at the prompt closes the old section. Later extrusion
		// during this pause belongs to the spool selected here.
		if current.Job != nil && current.Job.Changing {
			for i, m := range a.Measured {
				if a.awaitingSelection(m) {
					a.Measured[i].SpoolID = nextSpool
				}
			}
			current.Job.Changing = false
		}
	}
	a.SpoolID, a.Baseline, a.Assigned = nextSpool, current, assignedAt
	a.prepareBooking()
	a.Revision++
	return a
}

func Advance(a Assignment, r *Reading, now func() time.Time) (Assignment, bool) {
	// Outside a print the existing continuous baseline can catch up after
	// review. Inside a print capture each section even if the debit is held.
	if a.Pending > 0 && r.Job == nil && (a.Baseline == nil || a.Baseline.Job == nil) {
		return a, false
	}
	previousSpool := a.DebitSpool()
	next, changed := a.measure(r, now)
	if a.Pending > 0 && next.SpoolID != a.SpoolID {
		next.PendingSpool = previousSpool
	}
	if r.Job != nil && r.Job.Active && r.Job.Replacement != "" {
		if split, created := next.checkpoint(r, now); created {
			next, changed = split, true
		}
	}
	prepared := next.prepareBooking()
	return next, changed || prepared
}

func (a Assignment) measure(r *Reading, now func() time.Time) (Assignment, bool) {
	previous := a.Baseline
	var printKey string
	if r.Job != nil {
		if r.Job.continues(previous) {
			r.Job.Started = previous.Job.Started
			r.Job.Section = previous.Job.Section
			r.Job.Changing = previous.Job.Changing && r.Job.Paused
			printKey = r.Job.openKey()
		} else if r.Job.Active {
			if r.Job.Started == 0 {
				r.Job.Started = now().UnixNano()
			}
			a.LastPrint = max(r.Job.Started, a.LastPrint+1)
			r.Job.Started = a.LastPrint
			r.Job.Section = 1
		}
	}
	if r.Missing {
		r.NoBaseline = previous == nil || previous.NoBaseline
		if previous != nil {
			r.MM, r.Epoch, r.Tag = previous.MM, previous.Epoch, previous.Tag
		}
		return a, false
	}
	if previous == nil || previous.NoBaseline {
		a.Baseline = r
		return a, true
	}
	if previous.Missing || previous.Epoch != r.Epoch || previous.Tag != r.Tag {
		// Keep a measurable interval across a missing checkpoint or tag
		// change for review. Never subtract across counter resets.
		if previous.Epoch == r.Epoch {
			a.Unassigned += max(0, r.MM-previous.MM)
			if previous.Tag == r.Tag {
				r.MM = max(r.MM, previous.MM)
			}
		}
		if previous.Tag != r.Tag {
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
	m := Measured{Key: printKey, SpoolID: a.SpoolID, OpenUsage: OpenUsage{MM: r.MM - previous.MM}}
	if printKey != "" {
		m.Job, m.Name, m.Section = r.Job.BookingKey(), r.Job.Name, r.Job.Section
		if m.Name == "" {
			m.Name = previous.Job.Name
		}
	}
	if m.SpoolID == 0 && !a.awaitingSelection(m) {
		a.leaveOpen(m)
	} else {
		a.collect(m)
	}
	return a, true
}

func samePrint(a, b *PrintReading) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.ID == b.ID && a.Active == b.Active && a.Changing == b.Changing && a.Name == b.Name
}

func (a Assignment) DebitSpool() int {
	if a.PendingSpool > 0 {
		return a.PendingSpool
	}
	return a.SpoolID
}

func (a Assignment) RecordBooking(state string, grams float64, at time.Time, shares ...booking.Share) Assignment {
	entry := booking.Entry{
		Job: a.PendingPrint.Job, Name: a.PendingPrint.Name, Section: a.PendingPrint.Section, SpoolID: a.DebitSpool(),
		MM: a.Pending, Grams: grams, At: at, State: state, Retried: a.Attempt != nil && a.Attempt.Retried,
	}
	if len(shares) > 0 {
		entry.Details = &booking.Details{Shares: shares}
	}
	if entry.Retried {
		entry.Reason = a.Attempt.Reason
	}
	a.History = booking.Merge(a.History, entry)
	return a.ClearPending()
}

func (a Assignment) ClearPending() Assignment {
	a.Correction = nil
	a.Pending, a.PendingSpool, a.PendingReason = 0, 0, ""
	a.PendingPrint, a.Attempt = OpenUsage{}, nil
	a.DialFailures, a.NextAttempt = 0, time.Time{}
	a.Version++
	return a
}
