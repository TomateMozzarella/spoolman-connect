package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/tomatemozzarella/spoolman-connect/internal/httpapi"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
)

func (m *module) bookPositionUsage(w http.ResponseWriter, ctx context.Context, s *spoolman, key string, a assignment, body change, mm float64, releaseSpool func()) {
	if body.Print == "" {
		a.Unassigned = 0
	} else {
		a.PendingPrint = a.Prints[body.Print]
		delete(a.Prints, body.Print)
	}
	a.Pending, a.PendingSpool = mm, body.SpoolID
	a.Version++
	if err := s.saveContext(ctx, key, a, true); err != nil {
		httpapi.Problem(w, 503, "The booking could not be saved.")
		return
	}
	releaseSpool()
	m.wakeEndpoint()
	if err := s.finishBooking(context.WithoutCancel(ctx), key, a); err != nil {
		if errors.Is(err, errBookingQueued) {
			httpapi.JSONResponse(w, map[string]bool{"saved": true})
			return
		}
		logFailure("manual_booking_review", err, "device=%q tool=%q spool=%d usage=%q job=%q",
			body.Device, body.Tool, a.PendingSpool, s.usageLabel(a.PendingSpool, mm), body.Print)
		httpapi.CodedProblem(w, 502, "BOOKING_REVIEW", "Check the booking in Spoolman before acknowledging it.")
		return
	}
	if !s.quietBookings {
		log.Printf("Spoolman event=manual_booking device=%q tool=%q spool=%d usage=%q print=%q",
			body.Device, body.Tool, a.PendingSpool, s.usageLabel(a.PendingSpool, mm), body.Print)
	}
	httpapi.JSONResponse(w, map[string]bool{"saved": true})
	return
}

func (m *module) resolvePositionBooking(w http.ResponseWriter, ctx context.Context, s *spoolman, key string, a assignment, body change) {
	if a.Pending <= 0 || a.PendingReason == "offline" {
		httpapi.Problem(w, 409, "The booking has changed. Refresh the view.")
		return
	}
	if body.Retry {
		if err := s.retryReviewedBooking(ctx, key, a); err != nil && !errors.Is(err, errBookingQueued) {
			logFailure("manual_retry_needs_review", err, "device=%q tool=%q spool=%d", body.Device, body.Tool, a.DebitSpool())
			httpapi.CodedProblem(w, 502, "BOOKING_REVIEW", "Check again whether Spoolman booked the usage.")
			return
		}
		httpapi.JSONResponse(w, map[string]bool{"saved": true})
		return
	}
	if _, cached := s.profiles.Load(a.DebitSpool()); !cached {
		if _, err := s.bookingRoll(ctx, a.DebitSpool()); err != nil {
			logFailure("booking_profile_unavailable", err, "spool=%d", a.DebitSpool())
		}
	}
	if err := s.completeAndSaveBooking(ctx, key, a, "reviewed"); err != nil {
		httpapi.Problem(w, 503, "The booking could not be saved.")
		return
	}
	log.Printf("Spoolman event=booking_acknowledged device=%q tool=%q spool=%d usage=%q", body.Device, body.Tool, a.DebitSpool(), s.usageLabel(a.DebitSpool(), a.Pending))
	httpapi.JSONResponse(w, map[string]bool{"saved": true})
}

func (m *module) validatePositionSwitch(w http.ResponseWriter, ctx context.Context, principal string, body change, a assignment) (assignment, bool) {
	d, err := m.fleet.Get(ctx, deviceapi.GetParams{ID: body.Device, Principal: principal})
	if err != nil {
		logFailure("assignment_device_read_failed", err, "device=%q tool=%q", body.Device, body.Tool)
	}
	if err != nil || d.Retired {
		httpapi.Problem(w, 404, "This printer is unavailable.")
		return a, false
	}
	found := false
	var current *reading
	for _, t := range positions(d) {
		if string(t.ID) == body.Tool {
			found = true
			if d.Connected {
				current = jobReading(t, printerJob(d))
			}
			break
		}
	}
	if body.SpoolID > 0 && !found {
		httpapi.Problem(w, 409, "This filament position is currently unavailable.")
		return a, false
	}
	var state string
	_ = json.Unmarshal(d.State["/state"], &state)
	replacing := replacementPause(d, state)
	if a.SpoolID > 0 && d.Connected && (activeJobState(state) || replacing) {
		if !strings.EqualFold(state, "PAUSED") && !replacing {
			httpapi.CodedProblem(w, 409, "PAUSE_REQUIRED", "Pause the print before changing the spool.")
			return a, false
		}
		if current == nil || current.Missing || a.Baseline == nil || a.Baseline.Missing || current.Epoch != a.Baseline.Epoch || current.Tag != a.Baseline.Tag {
			httpapi.CodedProblem(w, 409, "NO_SWITCH_COUNTER", "Changing this spool requires a continuous filament counter for the previous spool.")
			return a, false
		}
	}
	a = switchAssignment(a, body.SpoolID, current, time.Now().UnixNano())
	return a, true
}
