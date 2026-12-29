package extension

import (
	"context"
	"time"

	"github.com/tomatemozzarella/spoolman-connect/internal/storage"
)

// completeAndSaveBooking atomically settles the persisted debit intent, one
// history entry and today's usage. A crash cannot commit only part of the booking.
func (s *spoolman) completeAndSaveBooking(ctx context.Context, key string, a assignment, state string) (err error) {
	if s.database == nil {
		return s.saveContext(ctx, key, s.completeBooking(a, state), false)
	}
	defer func() {
		if err != nil {
			logFailure("assignment_write_failed", err, "assignment=%q version=%d spool=%d pending_spool=%d", key, a.Version, a.SpoolID, a.PendingSpool)
		}
	}()
	now := time.Now()
	profile := s.usageProfile(a.DebitSpool())
	return s.database.Update(ctx, func(tx *storage.Write) error {
		generation := s.statsGeneration.Load()
		if a.StatsGeneration != generation {
			if err := tx.ResetUsage(key); err != nil {
				return err
			}
			a.StatsGeneration = generation
		}
		a.History, a.UsageDays = nil, nil
		if s.statsMode != "paused" {
			today := now.UTC().Format(time.DateOnly)
			current, err := tx.UsageDay(key, today)
			if err != nil {
				return err
			}
			a.UsageDays = map[string]usageDay{today: current}
			addUsageDay(&a, now, profile, s.statsRetention)
			if err := tx.PutUsageDay(key, today, a.UsageDays[today], statisticsCutoff(now, s.statsRetention)); err != nil {
				return err
			}
		}
		if _, ok := s.profiles.Load(a.DebitSpool()); ok {
			if err := tx.SaveProfile(endpointID(s.seed()), storage.Profile{ID: a.DebitSpool(), GramsPerMM: profile.gramsPerMM, Material: profile.material, Color: profile.color}); err != nil {
				return err
			}
		}
		next := a.RecordBooking(state, profile.gramsPerMM*a.Pending, now)
		entry := next.History[0]
		var cutoff *int64
		if s.historyRetention >= 0 {
			days := s.historyRetention
			if days == 0 {
				days = 90
			}
			epoch := now.AddDate(0, 0, -days).Unix()
			cutoff = &epoch
		}
		if err := tx.AppendBooking(key, entry, cutoff); err != nil {
			return err
		}
		next.ConnectionID = s.connectionID
		head, err := databaseHead(next)
		if err != nil {
			return err
		}
		return tx.SaveHead(key, head)
	})
}
