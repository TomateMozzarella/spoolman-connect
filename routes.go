package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/accessapi"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
)

type position struct {
	Device      string  `json:"device"`
	Name        string  `json:"name"`
	Model       string  `json:"model,omitempty"`
	Tool        string  `json:"tool"`
	Connected   bool    `json:"connected"`
	GCodeTools  []int   `json:"gcode_tools,omitempty"`
	HasOdometer bool    `json:"has_odometer"`
	Printing    bool    `json:"printing"`
	SpoolID     int     `json:"spool_id"`
	Pending     float64 `json:"pending_mm"`
	Version     uint64  `json:"version"`
}

func (m *module) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /positions", m.listPositions)
	mux.HandleFunc("GET /spools", m.listSpools)
	mux.HandleFunc("GET /print-policy", func(w http.ResponseWriter, _ *http.Request) {
		jsonResponse(w, map[string]bool{"confirm": m.confirm.Load()})
	})
	mux.HandleFunc("POST /positions", m.assign)
	return mux
}

func jsonResponse(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}

func problem(w http.ResponseWriter, status int, detail string) {
	codedProblem(w, status, "REQUEST_FAILED", detail)
}

func codedProblem(w http.ResponseWriter, status int, code, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type": "about:blank", "title": http.StatusText(status), "status": status,
		"detail": detail, "code": "spoolman-connect/" + code,
	})
}

func (m *module) listSpools(w http.ResponseWriter, r *http.Request) {
	s := m.spool.Load()
	if s == nil {
		codedProblem(w, 409, "UNCONFIGURED", "Set the Spoolman address in extension settings.")
		return
	}
	if s.invalid {
		codedProblem(w, 422, "INVALID_URL", "Enter a valid HTTP or HTTPS address.")
		return
	}
	spools := []spool{}
	if err := s.request(r.Context(), http.MethodGet, "?allow_archived=false", nil, &spools); err != nil {
		s.inventoryOK.Store(false)
		log.Printf("Spoolman inventory: %v", err)
		codedProblem(w, 502, "UPSTREAM", "The extension could not load inventory from Spoolman.")
		return
	}
	if !s.inventoryOK.Swap(true) {
		log.Printf("Spoolman: inventory reachable, %d active spools", len(spools))
	}
	jsonResponse(w, spools)
}

func (m *module) listPositions(w http.ResponseWriter, r *http.Request) {
	s := m.spool.Load()
	devices, err := m.devices(r.Context(), routesapi.PrincipalOf(r))
	if err != nil {
		problem(w, 503, "Die Druckerliste konnte nicht geladen werden.")
		return
	}
	rows := []position{}
	for _, d := range devices {
		printing := d.Connected && string(d.State["/state"]) == `"PRINTING"`
		tools := positions(d)
		tree := connectorapi.ReadTools(d.State)
		if len(tools) == 0 {
			rows = append(rows, position{Device: d.ID, Name: d.Name, Model: d.Model, Connected: d.Connected, Printing: printing})
		}
		for _, t := range tools {
			row := position{Device: d.ID, Name: d.Name, Model: d.Model, Tool: string(t.ID), Connected: d.Connected, Printing: printing, HasOdometer: readingFor(t) != nil}
			row.GCodeTools = gcodeTools(tree, t.ID)
			if s != nil && !s.invalid {
				a, err := s.load(assignmentKey(s, d.ID, row.Tool))
				if err != nil {
					problem(w, 503, "Die gespeicherten Rollenzuordnungen konnten nicht geladen werden.")
					return
				}
				row.SpoolID, row.Pending, row.Version = a.SpoolID, a.Pending, a.Version
			}
			rows = append(rows, row)
		}
	}
	jsonResponse(w, rows)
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
	Device  string `json:"device"`
	Tool    string `json:"tool"`
	SpoolID int    `json:"spool_id"`
	Resolve bool   `json:"resolve"`
	Version uint64 `json:"version"`
}

func (m *module) canOperate(ctx context.Context, principal, device string) bool {
	if principal == "" {
		return false
	}
	decision, err := m.access.Check(ctx, accessapi.CheckParams{
		Subject: principal, Action: "operate", ObjectType: "device", ObjectID: device,
	})
	return err == nil && decision.Allowed
}

func (m *module) assign(w http.ResponseWriter, r *http.Request) {
	s := m.spool.Load()
	if s == nil || s.invalid {
		problem(w, 503, "In den Erweiterungseinstellungen fehlt die Spoolman-Adresse.")
		return
	}
	var body change
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || dec.Decode(new(any)) != io.EOF ||
		body.Device == "" || body.Tool == "" || body.SpoolID < 0 {
		problem(w, 400, "Ungültige Rollenzuordnung.")
		return
	}
	ctx := r.Context()
	principal := routesapi.PrincipalOf(r)
	if !m.canOperate(ctx, principal, body.Device) {
		problem(w, 403, "Für diesen Drucker fehlt die Bedienberechtigung.")
		return
	}
	if !body.Resolve && body.SpoolID > 0 {
		var selected spool
		if err := s.request(ctx, http.MethodGet, fmt.Sprintf("/%d", body.SpoolID), nil, &selected); err != nil || selected.Archived || selected.ID != body.SpoolID {
			problem(w, 422, "Diese aktive Spoolman-Rolle konnte nicht geladen werden.")
			return
		}
	}
	m.writes.Lock()
	defer m.writes.Unlock()
	key := assignmentKey(s, body.Device, body.Tool)
	a, err := s.load(key)
	if err != nil {
		problem(w, 503, "Die Rollenzuordnung konnte nicht geladen werden.")
		return
	}
	if body.Resolve {
		if a.Pending <= 0 || a.Version != body.Version {
			problem(w, 409, "Die Buchung hat sich geändert. Aktualisiere die Ansicht.")
			return
		}
		a.Pending = 0
	} else {
		if a.Pending > 0 {
			problem(w, 409, "Kläre zuerst die offene Buchung.")
			return
		}
		if body.SpoolID == 0 && body.Version != 0 && a.Version != body.Version {
			problem(w, 409, "Die Zuordnung wurde seit dem letzten Laden geändert.")
			return
		}
		if body.SpoolID == a.SpoolID {
			jsonResponse(w, map[string]bool{"saved": true})
			return
		}
		d, err := m.fleet.Get(ctx, deviceapi.GetParams{ID: body.Device, Principal: principal})
		if err != nil || d.Retired {
			problem(w, 404, "Dieser Drucker ist nicht verfügbar.")
			return
		}
		a = assignment{SpoolID: body.SpoolID, Assigned: time.Now().UnixNano(), Version: a.Version}
		found := false
		for _, t := range positions(d) {
			if string(t.ID) == body.Tool {
				found = true
				if d.Connected {
					a.Baseline = readingFor(t)
				}
				break
			}
		}
		if a.SpoolID > 0 && !found {
			problem(w, 409, "Diese Filamentposition ist momentan nicht verfügbar.")
			return
		}
	}
	a.Version++
	if err := s.save(key, a); err != nil {
		problem(w, 503, "Die Rollenzuordnung konnte nicht gespeichert werden.")
		return
	}
	if body.Resolve {
		log.Printf("Spoolman: booking reviewed for printer %s, tool %s, spool #%d", body.Device, body.Tool, a.SpoolID)
	} else {
		log.Printf("Spoolman: printer %s, tool %s: spool assignment #%d (0 = unassigned)", body.Device, body.Tool, a.SpoolID)
	}
	jsonResponse(w, map[string]bool{"saved": true})
}
