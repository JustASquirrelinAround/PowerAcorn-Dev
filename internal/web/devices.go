package web

import (
	"context"
	"net/http"
	"reflect"
	"slices"
	"time"

	"poweracorn/internal/history"
	"poweracorn/internal/protection"
)

const devicePath = "/api/v1/protected-devices/shutdown"

// Preserve a simple existing trigger when opening an older mapping. Neither
// imported settings nor a previous build's authorization turns a device on.
func (s operationSettings) threshold(name string) protection.Threshold {
	d := s.Devices[name]
	if d.Threshold != nil {
		return *d.Threshold
	}
	draft, ok := s.Shutdown[d.UPS]
	if ok && draft.SecondSupply == "" && (draft.Target == name || slices.Contains(draft.Additional, name)) {
		trigger := draft.Trigger
		if trigger == "" {
			trigger = "runtime"
		}
		return protection.Threshold{Trigger: trigger, Limit: draft.Runtime + draft.Charge + draft.Elapsed}
	}
	return protection.Threshold{Trigger: "charge", Limit: 20}
}

func (s operationSettings) devicePlan(name string) *protection.DevicePlan {
	d := s.Devices[name]
	if d.Adapter != "ssh" || d.SSH == nil {
		return nil
	}
	return &protection.DevicePlan{Router: d.Router != nil && *d.Router, Name: name, Account: d.SSH.account(), Command: d.SSH.Shutdown, UPS: d.UPS, Threshold: s.threshold(name)}
}

// This separate POST cannot be triggered by reading status or changing a switch.
// Only the saved mapping supplies the endpoint, pin, account and command.
func (s *Server) testDeviceShutdown(w http.ResponseWriter, r *http.Request) {
	if !s.installedAdmin(w, r) {
		return
	}
	if r.Method != http.MethodPost {
		problem(w, "Method denied", http.StatusMethodNotAllowed)
		return
	}
	var input struct {
		Name     string `json:"name"`
		Revision string `json:"revision"`
		Password string `json:"password"`
	}
	if !checkOrigin(w, r) || !requestJSON(w, r, 2048, &input) || !s.reauthenticate(w, r, input.Password) {
		return
	}
	if s.DeviceControl == nil || http.NewResponseController(w).SetWriteDeadline(time.Now().Add(18*time.Second)) != nil {
		problem(w, "Shutdown testing is unavailable. Nothing was sent.", http.StatusServiceUnavailable)
		return
	}
	// Reject concurrent submissions instead of dispatching a queued test.
	if !s.settings.mu.TryLock() {
		problem(w, "Device settings are busy. No new command was sent.", http.StatusConflict)
		return
	}
	defer s.settings.mu.Unlock()
	saved, err := s.settings.load()
	if err != nil || input.Revision != saved.Revision {
		problem(w, "Device settings changed. Reload and review the command before testing.", http.StatusConflict)
		return
	}
	q := protection.Request{Action: protection.TestShutdown, Device: saved.Settings.devicePlan(input.Name)}
	if !q.Valid() {
		problem(w, "Save the device’s SSH login and shutdown command first.", http.StatusConflict)
		return
	}
	result, err := s.DeviceControl(r.Context(), q)
	s.audit(r, q.Action, err == nil && result.Test != nil && result.Test.Kind == history.ShutdownOK)
	if err != nil || result.Test == nil {
		problem(w, "No reply from the shutdown test. Check the device before trying again.", http.StatusBadGateway)
		return
	}
	writeJSON(w, result.Test)
}

func (s *Server) deviceShutdown(w http.ResponseWriter, r *http.Request) {
	if !s.installedAdmin(w, r) {
		return
	}
	q := protection.Request{Action: protection.Devices}
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		var input struct {
			Name     string `json:"name"`
			Enabled  *bool  `json:"enabled"`
			Revision string `json:"revision"`
			Password string `json:"password"`
		}
		if !checkOrigin(w, r) || !requestJSON(w, r, 2048, &input) {
			return
		}
		if input.Enabled == nil || !validUPSName(input.Name) || input.Name == "" {
			problem(w, "Choose a device and switch it on or off.", 400)
			return
		}
		if !*input.Enabled {
			q.Action = protection.TurnOff
			q.Names = []string{input.Name}
		} else {
			if !s.reauthenticate(w, r, input.Password) {
				return
			}
			s.settings.mu.Lock()
			defer s.settings.mu.Unlock()
			saved, err := s.settings.load()
			if err != nil || input.Revision != saved.Revision {
				problem(w, "Device settings changed. Reload before turning on shutdown.", 409)
				return
			}
			q.Device = saved.Settings.devicePlan(input.Name)
			if q.Device == nil {
				problem(w, "Set up SSH for this device first.", 409)
				return
			}
			q.Action = protection.TurnOn
		}
		if !q.Valid() {
			problem(w, "Save the SSH account, command and shutdown threshold first.", 409)
			return
		}
	default:
		problem(w, "Method denied", 405)
		return
	}
	if s.DeviceControl == nil {
		problem(w, "Shutdown settings are unavailable.", 503)
		return
	}
	result, err := s.DeviceControl(r.Context(), q)
	if r.Method == http.MethodPost {
		s.audit(r, q.Action, err == nil && !result.Conflict)
	}
	if result.Conflict {
		problem(w, "Shutdown is already on for this address. Refresh the device list.", 409)
		return
	}
	if err != nil {
		if q.Action == protection.TurnOn {
			problem(w, "Could not enable shutdown. Check the saved SSH password and device connection.", 503)
		} else {
			problem(w, "Could not confirm shutdown settings. Refresh the device list.", 503)
		}
		return
	}
	if result.Devices == nil {
		result.Devices = map[string]protection.DeviceState{}
	}
	writeJSON(w, result.Devices)
}

type deviceEdit struct {
	Remove      bool   `json:"remove,omitempty"`
	From        string `json:"from"`
	To          string `json:"to"`
	Password    string `json:"password,omitempty"`
	SSHPassword string `json:"sshPassword,omitempty"`
	LoginCheck  string `json:"loginCheck,omitempty"`
	Expected    string `json:"expected,omitempty"`
	move        *sshMove
}

// Keep the switch and outage history for an edit of an existing SSH
// account. Never transfer a password to a different host or account.
func (s *Server) syncDevices(w http.ResponseWriter, r *http.Request, old, next operationSettings, edit *deviceEdit) (string, []string, bool) {
	if s.DeviceControl == nil {
		return "", nil, true
	}
	fail := func() (string, []string, bool) {
		problem(w, "Could not update device shutdown. Reload and check the switches.", 503)
		return "", nil, false
	}
	control := func(q protection.Request) (protection.Status, bool) {
		res, err := s.DeviceControl(r.Context(), q)
		return res, err == nil && !res.Conflict
	}
	if r.URL.Path == restorePath {
		if _, ok := control(protection.Request{Action: "reset"}); !ok {
			return fail()
		}
		return "", nil, true
	}
	var changes []string
	for name, d := range old.Devices {
		if d.SSH != nil && (!reflect.DeepEqual(d, next.Devices[name]) || old.threshold(name) != next.threshold(name)) {
			changes = append(changes, name)
		}
	}
	if len(changes) == 0 {
		return "", nil, true
	}
	states, ok := control(protection.Request{Action: protection.Devices})
	if !ok {
		return fail()
	}
	var off []string
	var change *protection.Request
	for _, name := range changes {
		if !states.Devices[name].Enabled {
			continue
		}
		to := name
		if edit != nil && edit.From == name && edit.To != name {
			_, exists := old.Devices[edit.To]
			if exists || next.Devices[name].SSH != nil || next.Devices[edit.To].SSH == nil {
				problem(w, "Reload before renaming the device.", 409)
				return "", nil, false
			}
			to = edit.To
		}
		before, d := old.Devices[name], next.Devices[to]
		moving := edit != nil && edit.move != nil && edit.From == name && edit.To == to
		if d.SSH == nil || d.SSH.Shutdown == "" || (!moving && before.SSH.account() != d.SSH.account()) {
			off = append(off, name)
			continue
		}
		if change != nil {
			problem(w, "Edit one enabled device at a time.", 409)
			return "", nil, false
		}
		if !moving && (before.SSH.Shutdown != d.SSH.Shutdown || before.Address != d.Address) {
			if edit == nil || edit.From != name || edit.To != to || edit.Password == "" {
				problem(w, "Confirm the new command or address with your administrator password.", 409)
				return "", nil, false
			}
			if !s.reauthenticate(w, r, edit.Password) {
				return "", nil, false
			}
		}
		change = &protection.Request{Action: protection.Update, Names: []string{name}, Device: next.devicePlan(to)}
	}
	if len(off) > 0 {
		result, ok := control(protection.Request{Action: protection.TurnOff, Names: off})
		if !ok {
			return fail()
		}
		for _, name := range off {
			if result.Devices[name].Enabled {
				return fail()
			}
		}
	}
	if change == nil {
		return "", off, true
	}
	result, ok := control(*change)
	if !ok {
		return fail()
	}
	if !result.Devices[change.Device.Name].Enabled {
		off = append(off, change.Device.Name)
	}
	return change.Device.Name, off, true
}

// SyncNetworkRoles supplies the checkbox that pre-44 automation plans lacked.
// This request cannot enable a plan, replace a destination or change a trigger.
func (s *Server) SyncNetworkRoles(ctx context.Context) {
	for attempt := 0; attempt < 5 && ctx.Err() == nil; attempt++ {
		if s.syncNetworkRoles(ctx) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (s *Server) syncNetworkRoles(ctx context.Context) bool {
	s.settings.mu.Lock()
	defer s.settings.mu.Unlock()
	saved, err := s.settings.load()
	if err != nil {
		return false
	}
	for name, device := range saved.Settings.Devices {
		if device.Router == nil || !*device.Router {
			continue
		}
		plan := saved.Settings.devicePlan(name)
		if plan == nil || !plan.Valid() {
			continue
		}
		if _, err = s.DeviceControl(ctx, protection.Request{Action: protection.SyncRouter, Device: plan}); err != nil {
			return false
		}
	}
	return true
}
