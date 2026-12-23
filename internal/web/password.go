package web

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"poweracorn/internal/ipc"
)

// #nosec G101 -- This constant names an HTTP route and contains no credential.
const credentialChangePath = "/api/v1/access/password"
const rotatedVerifierFile = "administrator.json"

func loadPassword(root *os.Root, stateDir string) (passwordRecord, error) {
	var record passwordRecord
	info, err := os.Lstat(filepath.Join(stateDir, rotatedVerifierFile))
	switch {
	case errors.Is(err, os.ErrNotExist):
		seed, err := root.ReadFile("password.json")
		if err != nil {
			return record, err
		}
		if err := json.Unmarshal(seed, &record); err != nil {
			return record, errors.New("invalid administrator credential")
		}
	case err != nil:
		return record, err
	case !info.Mode().IsRegular():
		return record, errors.New("invalid administrator credential file")
	default:
		if err := readState(stateDir, rotatedVerifierFile, &record); err != nil {
			return record, err
		}
	}
	if record.Salt == [16]byte{} || record.Hash == [32]byte{} {
		return passwordRecord{}, errors.New("invalid administrator credential")
	}
	return record, nil
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	if !s.installedAdmin(w, r) {
		return
	}
	if r.Method != http.MethodPost {
		problem(w, "Method denied", http.StatusMethodNotAllowed)
		return
	}
	if !checkOrigin(w, r) {
		return
	}
	var input struct {
		Current      string `json:"current"`
		Next         string `json:"next"`
		Confirmation string `json:"confirmation"`
	}
	if !requestJSON(w, r, 6<<10, &input) {
		return
	}
	if !validPassword(input.Next) {
		problem(w, "Use 12 to 256 bytes and at least one non-space character for the new password.", http.StatusBadRequest)
		return
	}
	if input.Next != input.Confirmation {
		problem(w, "The new passwords don’t match. Enter the same password twice.", http.StatusBadRequest)
		return
	}
	if input.Next == input.Current {
		problem(w, "Choose a new password that differs from your current password.", http.StatusBadRequest)
		return
	}

	verified, ok := s.confirmedPassword(w, r, input.Current)
	if !ok {
		return
	}
	select {
	case s.reauthHash <- struct{}{}:
		defer func() { <-s.reauthHash }()
	default:
		problem(w, verificationBusy, http.StatusServiceUnavailable)
		return
	}
	record := newPasswordRecord(input.Next)
	s.mu.Lock()
	if s.sessionLocked(r, time.Now()) == nil || *s.password != verified || r.Context().Err() != nil {
		s.mu.Unlock()
		problem(w, "Sign in again and retry this action.", http.StatusUnauthorized)
		return
	}
	if err := s.replacePasswordLocked(record); err != nil {
		s.mu.Unlock()
		log.Printf("save administrator verifier: %v", err)
		problem(w, "Could not save the new password. Check disk space and permissions on the PowerAcorn host, then try again.", http.StatusServiceUnavailable)
		return
	}
	s.mu.Unlock()
	s.audit(r, "password-change", true)
	clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) reauthenticate(w http.ResponseWriter, r *http.Request, password string) bool {
	_, ok := s.confirmedPassword(w, r, password)
	return ok
}

func (s *Server) confirmedPassword(w http.ResponseWriter, r *http.Request, password string) (passwordRecord, bool) {
	record, status := s.checkPassword(r, password, true)
	s.mu.Lock()
	active := s.sessionLocked(r, time.Now()) != nil && s.password != nil && *s.password == record
	s.mu.Unlock()
	switch {
	case !active:
		problem(w, "Sign in again and retry this action.", http.StatusUnauthorized)
	case status == http.StatusTooManyRequests:
		problem(w, tooManyAttempts, status)
	case status == http.StatusServiceUnavailable:
		problem(w, verificationBusy, status)
	case status == http.StatusOK:
		return record, true
	default:
		s.audit(r, "password-confirmation", false)
		problem(w, "The administrator password was incorrect. Use the password you sign in with and try again.", http.StatusUnauthorized)
	}
	return passwordRecord{}, false
}

// RequestPasswordReset hashes the password in the local CLI, before IPC.
func RequestPasswordReset(ctx context.Context, webUID uint32, password string) error {
	if !validPassword(password) || !utf8.ValidString(password) || strings.ContainsAny(password, "\x00\r\n") {
		return errors.New("use 12 to 256 bytes of text with at least one non-space character")
	}
	return ipc.ResetPassword(ctx, webUID, ipc.Verifier(newPasswordRecord(password)))
}

// The caller holds s.mu, so concurrent sign-ins must recheck the new verifier
// before they can establish a session.
func (s *Server) replacePasswordLocked(record passwordRecord) error {
	if err := writeState(s.passwordDir, rotatedVerifierFile, record); err != nil {
		return err
	}
	*s.password = record
	clear(s.sessions)
	return nil
}

// ResetAdministrator is called only by the root-authenticated recovery socket.
func (s *Server) ResetAdministrator(v ipc.Verifier) error {
	if s.password == nil || s.passwordDir == "" {
		return errors.New("installed web service required")
	}
	s.mu.Lock()
	err := s.replacePasswordLocked(passwordRecord(v))
	if err == nil {
		clear(s.signInAttempts)
	}
	s.mu.Unlock()
	s.recordActivity(securityEvent{At: time.Now().UTC(), Actor: "root", Action: "password-reset", Success: err == nil})
	return err
}
