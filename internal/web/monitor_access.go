package web

import (
	"encoding/json"
	"log"
	"net/http"
	"sync"
)

const monitorAccessPath = "/api/v1/system/monitor-access"
const monitorAccessFile = "monitor-access.json"
const monitorSignInMessage = "Sign in to the HTTPS dashboard to view UPS readings."
const monitorReturnLink = `<p class="signin-return"><a href="/">Back to UPS monitor</a></p>`

type monitorAccessStatus struct {
	ShowNames     bool   `json:"showNames,omitempty"`
	RequireSignIn bool   `json:"requireSignIn"`
	Revision      uint64 `json:"revision"`
}

type monitorAccess struct {
	mu     sync.RWMutex
	status monitorAccessStatus
	permit chan struct{}
}

func (a *monitorAccess) load(dir string) {
	// Older versions stored only the sign-in flag. An absent file keeps
	// the original guest policy. Invalid saved values fail closed.
	raw := json.RawMessage("false")
	if err := readState(dir, monitorAccessFile, &raw); err == nil {
		switch string(raw) {
		case "true":
			a.status.RequireSignIn = true
			return
		case "false":
			return
		}
		var saved struct {
			RequireSignIn *bool  `json:"requireSignIn"`
			ShowNames     bool   `json:"showNames"`
			Revision      uint64 `json:"revision"`
		}
		if json.Unmarshal(raw, &saved) == nil && saved.RequireSignIn != nil {
			a.status = monitorAccessStatus{RequireSignIn: *saved.RequireSignIn, ShowNames: saved.ShowNames && !*saved.RequireSignIn, Revision: saved.Revision}
			return
		}
	}
	log.Print("Could not read monitor access settings")
	a.status = monitorAccessStatus{RequireSignIn: true}
}

func (a *monitorAccess) required() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.status.RequireSignIn
}

func (a *monitorAccess) guestPermit() <-chan struct{} {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.status.RequireSignIn {
		return nil
	}
	if a.permit == nil {
		a.permit = make(chan struct{})
	}
	return a.permit
}

// writeGuest serializes the final write with changes to access. Callers bound network writes.
func (a *monitorAccess) writeGuest(permit <-chan struct{}, write func() bool) bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return permit != nil && !a.status.RequireSignIn && permit == a.permit && write()
}

func (s *Server) monitorAccessSettings(w http.ResponseWriter, r *http.Request) {
	if !s.installedAdmin(w, r) {
		return
	}
	a := &s.monitorAccess
	switch r.Method {
	case http.MethodGet:
		a.mu.RLock()
		status := a.status
		a.mu.RUnlock()
		writeJSON(w, status)
	case http.MethodPost:
		if !checkOrigin(w, r) {
			return
		}
		var change struct {
			ShowNames     bool    `json:"showNames"`
			RequireSignIn *bool   `json:"requireSignIn"`
			Revision      *uint64 `json:"revision"`
		}
		if !requestJSON(w, r, 512, &change) {
			return
		}
		if change.RequireSignIn == nil || change.Revision == nil {
			problem(w, "Choose a monitor access setting and try again.", http.StatusBadRequest)
			return
		}
		a.mu.Lock()
		if *change.Revision != a.status.Revision {
			a.mu.Unlock()
			problem(w, "Monitor access settings changed. Reload the System page and try again.", http.StatusConflict)
			return
		}
		next := monitorAccessStatus{RequireSignIn: *change.RequireSignIn, ShowNames: change.ShowNames && !*change.RequireSignIn, Revision: a.status.Revision + 1}
		if err := writeState(s.passwordDir, monitorAccessFile, next); err != nil {
			a.mu.Unlock()
			problem(w, "Could not save monitor access settings. Check disk space and permissions on the PowerAcorn server.", http.StatusServiceUnavailable)
			return
		}
		a.status = next
		if a.permit != nil {
			close(a.permit)
			a.permit = nil
		}
		status := a.status
		a.mu.Unlock()
		s.audit(r, "monitor-access", true)
		writeJSON(w, status)
	default:
		problem(w, "Method denied", http.StatusMethodNotAllowed)
	}
}
