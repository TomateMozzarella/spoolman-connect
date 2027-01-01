package main

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
)

// Buddy's XX829 ("Replace filament") covers both an intentional change
// and a runout. A pause or an unrelated attention is not a section break.
var replaceFilament = regexp.MustCompile(`^[0-9]{2}829$`)

// Re-read the current dialog. A replayed issue event can predate this job.
// The dialog applies to the print and says nothing about spool assignments.
func replacementDialog(d deviceapi.Device) string {
	var code string
	id := d.State["/dialog/id"]
	if d.Dialog != nil {
		id, code = d.Dialog.ID, d.Dialog.Code
	} else if len(id) == 0 || json.Unmarshal(d.State["/dialog/code"], &code) != nil {
		return ""
	}
	if !replaceFilament.MatchString(code) {
		return ""
	}
	var value any
	if json.Unmarshal(id, &value) != nil {
		return ""
	}
	switch v := value.(type) {
	case string:
		return v
	case float64:
		return string(id)
	}
	return ""
}

func replacementPause(d deviceapi.Device, state string) bool {
	if !strings.EqualFold(state, "ATTENTION") {
		return false
	}
	print := printerJob(d)
	return print != nil && print.Replacement != ""
}
