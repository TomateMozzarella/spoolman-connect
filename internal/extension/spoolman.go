package extension

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"sync"
	"sync/atomic"

	"github.com/tomatemozzarella/spoolman-connect/internal/spoolmanapi"
	"github.com/tomatemozzarella/spoolman-connect/internal/storage"
)

type spoolman struct {
	database          *storage.Store
	base              string
	keySeed           string
	connectionID      string
	directory         string
	storeLocks        *assignmentStoreLocks
	client            *http.Client
	invalid           bool
	checkBookingHints bool
	historyRetention  int
	statsRetention    int
	statsMode         string
	statsGeneration   atomic.Int64
	usageUnit         string
	quietBookings     bool
	quietUnassigned   bool
	profiles          sync.Map
	inventoryOK       atomic.Bool
	retirementSweep   atomic.Int64
}

type spool = spoolmanapi.Spool

func (s *spoolman) seed() string {
	if s.keySeed != "" {
		return s.keySeed
	}
	return s.base
}

func (s *spoolman) request(ctx context.Context, method, path string, body io.Reader, out any) error {
	return spoolmanapi.Request(ctx, s.client, s.base, method, path, body, out)
}

func (s *spoolman) use(ctx context.Context, id int, mm float64) error {
	result, err := spoolmanapi.Use(ctx, s.client, s.base, id, mm)
	if err == nil && result.ID == id && (result.Filament.Material != "" || result.Filament.Color != "" ||
		result.Filament.Diameter != nil && result.Filament.Density != nil) {
		s.rememberMass(result)
	}
	return err
}

func (s *spoolman) rememberMass(roll spool) {
	d, density := roll.Filament.Diameter, roll.Filament.Density
	profile := filamentProfile{material: roll.Filament.Material, color: roll.Filament.Color}
	if d != nil && density != nil && *d > 0 && *density > 0 {
		factor := math.Pi * (*d / 2) * (*d / 2) * *density / 1000
		if factor > 0 && !math.IsInf(factor, 0) {
			profile.gramsPerMM = factor
		}
	}
	s.profiles.Store(roll.ID, profile)
}

func (s *spoolman) usageProfile(id int) filamentProfile {
	profile, ok := s.profiles.Load(id)
	if !ok {
		return filamentProfile{}
	}
	return profile.(filamentProfile)
}

func (s *spoolman) grams(id int, mm float64) float64 {
	return s.usageProfile(id).gramsPerMM * mm
}

func (s *spoolman) usageLabel(id int, mm float64) string {
	if s.usageUnit != "mm" {
		if grams := s.grams(id, mm); grams > 0 {
			if grams < 0.01 {
				return "< 0.01 g"
			}
			return fmt.Sprintf("%.2f g", grams)
		}
	}
	return fmt.Sprintf("%.2f mm", mm)
}
