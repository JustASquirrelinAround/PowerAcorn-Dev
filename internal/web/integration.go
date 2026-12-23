package web

import (
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"poweracorn/internal/monitor"
)

const (
	integrationAdminPath    = "/api/v1/integration-token"
	integrationSnapshotPath = "/api/v1/integrations/snapshot"
	integrationMetricsPath  = "/metrics"
	integrationFile         = "integration-token.json"
)

type integrationCredential struct {
	Hash    [32]byte  `json:"hash"`
	Expires time.Time `json:"expires"`
}

type integrationStatus struct {
	Active  bool      `json:"active"`
	Expires time.Time `json:"expires,omitzero"`
	Token   string    `json:"token,omitempty"`
}

func (s *Server) integrationToken(w http.ResponseWriter, r *http.Request) {
	if !s.installedAdmin(w, r) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		var saved integrationCredential
		if err := readState(s.settings.dir, integrationFile, &saved); err != nil {
			problem(w, "Could not check the API token. Select Retry token status.", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, integrationStatus{Active: time.Now().Before(saved.Expires), Expires: saved.Expires})
	case http.MethodPost:
		if !checkOrigin(w, r) {
			return
		}
		var input struct {
			Action   string `json:"action"`
			Password string `json:"password"`
		}
		if !requestJSON(w, r, 4096, &input) {
			return
		}
		if input.Action != "rotate" && input.Action != "revoke" {
			problem(w, "Choose a token operation.", http.StatusBadRequest)
			return
		}
		if !s.reauthenticate(w, r, input.Password) {
			return
		}
		var saved integrationCredential
		var status integrationStatus
		if input.Action == "rotate" {
			value := token()
			saved = integrationCredential{Hash: sha256.Sum256([]byte(value)), Expires: time.Now().Add(90 * 24 * time.Hour).UTC()}
			status = integrationStatus{Active: true, Expires: saved.Expires, Token: value}
		}
		s.settings.mu.Lock()
		err := writeState(s.settings.dir, integrationFile, saved)
		s.settings.mu.Unlock()
		if err != nil {
			problem(w, "Could not save the token change. Check the PowerAcorn host and reopen Integrations before trying again.", http.StatusServiceUnavailable)
			return
		}
		s.audit(r, "token-"+input.Action, true)
		writeJSON(w, status)
	default:
		problem(w, "Method denied", http.StatusMethodNotAllowed)
	}
}

func (s *Server) integrationSnapshot(w http.ResponseWriter, r *http.Request) {
	if s.password == nil {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		problem(w, "Method denied", http.StatusMethodNotAllowed)
		return
	}
	value, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	var saved integrationCredential
	if bearer && len(value) == 43 {
		if err := readState(s.settings.dir, integrationFile, &saved); err != nil {
			problem(w, "API unavailable.", http.StatusServiceUnavailable)
			return
		}
	}
	hash := sha256.Sum256([]byte(value))
	if !time.Now().Before(saved.Expires) || subtle.ConstantTimeCompare(saved.Hash[:], hash[:]) != 1 {
		w.Header().Set("WWW-Authenticate", "Bearer")
		problem(w, "Valid UPS API token required.", http.StatusUnauthorized)
		return
	}
	snapshot, err := s.read(r.Context())
	if err != nil || snapshot.Source != "nut" {
		if r.URL.Path == integrationMetricsPath {
			writeMetrics(w, monitor.Snapshot{})
			return
		}
		problem(w, "UPS data is unavailable.", http.StatusServiceUnavailable)
		return
	}
	if r.URL.Path == integrationMetricsPath {
		writeMetrics(w, snapshot)
		return
	}
	writeJSON(w, snapshot)
}

func writeMetrics(w http.ResponseWriter, snapshot monitor.Snapshot) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	if snapshot.Quality != "fresh" {
		_, _ = fmt.Fprintln(w, "# TYPE poweracorn_nut_fresh gauge\npoweracorn_nut_fresh 0")
		return
	}
	_, _ = fmt.Fprintln(w, "# TYPE poweracorn_nut_fresh gauge\npoweracorn_nut_fresh 1")
	if !snapshot.Sampled.IsZero() {
		_, _ = fmt.Fprintf(w, "# TYPE poweracorn_nut_sample_timestamp_seconds gauge\npoweracorn_nut_sample_timestamp_seconds %d\n", snapshot.Sampled.Unix())
	}
	_, _ = fmt.Fprintln(w, "# TYPE poweracorn_ups_fresh gauge")
	for _, device := range snapshot.Devices {
		fresh := 0
		if device.HasReadings() {
			fresh = 1
		}
		_, _ = fmt.Fprintf(w, "poweracorn_ups_fresh{ups=%q} %d\n", device.ID, fresh)
	}
	writePowerMetrics(w, snapshot.Devices)
	for _, name := range []string{"ups_battery_charge_percent", "ups_battery_runtime_seconds", "ups_load_percent", "ups_input_voltage_volts"} {
		_, _ = fmt.Fprintf(w, "# TYPE poweracorn_%s gauge\n", name)
		for _, device := range snapshot.Devices {
			if !device.HasReadings() {
				continue
			}
			var value *float64
			switch name {
			case "ups_battery_charge_percent":
				if device.Charge != nil {
					number := float64(*device.Charge)
					value = &number
				}
			case "ups_battery_runtime_seconds":
				if device.Runtime != nil {
					number := float64(*device.Runtime)
					value = &number
				}
			case "ups_load_percent":
				value = device.Load
			case "ups_input_voltage_volts":
				value = device.Voltage
			}
			if value != nil {
				_, _ = fmt.Fprintf(w, "poweracorn_%s{ups=%q} %g\n", name, device.ID, *value)
			}
		}
	}
}

func writePowerMetrics(w http.ResponseWriter, devices []monitor.Device) {
	flags := []string{"OL", "OB", "LB", "CHRG", "DISCHRG", "OVER", "RB", "ALARM", "FSD", "OFF", "BYPASS", "NOCOMM", "WAIT"}
	_, _ = fmt.Fprintln(w, "# TYPE poweracorn_ups_status gauge")
	for _, device := range devices {
		if !device.HasReadings() || device.Flags == "" {
			continue
		}
		reported := strings.Fields(device.Flags)
		for _, flag := range flags {
			value := 0
			if slices.Contains(reported, flag) {
				value = 1
			}
			_, _ = fmt.Fprintf(w, "poweracorn_ups_status{ups=%q,flag=%q} %d\n", device.ID, flag, value)
		}
	}
	_, _ = fmt.Fprintln(w, "# TYPE poweracorn_ups_on_battery gauge")
	for _, device := range devices {
		switch device.VerifiedPower() {
		case "online":
			_, _ = fmt.Fprintf(w, "poweracorn_ups_on_battery{ups=%q} 0\n", device.ID)
		case "on battery":
			_, _ = fmt.Fprintf(w, "poweracorn_ups_on_battery{ups=%q} 1\n", device.ID)
		}
	}
	_, _ = fmt.Fprintln(w, "# TYPE poweracorn_ups_low_battery gauge")
	for _, device := range devices {
		if !device.HasReadings() || device.Flags == "" {
			continue
		}
		value := 0
		if slices.Contains(strings.Fields(device.Flags), "LB") {
			value = 1
		}
		_, _ = fmt.Fprintf(w, "poweracorn_ups_low_battery{ups=%q} %d\n", device.ID, value)
	}
}
