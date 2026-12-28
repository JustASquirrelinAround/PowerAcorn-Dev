package web

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/netip"
	"strings"
	"sync"

	"poweracorn/internal/sshcheck"
)

const sshLoginPath = "/api/v1/protected-devices/ssh-login"

var loginKey = sync.OnceValue(token)

// Bind Save to the exact login that worked without keeping a pending password
// on the server. The receipt expires with the session or settings revision.
// It grants no access to stored credentials or shutdown.
func loginCheck(r *http.Request, revision, from string, account sshcheck.Account, password string) string {
	mac := hmac.New(sha256.New, []byte(loginKey()))
	session := sessionDigest(r)
	mac.Write(session[:])
	mac.Write([]byte(strings.Join([]string{revision, from, account.Endpoint, account.Fingerprint, account.User, password}, "\x00")))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *Server) testSSHLogin(w http.ResponseWriter, r *http.Request) {
	if !s.sshPost(w, r) {
		return
	}
	if s.sshKey == nil {
		problem(w, "Check the automation service and try again.", 503)
		return
	}
	var input struct {
		Revision    string `json:"revision"`
		From        string `json:"from"`
		IP          string `json:"ip"`
		Port        int    `json:"port"`
		User        string `json:"user"`
		Password    string `json:"sshPassword"`
		Command     string `json:"command"`
		LoginCheck  string `json:"loginCheck"`
		Fingerprint string `json:"fingerprint"`
	}
	if !requestJSON(w, r, 4096, &input) {
		return
	}
	ip, err := netip.ParseAddr(input.IP)
	device := sshSettings{IP: ip.String(), Port: input.Port, User: input.User}
	if err != nil || !device.valid() {
		problem(w, "Check the private IP address, SSH port and username.", 400)
		return
	}
	s.settings.mu.Lock()
	saved, err := s.settings.load()
	s.settings.mu.Unlock()
	previous, exists := saved.Settings.Devices[input.From]
	if err != nil || saved.Revision != input.Revision || input.From != "" && !exists {
		problem(w, "Device settings changed. Reload the page and try again.", 409)
		return
	}
	pin := input.Fingerprint
	action := sshcheck.TestLogin
	if input.Command != "" || input.LoginCheck != "" {
		// Reuse the verified identity. Never rediscover or repin on review.
		device.Fingerprint = pin
		if !device.account().Valid() || !hmac.Equal([]byte(input.LoginCheck), []byte(loginCheck(r, input.Revision, input.From, device.account(), input.Password))) {
			problem(w, "Go back and verify the SSH login again.", 409)
			return
		}
		if !sshcheck.ValidCommand(input.Command) {
			problem(w, "Check the shutdown command. Enter one command without shell operators.", 400)
			return
		}
		action = sshcheck.TestPermission
	} else {
		pin = s.firstFingerprint(w, r, device, saved.Settings.Devices)
		if pin == "" {
			return
		}
	}
	retryChanged := input.Fingerprint != "" && pin != input.Fingerprint
	savedChanged := previous.SSH != nil && previous.SSH.Fingerprint != "" && previous.SSH.Fingerprint != pin
	if retryChanged || savedChanged {
		problem(w, "The SSH host key changed. Check the device before trying again. No password was sent.", 409)
		return
	}
	device.Fingerprint = pin
	q := sshcheck.KeyRequest{Account: device.account(), Action: action, Draft: input.Command, Purpose: sshcheck.PasswordPurpose, Secret: []byte(input.Password)}
	defer clear(q.Secret)
	if !q.Valid() {
		problem(w, "Use an SSH password of up to 256 bytes without line breaks.", 400)
		return
	}
	reply, err := s.sshKey(r.Context(), q)
	valid := err == nil && reply.Valid() && (action == sshcheck.TestPermission || reply.Permission == "")
	ok := valid && reply.Result == sshcheck.Authenticated
	s.audit(r, "authenticate-ssh-password", ok)
	if !valid {
		problem(w, "Could not check the login. Check the automation service and try again.", 503)
		return
	}
	if reply.Result == sshcheck.Busy {
		problem(w, "Another SSH check just ran. Wait two seconds and try again.", 429)
		return
	}
	if reply.Result == sshcheck.Denied {
		problem(w, "The server’s SSH policy does not allow this address and port.", 403)
		return
	}
	if action == sshcheck.TestPermission {
		writeJSON(w, struct {
			Result      sshcheck.Result     `json:"result"`
			Permission  sshcheck.Permission `json:"permission,omitempty"`
			Interactive bool                `json:"keyboardInteractive,omitempty"`
		}{reply.Result, reply.Permission, reply.KeyboardInteractive})
		return
	}
	response := struct {
		Result      sshcheck.Result `json:"result"`
		Interactive bool            `json:"keyboardInteractive,omitempty"`
		Fingerprint string          `json:"fingerprint"`
		LoginCheck  string          `json:"loginCheck,omitempty"`
	}{reply.Result, reply.KeyboardInteractive, pin, ""}
	if ok {
		response.LoginCheck = loginCheck(r, input.Revision, input.From, q.Account, input.Password)
	}
	writeJSON(w, response)
}
