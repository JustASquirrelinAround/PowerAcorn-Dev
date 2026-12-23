package web

import (
	"encoding/json"
	"maps"
)

func (s *Server) exportSettings(settings operationSettings) (settingsBackup, error) {
	s.names.mu.Lock()
	defer s.names.mu.Unlock()
	s.inventory.mu.Lock()
	defer s.inventory.mu.Unlock()
	b := settingsBackup{Version: 2, Settings: settings}
	var err error
	b.Names, err = s.names.load()
	if err == nil {
		b.Inventory, err = s.inventory.load()
	}
	return b, err
}

func (b settingsBackup) valid() bool {
	if !b.Settings.complete() {
		return false
	}
	if b.Version == 1 {
		return b.Names == nil && b.Inventory == nil
	}
	if b.Version != 2 || len(b.Names) > maxNames || len(b.Inventory) > maxInventory {
		return false
	}
	validID := func(id string) bool { return id != "" && len(id) <= 128 && printable(id) }
	for id, name := range b.Names {
		if !validID(id) || !validUPSName(name) {
			return false
		}
	}
	seen := map[string]bool{}
	for _, d := range b.Inventory {
		if seen[d.ID] || !validID(d.ID) || hardwareLabel(d.Manufacturer) != d.Manufacturer || hardwareLabel(d.Model) != d.Model || hardwareLabel(d.Driver) != d.Driver {
			return false
		}
		seen[d.ID] = true
	}
	return true
}

// Caller holds both store locks. Existing local labels and hardware win.
func (s *Server) mergeInventory(b *settingsBackup) bool {
	names, err := s.names.load()
	if err != nil {
		return false
	}
	if b.Names == nil {
		b.Names = map[string]string{}
	}
	maps.Copy(b.Names, names)
	local, err := s.inventory.load()
	if err != nil {
		return false
	}
	seen := map[string]bool{}
	for _, d := range local {
		seen[d.ID] = true
	}
	for _, d := range b.Inventory {
		if !seen[d.ID] {
			local = append(local, d)
		}
	}
	sortInventory(local)
	b.Inventory = local
	if !b.valid() {
		return false
	}
	for _, v := range []any{b.Names, b.Inventory} {
		if raw, err := json.Marshal(v); err != nil || len(raw) >= maxStateFile {
			return false
		}
	}
	return true
}
