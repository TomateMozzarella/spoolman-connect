package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/tomatemozzarella/spoolman-connect/internal/booking"
	"github.com/tomatemozzarella/spoolman-connect/internal/httpapi"
	"log"
	"maps"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/prusa3d/prusa-connect/sdk/accessapi"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
)

type position struct {
	Correction          *booking.Correction  `json:"pending_correction,omitempty"`
	ActiveSection       openUsage            `json:"active_section,omitzero"`
	Measured            []measuredUsage      `json:"measured,omitempty"`
	TagFullWeight       *float64             `json:"tag_full_weight,omitempty"`
	TagNominal          bool                 `json:"tag_nominal,omitempty"`
	Device              string               `json:"device"`
	Name                string               `json:"name"`
	Model               string               `json:"model,omitempty"`
	Tool                string               `json:"tool"`
	Connected           bool                 `json:"connected"`
	GCodeTools          []int                `json:"gcode_tools,omitempty"`
	HasOdometer         bool                 `json:"has_odometer"`
	Printing            bool                 `json:"printing"`
	Paused              bool                 `json:"paused,omitempty"`
	SwitchNeedsPause    bool                 `json:"switch_needs_pause,omitempty"`
	SpoolID             int                  `json:"spool_id"`
	Pending             float64              `json:"pending_mm"`
	PendingSpool        int                  `json:"pending_spool_id"`
	PendingReason       string               `json:"pending_reason,omitempty"`
	PendingPrint        openUsage            `json:"pending_print,omitzero"`
	PendingRetried      bool                 `json:"pending_retried,omitempty"`
	PendingLastUsedHint bool                 `json:"pending_last_used_hint,omitempty"`
	History             []bookedUsage        `json:"history,omitempty"`
	Unassigned          float64              `json:"unassigned_mm"`
	Prints              map[string]openUsage `json:"open_prints,omitempty"`
	Version             uint64               `json:"version"`
	Revision            uint64               `json:"assignment_version"`
}

func (m *module) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /positions", m.listPositions)
	mux.HandleFunc("GET /spools", httpapi.RequirePrincipal(m.listSpools))
	mux.HandleFunc("GET /usage-statistics", m.usageStatistics)
	mux.HandleFunc("GET /usage-statistics/by-printer", m.printerUsageStatistics)
	mux.HandleFunc("DELETE /usage-statistics", m.resetUsageStatistics)
	mux.HandleFunc("GET /inventory-policy", httpapi.RequirePrincipal(m.inventoryPolicy))
	mux.HandleFunc("GET /preferences", m.preferences)
	mux.HandleFunc("GET /personal-settings", m.personalSettings)
	mux.HandleFunc("PUT /personal-settings", m.personalSettings)
	mux.HandleFunc("PUT /preferences", m.preferences)
	mux.HandleFunc("GET /data-backup", m.dataBackup)
	mux.HandleFunc("POST /data-backup/transfer", m.transferBackup)
	mux.HandleFunc("POST /data-backup/uploads", m.beginBackupUpload)
	mux.HandleFunc("PUT /data-backup/uploads/{transfer}", m.appendBackupUpload)
	mux.HandleFunc("GET /data-backup/downloads/{transfer}", m.readBackupDownload)
	mux.HandleFunc("POST /data-backup/preview", m.previewBackup)
	mux.HandleFunc("POST /data-backup/restore", m.restoreBackup)
	mux.HandleFunc("PATCH /spools/{id}", m.editSpool)
	mux.HandleFunc("GET /print-policy", httpapi.RequirePrincipal(func(w http.ResponseWriter, _ *http.Request) {
		policy := m.printPolicy.Load()
		if policy == nil {
			policy = &printPreferences{Confirm: true, MaterialWarning: true, SpoolSuggestions: true, UsageUnit: "g"}
		}
		httpapi.JSONResponse(w, policy)
	}))
	mux.HandleFunc("POST /positions", m.assign)
	mux.HandleFunc("PUT /positions/assignment", m.positionAction("assignment"))
	mux.HandleFunc("POST /positions/corrections", m.positionAction("corrections"))
	mux.HandleFunc("POST /positions/bookings", m.positionAction("bookings"))
	mux.HandleFunc("POST /positions/pending/acknowledge", m.positionAction("acknowledge"))
	mux.HandleFunc("POST /positions/pending/retry", m.positionAction("retry"))
	return mux
}

func (m *module) listSpools(w http.ResponseWriter, r *http.Request) {
	s := m.spool.Load()
	if s == nil {
		httpapi.CodedProblem(w, 409, "UNCONFIGURED", "Set the Spoolman address in the extension settings.")
		return
	}
	if s.invalid {
		httpapi.CodedProblem(w, 422, "INVALID_URL", "Enter a valid HTTP or HTTPS address.")
		return
	}
	spools := []spool{}
	if err := s.request(r.Context(), http.MethodGet, "?allow_archived=false", nil, &spools); err != nil {
		s.inventoryOK.Store(false)
		if !errors.Is(err, context.Canceled) {
			logFailure("inventory_read_failed", err, "source=spoolman")
		}
		httpapi.CodedProblem(w, 502, "UPSTREAM", "The spool inventory could not be loaded from Spoolman.")
		return
	}
	if !s.inventoryOK.Swap(true) {
		log.Printf("Spoolman: inventory reachable, %d active spools", len(spools))
	}
	for _, roll := range spools {
		s.rememberMass(roll)
	}
	offset, paged, ok := httpapi.ReadPageOffset(w, r)
	if !ok {
		return
	}
	httpapi.WriteReadPage(w, r, spools, offset, paged, func(yield func(spool) bool) {
		slices.SortFunc(spools, func(a, b spool) int { return cmp.Compare(a.ID, b.ID) })
		for _, roll := range spools {
			if !yield(roll) {
				return
			}
		}
	})
}

func (m *module) canEditInventory(r *http.Request) bool {
	principal := routesapi.PrincipalOf(r)
	if principal == "" {
		return false
	}
	decision, err := m.access.Check(r.Context(), accessapi.CheckParams{
		Subject: principal, Action: "configure_resource", ObjectType: "resource_kind", ObjectID: "sink",
	})
	if err != nil {
		logFailure("access_check_failed", err, "action=configure_resource")
	}
	return err == nil && decision.Allowed
}

func (m *module) inventoryPolicy(w http.ResponseWriter, r *http.Request) {
	allowed := m.canEditInventory(r)
	result := map[string]any{"edit": allowed}
	if s := m.spool.Load(); allowed && s != nil && !s.invalid {
		if endpoint, err := url.Parse(s.base); err == nil && endpoint.Path == "" {
			result["spoolman_url"] = endpoint.Scheme + "://" + endpoint.Host
		}
	}
	httpapi.JSONResponse(w, result)
}

type spoolEdit struct {
	Comment   *string  `json:"comment,omitempty"`
	Location  *string  `json:"location,omitempty"`
	Remaining *float64 `json:"remaining_weight,omitempty"`
	Archived  bool     `json:"archived,omitempty"`
}

func (m *module) editSpool(w http.ResponseWriter, r *http.Request) {
	if !m.canEditInventory(r) {
		httpapi.CodedProblem(w, 403, "INVENTORY_PERMISSION", "Permission to edit the inventory is required.")
		return
	}
	id, err := strconv.Atoi(r.PathValue("id"))
	var patch spoolEdit
	if err != nil || id <= 0 || !httpapi.DecodeJSON(w, r, 16<<10, &patch) ||
		(patch.Location == nil && patch.Comment == nil && patch.Remaining == nil && !patch.Archived) ||
		(patch.Comment != nil && utf8.RuneCountInString(*patch.Comment) > 1024) ||
		(patch.Location != nil && utf8.RuneCountInString(*patch.Location) > 256) ||
		(patch.Remaining != nil && *patch.Remaining < 0) {
		httpapi.Problem(w, 400, "Invalid inventory change.")
		return
	}
	s := m.spool.Load()
	if s == nil || s.invalid {
		httpapi.Problem(w, 503, "The Spoolman address is unavailable.")
		return
	}
	path := fmt.Sprintf("/%d", id)
	m.writes.RLock()
	defer m.writes.RUnlock()
	if m.spool.Load() != s {
		httpapi.Problem(w, 409, "The Spoolman configuration has changed. Refresh the view.")
		return
	}
	unlock := s.lockSpool(id)
	defer unlock()
	if patch.Archived {
		inUse, err := s.spoolInUseContext(r.Context(), id)
		if err != nil {
			httpapi.Problem(w, 503, "The saved assignments could not be checked.")
			return
		}
		if inUse {
			httpapi.CodedProblem(w, 409, "SPOOL_IN_USE", "Remove all assignments and resolve any pending bookings for this spool first.")
			return
		}
	}
	if patch.Remaining != nil && !validRemaining(w, r.Context(), s, path, id, *patch.Remaining) {
		return
	}
	data, _ := json.Marshal(patch)
	if err := s.request(r.Context(), http.MethodPatch, path, bytes.NewReader(data), nil); err != nil {
		logFailure("inventory_update_failed", err, "spool=%d", id)
		httpapi.Problem(w, 502, "Spoolman could not save the inventory change.")
		return
	}
	if patch.Remaining != nil {
		log.Printf("Spoolman event=inventory_update spool=%d remaining_g=%.2f location_changed=%t comment_changed=%t archived=%t",
			id, *patch.Remaining, patch.Location != nil, patch.Comment != nil, patch.Archived)
	} else {
		log.Printf("Spoolman event=inventory_update spool=%d location_changed=%t comment_changed=%t archived=%t",
			id, patch.Location != nil, patch.Comment != nil, patch.Archived)
	}
	httpapi.JSONResponse(w, map[string]bool{"saved": true})
}

func validRemaining(w http.ResponseWriter, ctx context.Context, s *spoolman, path string, id int, remaining float64) bool {
	var current spool
	if err := s.request(ctx, http.MethodGet, path, nil, &current); err != nil {
		logFailure("inventory_read_failed", err, "source=edit spool=%d", id)
		httpapi.Problem(w, 502, "The spool could not be loaded.")
		return false
	}
	if current.Initial == nil || remaining > *current.Initial {
		httpapi.CodedProblem(w, 422, "INVALID_WEIGHT", "Remaining weight requires a known initial weight and cannot exceed it.")
		return false
	}
	return true
}

func (s *spoolman) spoolInUse(id int) (bool, error) {
	return s.spoolInUseContext(context.Background(), id)
}
func (s *spoolman) spoolInUseContext(ctx context.Context, id int) (bool, error) {
	if s.database != nil {
		return s.database.SpoolInUse(ctx, id)
	}
	if s.storeLocks != nil {
		s.storeLocks.files.RLock()
		defer s.storeLocks.files.RUnlock()
	}
	heads, err := s.positionHeads(ctx)
	if err != nil {
		return false, err
	}
	for _, a := range heads {
		if a.SpoolID == id || (a.Pending > 0 && a.PendingSpool == id) ||
			a.Correction != nil && (a.Correction.From == id || a.Correction.To == id) {
			return true, nil
		}
		for _, m := range a.Measured {
			if m.SpoolID == id {
				return true, nil
			}
		}
	}
	return false, nil
}

func (m *module) listPositions(w http.ResponseWriter, r *http.Request) {
	principal := routesapi.PrincipalOf(r)
	if principal == "" {
		httpapi.Problem(w, http.StatusForbidden, "Sign-in is required to list printers.")
		return
	}
	offset, paged, ok := httpapi.ReadPageOffset(w, r)
	if !ok {
		return
	}
	s := m.spool.Load()
	devices, err := m.devices(r.Context(), principal)
	if err != nil {
		logFailure("device_list_failed", err, "source=positions")
		httpapi.Problem(w, 503, "The printer list could not be loaded.")
		return
	}
	rows := []position{}
	for _, d := range devices {
		var state string
		_ = json.Unmarshal(d.State["/state"], &state)
		replacing := replacementPause(d, state)
		printing := d.Connected && (activeJobState(state) || replacing)
		paused := printing && (strings.EqualFold(state, "PAUSED") || replacing)
		tools := positions(d)
		tree := connectorapi.ReadTools(d.State)
		if len(tools) == 0 {
			rows = append(rows, position{Device: d.ID, Name: d.Name, Model: d.Model, Connected: d.Connected, Printing: printing, Paused: paused})
		}
		for _, t := range tools {
			row := position{Device: d.ID, Name: d.Name, Model: d.Model, Tool: string(t.ID), Connected: d.Connected, Printing: printing, Paused: paused, HasOdometer: readingFor(t) != nil}
			row.GCodeTools = gcodeTools(tree, t.ID)
			if reported := t.Reported; reported != nil {
				row.TagFullWeight = positiveWeight(reported.FullWeight)
				if row.TagFullWeight == nil {
					row.TagFullWeight = positiveWeight(reported.NominalFullWeight)
					row.TagNominal = row.TagFullWeight != nil
				}
			}
			if s != nil && !s.invalid {
				a, err := s.loadParts(r.Context(), assignmentKey(s, d.ID, row.Tool), true, false)
				if err != nil {
					httpapi.Problem(w, 503, "The saved spool assignments could not be loaded.")
					return
				}
				row.SpoolID, row.Pending, row.Version = a.SpoolID, a.Pending, a.Version
				row.SwitchNeedsPause = a.SpoolID > 0 && printing && !paused
				row.Revision = a.Revision
				row.Unassigned, row.PendingSpool = a.Unassigned, a.PendingSpool
				row.PendingReason = a.PendingReason
				row.Correction, row.ActiveSection = a.Correction, activeSection(a)
				row.PendingPrint, row.History = a.PendingPrint, s.visibleHistory(a.History)
				for i := range row.History {
					row.History[i].Details = nil
				}
				row.PendingRetried = a.Attempt != nil && a.Attempt.Retried
				row.PendingLastUsedHint = a.Attempt != nil && a.Attempt.UsedSinceAttempt
				row.Prints = a.Prints
				row.Measured = a.Measured
				if row.PendingSpool == 0 && a.Pending > 0 {
					row.PendingSpool = a.SpoolID
				}
			}
			rows = append(rows, row)
		}
	}
	httpapi.WriteReadPage(w, r, rows, offset, paged, func(yield func(position) bool) {
		slices.SortFunc(rows, func(a, b position) int {
			if a.Device == b.Device {
				return cmp.Compare(a.Tool, b.Tool)
			}
			return cmp.Compare(a.Device, b.Device)
		})
		for _, row := range rows {
			history, prints := row.History, row.Prints
			if len(history) == 0 && len(prints) == 0 {
				if !yield(row) {
					return
				}
				continue
			}
			row.Prints = nil
			for i := 0; i < len(history); i += 32 {
				row.History = history[i:min(i+32, len(history))]
				if !yield(row) {
					return
				}
			}
			row.History = nil
			for _, id := range slices.Sorted(maps.Keys(prints)) {
				row.Prints = map[string]openUsage{id: prints[id]}
				if !yield(row) {
					return
				}
			}
		}
	})
}

func positiveWeight(weight *float64) *float64 {
	if weight == nil || *weight <= 0 || math.IsNaN(*weight) || math.IsInf(*weight, 0) {
		return nil
	}
	return weight
}

func gcodeTools(tree connectorapi.ToolTree, tool connectorapi.ToolID) []int {
	var numbers []int
	for number, mapped := range tree.GCodeToolMap {
		if number >= 0 && mapped == tool {
			numbers = append(numbers, number)
		}
	}
	id := string(tool)
	if number, err := strconv.Atoi(id[strings.LastIndexByte(id, '.')+1:]); err == nil {
		if _, mapped := tree.GCodeToolMap[number]; !mapped && tree.Resolve(number) == tool {
			numbers = append(numbers, number)
		}
	}
	slices.Sort(numbers)
	return numbers
}

type change struct {
	Correction *correctionRequest `json:"-"`
	Device     string             `json:"device"`
	Tool       string             `json:"tool"`
	SpoolID    int                `json:"spool_id"`
	Resolve    bool               `json:"resolve"`
	Retry      bool               `json:"retry,omitempty"`
	Book       bool               `json:"book"`
	Print      string             `json:"print,omitempty"`
	Version    *uint64            `json:"version"`
	Revision   *uint64            `json:"assignment_version,omitempty"`
	Source     string             `json:"source,omitempty"`
}

type positionVersionRequest struct {
	Device  string  `json:"device"`
	Tool    string  `json:"tool"`
	Version *uint64 `json:"version"`
}

func readPositionChange(w http.ResponseWriter, r *http.Request, action string) (change, bool) {
	const limit = 4096
	switch action {
	case "assignment":
		var input struct {
			positionVersionRequest
			SpoolID  *int    `json:"spool_id"`
			Revision *uint64 `json:"assignment_version,omitempty"`
			Source   string  `json:"source,omitempty"`
		}
		if !httpapi.DecodeJSON(w, r, limit, &input) || input.SpoolID == nil {
			return change{}, false
		}
		return change{Device: input.Device, Tool: input.Tool, Version: input.Version,
			SpoolID: *input.SpoolID, Revision: input.Revision, Source: input.Source}, true
	case "corrections":
		var input struct {
			positionVersionRequest
			correctionRequest
		}
		if !httpapi.DecodeJSON(w, r, limit, &input) || input.Job == "" || input.Section <= 0 ||
			input.From <= 0 || input.To <= 0 || input.From == input.To {
			return change{}, false
		}
		return change{Device: input.Device, Tool: input.Tool, Version: input.Version, Correction: &input.correctionRequest}, true
	case "bookings":
		var input struct {
			positionVersionRequest
			SpoolID *int   `json:"spool_id"`
			Print   string `json:"print,omitempty"`
		}
		if !httpapi.DecodeJSON(w, r, limit, &input) || input.SpoolID == nil {
			return change{}, false
		}
		return change{Device: input.Device, Tool: input.Tool, Version: input.Version,
			SpoolID: *input.SpoolID, Print: input.Print, Book: true}, true
	case "acknowledge", "retry":
		var input positionVersionRequest
		ok := httpapi.DecodeJSON(w, r, limit, &input)
		return change{Device: input.Device, Tool: input.Tool, Version: input.Version, Resolve: true, Retry: action == "retry"}, ok
	default:
		var input change
		ok := httpapi.DecodeJSON(w, r, limit, &input)
		return input, ok
	}
}

func (m *module) canOperate(ctx context.Context, principal, device string) bool {
	if principal == "" {
		return false
	}
	decision, err := m.access.Check(ctx, accessapi.CheckParams{
		Subject: principal, Action: "operate", ObjectType: "device", ObjectID: device,
	})
	if err != nil {
		logFailure("access_check_failed", err, "action=operate device=%q", device)
	}
	return err == nil && decision.Allowed
}

func (m *module) assign(w http.ResponseWriter, r *http.Request) {
	m.changePosition(w, r, "")
}

func (m *module) positionAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { m.changePosition(w, r, action) }
}

func (m *module) changePosition(w http.ResponseWriter, r *http.Request, action string) {
	s := m.spool.Load()
	if s == nil || s.invalid {
		httpapi.Problem(w, 503, "The Spoolman address is missing from the extension settings.")
		return
	}
	body, valid := readPositionChange(w, r, action)
	if !valid || body.Device == "" || body.Tool == "" || body.SpoolID < 0 || body.Version == nil ||
		(body.Resolve && (body.Book || body.SpoolID != 0)) || (body.Book && body.SpoolID == 0) ||
		(body.Retry && !body.Resolve) ||
		(body.Print != "" && !body.Book) ||
		(body.Source != "" && (body.Source != "preflight" || body.Book || body.Resolve || body.SpoolID == 0)) {
		httpapi.Problem(w, 400, "Invalid spool assignment request.")
		return
	}
	ctx := r.Context()
	principal := routesapi.PrincipalOf(r)
	if !m.canOperate(ctx, principal, body.Device) {
		httpapi.Problem(w, 403, "Permission to operate this printer is required.")
		return
	}
	key := assignmentKey(s, body.Device, body.Tool)
	unlock := m.lockPosition(key)
	defer unlock()
	full := body.Correction != nil
	a, err := s.loadParts(ctx, key, full, full)
	if err == nil && s.database != nil && body.Resolve && a.Correction != nil {
		a, err = s.loadParts(ctx, key, true, true)
	}
	if err != nil {
		httpapi.Problem(w, 503, "The spool assignment could not be loaded.")
		return
	}
	a.ScopeID, a.DeviceID, a.ToolID = endpointID(s.seed()), body.Device, body.Tool
	stale := a.Version != *body.Version
	if !body.Book && !body.Resolve && body.Revision != nil {
		stale = a.Revision != *body.Revision
	}
	if stale || m.spool.Load() != s {
		httpapi.Problem(w, 409, "The spool assignment or booking has changed. Refresh the view.")
		return
	}
	if body.Correction != nil || body.Resolve && a.Correction != nil {
		s.correctSection(w, ctx, key, a, body)
		return
	}
	if body.Resolve {
		m.resolvePositionBooking(w, ctx, s, key, a, body)
		return
	}

	mm := a.Unassigned
	if body.Book {
		if body.Print != "" {
			mm = a.Prints[body.Print].MM
		}
		if a.Pending > 0 || mm <= 0 {
			httpapi.Problem(w, 409, "There is no unassigned usage to book.")
			return
		}
	} else {
		if a.Pending > 0 {
			httpapi.Problem(w, 409, "Resolve the pending booking first.")
			return
		}
		if body.SpoolID == a.SpoolID {
			httpapi.JSONResponse(w, map[string]bool{"saved": true})
			return
		}
	}
	// Serialize selection and the persisted intent with archival of this spool.
	// Release before sending any debit, including a debit to the same spool.
	var releaseSpool func()
	if !body.Resolve && body.SpoolID > 0 {
		releaseSpool = s.lockSpool(body.SpoolID)
		defer func() {
			if releaseSpool != nil {
				releaseSpool()
			}
		}()
		var selected spool
		if err := s.request(ctx, http.MethodGet, fmt.Sprintf("/%d", body.SpoolID), nil, &selected); err != nil {
			logFailure("assignment_spool_read_failed", err, "device=%q tool=%q spool=%d", body.Device, body.Tool, body.SpoolID)
			httpapi.Problem(w, 422, "This active spool could not be loaded from Spoolman.")
			return
		}
		if selected.Archived || selected.ID != body.SpoolID {
			log.Printf("Spoolman event=assignment_spool_unavailable device=%q tool=%q spool=%d archived=%t",
				body.Device, body.Tool, body.SpoolID, selected.Archived)
			httpapi.Problem(w, 422, "This active spool could not be loaded from Spoolman.")
			return
		}
		s.rememberMass(selected)
	}
	previousSpool := a.SpoolID
	source := body.Source
	if source == "" {
		source = "tool_assignment"
	}
	if body.Book {
		m.bookPositionUsage(w, ctx, s, key, a, body, mm, func() { releaseSpool(); releaseSpool = nil })
		return
	}
	a, ok := m.validatePositionSwitch(w, ctx, principal, body, a)
	if !ok {
		return
	}

	a.Version++
	if err := s.saveContext(ctx, key, a, true); err != nil {
		httpapi.Problem(w, 503, "The spool assignment could not be saved.")
		return
	}
	if releaseSpool != nil {
		releaseSpool()
		releaseSpool = nil
		m.wakeEndpoint()
	}
	if a.Pending > 0 {
		if err := s.finishBooking(context.WithoutCancel(ctx), key, a); err != nil {
			if errors.Is(err, errBookingQueued) {
				httpapi.JSONResponse(w, map[string]bool{"saved": true})
				return
			}
			logFailure("assignment_saved_booking_needs_review", err, "device=%q tool=%q old_spool=%d new_spool=%d source=%s usage=%q",
				body.Device, body.Tool, previousSpool, a.SpoolID, source, s.usageLabel(previousSpool, a.Pending))
			httpapi.CodedProblem(w, 502, "CHANGE_BOOKING_REVIEW", "The assignment was saved. Check the deduction for the previous spool.")
			return
		}
	}
	log.Printf("Spoolman event=assignment_saved device=%q tool=%q old_spool=%d new_spool=%d source=%s",
		body.Device, body.Tool, previousSpool, a.SpoolID, source)
	if a.Pending > 0 && !s.quietBookings {
		log.Printf("Spoolman event=switch_booking device=%q tool=%q spool=%d usage=%q",
			body.Device, body.Tool, previousSpool, s.usageLabel(previousSpool, a.Pending))
	}
	httpapi.JSONResponse(w, map[string]bool{"saved": true})
}
