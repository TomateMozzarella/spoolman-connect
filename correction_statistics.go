package main

import (
	"strings"
	"time"

	"github.com/tomatemozzarella/spoolman-connect/internal/booking"
	"github.com/tomatemozzarella/spoolman-connect/internal/usage"
)

func (p filamentProfile) snapshot() booking.Profile {
	return booking.Profile{GramsPerMM: p.gramsPerMM, Material: strings.TrimSpace(p.material), Color: p.color}
}

func (s *spoolman) recordUsage(a assignment, state string, profile filamentProfile, now time.Time) assignment {
	grams := profile.gramsPerMM * a.Pending
	if a.PendingPrint.Section == 0 || s.statsMode == "paused" {
		return a.RecordBooking(state, grams, now)
	}
	return a.RecordBooking(state, grams, now, booking.Share{
		Day: now.UTC().Format(time.DateOnly), Generation: a.StatsGeneration, Profile: profile.snapshot(), MM: a.Pending,
	})
}

func contribution(mm, factor float64) usageTotals {
	t := usageTotals{MM: mm, Grams: factor * mm}
	if factor == 0 {
		t.UnknownMM = mm
	}
	return t
}

func subtractUsage(t, part usageTotals) usageTotals {
	// Merging a print's samples before subtraction can leave rounding dust.
	if t.MM-part.MM < 1e-8 {
		return usageTotals{}
	}
	return usageTotals{MM: t.MM - part.MM, Grams: max(0, t.Grams-part.Grams), UnknownMM: max(0, t.UnknownMM-part.UnknownMM)}
}

func moveCategory(values map[string]usageTotals, old, next string, before, after usageTotals) {
	rest := subtractUsage(values[old], before)
	if rest.MM == 0 {
		delete(values, old)
	} else {
		values[old] = rest
	}
	usage.AddCategory(values, next, after)
}

func (s *spoolman) settleCorrection(a *assignment, now time.Time) {
	c := a.Correction
	for i := range a.History {
		e := &a.History[i]
		if e.Job != a.PendingPrint.Job || e.Section != a.PendingPrint.Section {
			continue
		}
		if e.Details == nil {
			e.Details = &booking.Details{}
		}
		e.Details.Transfers = append(e.Details.Transfers, booking.Transfer{
			At: now, From: c.From, To: c.To, MM: e.MM, Grams: e.Grams,
		})
		e.SpoolID, e.Grams = c.To, c.Target.GramsPerMM*e.MM
		for j := range e.Details.Shares {
			share := &e.Details.Shares[j]
			day, ok := a.UsageDays[share.Day]
			if !ok || share.Generation != a.StatsGeneration || share.Generation != s.statsGeneration.Load() {
				continue
			}
			// Old backups may lack the original categories. Never fabricate
			// usage for a day that cannot be reconciled.
			if day.Materials == nil || day.Colors == nil || day.Total.MM+1e-8 < share.MM ||
				day.Materials[share.Material].MM+1e-8 < share.MM || day.Colors[share.Color].MM+1e-8 < share.MM {
				continue
			}
			before := contribution(share.MM, share.GramsPerMM)
			after := contribution(share.MM, c.Target.GramsPerMM)
			day.Total = subtractUsage(day.Total, before).Add(after)
			moveCategory(day.Materials, share.Material, c.Target.Material, before, after)
			moveCategory(day.Colors, share.Color, c.Target.Color, before, after)
			a.UsageDays[share.Day] = day
			share.Profile = c.Target
		}
	}
	*a = a.ClearPending()
}
