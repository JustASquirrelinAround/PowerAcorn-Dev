package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
)

const inventoryFile = "ups-inventory.json"
const maxInventory = 128
const maxImportDevices = 64

type inventoryDevice struct {
	ID           string `json:"id"`
	Manufacturer string `json:"manufacturer,omitempty"`
	Model        string `json:"model,omitempty"`
	Driver       string `json:"driver,omitempty"`
}

type inventoryStore struct {
	dir string
	mu  sync.Mutex
}

// load is called with the inventory lock held.
func (store *inventoryStore) load() ([]inventoryDevice, error) {
	records := []inventoryDevice{}
	if err := readState(store.dir, inventoryFile, &records); err != nil {
		return nil, err
	}
	if records == nil || len(records) > maxInventory {
		return nil, errors.New("invalid UPS inventory")
	}
	return records, nil
}

func (store *inventoryStore) save(devices []inventoryDevice) ([]inventoryDevice, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	records, err := store.load()
	if err != nil {
		return nil, err
	}
	for _, device := range devices {
		index := slices.IndexFunc(records, func(existing inventoryDevice) bool { return existing.ID == device.ID })
		if index < 0 {
			records = append(records, device)
		} else {
			records[index] = device
		}
	}
	if len(records) > maxInventory {
		return nil, errors.New("UPS inventory limit reached")
	}
	sortInventory(records)
	return records, writeState(store.dir, inventoryFile, records)
}

func sortInventory(devices []inventoryDevice) {
	slices.SortFunc(devices, func(a, b inventoryDevice) int { return strings.Compare(a.ID, b.ID) })
}

func hardwareLabel(value string) string {
	if len(value) <= 48 && printable(value) {
		return value
	}
	return ""
}

func (s *Server) importCandidates(ctx context.Context) ([]inventoryDevice, bool) {
	snap, err := s.read(ctx)
	if err != nil || snap.Source != "nut" || snap.Quality != "fresh" {
		return nil, false
	}
	devices := make([]inventoryDevice, 0, len(snap.Devices))
	for _, ups := range snap.Devices {
		if ups.Remote || !ups.HasReadings() {
			continue
		}
		devices = append(devices, inventoryDevice{
			ID: ups.ID, Manufacturer: hardwareLabel(ups.Details["ups.mfr"]),
			Model: hardwareLabel(ups.Details["ups.model"]), Driver: hardwareLabel(ups.Details["driver.name"]),
		})
	}
	sortInventory(devices)
	return devices, true
}

// The review binds the reported identities and hardware details to the import. Telemetry can change during review.
func importReview(devices []inventoryDevice) string {
	data, _ := json.Marshal(devices)
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func (s *Server) upsInventory(w http.ResponseWriter, r *http.Request) {
	if s.password == nil {
		http.NotFound(w, r)
		return
	}
	if !s.valid(r) {
		problem(w, "Sign in again and retry this action.", http.StatusUnauthorized)
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/v1/ups-inventory":
		s.inventory.mu.Lock()
		records, err := s.inventory.load()
		s.inventory.mu.Unlock()
		if err != nil {
			log.Printf("read UPS inventory: %v", err)
			problem(w, "Could not load UPS inventory", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(records)
	case r.Method == http.MethodGet:
		devices, current := s.importCandidates(r.Context())
		if !current {
			problem(w, "Wait for current readings from the local NUT server, then scan again.", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			Devices []inventoryDevice `json:"devices"`
			Review  string            `json:"review"`
		}{devices, importReview(devices)})
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/ups-inventory":
		s.forgetUPS(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/nut-import":
		s.saveImportedDevices(w, r)
	default:
		problem(w, "Method denied", http.StatusMethodNotAllowed)
	}
}

func (s *Server) saveImportedDevices(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != "https://"+r.Host {
		problem(w, "PowerAcorn could not verify this request. Reopen the page and try again.", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		problem(w, "Could not read the selected devices. Scan again and select the devices to import.", http.StatusBadRequest)
		return
	}
	ids := r.PostForm["id"]
	if len(ids) == 0 || len(ids) > maxImportDevices || len(r.PostForm.Get("review")) != sha256.Size*2 {
		problem(w, "Review and select the UPS devices to import.", http.StatusBadRequest)
		return
	}
	devices, current := s.importCandidates(r.Context())
	if !current || r.PostForm.Get("review") != importReview(devices) {
		problem(w, "The local NUT inventory changed or is unavailable. Scan again before importing.", http.StatusConflict)
		return
	}
	available := make(map[string]inventoryDevice, len(devices))
	for _, device := range devices {
		available[device.ID] = device
	}
	selected := make([]inventoryDevice, 0, len(ids))
	for _, id := range ids {
		device, ok := available[id]
		if !ok {
			problem(w, "Select each UPS once from the current review.", http.StatusBadRequest)
			return
		}
		selected = append(selected, device)
		delete(available, id)
	}
	records, err := s.inventory.save(selected)
	if err != nil {
		log.Printf("save UPS inventory: %v", err)
		problem(w, "Could not save the selected UPS devices. Check disk space on the PowerAcorn host before trying again.", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(records)
}

// Forget only the reviewed offline inventory record. Live monitoring,
// names, maintenance records and policies are independent.
func (s *Server) forgetUPS(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Device   inventoryDevice `json:"device"`
		Password string          `json:"password"`
	}
	if !checkOrigin(w, r) || !requestJSON(w, r, 4096, &input) {
		return
	}
	if input.Device.ID == "" {
		problem(w, "Select a saved UPS.", http.StatusBadRequest)
		return
	}
	if !s.reauthenticate(w, r, input.Password) {
		return
	}
	s.inventory.mu.Lock()
	defer s.inventory.mu.Unlock()
	records, err := s.inventory.load()
	if err == nil {
		i := slices.Index(records, input.Device)
		if i < 0 {
			problem(w, "The inventory changed. Reopen UPS devices to review the saved details.", http.StatusConflict)
			return
		}
		records = slices.Delete(records, i, i+1)
		err = writeState(s.inventory.dir, inventoryFile, records)
	}
	if err != nil {
		problem(w, "Could not update the saved inventory.", http.StatusServiceUnavailable)
		return
	}
	s.audit(r, "forget-ups", true)
	writeJSON(w, records)
}
