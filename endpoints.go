package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"os"
	"time"

	"github.com/tomatemozzarella/spoolman-connect/internal/storage"
)

const endpointFile = "spoolman-endpoints.json"

type endpointRegistry struct {
	Active      string                   `json:"active"`
	Scopes      map[string]string        `json:"scopes"`
	Inventories map[string]inventoryMark `json:"inventories"`
}

type inventoryMark map[int]string

func (mark inventoryMark) matches(known inventoryMark) bool {
	matched := false
	for id, registered := range known {
		current, present := mark[id]
		if !present {
			continue
		}
		if current != registered {
			return false
		}
		matched = true
	}
	return matched
}

func endpointID(value string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(value))) }

func readEndpointRegistry(directory string) (endpointRegistry, error) {
	return loadEndpointRegistry(context.Background(), nil, directory)
}

func loadEndpointRegistry(ctx context.Context, db *storage.Store, directory string) (endpointRegistry, error) {
	registry := endpointRegistry{Scopes: make(map[string]string), Inventories: make(map[string]inventoryMark)}
	raw, err := readMetadataContext(ctx, db, directory, endpointFile)
	if errors.Is(err, os.ErrNotExist) {
		return registry, nil
	}
	if err != nil {
		return registry, err
	}
	if err = json.Unmarshal(raw, &registry); err != nil {
		return registry, err
	}
	if registry.Scopes == nil || registry.Inventories == nil {
		return registry, errors.New("invalid endpoint registry")
	}
	return registry, nil
}

// Spoolman IDs are local to a database. Registration times let us distinguish
// an address change from switching to a different inventory with overlapping IDs.
// Include archived spools and exclude mutable fields like weight and location.
func (s *spoolman) inventoryIdentity(ctx context.Context) (inventoryMark, error) {
	var rolls []spool
	if err := s.request(ctx, http.MethodGet, "?allow_archived=true", nil, &rolls); err != nil {
		return nil, err
	}
	mark := make(inventoryMark, len(rolls))
	for _, roll := range rolls {
		if roll.ID <= 0 || mark[roll.ID] != "" || roll.Registered.IsZero() {
			return nil, nil
		}
		mark[roll.ID] = roll.Registered.UTC().Format(time.RFC3339Nano)
	}
	return mark, nil
}

// Keep the original key seed so records and statistics remain available even
// for printers absent during migration. The seed belongs to this private
// registry and is never returned in API payloads or included in backups.
func (s *spoolman) bindEndpoint(ctx context.Context, directory string) error {
	registry, err := loadEndpointRegistry(ctx, s.database, directory)
	if err != nil {
		return err
	}
	id := endpointID(s.base)
	scope := registry.Scopes[id]
	if scope == "" {
		scope = s.base
		if len(registry.Scopes) > 0 {
			probe, cancel := context.WithTimeout(ctx, 3*time.Second)
			mark, err := s.inventoryIdentity(probe)
			cancel()
			if err != nil {
				return fmt.Errorf("verify changed Spoolman address: %w", err)
			}
			if len(mark) > 0 {
				// If several independent scopes contain an identical copy, prefer the
				// active scope. Otherwise bind only when the match is unambiguous.
				activeScope := registry.Scopes[registry.Active]
				switch {
				case mark.matches(registry.Inventories[endpointID(activeScope)]):
					scope = activeScope
				default:
					match := ""
					for _, candidate := range registry.Scopes {
						if !mark.matches(registry.Inventories[endpointID(candidate)]) {
							continue
						}
						if match != "" && match != candidate {
							match = ""
							break
						}
						match = candidate
					}
					if match != "" {
						scope = match
					}
				}
				if scope != s.base {
					verified, err := s.verifyAssignedInventory(ctx, registry, scope, mark)
					if err != nil {
						return err
					}
					if !verified {
						scope = s.base
					}
				}
				registry.Inventories[endpointID(scope)] = mark
			}
			if scope == s.base {
				log.Print("Spoolman event=endpoint_inventory_unmatched")
			} else {
				log.Print("Spoolman event=endpoint_inventory_migrated")
			}
		}
		registry.Scopes[id] = scope
	}
	s.keySeed = scope
	s.connectionID = id
	if registry.Active != id {
		registry.Active = id
		if err := updateMetadataContext(ctx, s.database, directory, endpointFile, registry); err != nil {
			return err
		}
	}
	if s.database != nil {
		profiles, err := s.database.Profiles(ctx, endpointID(s.seed()))
		if err != nil {
			return err
		}
		for _, p := range profiles {
			s.profiles.Store(p.ID, filamentProfile{gramsPerMM: p.GramsPerMM, material: p.Material, color: p.Color})
		}
	}
	return s.loadStatisticsGenerationContext(ctx)
}

// A checkpoint can predate an assignment. A matching inventory alone is
// insufficient if the checkpoint never observed one of its assigned spool IDs.
func (s *spoolman) verifyAssignedInventory(ctx context.Context, registry endpointRegistry, scope string, current inventoryMark) (bool, error) {
	known := registry.Inventories[endpointID(scope)]
	verified := func(id int) bool { return id == 0 || known[id] != "" && current[id] == known[id] }
	heads, err := s.positionHeads(ctx)
	if err != nil {
		return false, err
	}
	for _, state := range heads {
		if other := registry.Scopes[state.ConnectionID]; other != "" && other != scope {
			continue
		}
		for _, m := range state.Measured {
			if !verified(m.SpoolID) {
				return false, nil
			}
		}
		if !verified(state.SpoolID) ||
			state.Correction != nil && (!verified(state.Correction.From) || !verified(state.Correction.To)) ||
			state.Pending > 0 && (state.DebitSpool() <= 0 || !verified(state.DebitSpool())) {
			return false, nil
		}
	}
	return true, nil
}

func (m *module) wakeEndpoint() {
	select {
	case m.endpointWake <- struct{}{}:
	default:
	}
}

func (m *module) observeEndpoint(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	var lastSpool *spoolman
	var lastMark inventoryMark
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.endpointWake:
		case <-ticker.C:
		}
		s := m.spool.Load()
		if s == nil || s.invalid {
			continue
		}
		probe, cancel := context.WithTimeout(ctx, 5*time.Second)
		mark, err := s.inventoryIdentity(probe)
		cancel()
		if err != nil || len(mark) == 0 {
			continue
		}
		if lastSpool == s && maps.Equal(lastMark, mark) {
			continue
		}
		if err := m.rememberInventoryContext(ctx, s, mark); err != nil {
			logFailure("endpoint_identity_save_failed", err, "")
		} else {
			lastSpool, lastMark = s, mark
		}
	}
}

func (m *module) rememberInventory(s *spoolman, mark inventoryMark) error {
	return m.rememberInventoryContext(context.Background(), s, mark)
}
func (m *module) rememberInventoryContext(ctx context.Context, s *spoolman, mark inventoryMark) error {
	m.writes.Lock()
	defer m.writes.Unlock()
	if m.spool.Load() != s {
		return nil
	}
	registry, err := loadEndpointRegistry(ctx, s.database, m.dataDirectory)
	if err != nil {
		return err
	}
	scope := endpointID(s.seed())
	if maps.Equal(registry.Inventories[scope], mark) {
		return nil
	}
	registry.Inventories[scope] = mark
	return updateMetadataContext(ctx, s.database, m.dataDirectory, endpointFile, registry)
}
