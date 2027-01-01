package booking

import (
	"slices"
	"time"
)

// Correction uses the position's existing pending length, print and spool.
// Phase identifies the only operation that may still need manual review.
type Correction struct {
	From   int     `json:"from_spool_id"`
	To     int     `json:"spool_id"`
	Phase  string  `json:"phase"`
	Target Profile `json:"target"`
}

type Profile struct {
	GramsPerMM float64 `json:"grams_per_mm"`
	Material   string  `json:"material"`
	Color      string  `json:"color"`
}

// A history row can cover multiple UTC days, profile edits and statistics
// resets. Only move the contributions actually included in the statistics.
type Share struct {
	Day        string `json:"day"`
	Generation int64  `json:"generation"`
	Profile
	MM float64 `json:"mm"`
}

type Transfer struct {
	At    time.Time `json:"at"`
	From  int       `json:"from_spool_id"`
	To    int       `json:"spool_id"`
	MM    float64   `json:"mm"`
	Grams float64   `json:"original_grams"`
}

type Details struct {
	Shares    []Share    `json:"shares,omitempty"`
	Transfers []Transfer `json:"transfers,omitempty"`
}

func mergeDetails(old, next *Details) *Details {
	if old == nil {
		return next
	}
	if next == nil {
		return old
	}
	result := &Details{Shares: slices.Clone(old.Shares), Transfers: slices.Concat(old.Transfers, next.Transfers)}
	for _, share := range next.Shares {
		n := len(result.Shares)
		if n > 0 {
			last := &result.Shares[n-1]
			if last.Day == share.Day && last.Generation == share.Generation && last.Profile == share.Profile {
				last.MM += share.MM
				continue
			}
		}
		result.Shares = append(result.Shares, share)
	}
	return result
}

func (e Entry) ValidShares() bool {
	if e.Details == nil {
		return true
	}
	var mm float64
	for _, share := range e.Details.Shares {
		if _, err := time.Parse(time.DateOnly, share.Day); err != nil || share.MM <= 0 || share.Generation < 0 || share.GramsPerMM < 0 {
			return false
		}
		mm += share.MM
	}
	return mm <= e.MM+1e-8
}

func (e *Entry) RestoreShares(source, target int64) {
	if e.Details == nil {
		return
	}
	details := *e.Details
	details.Shares = nil
	for _, share := range e.Details.Shares {
		if share.Generation == source {
			share.Generation = target
			details.Shares = append(details.Shares, share)
		}
	}
	e.Details = &details
}
