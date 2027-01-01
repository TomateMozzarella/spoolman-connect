// Package booking defines the persisted booking history and combines events for the same print.
package booking

import (
	"slices"
	"time"
)

type Attempt struct {
	At       time.Time  `json:"at"`
	LastUsed *time.Time `json:"last_used,omitempty"`
	// Retried and Reason are retained for pending records written by older versions.
	Retried          bool   `json:"retried,omitempty"`
	Reason           string `json:"reason,omitempty"`
	Checked          bool   `json:"checked,omitempty"`
	UsedSinceAttempt bool   `json:"used_since_attempt,omitempty"`
}

type Entry struct {
	Details *Details  `json:"details,omitempty"`
	Section int       `json:"section,omitempty"`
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

func Merge(previous []Entry, entry Entry) []Entry {
	history := slices.Clone(previous)
	for i, old := range history {
		if entry.Job != "" && entry.Job == old.Job && entry.Section == old.Section && entry.SpoolID == old.SpoolID &&
			entry.State == old.State && entry.Retried == old.Retried && entry.Reason == old.Reason {
			entry.Details = mergeDetails(old.Details, entry.Details)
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
	return append(history, entry)
}
