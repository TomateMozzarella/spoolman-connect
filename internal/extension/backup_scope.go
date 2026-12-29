package extension

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
)

// A legacy record without position metadata can only restore to a key derived
// from a visible printer and tool at the currently configured Spoolman address.
func backupTargets(s *spoolman, backup backupData, devices []deviceapi.Device) (map[string]string, []deviceapi.Device, bool) {
	visible := make(map[string]string)
	for _, device := range devices {
		if device.Retired {
			continue
		}
		for _, tool := range positionsForBackup(device) {
			visible[assignmentKey(s, device.ID, tool)] = device.ID
		}
	}
	targets := make(map[string]string, len(backup.Assignments))
	printers := make(map[string]bool)
	for source, record := range backup.Assignments {
		key := source
		if record.Position != nil {
			id, ok := restoreDevice(record.Position, devices)
			if !ok {
				return nil, nil, false
			}
			key = assignmentKey(s, id, record.Position.Tool)
		}
		id, ok := visible[key]
		if !ok {
			return nil, nil, false
		}
		targets[source] = key
		printers[id] = true
	}
	var affected []deviceapi.Device
	for _, device := range devices {
		if printers[device.ID] {
			affected = append(affected, device)
		}
	}
	return targets, affected, true
}

// The active directory is switched atomically. Carry forward files for
// untouched printers and the destination's statistics generation verbatim.
func copyUntouchedBackupState(source, target string, restored map[string]assignment) error {
	root, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	entries, err := dir.ReadDir(-1)
	_ = dir.Close()
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		key := name
		if usageFileName.MatchString(name) {
			key = name[:64] + ".json"
		} else if !assignmentFilename.MatchString(name) && !statisticsFilename(name) {
			continue
		}
		if _, replaced := restored[key]; replaced {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return errors.New("invalid assignment state file")
		}
		if err := copyBackupStateFile(root, target, name); err != nil {
			return err
		}
	}
	return nil
}

func copyBackupStateFile(root *os.Root, target, name string) error {
	input, err := root.Open(name)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(filepath.Join(target, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(output, input)
	if err == nil {
		err = output.Sync()
	}
	return errors.Join(err, output.Close())
}
