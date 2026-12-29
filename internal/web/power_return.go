package web

import (
	"net/http"

	"poweracorn/internal/protection"
	"poweracorn/internal/setup"
)

const returnPath = "/api/v1/power-recovery"

// This route can change a preference, never submit a shutdown or FSD.
func (s *Server) powerReturn(w http.ResponseWriter, r *http.Request) {
	if !s.installedAdmin(w, r) {
		return
	}
	if r.Method != http.MethodPost {
		problem(w, "Method denied", 405)
		return
	}
	var input struct {
		protection.RecoverySettings
		Confirmed bool   `json:"confirmed"`
		Password  string `json:"password"`
	}
	if !checkOrigin(w, r) || !requestJSON(w, r, 2048, &input) {
		return
	}
	if !input.Valid() || !setup.IsIdentifier(input.UPS) || (input.Enabled && !input.Confirmed) {
		problem(w, "Check the UPS, both wait times and the recovery confirmation.", 400)
		return
	}
	if s.DeviceControl == nil || s.setupUPS == nil {
		problem(w, "Power recovery is unavailable.", 503)
		return
	}
	if input.Enabled {
		if !s.reauthenticate(w, r, input.Password) {
			return
		}
		info, err := s.setupUPS(r.Context(), setup.Request{Operation: setup.SetupStatus})
		if err != nil || !info.Ready || info.Health == nil || !info.Health.PowerRecovery || info.Health.Supply != input.UPS {
			problem(w, "This UPS is no longer available for automatic power recovery. Check server protection.", 409)
			return
		}
	}
	result, err := s.DeviceControl(r.Context(), protection.Request{Action: protection.SetRecovery, Recovery: &input.RecoverySettings})
	ok := err == nil && result.Recovery != nil && result.Recovery.RecoverySettings == input.RecoverySettings
	s.audit(r, protection.SetRecovery, ok)
	if !ok {
		problem(w, "Could not confirm the change. Refresh the page to check utility power and recovery status.", 409)
		return
	}
	writeJSON(w, result.Recovery)
}
