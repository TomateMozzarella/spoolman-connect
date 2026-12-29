package extension

import (
	"bufio"
	"encoding/json"
	"io"
	"maps"
	"slices"
)

type backupJSONWriter struct {
	out       *bufio.Writer
	remaining int
	err       error
}

// Keep memory proportional to a single history entry or statistics day, even
// when one assignment holds nearly the entire export.
func streamBackup(out io.Writer, backup backupData, limit int) error {
	w := &backupJSONWriter{out: bufio.NewWriterSize(out, 32<<10), remaining: limit}
	w.raw("{\"format\":")
	w.value(backup.Format)
	w.raw(",\"created\":")
	w.value(backup.Created)
	w.raw(",\"preferences\":")
	w.value(backup.Preferences)
	w.raw(",\"statistics\":")
	streamBackupMap(w, backup.Statistics, func(value int64) { w.value(value) })
	if backup.ActiveStatistics != "" {
		w.raw(",\"active_statistics\":")
		w.value(backup.ActiveStatistics)
	}
	w.raw(",\"assignments\":")
	streamBackupMap(w, backup.Assignments, w.record)
	w.raw("}")
	if w.err != nil {
		return w.err
	}
	return w.out.Flush()
}

func (w *backupJSONWriter) raw(value string) {
	if w.err != nil {
		return
	}
	if len(value) > w.remaining {
		w.err = errBackupLimit
		return
	}
	w.remaining -= len(value)
	_, w.err = w.out.WriteString(value)
}

func (w *backupJSONWriter) value(value any) {
	if w.err != nil {
		return
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		w.err = err
		return
	}
	w.raw(string(encoded))
}

func streamBackupMap[T any](w *backupJSONWriter, entries map[string]T, write func(T)) {
	if entries == nil {
		w.raw("null")
		return
	}
	w.raw("{")
	for i, key := range slices.Sorted(maps.Keys(entries)) {
		if w.err != nil {
			break
		}
		if i > 0 {
			w.raw(",")
		}
		w.value(key)
		w.raw(":")
		write(entries[key])
	}
	w.raw("}")
}

func (w *backupJSONWriter) record(record backupRecord) {
	w.raw("{")
	if record.Position != nil {
		w.raw("\"position\":")
		w.value(record.Position)
		w.raw(",")
	}
	w.raw("\"state\":")
	hot := record.State
	history, days, prints := hot.History, hot.UsageDays, hot.Prints
	hot.History, hot.UsageDays, hot.Prints = nil, nil, nil
	encoded, err := json.Marshal(hot)
	if err != nil {
		w.err = err
		return
	}
	w.raw(string(encoded[:len(encoded)-1]))
	if len(history) > 0 {
		w.raw(",\"history\":[")
		for i, entry := range history {
			if w.err != nil {
				break
			}
			if i > 0 {
				w.raw(",")
			}
			w.value(entry)
		}
		w.raw("]")
	}
	if len(days) > 0 {
		w.raw(",\"usage_days\":")
		streamBackupMap(w, days, func(value usageDay) { w.value(value) })
	}
	if len(prints) > 0 {
		w.raw(",\"prints\":")
		streamBackupMap(w, prints, func(value openUsage) { w.value(value) })
	}
	w.raw("}}")
}
