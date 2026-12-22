// Package position carries the spool and extrusion state for a printer tool.
package position

import (
	"strconv"
	"time"

	"github.com/tomatemozzarella/spoolman-connect/internal/booking"
	"github.com/tomatemozzarella/spoolman-connect/internal/usage"
)

type Reading struct {
	MM    float64       `json:"mm"`
	Epoch int64         `json:"epoch"`
	Tag   string        `json:"tag,omitempty"`
	Job   *PrintReading `json:"job,omitempty"`
}

type PrintReading struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Active  bool   `json:"active"`
	Started int64  `json:"started,omitempty"`
}

type OpenUsage struct {
	Name string  `json:"name"`
	MM   float64 `json:"mm"`
	Job  string  `json:"job,omitempty"`
}

type Assignment struct {
	ScopeID, DeviceID, ToolID string               `json:"-"`
	SchemaVersion             int                  `json:"schema_version,omitempty"`
	ConnectionID              string               `json:"connection_id,omitempty"`
	SpoolID                   int                  `json:"spool_id"`
	Baseline                  *Reading             `json:"baseline,omitempty"`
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
		oldSpool := a.SpoolID
		if previous := a.Baseline; previous != nil && previous.Epoch == current.Epoch && previous.Tag == current.Tag {
			current.MM = max(current.MM, previous.MM)
		}
		a, _ = Advance(a, current, now)
		if a.Pending > 0 {
			a.PendingSpool = oldSpool
		}
	}
	a.SpoolID, a.Baseline, a.Assigned = nextSpool, current, assignedAt
	a.Revision++
	return a
}

func Advance(a Assignment, r *Reading, now func() time.Time) (Assignment, bool) {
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
				r.Job.Started = now().UnixNano()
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
				a.Prints = make(map[string]OpenUsage)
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
		a.PendingPrint = OpenUsage{Job: r.Job.ID + "/" + printKey, Name: r.Job.Name}
		if a.PendingPrint.Name == "" {
			a.PendingPrint.Name = previous.Job.Name
		}
	}
	return a, true
}

func samePrint(a, b *PrintReading) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.ID == b.ID && a.Active == b.Active && a.Name == b.Name
}

func (a Assignment) DebitSpool() int {
	if a.PendingSpool > 0 {
		return a.PendingSpool
	}
	return a.SpoolID
}

func (a Assignment) RecordBooking(state string, grams float64, at time.Time) Assignment {
	entry := booking.Entry{
		Job: a.PendingPrint.Job, Name: a.PendingPrint.Name, SpoolID: a.DebitSpool(),
		MM: a.Pending, Grams: grams, At: at, State: state, Retried: a.Attempt != nil && a.Attempt.Retried,
	}
	if entry.Retried {
		entry.Reason = a.Attempt.Reason
	}
	a.History = booking.Merge(a.History, entry)
	a.Pending, a.PendingSpool, a.PendingReason = 0, 0, ""
	a.PendingPrint, a.Attempt = OpenUsage{}, nil
	a.DialFailures, a.NextAttempt = 0, time.Time{}
	a.Version++
	return a
}
