package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"slices"
	"time"
)

type debitAttempt struct {
	At               time.Time  `json:"at"`
	LastUsed         *time.Time `json:"last_used,omitempty"`
	Retried          bool       `json:"retried,omitempty"`
	Reason           string     `json:"reason,omitempty"`
	Checked          bool       `json:"checked,omitempty"`
	UsedSinceAttempt bool       `json:"used_since_attempt,omitempty"`
}

type bookedUsage struct {
	Job     string    `json:"job,omitempty"`
	Name    string    `json:"name,omitempty"`
	SpoolID int       `json:"spool_id"`
	MM      float64   `json:"mm"`
	Grams   float64   `json:"grams,omitempty"`
	At      time.Time `json:"at"`
	State   string    `json:"state"`
	Retried bool      `json:"retried,omitempty"`
	Reason  string    `json:"reason,omitempty"`
}

func (a assignment) debitSpool() int {
	if a.PendingSpool > 0 {
		return a.PendingSpool
	}
	return a.SpoolID
}

func (s *spoolman) completeBooking(a assignment, state string) assignment {
	generation := s.statsGeneration.Load()
	if a.StatsGeneration != generation {
		a.UsageDays = nil
		a.StatsGeneration = generation
	}
	if state != "assumed" && s.statsMode != "paused" {
		a.addUsageDay(time.Now(), s.usageProfile(a.debitSpool()), s.statsRetention)
	}
	resolved := a.recordBooking(state, s.grams(a.debitSpool(), a.Pending))
	resolved.History = s.visibleHistory(resolved.History)
	return resolved
}

func (s *spoolman) visibleHistory(history []bookedUsage) []bookedUsage {
	if s.historyRetention < 0 {
		return history
	}
	days := s.historyRetention
	if days == 0 {
		days = 90
	}
	cutoff := time.Now().AddDate(0, 0, -days)
	return slices.DeleteFunc(slices.Clone(history), func(entry bookedUsage) bool { return entry.At.Before(cutoff) })
}

func (a assignment) recordBooking(state string, grams float64) assignment {
	entry := bookedUsage{
		Job: a.PendingPrint.Job, Name: a.PendingPrint.Name, SpoolID: a.debitSpool(),
		MM: a.Pending, Grams: grams, At: time.Now(), State: state, Retried: a.Attempt != nil && a.Attempt.Retried,
	}
	if entry.Retried {
		entry.Reason = a.Attempt.Reason
	}
	history := slices.Clone(a.History)
	for i, old := range history {
		if entry.Job != "" && entry.Job == old.Job && entry.SpoolID == old.SpoolID &&
			entry.State == old.State && entry.Retried == old.Retried && entry.Reason == old.Reason {
			entry.MM += old.MM
			if old.Grams > 0 && entry.Grams > 0 {
				entry.Grams += old.Grams
			} else {
				entry.Grams = 0
			}
			history = slices.Delete(history, i, i+1)
			break
		}
	}
	a.History = append(history, entry)
	a.Pending, a.PendingSpool, a.PendingReason = 0, 0, ""
	a.PendingPrint, a.Attempt = openUsage{}, nil
	a.DialFailures, a.NextAttempt = 0, time.Time{}
	a.Version++
	return a
}

func (s *spoolman) bookingRoll(ctx context.Context, id int) (spool, error) {
	var roll spool
	err := s.request(ctx, http.MethodGet, fmt.Sprintf("/%d", id), nil, &roll)
	if err == nil && roll.ID != id {
		err = fmt.Errorf("spool #%d was not found", id)
	}
	if err == nil {
		s.rememberMass(roll)
	}
	return roll, err
}

func (s *spoolman) debitRoll(ctx context.Context, id int) (spool, error) {
	roll, err := s.bookingRoll(ctx, id)
	if err == nil && roll.Archived {
		err = fmt.Errorf("active spool #%d was not found", id)
	}
	return roll, err
}

func (s *spoolman) retryReviewedBooking(ctx context.Context, key string, a assignment) error {
	roll, err := s.debitRoll(ctx, a.debitSpool())
	if err != nil {
		return err
	}
	reason := a.PendingReason
	// Reserve the new attempt before the PUT. The timestamp is for review only.
	a.PendingReason, a.Attempt = "", nil
	if s.checkBookingHints {
		a.Attempt = &debitAttempt{At: time.Now(), LastUsed: roll.LastUsed}
	}
	a.Version++
	if err := s.save(key, a); err != nil {
		return err
	}
	log.Printf("Spoolman event=manual_retry spool=%d usage=%q reason=%q", a.debitSpool(), s.usageLabel(a.debitSpool(), a.Pending), reason)
	return s.sendBooking(ctx, key, a)
}

// The write lock serializes recovery and manual acknowledgement.
func (s *spoolman) recoverBooking(ctx context.Context, key string, a assignment, device, tool string) error {
	if a.PendingReason == "offline" {
		if time.Now().Before(a.NextAttempt) {
			return nil
		}
		// If we stop during this send, its result is unknown. A previous dial
		// failure must never authorize a replay of this new attempt.
		a.PendingReason = ""
		a.Attempt = nil
		a.Version++
		if err := s.save(key, a); err != nil {
			return err
		}
		if err := s.finishBooking(ctx, key, a); err != nil {
			return err
		}
		if !s.quietBookings {
			log.Printf("Spoolman event=booking_resumed device=%q tool=%q spool=%d usage=%q", device, tool,
				a.debitSpool(), s.usageLabel(a.debitSpool(), a.Pending))
		}
		return nil
	}
	attempt := a.Attempt
	if !s.checkBookingHints || attempt == nil || attempt.Checked || a.PendingReason == "local_save" ||
		time.Since(attempt.At) < 30*time.Second {
		return nil
	}
	id := a.debitSpool()
	roll, err := s.bookingRoll(ctx, id)
	if err != nil {
		return fmt.Errorf("check last_used for spool #%d: %w", id, err)
	}
	// Other integrations can move last_used. It is a hint for manual review.
	evidence := *attempt
	evidence.Checked = true
	evidence.UsedSinceAttempt = roll.LastUsed != nil && !roll.LastUsed.Before(attempt.At) &&
		(attempt.LastUsed == nil || roll.LastUsed.After(*attempt.LastUsed))
	a.Attempt = &evidence
	a.Version++
	if err := s.save(key, a); err != nil {
		return err
	}
	log.Printf("Spoolman event=booking_last_used_checked device=%q tool=%q spool=%d usage=%q timestamp_advanced=%t",
		device, tool, id, s.usageLabel(id, a.Pending), evidence.UsedSinceAttempt)
	return nil
}
