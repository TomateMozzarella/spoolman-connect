package position

import (
	"strconv"
	"time"
)

// Checkpoint records this position's reading at the start of a new section.
// It survives a later baseline advance, including on tools that did not move.
type Checkpoint struct {
	Dialog  string    `json:"dialog"`
	Job     string    `json:"job"`
	Section int       `json:"section"`
	At      time.Time `json:"at"`
	MM      float64   `json:"mm"`
	Epoch   int64     `json:"epoch"`
	Tag     string    `json:"tag,omitempty"`
	Missing bool      `json:"missing,omitempty"`
}

func (p *PrintReading) openKey() string {
	key := strconv.FormatInt(p.Started, 10)
	if p.Section > 1 {
		key += "/" + strconv.Itoa(p.Section)
	}
	return key
}

// Close the previous interval before opening the next one. An unchanged
// counter still marks a boundary. Never move the baseline backwards.
func (a Assignment) checkpoint(r *Reading, now func() time.Time) (Assignment, bool) {
	p := r.Job
	job := p.BookingKey()
	for i := len(a.Checkpoints) - 1; i >= 0; i-- {
		c := a.Checkpoints[i]
		if c.Job == job && c.Dialog == p.Replacement {
			return a, false
		}
	}
	if previous := a.Baseline; previous != nil && previous.Epoch == r.Epoch && previous.Tag == r.Tag {
		r.MM = max(r.MM, previous.MM)
	}
	p.Section = max(1, p.Section) + 1
	p.Changing = p.Paused
	a.Checkpoints = append(a.Checkpoints, Checkpoint{Dialog: p.Replacement, Job: job, Section: p.Section, At: now(),
		MM: r.MM, Epoch: r.Epoch, Tag: r.Tag, Missing: r.Missing})
	a.Baseline = r
	return a, true
}

// Measured is usage that has never been sent to Spoolman. It waits while
// the operator chooses a spool or an earlier deduction needs review.
type Measured struct {
	OpenUsage
	SpoolID int    `json:"spool_id"`
	Key     string `json:"key,omitempty"`
}

func (a *Assignment) collect(m Measured) {
	if n := len(a.Measured); n > 0 {
		last := &a.Measured[n-1]
		if last.Job == m.Job && last.Section == m.Section && last.SpoolID == m.SpoolID && last.Key == m.Key {
			last.MM += m.MM
			return
		}
	}
	a.Measured = append(a.Measured, m)
}

func (a *Assignment) leaveOpen(m Measured) {
	if m.Key == "" {
		a.Unassigned += m.MM
		return
	}
	if a.Prints == nil {
		a.Prints = make(map[string]OpenUsage)
	}
	entry := m.OpenUsage
	entry.MM += a.Prints[m.Key].MM
	a.Prints[m.Key] = entry
}

// Never turn a restored snapshot into an instruction to debit live stock.
func (a *Assignment) OpenMeasurements() {
	for _, m := range a.Measured {
		a.leaveOpen(m)
	}
	a.Measured = nil
}

func (a *Assignment) awaitingSelection(m Measured) bool {
	return a.Baseline != nil && a.Baseline.Job != nil && a.Baseline.Job.Changing &&
		m.Key == a.Baseline.Job.openKey()
}

// Only the first unsent measurement can become a debit. Its intent and
// removal from this list are saved together before the caller sends it.
func (a *Assignment) prepareBooking() bool {
	changed := false
	for len(a.Measured) > 0 && a.Pending == 0 {
		m := a.Measured[0]
		if a.awaitingSelection(m) {
			break
		}
		a.Measured = a.Measured[1:]
		changed = true
		if m.SpoolID == 0 {
			a.leaveOpen(m)
			continue
		}
		a.Pending = m.MM
		a.PendingPrint = m.OpenUsage
		a.PendingPrint.MM = 0
		if m.SpoolID != a.SpoolID {
			a.PendingSpool = m.SpoolID
		}
	}
	return changed
}
