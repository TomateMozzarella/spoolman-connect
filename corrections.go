package main

import (
	"context"
	"fmt"
	"log"
	"math"
	"net/http"
	"time"

	"github.com/tomatemozzarella/spoolman-connect/internal/booking"
	"github.com/tomatemozzarella/spoolman-connect/internal/httpapi"
)

type correctionRequest struct {
	Job     string `json:"job"`
	Section int    `json:"section"`
	From    int    `json:"from_spool_id"`
	To      int    `json:"spool_id"`
}

// The UI chooses a section, never a distance. A confirmed and a reviewed
// booking for the same spool can both contribute to that section.
func bookedSection(history []bookedUsage, job string, section, from int) (openUsage, float64) {
	print := openUsage{Job: job, Section: section}
	var grams float64
	for _, e := range history {
		if e.Job != job || e.Section != section {
			continue
		}
		if e.SpoolID != from || e.MM <= 0 || (e.State != "confirmed" && e.State != "reviewed") {
			return openUsage{}, 0
		}
		print.Name = e.Name
		if e.Grams > 0 && (print.MM == 0 || grams > 0) {
			grams += e.Grams
		} else {
			grams = 0
		}
		print.MM += e.MM
	}
	return print, grams
}

func activeSection(a assignment) openUsage {
	if a.Baseline != nil {
		if job := a.Baseline.Job; job != nil && job.Active && job.Started > 0 {
			return openUsage{Job: job.BookingKey(), Section: job.Section}
		}
	}
	return openUsage{}
}

func sectionOpen(a assignment, job string, section int) bool {
	matches := func(p openUsage) bool { return p.Job == job && p.Section == section }
	if matches(activeSection(a)) {
		return true
	}
	for _, p := range a.Prints {
		if matches(p) {
			return true
		}
	}
	for _, m := range a.Measured {
		if matches(m.OpenUsage) {
			return true
		}
	}
	return false
}

func validCorrection(a assignment) bool {
	c, p := a.Correction, a.PendingPrint
	if c == nil {
		return true
	}
	if c.From <= 0 || c.To <= 0 || c.From == c.To || p.Job == "" || p.Section <= 0 ||
		c.Target.GramsPerMM <= 0 || a.Pending <= 0 || a.Attempt != nil {
		return false
	}
	print, _ := bookedSection(a.History, p.Job, p.Section, c.From)
	return print.MM == a.Pending && (c.Phase == "credit" && a.PendingSpool == c.From || c.Phase == "debit" && a.PendingSpool == c.To)
}

func (s *spoolman) correctSection(w http.ResponseWriter, ctx context.Context, key string, a assignment, body change) {
	if body.Resolve {
		// Both balances have been reconciled by hand. Even if the first
		// response was lost, neither spool should be touched again.
		if body.Retry || !validCorrection(a) {
			httpapi.Problem(w, 409, "Verify both weights in Spoolman before acknowledging the correction.")
			return
		}
		s.settleCorrection(&a, time.Now())
		if err := s.saveContext(ctx, key, a, false); err != nil {
			httpapi.Problem(w, 503, "The correction could not be saved.")
			return
		}
		httpapi.JSONResponse(w, map[string]bool{"saved": true})
		return
	}

	r := body.Correction
	p, grams := bookedSection(a.History, r.Job, r.Section, r.From)
	visible, _ := bookedSection(s.visibleHistory(a.History), r.Job, r.Section, r.From)
	if a.Pending > 0 || p.MM <= 0 || p.MM != visible.MM || sectionOpen(a, r.Job, r.Section) {
		httpapi.Problem(w, 409, "This section is no longer available for correction.")
		return
	}
	unlock := s.lockTransfer(r.From, r.To)
	defer unlock()

	source, err := s.bookingRoll(ctx, r.From)
	current := rollProfile(source).gramsPerMM * p.MM
	if grams == 0 {
		grams = current
	}
	// Spoolman clamps used_weight at zero. Refuse a partial refund.
	if err != nil || grams <= 0 || source.Used == nil || *source.Used+1e-8 < grams {
		httpapi.CodedProblem(w, 422, "CREDIT_UNAVAILABLE", "Check the original spool and its used weight in Spoolman.")
		return
	}
	target, err := s.debitRoll(ctx, r.To)
	profile := rollProfile(target).snapshot()
	if err != nil || profile.GramsPerMM <= 0 {
		httpapi.CodedProblem(w, 422, "TARGET_UNAVAILABLE", "Check the replacement spool and its filament profile in Spoolman.")
		return
	}

	a.Pending, p.MM = p.MM, 0
	a.PendingPrint, a.PendingSpool, a.PendingReason = p, r.From, "unconfirmed"
	a.Correction = &booking.Correction{From: r.From, To: r.To, Phase: "credit", Target: profile}
	a.Version++
	if err := s.saveContext(ctx, key, a, true); err != nil {
		httpapi.Problem(w, 503, "The correction could not be saved.")
		return
	}
	if err := s.applyCorrection(context.WithoutCancel(ctx), key, a, grams, current); err != nil {
		logFailure("correction_review", err, "assignment=%q job=%q section=%d from=%d to=%d", key, r.Job, r.Section, r.From, r.To)
		httpapi.CodedProblem(w, 502, "CORRECTION_REVIEW", "Check both spool weights in Spoolman.")
		return
	}
	if !s.quietBookings {
		log.Printf("Spoolman event=correction device=%q tool=%q job=%q section=%d from=%d to=%d mm=%g",
			body.Device, body.Tool, r.Job, r.Section, r.From, r.To, a.Pending)
	}
	httpapi.JSONResponse(w, map[string]bool{"saved": true})
}

// The credit intent is already durable. Save the debit intent between
// writes so a failure always leaves a record of the last attempted step.
func (s *spoolman) applyCorrection(ctx context.Context, key string, a assignment, grams, current float64) error {
	c := a.Correction
	var err error
	if math.Abs(grams-current) > 1e-8 {
		// A profile edit must not change the mass originally deducted.
		err = s.putUsage(ctx, c.From, fmt.Sprintf(`{"use_weight":%g}`, -grams))
	} else {
		err = s.use(ctx, c.From, -a.Pending)
	}
	if err != nil {
		return err
	}
	c.Phase, a.PendingSpool = "debit", c.To
	a.Version++
	if err := s.saveContext(ctx, key, a, true); err != nil {
		return err
	}
	if err := s.use(ctx, c.To, a.Pending); err != nil {
		return err
	}
	s.settleCorrection(&a, time.Now())
	return s.saveContext(ctx, key, a, false)
}
