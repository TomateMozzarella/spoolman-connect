package extension

import (
	"encoding/json"
	"errors"
	"strings"
)

// Decode backup members incrementally. In particular, never make encoding/json
// buffer the entire 64 MiB archive or an assignment's full history as one value.
func decodeBackupDocument(dec *json.Decoder, b *backupData) error {
	_, err := readBackupObject(dec, func(key string) error {
		switch strings.ToLower(key) {
		case "format":
			return dec.Decode(&b.Format)
		case "created":
			return dec.Decode(&b.Created)
		case "preferences":
			return dec.Decode(&b.Preferences)
		case "statistics":
			return dec.Decode(&b.Statistics)
		case "active_statistics":
			return dec.Decode(&b.ActiveStatistics)
		case "assignments":
			records := make(map[string]backupRecord)
			present, err := readBackupObject(dec, func(key string) error {
				record, err := decodeBackupRecord(dec)
				if err == nil {
					records[key] = record
				}
				return err
			})
			if present {
				b.Assignments = records
			} else {
				b.Assignments = nil
			}
			return err
		default:
			var ignored json.RawMessage
			return dec.Decode(&ignored)
		}
	})
	return err
}

func decodeBackupRecord(dec *json.Decoder) (record backupRecord, err error) {
	_, err = readBackupObject(dec, func(key string) error {
		switch strings.ToLower(key) {
		case "position":
			return dec.Decode(&record.Position)
		case "state":
			return decodeBackupAssignment(dec, &record.State)
		default:
			var ignored json.RawMessage
			return dec.Decode(&ignored)
		}
	})
	return record, err
}

func decodeBackupAssignment(dec *json.Decoder, a *assignment) error {
	head := make(map[string]json.RawMessage)
	var history []bookedUsage
	var days map[string]usageDay
	var prints map[string]openUsage
	_, err := readBackupObject(dec, func(key string) error {
		switch strings.ToLower(key) {
		case "history":
			history = nil
			token, err := dec.Token()
			if err != nil || token == nil {
				return err
			}
			if token != json.Delim('[') {
				return errors.New("invalid history")
			}
			for dec.More() {
				var entry bookedUsage
				if err := dec.Decode(&entry); err != nil {
					return err
				}
				history = append(history, entry)
			}
			_, err = dec.Token()
			return err
		case "usage_days":
			var err error
			days, err = readBackupMap[usageDay](dec)
			return err
		case "prints":
			var err error
			prints, err = readBackupMap[openUsage](dec)
			return err
		default:
			var raw json.RawMessage
			if err := dec.Decode(&raw); err != nil {
				return err
			}
			head[key] = raw
			return nil
		}
	})
	if err != nil {
		return err
	}
	raw, err := json.Marshal(head)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(raw, a); err != nil {
		return err
	}
	a.History, a.UsageDays, a.Prints = history, days, prints
	return nil
}

func readBackupMap[T any](dec *json.Decoder) (map[string]T, error) {
	items := map[string]T{}
	present, err := readBackupObject(dec, func(key string) error {
		var value T
		if err := dec.Decode(&value); err != nil {
			return err
		}
		items[key] = value
		return nil
	})
	if !present {
		return nil, err
	}
	return items, err
}

func readBackupObject(dec *json.Decoder, field func(string) error) (bool, error) {
	token, err := dec.Token()
	if err != nil || token == nil {
		return false, err
	}
	if token != json.Delim('{') {
		return false, errors.New("invalid backup object")
	}
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return false, err
		}
		key, ok := token.(string)
		if !ok {
			return false, errors.New("invalid backup key")
		}
		if err := field(key); err != nil {
			return false, err
		}
	}
	_, err = dec.Token()
	return true, err
}
