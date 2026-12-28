package web

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"

	"poweracorn/internal/setup"
	"poweracorn/internal/sshcheck"
)

const sshIdentityPath = "/api/v1/protected-devices/ssh-identity"

type identityHint struct {
	Fingerprint string `json:"fingerprint,omitempty"`
	Source      string `json:"source,omitempty"`
}

// First use reads the key without authenticating. The UI saves it with
// the device revision. A saved pin always takes precedence.
func (s *Server) suggestSSHIdentity(w http.ResponseWriter, r *http.Request) {
	if !s.sshPost(w, r) {
		return
	}
	var input struct {
		Name     string `json:"name"`
		FirstUse bool   `json:"firstUse"`
		Revision string `json:"revision"`
	}
	if !requestJSON(w, r, 1024, &input) {
		return
	}
	s.settings.mu.Lock()
	saved, err := s.settings.load()
	s.settings.mu.Unlock()
	if err != nil || saved.Revision != input.Revision {
		problem(w, "Reload device settings and try again.", http.StatusConflict)
		return
	}
	device := saved.Settings.Devices[input.Name]
	if device.Adapter != "ssh" || device.SSH == nil || device.SSH.Fingerprint != "" || !device.SSH.valid() {
		problem(w, "Choose a saved SSH device awaiting verification.", http.StatusBadRequest)
		return
	}
	if !input.FirstUse {
		writeJSON(w, s.identityHint(r.Context(), *device.SSH, saved.Settings.Devices))
		return
	}
	if pin := s.firstFingerprint(w, r, *device.SSH, saved.Settings.Devices); pin != "" {
		writeJSON(w, identityHint{pin, "first-use"})
	}
}

func (s *Server) firstFingerprint(w http.ResponseWriter, r *http.Request, device sshSettings, devices map[string]protectedDevice) string {
	if s.sshKey == nil {
		problem(w, "Check the automation service and try again.", 503)
		return ""
	}
	reply, err := s.sshKey(r.Context(), sshcheck.KeyRequest{Account: device.account(), Action: sshcheck.Discover})
	if err == nil && reply.Result == sshcheck.Busy {
		problem(w, "Another SSH check just ran. Wait two seconds and try again.", 429)
		return ""
	}
	if err != nil || reply.Result != sshcheck.Discovered || !reply.Valid() {
		problem(w, "Could not read the device fingerprint. Check the address and SSH port, then try again.", 503)
		return ""
	}
	for _, other := range devices {
		if other.SSH != nil && other.SSH.IP == device.IP && other.SSH.Port == device.Port && other.SSH.Fingerprint != "" && other.SSH.Fingerprint != reply.Fingerprint {
			problem(w, "SSH host key changed. Check the device before reconnecting.", 409)
			return ""
		}
	}
	if pin := systemHostPin("/etc/ssh/ssh_known_hosts", 0, device); pin != "" && pin != reply.Fingerprint {
		problem(w, "SSH host key differs from the server’s saved key. Check the device.", 409)
		return ""
	}
	return reply.Fingerprint
}

func (s *Server) identityHint(ctx context.Context, device sshSettings, devices map[string]protectedDevice) identityHint {
	var candidate sshcheck.Target
	for _, other := range devices {
		if other.SSH == nil || other.SSH.Fingerprint == "" || other.SSH.IP != device.IP || other.SSH.Port != device.Port {
			continue
		}
		target := other.SSH.target()
		if !target.Valid() || (candidate.Fingerprint != "" && target != candidate) {
			return identityHint{}
		}
		candidate = target
	}
	if candidate.Fingerprint != "" {
		// Never substitute a different identity for an existing mapping.
		if s.setupUPS != nil {
			ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			state, err := s.setupUPS(ctx, setup.Request{Operation: "ssh-pin-status", SSH: &candidate})
			if err == nil && state.Ready {
				return identityHint{candidate.Fingerprint, "approved"}
			}
		}
		return identityHint{}
	}
	if pin := systemHostPin("/etc/ssh/ssh_known_hosts", 0, device); pin != "" {
		return identityHint{pin, "system"}
	}
	return identityHint{}
}

// Accept a narrow subset of the administrator's system-wide OpenSSH file.
// No home directories, wildcard expansion, aliases, CA or network lookups.
// Ed25519 is first in PowerAcorn's SSH host algorithm preference.
func systemHostPin(path string, owner uint32, device sshSettings) string {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0) // #nosec G304 -- Fixed system path in production.
	if err != nil {
		return ""
	}
	defer f.Close()
	const limit = 256 << 10
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0022 != 0 || st.Sys().(*syscall.Stat_t).Uid != owner || st.Size() > limit {
		return ""
	}
	host := device.IP
	if device.Port != 22 {
		host = "[" + host + "]:" + strconv.Itoa(device.Port)
	}
	reader := &io.LimitedReader{R: f, N: limit + 1}
	scan := bufio.NewScanner(reader)
	var pin string
	for scan.Scan() {
		line := strings.TrimSpace(scan.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		marker, hosts, key, _, _, err := ssh.ParseKnownHosts([]byte(line))
		if err != nil || marker != "" || strings.HasPrefix(line, "@") {
			return ""
		}
		if len(hosts) != 1 || hosts[0] != host || key.Type() != ssh.KeyAlgoED25519 {
			continue
		}
		found := ssh.FingerprintSHA256(key)
		if pin != "" && pin != found {
			return ""
		}
		pin = found
	}
	if scan.Err() != nil || reader.N == 0 {
		return ""
	}
	return pin
}
