package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"poweracorn/internal/protection"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"time"

	"poweracorn/internal/history"
)

const (
	settingsPath = "/api/v1/operations-settings"
	backupPath   = "/api/v1/operations-settings/backup"
	restorePath  = "/api/v1/operations-settings/restore"
	settingsFile = "operations-settings.json"
	maxSettings  = 64
)

type batteryRecord struct {
	Installed string `json:"installed"`
	Review    string `json:"review"`
}

type protectedDevice struct {
	Router    *bool                 `json:"router,omitempty"`
	Threshold *protection.Threshold `json:"threshold,omitempty"`
	Address   string                `json:"address"`
	UPS       string                `json:"ups"`
	Adapter   string                `json:"adapter"`
	SSH       *sshSettings          `json:"ssh,omitempty"`
}

type shutdownDraft struct {
	SecondSupply string   `json:"secondSupply,omitempty"`
	Urgent       bool     `json:"urgent,omitempty"`
	Additional   []string `json:"additional,omitempty"`
	Work         int      `json:"work,omitempty"`
	Reserve      int      `json:"reserve,omitempty"`
	Target       string   `json:"target"`
	Trigger      string   `json:"trigger,omitempty"`
	Runtime      int      `json:"runtime,omitempty"`
	Charge       int      `json:"charge,omitempty"`
	Elapsed      int      `json:"elapsed,omitempty"`
}

func (draft shutdownDraft) validTrigger() bool {
	if (draft.Work != 0 || draft.Reserve != 0) && (draft.Work < 1 || draft.Reserve < 1 || draft.Work > 120 || draft.Reserve > 120) {
		return false
	}
	if draft.SecondSupply != "" {
		work, reserve := draft.Work, draft.Reserve
		if work == 0 {
			work, reserve = 3, 2
		}
		if draft.Urgent || ((draft.Trigger == "" || draft.Trigger == "runtime") && draft.Runtime <= work+reserve) {
			return false
		}
	}
	switch draft.Trigger {
	case "", "runtime":
		return draft.Runtime >= 1 && draft.Runtime <= 120 && draft.Charge == 0 && draft.Elapsed == 0
	case "charge":
		return draft.Charge >= 1 && draft.Charge <= 100 && draft.Runtime == 0 && draft.Elapsed == 0
	case "low-battery":
		return draft.Runtime == 0 && draft.Charge == 0 && draft.Elapsed == 0
	case "time-on-battery":
		return draft.Elapsed >= 1 && draft.Elapsed <= 120 && draft.Runtime == 0 && draft.Charge == 0
	default:
		return false
	}
}

type recoveryDraft struct {
	SecondSupply string   `json:"secondSupply,omitempty"`
	Additional   []string `json:"additional,omitempty"`
	Target       string   `json:"target"`
	Charge       int      `json:"charge"`
	Stability    int      `json:"stability"`
}

// This file is owned by the web service. It has no credentials or arming fields.
type operationSettings struct {
	Batteries     map[string]batteryRecord   `json:"batteries"`
	Devices       map[string]protectedDevice `json:"devices"`
	Shutdown      map[string]shutdownDraft   `json:"shutdown"`
	Recovery      map[string]recoveryDraft   `json:"recovery"`
	Notifications []string                   `json:"notifications"`
}

// UnmarshalJSON distinguishes an explicitly empty settings document from a
// partial replacement. Only a missing state file may start with default values.
func (data *operationSettings) UnmarshalJSON(raw []byte) error {
	type document operationSettings
	var decoded document
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&decoded); err != nil {
		return err
	}
	if !operationSettings(decoded).complete() {
		return errors.New("incomplete operations settings")
	}
	*data = operationSettings(decoded)
	return nil
}

func (data operationSettings) complete() bool {
	return data.Batteries != nil && data.Devices != nil && data.Shutdown != nil &&
		data.Recovery != nil && data.Notifications != nil
}

type settingsStore struct {
	dir string
	mu  sync.Mutex
}

type settingsRevision struct {
	Revision string            `json:"revision"`
	Settings operationSettings `json:"settings"`
}

type settingsBackup struct {
	Names     map[string]string `json:"names,omitempty"`
	Inventory []inventoryDevice `json:"inventory,omitempty"`
	Version   int               `json:"version"`
	Settings  operationSettings `json:"settings"`
}

var upsIdentifier = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
var addressLabel = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)

func validAddress(value string) bool {
	if addr, err := netip.ParseAddr(value); err == nil {
		return addr.Zone() == ""
	}
	if len(value) > 253 {
		return false
	}
	for _, part := range strings.Split(value, ".") {
		if !addressLabel.MatchString(part) {
			return false
		}
	}
	return true
}

func validDate(value string) bool {
	if value == "" {
		return true
	}
	parsed, err := time.Parse(time.DateOnly, value)
	return err == nil && parsed.Year() >= 1970 && parsed.Format(time.DateOnly) == value
}

func normalizeMap[K comparable, V any](data map[K]V) map[K]V {
	if data == nil {
		return make(map[K]V)
	}
	return data
}

func (data *operationSettings) validate() error {
	data.Batteries = normalizeMap(data.Batteries)
	data.Devices = normalizeMap(data.Devices)
	data.Shutdown = normalizeMap(data.Shutdown)
	data.Recovery = normalizeMap(data.Recovery)
	if data.Notifications == nil {
		data.Notifications = []string{}
	}
	if len(data.Batteries) > maxSettings || len(data.Devices) > maxSettings || len(data.Shutdown) > maxSettings || len(data.Recovery) > maxSettings {
		return errors.New("Save up to 64 entries in each section. Remove unused entries before adding more.")
	}
	for id, record := range data.Batteries {
		if !upsIdentifier.MatchString(id) || !validDate(record.Installed) || !validDate(record.Review) ||
			(record.Review != "" && record.Installed != "" && record.Review < record.Installed) {
			return errors.New("Check the battery dates. The review date must be on or after installation.")
		}
	}
	for name, device := range data.Devices {
		if strings.TrimSpace(name) == "" || name != strings.TrimSpace(name) || !validUPSName(name) ||
			!validAddress(device.Address) || !upsIdentifier.MatchString(device.UPS) || (device.Adapter != "native-nut" && device.Adapter != "ssh") {
			return errors.New("Enter a device name and valid host name or IP address, then select a UPS and a planned connection method.")
		}
		if device.Threshold != nil && (!device.Threshold.Valid() || device.Adapter != "ssh") {
			return errors.New("Choose when this device should shut down.")
		}
		if device.SSH != nil {
			if ip, err := netip.ParseAddr(device.SSH.IP); err == nil {
				device.SSH.IP = ip.String()
			}
		}
		if device.SSH != nil && (device.Adapter != "ssh" || !device.SSH.valid()) {
			return errors.New("Check the private IPv4 or IPv6 address, SSH port, username and command. For sudo -S, use an absolute command path.")
		}
	}
	validGroup := func(ups, second, target string, additional []string) bool {
		if second != "" && (!upsIdentifier.MatchString(second) || second == ups) {
			return false
		}
		seen := map[string]bool{}
		for _, name := range append([]string{target}, additional...) {
			if seen[name] || ups == "" || data.Devices[name].UPS != ups {
				return false
			}
			seen[name] = true
		}
		return true
	}
	for ups, draft := range data.Shutdown {
		if !validGroup(ups, draft.SecondSupply, draft.Target, draft.Additional) {
			return errors.New("Choose distinct shutdown targets powered by the same UPS and a different second supply.")
		}
		if device, exists := data.Devices[draft.Target]; !exists || device.UPS != ups || !draft.validTrigger() {
			return errors.New("Choose a device mapped to this UPS and a valid shutdown trigger. Runtime, time on battery and both time estimates accept 1 to 120 minutes. Charge accepts 1 to 100%.")
		}
	}
	for ups, draft := range data.Recovery {
		if !validGroup(ups, draft.SecondSupply, draft.Target, draft.Additional) {
			return errors.New("Choose distinct power-on targets powered by the same UPS and a different second supply.")
		}
		if device, exists := data.Devices[draft.Target]; !exists || device.UPS != ups || draft.Charge < 1 || draft.Charge > 100 || draft.Stability < 1 || draft.Stability > 120 {
			return errors.New("Choose a device mapped to this UPS, a minimum charge of 1 to 100%, and a minimum time on utility power of 1 to 120 minutes.")
		}
	}
	seen := map[string]bool{}
	for _, kind := range data.Notifications {
		if !history.ValidKind(kind) {
			return errors.New("Choose event types from the list on Notifications.")
		}
		if seen[kind] {
			return errors.New("Choose each event type once.")
		}
		seen[kind] = true
	}
	return nil
}

// load runs under the store mutex.
func (store *settingsStore) load() (settingsRevision, error) {
	var data operationSettings
	if err := readState(store.dir, settingsFile, &data); err != nil {
		return settingsRevision{}, err
	}
	if err := data.validate(); err != nil {
		return settingsRevision{}, err
	}
	return settingVersion(data), nil
}

func settingVersion(settings operationSettings) settingsRevision {
	data, _ := json.Marshal(settings)
	digest := sha256.Sum256(data)
	return settingsRevision{Revision: hex.EncodeToString(digest[:]), Settings: settings}
}

func requestJSON(w http.ResponseWriter, r *http.Request, limit int64, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil || decoder.Decode(new(any)) != io.EOF {
		problem(w, "Could not read the request. Reload the page and check your entries before trying again.", http.StatusBadRequest)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(data)
}

func (s *Server) operationSettings(w http.ResponseWriter, r *http.Request) {
	if !s.installedAdmin(w, r) {
		return
	}
	if r.Method == http.MethodGet && r.URL.Path != restorePath {
		s.settings.mu.Lock()
		current, err := s.settings.load()
		s.settings.mu.Unlock()
		if err != nil {
			problem(w, "Could not load saved settings. Select Reload settings to try again.", http.StatusServiceUnavailable)
			return
		}
		if r.URL.Path == backupPath {
			w.Header().Set("Content-Disposition", `attachment; filename="poweracorn-operations.json"`)
			backup, err := s.exportSettings(current.Settings)
			if err != nil {
				problem(w, "Could not load the saved UPS names and inventory.", 503)
				return
			}
			writeJSON(w, backup)
		} else {
			writeJSON(w, current)
		}
		return
	}
	if r.Method != http.MethodPost || r.URL.Path == backupPath {
		problem(w, "Method denied", http.StatusMethodNotAllowed)
		return
	}
	if !checkOrigin(w, r) {
		return
	}
	var migration settingsBackup
	var update struct {
		settingsRevision
		Edit *deviceEdit `json:"edit,omitempty"`
	}
	if r.URL.Path == restorePath {
		var input struct {
			Revision string         `json:"revision"`
			Backup   settingsBackup `json:"backup"`
			Password string         `json:"password"`
		}
		if !requestJSON(w, r, 4*maxStateFile, &input) {
			return
		}
		if !input.Backup.valid() {
			problem(w, "Choose a valid PowerAcorn settings backup (version 1 or 2).", http.StatusBadRequest)
			return
		}
		if !s.reauthenticate(w, r, input.Password) {
			return
		}
		migration = input.Backup
		update.settingsRevision = settingsRevision{Revision: input.Revision, Settings: input.Backup.Settings}
	} else if !requestJSON(w, r, maxStateFile, &update) {
		return
	}
	if !update.Settings.complete() {
		problem(w, "Include all operations settings before saving.", http.StatusBadRequest)
		return
	}
	if err := update.Settings.validate(); err != nil {
		problem(w, err.Error(), http.StatusBadRequest)
		return
	}
	if raw, err := json.Marshal(update.Settings); err != nil || len(raw) >= maxStateFile {
		problem(w, "Settings exceed the storage limit.", 400)
		return
	}
	s.settings.mu.Lock()
	defer s.settings.mu.Unlock()
	current, err := s.settings.load()
	if err != nil {
		problem(w, "Could not load saved settings. Select Reload settings to try again.", http.StatusServiceUnavailable)
		return
	}
	if current.Revision != update.Revision {
		problem(w, "Operations settings changed. Reload them and review your changes.", http.StatusConflict)
		return
	}
	for ups, draft := range update.Settings.Shutdown {
		if reflect.DeepEqual(current.Settings.Shutdown[ups], draft) {
			continue
		}
		if draft.Trigger != "" && draft.Trigger != "runtime" {
			continue
		}
		work, reserve := draft.Work, draft.Reserve
		if work == 0 {
			work, reserve = 3, 2
		}
		if draft.Runtime <= reserve || (!draft.Urgent && draft.Runtime <= work+reserve) {
			problem(w, "Set runtime above the host reserve and device shutdown time, or choose the short runtime option and leave the host reserve intact.", 400)
			return
		}
	}
	lock, lockErr := lockSettings(s.settings.dir)
	if lockErr != nil {
		problem(w, "Settings busy. Retry after the current operation.", 409)
		return
	}
	defer lock.Close()
	var cleanup credentialRemoval
	if edit := update.Edit; edit != nil && edit.Remove {
		_, exists := current.Settings.Devices[edit.From]
		_, retained := update.Settings.Devices[edit.From]
		if !exists || retained || *edit != (deviceEdit{From: edit.From, Remove: true}) || len(update.Settings.Devices)+1 != len(current.Settings.Devices) {
			problem(w, "Reload and select one device to remove.", 409)
			return
		}
		for name, d := range update.Settings.Devices {
			if !reflect.DeepEqual(d, current.Settings.Devices[name]) {
				problem(w, "Save other device edits separately.", 409)
				return
			}
		}
		cleanup.name = edit.From
		update.Edit = nil
	}
	move, ok := s.prepareMove(w, r, current.Settings, update.Settings, update.Edit, current.Revision)
	if !ok {
		return
	}
	if !s.checkRemovedSSHBindings(w, r, current.Settings.Devices, update.Settings.Devices, move, &cleanup) {
		return
	}
	committed := false
	if move != nil {
		defer func() { move.finish(s, r, committed) }()
		if !move.start(s, w, r, update.Edit.SSHPassword) {
			return
		}
		if move.before.Account.User != "" {
			update.Edit.move = move
		}
	}
	if migration.Version == 2 {
		s.names.mu.Lock()
		defer s.names.mu.Unlock()
		s.inventory.mu.Lock()
		defer s.inventory.mu.Unlock()
		if !s.mergeInventory(&migration) {
			problem(w, "Could not merge the UPS inventory. Check existing records and storage limits.", 409)
			return
		}
	}
	changed, off, ok := s.syncDevices(w, r, current.Settings, update.Settings, update.Edit)
	if !ok {
		return
	}
	if err := writeState(s.settings.dir, settingsFile, update.Settings); err != nil {
		if changed != "" {
			result, stopErr := s.DeviceControl(context.WithoutCancel(r.Context()), protection.Request{Action: protection.TurnOff, Names: []string{changed}})
			if stopErr != nil || result.Conflict || result.Devices[changed].Enabled {
				problem(w, "Could not save settings or confirm that shutdown stopped. Reload and check this device immediately.", 503)
				return
			}
			problem(w, "Could not save settings. Shutdown turned off for this device. Reload and check its settings before switching it on again.", 503)
			return
		}
		problem(w, "Could not save settings. Reload and check the shutdown switches before retrying.", 503)
		return
	}
	committed = true
	// Do not delete working credentials if settings could not be written.
	if !cleanup.finish(s, r) {
		if writeState(s.settings.dir, settingsFile, current.Settings) != nil {
			problem(w, "Device removed, but SSH credentials may remain. Check storage and the automation service.", 503)
		} else {
			problem(w, "Could not finish removing the SSH login. Shutdown is off. Reload the device and retry removal.", 503)
		}
		return
	}
	if move != nil && move.replacing && !move.replace(s, r, update.Edit.SSHPassword) {
		problem(w, "Device settings saved, but the password change could not be confirmed. Reload the device and test the connection.", 503)
		return
	}
	if r.URL.Path == restorePath {
		if migration.Version == 2 && (writeState(s.names.dir, namesFile, migration.Names) != nil || writeState(s.inventory.dir, inventoryFile, migration.Inventory) != nil) {
			s.audit(r, "restore", false)
			problem(w, "Operations settings restored with shutdown off. Some UPS names or inventory could not be saved. Reload, check disk space and retry.", 503)
			return
		}
		s.audit(r, "restore", true)
	}
	writeJSON(w, struct {
		settingsRevision
		Off []string `json:"shutdownOff,omitempty"`
	}{settingVersion(update.Settings), off})
}

func (s *Server) installedAdmin(w http.ResponseWriter, r *http.Request) bool {
	if s.password == nil {
		http.NotFound(w, r)
		return false
	}
	if !s.valid(r) {
		problem(w, "Sign in again and retry this action.", http.StatusUnauthorized)
		return false
	}
	return true
}

func checkOrigin(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("Origin") != "https://"+r.Host {
		problem(w, "PowerAcorn could not verify this request. Reopen the page and try again.", http.StatusForbidden)
		return false
	}
	return true
}
