package web

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"time"

	"poweracorn/internal/protection"
	"poweracorn/internal/setup"
	"poweracorn/internal/sshcheck"
)

const sshCheckPath = "/api/v1/protected-devices/ssh-check"
const sshKeyPath = "/api/v1/protected-devices/ssh-key"

type SSHAccess struct {
	Check func(context.Context, sshcheck.Target) (sshcheck.Result, error)
	Key   func(context.Context, sshcheck.KeyRequest) (sshcheck.KeyReply, error)
}

type sshSettings struct {
	// Guide distinguishes presets sharing one command. It is never used for execution.
	Guide       string `json:"guide,omitempty"`
	IP          string `json:"ip"`
	Port        int    `json:"port"`
	User        string `json:"user"`
	Fingerprint string `json:"fingerprint"`
	Shutdown    string `json:"shutdown"`
}

func (settings sshSettings) target() sshcheck.Target {
	return sshcheck.Target{Endpoint: net.JoinHostPort(settings.IP, strconv.Itoa(settings.Port)), Fingerprint: settings.Fingerprint}
}

func (settings sshSettings) valid() bool {
	return settings.account().ValidDraft() && (settings.Guide == "" || validUPSName(settings.Guide)) &&
		len(settings.Shutdown) <= 256 && (settings.Shutdown == "" || protection.ValidCommand(settings.Shutdown))
}

func (settings sshSettings) account() sshcheck.Account {
	return sshcheck.Account{Target: settings.target(), User: settings.User}
}

func (s *Server) savedSSH(w http.ResponseWriter, name, revision string) *sshSettings {
	s.settings.mu.Lock()
	defer s.settings.mu.Unlock()
	return s.savedSSHLocked(w, name, revision)
}

// savedSSHLocked requires settings.mu.
func (s *Server) savedSSHLocked(w http.ResponseWriter, name, revision string) *sshSettings {
	saved, err := s.settings.load()
	if err != nil {
		problem(w, "Could not load saved settings. Reload them before testing SSH.", http.StatusServiceUnavailable)
		return nil
	}
	if saved.Revision != revision {
		problem(w, "Device settings changed. Reload them before testing SSH.", http.StatusConflict)
		return nil
	}
	device := saved.Settings.Devices[name]
	if device.Adapter != "ssh" || device.SSH == nil {
		problem(w, "Save the device’s SSH settings before continuing.", http.StatusBadRequest)
		return nil
	}
	if !device.SSH.account().Valid() {
		problem(w, "Open Edit and save the device SSH login first.", http.StatusConflict)
		return nil
	}
	return device.SSH
}

func (s *Server) sshPost(w http.ResponseWriter, r *http.Request) bool {
	if !s.installedAdmin(w, r) {
		return false
	}
	if r.Method != http.MethodPost {
		problem(w, "Method denied", http.StatusMethodNotAllowed)
		return false
	}
	return checkOrigin(w, r)
}

func (s *Server) testSSH(w http.ResponseWriter, r *http.Request) {
	if !s.sshPost(w, r) {
		return
	}
	var input struct {
		Name     string `json:"name"`
		Revision string `json:"revision"`
	}
	if !requestJSON(w, r, 1024, &input) {
		return
	}
	if s.checkSSH == nil {
		problem(w, "The SSH check is unavailable. Check the PowerAcorn automation service and try again.", http.StatusServiceUnavailable)
		return
	}
	settings := s.savedSSH(w, input.Name, input.Revision)
	if settings == nil {
		return
	}
	result, err := s.checkSSH(r.Context(), settings.target())
	s.audit(r, "check-ssh-host", err == nil && result == sshcheck.Verified)
	if err != nil {
		problem(w, "Could not complete the SSH check. Check the PowerAcorn automation service and try again.", http.StatusServiceUnavailable)
		return
	}
	switch result {
	case sshcheck.Verified, sshcheck.Changed, sshcheck.Unavailable, sshcheck.Denied, sshcheck.Busy:
		writeJSON(w, struct {
			Result sshcheck.Result `json:"result"`
		}{result})
	default:
		problem(w, "Could not confirm the SSH check result.", http.StatusServiceUnavailable)
	}
}

func (s *Server) manageSSHKey(w http.ResponseWriter, r *http.Request) {
	if !s.sshPost(w, r) {
		return
	}
	var input struct {
		Name       string             `json:"name"`
		Revision   string             `json:"revision"`
		Action     sshcheck.KeyAction `json:"action"`
		Expected   string             `json:"expected,omitempty"`
		Purpose    string             `json:"purpose,omitempty"`
		Password   string             `json:"password,omitempty"`
		PrivateKey *string            `json:"privateKey,omitempty"`

		ApproveHost bool    `json:"approveHost,omitempty"`
		SSHPassword *string `json:"sshPassword,omitempty"`
	}
	if !requestJSON(w, r, 4096, &input) {
		return
	}
	if s.sshKey == nil {
		problem(w, "SSH credentials are unavailable. Check the PowerAcorn automation service and try again.", http.StatusServiceUnavailable)
		return
	}
	if input.ApproveHost && (input.Action != sshcheck.KeyCreate || input.Purpose != sshcheck.PasswordPurpose || input.Expected != "") {
		problem(w, "Host approval is available only when adding a device password.", http.StatusBadRequest)
		return
	}
	importing := input.Action == sshcheck.KeyImport
	if importing != (input.PrivateKey != nil) || importing && input.Purpose != "" {
		problem(w, "Choose a dedicated Ed25519 login key.", http.StatusBadRequest)
		return
	}
	mutation := importing || input.Action == sshcheck.KeyCreate || input.Action == sshcheck.KeyRemove
	if (!mutation && input.Password != "") || (input.SSHPassword != nil && (input.Action != sshcheck.KeyCreate || input.Purpose != sshcheck.PasswordPurpose)) {
		problem(w, "Unexpected password for this action.", http.StatusBadRequest)
		return
	}
	var settings *sshSettings
	if mutation {
		if input.Password != "" && !s.reauthenticate(w, r, input.Password) {
			return
		}
		// Serialize credential changes with mapping edits and backup restores.
		s.settings.mu.Lock()
		defer s.settings.mu.Unlock()
		settings = s.savedSSHLocked(w, input.Name, input.Revision)
	} else {
		settings = s.savedSSH(w, input.Name, input.Revision)
	}
	if settings == nil {
		return
	}
	request := sshcheck.KeyRequest{Account: settings.account(), Action: input.Action, Expected: input.Expected, Purpose: input.Purpose}
	if importing {
		request.Secret = sshcheck.ImportSeed([]byte(*input.PrivateKey))
		if request.Secret == nil {
			problem(w, "Use one unencrypted OpenSSH Ed25519 private key.", http.StatusBadRequest)
			return
		}
		defer clear(request.Secret)
	}
	if input.SSHPassword != nil {
		request.Secret = []byte(*input.SSHPassword)
		defer clear(request.Secret)
	}
	if input.Action == sshcheck.KeyCheckCommand && input.Purpose == sshcheck.PasswordPurpose {
		request.Draft = settings.Shutdown
	}
	sudoTarget, sudoSupported := sshcheck.SudoTarget(settings.Shutdown)
	if input.Purpose == sshcheck.SudoKeyPurpose && (input.Action == sshcheck.KeyCreate || input.Action == sshcheck.KeyAuthenticate) && !sudoSupported {
		problem(w, "Save a shutdown command using sudo -n and an absolute command path before checking sudo policy.", http.StatusBadRequest)
		return
	}
	if input.Purpose == sshcheck.SudoKeyPurpose && input.Action == sshcheck.KeyAuthenticate {
		request.Draft = settings.Shutdown
	}
	if !request.Valid() {
		problem(w, "Check the SSH credential and reload the saved account if needed.", http.StatusBadRequest)
		return
	}
	// Validate the whole request before approval and keep the mapping locked
	// through both operations.
	createdGrant := false
	if input.ApproveHost {
		result, err := s.updateSSHApproval(r, request.Target, "approve")
		if err != nil || (!result.Ready && result.Issue != "host-policy") {
			problem(w, "Could not confirm approval. The password was not saved. Check the host settings.", http.StatusServiceUnavailable)
			return
		}
		createdGrant = result.Issue == "created"
		// With a manual policy the vault independently checks the allowlist.
	}
	reply, err := s.sshKey(r.Context(), request)
	valid := err == nil && reply.Valid()
	if createdGrant && (!valid || reply.Result != sshcheck.PasswordReady) {
		// Complete the compensating operation even if the browser disconnected.
		rollback := r.WithContext(context.WithoutCancel(r.Context()))
		revoked, e := s.updateSSHApproval(rollback, request.Target, "revoke")
		if e != nil || !revoked.Ready {
			s.audit(r, "ssh-enrollment-incomplete", false)
			problem(w, "Could not confirm password setup or remove the new approval. Reopen Edit and check the saved device before retrying.", 503)
			return
		}
	}
	if input.Action != sshcheck.KeyStatus {
		success := reply.Result == sshcheck.KeyReady || reply.Result == sshcheck.PasswordReady ||
			reply.Result == sshcheck.KeyRemoved || reply.Result == sshcheck.Authenticated || reply.Result == sshcheck.SudoListed
		s.audit(r, credentialAction(input.Action, input.Purpose), valid && success)
	}
	if !valid {
		problem(w, "Could not confirm the SSH credential operation. Check the PowerAcorn automation service and try again.", http.StatusServiceUnavailable)
		return
	}
	if input.Purpose == sshcheck.SudoKeyPurpose {
		response := struct {
			sshcheck.KeyReply
			Supported bool   `json:"supported"`
			Entry     string `json:"entry,omitempty"`
		}{KeyReply: reply, Supported: sudoSupported}
		if sudoSupported && reply.Result == sshcheck.KeyReady {
			response.Entry = sudoTarget.Entry(reply.PublicKey)
		}
		writeJSON(w, response)
		return
	}
	writeJSON(w, reply)
}

func credentialAction(action sshcheck.KeyAction, purpose string) string {
	if purpose == "" {
		purpose = "key"
	}
	return string(action) + "-ssh-" + purpose
}

// A confirmed removal can only retire unshared credentials for that exact
// account. Resolve revisions before switching off and keep the password last
// so an interrupted cleanup can be retried from the restored mapping.
type credentialRemoval struct {
	name     string
	requests []sshcheck.KeyRequest
}

func (c credentialRemoval) finish(s *Server, r *http.Request) bool {
	for _, q := range c.requests {
		reply, err := s.sshKey(context.WithoutCancel(r.Context()), q)
		ok := err == nil && reply.Valid() && (reply.Result == sshcheck.KeyRemoved || reply.Result == sshcheck.KeyMissing)
		s.audit(r, credentialAction(q.Action, q.Purpose), ok)
		if !ok {
			return false
		}
	}
	return true
}

// checkRemovedSSHBindings requires settings.mu so a credential cannot be created for a mapping during its removal.
func (s *Server) checkRemovedSSHBindings(w http.ResponseWriter, r *http.Request, current, next map[string]protectedDevice, move *sshMove, cleanup *credentialRemoval) bool {
	if s.sshKey == nil {
		if d := current[cleanup.name]; d.SSH != nil && d.SSH.Fingerprint != "" {
			problem(w, "Check the automation service before removing this device.", 503)
			return false
		}
		return true
	}
	retained := make(map[sshcheck.Account]bool)
	for _, device := range next {
		if device.SSH != nil {
			retained[device.SSH.account()] = true
		}
	}
	for name, device := range current {
		if device.SSH == nil || device.SSH.Fingerprint == "" {
			continue
		}
		account := device.SSH.account()
		if retained[account] {
			continue
		}
		for _, purpose := range []string{"", sshcheck.SudoKeyPurpose, sshcheck.PasswordPurpose} {
			reply, err := s.sshKey(r.Context(), sshcheck.KeyRequest{Account: account, Action: sshcheck.KeyStatus, Purpose: purpose})
			if name == cleanup.name && err == nil && reply.Valid() {
				expected := reply.Fingerprint
				if purpose == sshcheck.PasswordPurpose {
					expected = reply.Revision
				}
				q := sshcheck.KeyRequest{Account: account, Action: sshcheck.KeyRemove, Purpose: purpose, Expected: expected}
				if q.Valid() && (reply.Result == sshcheck.PasswordReady || reply.Result == sshcheck.KeyReady) {
					cleanup.requests = append(cleanup.requests, q)
					continue
				}
			}
			if err == nil && reply.Valid() && reply.Result == sshcheck.PasswordReady {
				if move != nil && purpose == sshcheck.PasswordPurpose && account == move.before.Account {
					move.before.Expected = reply.Revision
					continue
				}
				problem(w, "Open Edit and remove the saved SSH password in the SSH connection step first.", http.StatusConflict)
				return false
			}
			if err != nil || !reply.Valid() || (reply.Result != sshcheck.KeyMissing && reply.Result != sshcheck.KeyReady) {
				problem(w, "Could not check saved SSH credentials. Check the PowerAcorn automation service before changing this mapping.", http.StatusServiceUnavailable)
				return false
			}
			if reply.Result == sshcheck.KeyReady {
				problem(w, "Open Edit and remove the old SSH key in the SSH connection step first.", http.StatusConflict)
				return false
			}
		}
		retained[account] = true
	}
	return true
}

const sshApprovalPath = "/api/v1/protected-devices/ssh-approval"

func (s *Server) changeSSHApproval(w http.ResponseWriter, r *http.Request) {
	if !s.sshPost(w, r) {
		return
	}
	var input struct {
		Name     string `json:"name"`
		Revision string `json:"revision"`
		Password string `json:"password"`
		Action   string `json:"action"`
	}
	if !requestJSON(w, r, 1024, &input) {
		return
	}
	if input.Action == "status" {
		if input.Password != "" {
			problem(w, "Checking SSH access does not require a password.", http.StatusBadRequest)
			return
		}
		s.sshAccessStatus(w, r, input.Name, input.Revision)
		return
	}
	if input.Action != "approve" && input.Action != "revoke" {
		problem(w, "Choose an SSH approval action.", 400)
		return
	}
	if input.Password != "" && !s.reauthenticate(w, r, input.Password) {
		return
	}
	s.settings.mu.Lock()
	defer s.settings.mu.Unlock()
	settings := s.savedSSHLocked(w, input.Name, input.Revision)
	if settings == nil {
		return
	}
	result, err := s.updateSSHApproval(r, settings.target(), input.Action)
	if result.Issue == "host-policy" {
		problem(w, "A manual server policy controls SSH access. Ask the server administrator to review /etc/poweracorn-ssh-targets.", 409)
		return
	}
	if err != nil || !result.Ready {
		problem(w, "Could not confirm the approval change. Check the setup service.", 503)
		return
	}
	writeJSON(w, map[string]bool{"approved": input.Action == "approve"})
}

func (s *Server) updateSSHApproval(r *http.Request, target sshcheck.Target, action string) (setup.Result, error) {
	if s.setupUPS == nil {
		return setup.Result{}, errors.New("setup unavailable")
	}
	operation := action + "-ssh"
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	result, err := s.setupUPS(ctx, setup.Request{Operation: operation, SSH: &target})
	s.audit(r, operation, err == nil && result.Ready)
	return result, err
}

func (s *Server) sshAccessStatus(w http.ResponseWriter, r *http.Request, name, revision string) {
	settings := s.savedSSH(w, name, revision)
	if settings == nil {
		return
	}
	const unavailable = "Could not check SSH approval. Retry or check the setup service in Troubleshooting."
	if s.setupUPS == nil {
		problem(w, unavailable, http.StatusServiceUnavailable)
		return
	}
	target := settings.target()
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	state, err := s.setupUPS(ctx, setup.Request{Operation: "ssh-access-status", SSH: &target})
	if err != nil || (state.Issue != "" && state.Issue != "host-policy") {
		problem(w, unavailable, http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, struct {
		Approved bool `json:"approved"`
		Manual   bool `json:"manual"`
	}{state.Ready, state.Issue == "host-policy"})
}
