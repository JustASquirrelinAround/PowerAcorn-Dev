package web

import (
	"context"
	"net/http"
	"time"

	"poweracorn/internal/buildinfo"
	"poweracorn/internal/history"
	"poweracorn/internal/protection"
	"poweracorn/internal/setup"
)

const diagnosticsPath = "/api/v1/diagnostics/status"
const buildInfoPath = "/api/v1/system/build"

type diagnosticsStatus struct {
	Recovery           *protection.RecoveryState `json:"powerRecovery,omitempty"`
	Automation         string                    `json:"automation"`
	History            string                    `json:"history"`
	Setup              *setup.Health             `json:"setup,omitempty"`
	CertificateExpires time.Time                 `json:"certificateExpires,omitzero"`
	Build              buildinfo.Info            `json:"build"`
}

func (s *Server) buildInfo(w http.ResponseWriter, r *http.Request) {
	if !s.installedAdmin(w, r) {
		return
	}
	if r.Method != http.MethodGet {
		problem(w, "Method denied", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, about())
}

func (s *Server) diagnostics(w http.ResponseWriter, r *http.Request) {
	if !s.installedAdmin(w, r) {
		return
	}
	if r.Method != http.MethodGet {
		problem(w, "Method denied", http.StatusMethodNotAllowed)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	s.identityMu.RLock()
	status := diagnosticsStatus{Automation: "unreachable", History: "unknown", CertificateExpires: s.certificateExpires, Build: buildinfo.Current()}
	s.identityMu.RUnlock()
	historyResult := make(chan string, 1)
	setupResult := make(chan *setup.Health, 1)
	if s.automationHealth != nil {
		go func() {
			state, err := s.automationHealth(ctx)
			if err != nil {
				state = ""
			}
			historyResult <- state
		}()
	} else {
		historyResult <- ""
	}
	if s.setupUPS != nil {
		go func() {
			result, err := s.setupUPS(ctx, setup.Request{Operation: setup.SetupStatus})
			if err != nil || !result.Ready {
				result.Health = nil
			}
			setupResult <- result.Health
		}()
	} else {
		setupResult <- nil
	}
	var recoveryResult chan *protection.RecoveryState
	if s.DeviceControl != nil {
		result := make(chan *protection.RecoveryState, 1)
		recoveryResult = result
		go func() {
			state, err := s.DeviceControl(ctx, protection.Request{Action: protection.RecoveryStatus})
			if err != nil {
				state.Recovery = nil
			}
			result <- state.Recovery
		}()
	}
	for historyResult != nil || setupResult != nil || recoveryResult != nil {
		select {
		case state := <-historyResult:
			switch state {
			case history.Opening, history.Unavailable, history.Recording, history.WriteFailed:
				status.Automation, status.History = "reachable", state
			}
			historyResult = nil
		case status.Recovery = <-recoveryResult:
			recoveryResult = nil
		case status.Setup = <-setupResult:
			setupResult = nil
		case <-ctx.Done():
			writeJSON(w, status)
			return
		}
	}
	writeJSON(w, status)
}
