package web

import (
	"crypto/sha256"
	"crypto/subtle"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"
)

const sessionsPath = "/api/v1/access/sessions"
const sessionLifetime = 12 * time.Hour
const sessionIdle = 30 * time.Minute
const demoLifetime = time.Hour
const sessionLimit = 12
const maxSignInClients = 512

type adminSession struct {
	view      sessionView
	expires   time.Time
	challenge attemptWindow
}

type sessionView struct {
	ID      string    `json:"id"`
	Address string    `json:"address,omitempty"`
	Created time.Time `json:"created"`
	Active  time.Time `json:"active"`
	Current bool      `json:"current"`
}

type attemptWindow struct {
	count int
	until time.Time
}

func (a *attemptWindow) allow(now time.Time) bool {
	if !now.Before(a.until) {
		*a = attemptWindow{until: now.Add(time.Minute)}
	}
	if a.count >= 10 {
		return false
	}
	a.count++
	return true
}

func clientIP(r *http.Request) netip.Addr {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip, _ := netip.ParseAddr(host)
	return ip.Unmap().WithZone("")
}

func sessionDigest(r *http.Request) [32]byte {
	if c, err := r.Cookie(cookie); err == nil && len(c.Value) == 43 {
		return sha256.Sum256([]byte(c.Value))
	}
	return [32]byte{}
}

func (s *Server) activeSession(session *adminSession, now time.Time) bool {
	return session != nil && now.Before(session.expires) &&
		(s.password == nil || now.Before(session.view.Active.Add(sessionIdle)))
}

// sessionLocked must be called with s.mu held.
func (s *Server) sessionLocked(r *http.Request, now time.Time) *adminSession {
	digest := sessionDigest(r)
	session := s.sessions[digest]
	if !s.activeSession(session, now) {
		delete(s.sessions, digest)
		return nil
	}
	return session
}

func (s *Server) valid(r *http.Request) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessionLocked(r, time.Now()) != nil
}

func (s *Server) touchSession(r *http.Request) {
	// Automatic status polling must not extend an idle administrator session.
	if r.Method == http.MethodGet && r.URL.Path == devicePath {
		return
	}
	if s.password == nil || (r.URL.Path != "/" && !strings.HasPrefix(r.URL.Path, "/api/v1/")) {
		return
	}
	switch r.URL.Path {
	case "/api/v1/snapshot", "/api/v1/events", guestEventsPath, guestSnapshotPath:
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if session := s.sessionLocked(r, now); session != nil {
		session.view.Active = now
	}
}

// allowSignInLocked charges the actual TCP peer. Untrusted forwarding headers have no effect.
func (s *Server) allowSignInLocked(ip netip.Addr, now time.Time) bool {
	ip = quotaKey(ip)
	for peer, attempts := range s.signInAttempts {
		if !now.Before(attempts.until) {
			delete(s.signInAttempts, peer)
		}
	}
	attempts, known := s.signInAttempts[ip]
	if !known && len(s.signInAttempts) >= maxSignInClients {
		return false
	}
	allowed := attempts.allow(now)
	s.signInAttempts[ip] = attempts
	return allowed
}

// checkPassword reserves separate Argon2 capacity for sign-in and authenticated confirmation.
// Verification runs outside the session lock. Callers that commit a credential or session
// recheck the returned record and authorization under the lock.
func (s *Server) checkPassword(r *http.Request, password string, confirmation bool) (passwordRecord, int) {
	ip := clientIP(r)
	s.mu.Lock()
	now := time.Now()
	session := s.sessionLocked(r, now)
	if s.password == nil || (confirmation && session == nil) {
		s.mu.Unlock()
		return passwordRecord{}, http.StatusUnauthorized
	}
	slots := s.signInHash
	allowed := false
	if confirmation {
		slots = s.reauthHash
		allowed = session.challenge.allow(now)
	} else {
		allowed = s.allowSignInLocked(ip, now)
	}
	record := *s.password
	s.mu.Unlock()
	if !allowed {
		return record, http.StatusTooManyRequests
	}
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	default:
		return record, http.StatusServiceUnavailable
	}
	if !confirmation {
		if !s.signInPeers.acquire(ip, 1) {
			return record, http.StatusServiceUnavailable
		}
		defer s.signInPeers.release(ip)
	}
	if r.Context().Err() != nil || !record.verify(password) {
		return record, http.StatusUnauthorized
	}
	return record, http.StatusOK
}

const tooManyAttempts = "Too many attempts. Try again in one minute."
const verificationBusy = "PowerAcorn is checking other passwords. Wait a moment and try again."

func (s *Server) startSession(r *http.Request) (string, int, string) {
	var verified passwordRecord
	if s.password != nil {
		record, status := s.checkPassword(r, r.PostForm.Get("password"), false)
		switch status {
		case http.StatusTooManyRequests:
			return "", status, tooManyAttempts
		case http.StatusServiceUnavailable:
			return "", status, verificationBusy
		case http.StatusOK:
			verified = record
		default:
			return "", status, "That password didn’t match. Try your current PowerAcorn administrator password."
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	lifetime := sessionLifetime
	if s.password != nil {
		if *s.password != verified {
			return "", http.StatusUnauthorized, "The password changed. Enter your current PowerAcorn password."
		}
	} else {
		if !s.allowSignInLocked(clientIP(r), now) {
			return "", http.StatusTooManyRequests, tooManyAttempts
		}
		digest := sha256.Sum256([]byte(r.PostForm.Get("token")))
		if !now.Before(s.bootstrapUntil) || subtle.ConstantTimeCompare(s.bootstrap[:], digest[:]) != 1 {
			return "", http.StatusUnauthorized, "The access code is incorrect, expired, or already used. Check the code file or restart the simulator for a new code."
		}
		s.bootstrapUntil = time.Time{}
		lifetime = demoLifetime
	}
	for digest, session := range s.sessions {
		if !s.activeSession(session, now) {
			delete(s.sessions, digest)
		}
	}
	delete(s.sessions, sessionDigest(r))
	if len(s.sessions) >= sessionLimit {
		return "", http.StatusTooManyRequests, "Too many active sessions. Sign out of a session on another browser and try again."
	}
	value := token()
	view := sessionView{ID: token(), Created: now, Active: now}
	if ip := clientIP(r); ip.IsValid() {
		view.Address = ip.String()
	}
	session := &adminSession{view: view, expires: now.Add(lifetime)}
	s.sessions[sha256.Sum256([]byte(value))] = session
	return value, http.StatusOK, ""
}

func (s *Server) manageSessions(w http.ResponseWriter, r *http.Request) {
	if !s.installedAdmin(w, r) {
		return
	}
	var target struct {
		ID string `json:"id"`
	}
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		if !checkOrigin(w, r) || !requestJSON(w, r, 256, &target) {
			return
		}
		if len(target.ID) != 43 {
			problem(w, "Choose a session to sign out.", http.StatusBadRequest)
			return
		}
	default:
		problem(w, "Method denied", http.StatusMethodNotAllowed)
		return
	}
	s.mu.Lock()
	now := time.Now()
	current := sessionDigest(r)
	if !s.activeSession(s.sessions[current], now) {
		s.mu.Unlock()
		problem(w, "Sign in again and retry this action.", http.StatusUnauthorized)
		return
	}
	revoked := false
	views := make([]sessionView, 0, len(s.sessions))
	for digest, session := range s.sessions {
		if !s.activeSession(session, now) || (target.ID == session.view.ID && digest != current) {
			if digest != current && target.ID == session.view.ID && s.activeSession(session, now) {
				revoked = true
			}
			delete(s.sessions, digest)
			continue
		}
		view := session.view
		view.Created, view.Active = view.Created.UTC(), view.Active.UTC()
		view.Current = digest == current
		views = append(views, view)
	}
	s.mu.Unlock()
	if revoked {
		s.audit(r, "revoke-session", true)
	}
	slices.SortFunc(views, func(a, b sessionView) int {
		if a.Current != b.Current {
			if a.Current {
				return -1
			}
			return 1
		}
		return b.Created.Compare(a.Created)
	})
	writeJSON(w, views)
}
