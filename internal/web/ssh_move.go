package web

import (
	"context"
	"crypto/hmac"
	"net/http"

	"poweracorn/internal/protection"
	"poweracorn/internal/sshcheck"
)

// Keep the existing account usable until the new one has proved both the
// saved host key and its own login. Never copy or decrypt the old password.
type sshMove struct {
	before, after sshcheck.KeyRequest
	grant         bool
	replacing     bool
}

func (s *Server) prepareMove(w http.ResponseWriter, r *http.Request, old, next operationSettings, edit *deviceEdit, revision string) (*sshMove, bool) {
	if edit == nil || edit.SSHPassword == "" {
		return nil, true
	}
	from, to := old.Devices[edit.From].SSH, next.Devices[edit.To].SSH
	_, sourceExists := old.Devices[edit.From]
	_, targetExists := old.Devices[edit.To]
	if s.sshKey == nil || to == nil || (edit.From != "" && !sourceExists) ||
		(edit.From != edit.To && (next.Devices[edit.From].SSH != nil || targetExists)) {
		problem(w, "Reload device settings and try again.", 409)
		return nil, false
	}
	first := from == nil || from.Fingerprint == ""
	if !first && from.Fingerprint != to.Fingerprint {
		problem(w, "Keep the saved fingerprint when moving a device. Add a different device separately.", 409)
		return nil, false
	}
	if !to.account().Valid() || !hmac.Equal([]byte(edit.LoginCheck), []byte(loginCheck(r, revision, edit.From, to.account(), edit.SSHPassword))) {
		problem(w, "Go back and verify the SSH login before saving.", 409)
		return nil, false
	}
	same := !first && from.account() == to.account()
	if !same && edit.Expected != "" {
		problem(w, "Reload the device and enter the new login password.", 409)
		return nil, false
	}
	for name, d := range next.Devices {
		if name != edit.To && d.SSH != nil && d.SSH.account() == to.account() {
			problem(w, "That SSH login is already saved for another device.", 409)
			return nil, false
		}
	}
	move := &sshMove{after: sshcheck.KeyRequest{Account: to.account(), Action: sshcheck.KeyRemove, Purpose: sshcheck.PasswordPurpose}}
	if same && edit.Expected != "" {
		move.replacing = true
		move.after.Expected = edit.Expected
	}
	if !same && !first {
		if s.DeviceControl != nil {
			states, err := s.DeviceControl(r.Context(), protection.Request{Action: protection.Devices})
			if err != nil || states.Conflict {
				problem(w, "Could not check shutdown status. Try again.", 503)
				return nil, false
			}
			if states.Devices[edit.From].Enabled && !s.reauthenticate(w, r, edit.Password) {
				return nil, false
			}
		}
		move.before = sshcheck.KeyRequest{Account: from.account(), Action: sshcheck.KeyRemove, Purpose: sshcheck.PasswordPurpose}
	}
	return move, true
}

func (m *sshMove) start(s *Server, w http.ResponseWriter, r *http.Request, password string) bool {
	q := m.after
	q.Action = sshcheck.KeyCreate
	q.Secret = []byte(password)
	defer clear(q.Secret)
	if !q.Valid() {
		problem(w, "Check the device password. Use up to 256 bytes without line breaks.", 400)
		return false
	}
	result, err := s.updateSSHApproval(r, m.after.Target, "approve")
	if err != nil || (!result.Ready && result.Issue != "host-policy") {
		problem(w, "Could not save access for the new SSH login. Check the address and port.", 503)
		return false
	}
	m.grant = result.Issue == "created"
	if m.replacing {
		status, err := s.sshKey(r.Context(), sshcheck.KeyRequest{Account: m.after.Account, Action: sshcheck.KeyStatus, Purpose: sshcheck.PasswordPurpose})
		if err != nil || !status.Valid() || status.Result != sshcheck.PasswordReady || status.Revision != m.after.Expected {
			problem(w, "The saved password changed. Reopen Edit and try again.", 409)
			return false
		}
		// Keep the current password intact if the settings update fails.
		return true
	}

	reply, err := s.sshKey(r.Context(), q)
	if err != nil || !reply.Valid() || reply.Result != sshcheck.PasswordReady {
		problem(w, "Could not save the new SSH password. Check the account and try again.", 409)
		return false
	}
	m.after.Expected = reply.Revision
	return true
}

func (m *sshMove) finish(s *Server, r *http.Request, committed bool) {
	cleanup := r.WithContext(context.WithoutCancel(r.Context()))
	remove := m.after
	if committed {
		remove = m.before
	}
	if !m.replacing && remove.Expected != "" {
		reply, err := s.sshKey(cleanup.Context(), remove)
		if err != nil || reply.Result != sshcheck.KeyRemoved {
			s.audit(cleanup, "remove-ssh-password", false)
		}
	}
	if !committed && m.grant {
		_, _ = s.updateSSHApproval(cleanup, m.after.Target, "revoke")
	}
	if m.before.Account.User != "" {
		s.audit(cleanup, "move-ssh-account", committed)
	} else if !m.replacing {
		s.audit(cleanup, "create-ssh-password", committed)
	}
}

// Replace only the exact revision shown when the editor opened. A failed
// replacement leaves the previous password usable and is reported separately.
func (m *sshMove) replace(s *Server, r *http.Request, password string) bool {
	q := m.after
	q.Action = sshcheck.KeyCreate
	q.Secret = []byte(password)
	defer clear(q.Secret)
	reply, err := s.sshKey(context.WithoutCancel(r.Context()), q)
	ok := err == nil && reply.Valid() && reply.Result == sshcheck.PasswordReady
	s.audit(r, "create-ssh-password", ok)
	return ok
}
