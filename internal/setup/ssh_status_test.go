package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"poweracorn/internal/sshcheck"
)

func TestSSHApprovedIdentityLookup(t *testing.T) {
	a := sshcheck.Approvals{Policy: filepath.Join(t.TempDir(), "policy"), Dir: t.TempDir(), Owner: uint32(os.Geteuid())}
	service := Service{Approvals: a}
	target := sshcheck.Target{Endpoint: "192.168.2.10:22", Fingerprint: "SHA256:" + strings.Repeat("A", 43)}
	request := Request{Operation: "ssh-pin-status", SSH: &target}
	if service.Handle(t.Context(), request).Ready || a.Approved(target) {
		t.Fatal("lookup granted access")
	}
	if a.Change(target, true) != "approved" || !service.Handle(t.Context(), request).Ready || !a.Approved(target) {
		t.Fatal("expected saved identity")
	}
	request.Identifier = "wrong"
	if service.Handle(t.Context(), request).Issue != "invalid" {
		t.Fatal("accepted extra parameters")
	}
	request.Identifier = ""
	if err := os.WriteFile(a.Policy, []byte(target.Endpoint), 0600); err != nil {
		t.Fatal(err)
	}
	if !a.Approved(target) || service.Handle(t.Context(), request).Ready {
		t.Fatal("manual endpoint is not a trusted pin")
	}
	request.Operation = "ssh-access-status"
	if result := service.Handle(t.Context(), request); !result.Ready || result.Issue != "host-policy" {
		t.Fatal("missing manual approval")
	}
	if err := os.WriteFile(a.Policy, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if result := service.Handle(t.Context(), request); result.Ready || result.Issue != "host-policy" {
		t.Fatal("empty policy did not block access")
	}
	if err := os.Remove(a.Policy); err != nil {
		t.Fatal(err)
	}
	if result := service.Handle(t.Context(), request); !result.Ready || result.Issue != "" {
		t.Fatal("app permission missing")
	}
}
