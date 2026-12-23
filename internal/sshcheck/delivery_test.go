package sshcheck

import (
	"bytes"
	"crypto/sha256"
	"testing"

	"poweracorn/internal/secret"
)

func TestDeliveryCredentialBinding(t *testing.T) {
	seal, err := secret.Cipher(bytes.Repeat([]byte{4}, 32))
	if err != nil {
		t.Fatal(err)
	}
	allowed := true
	v := Vault{dir: t.TempDir(), seal: seal, approved: func(Target) bool { return allowed }}
	a := Account{Target: Target{Endpoint: "192.168.0.10:22", Fingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}, User: "ups"}
	req := KeyRequest{Account: a, Action: KeyCreate, Purpose: PasswordPurpose, Secret: []byte("fixture")}
	saved := v.Handle(t.Context(), req)
	rev := sha256.Sum256([]byte(saved.Revision))
	var used []byte
	if !v.WithDispatchPassword(a, rev, func(p []byte) {
		if !bytes.Equal(p, req.Secret) {
			t.Fatal("login")
		}
		used = p
	}) || len(used) == 0 || !bytes.Equal(used, make([]byte, len(used))) {
		t.Fatal("credential lifetime")
	}
	reject := func(other Account) {
		if v.WithDispatchPassword(other, rev, func([]byte) { t.Fatal("leak") }) {
			t.Fatal("binding")
		}
	}
	wrong := a
	wrong.User = "other"
	reject(wrong)
	allowed = false
	reject(a)
	allowed = true
	req.Expected = saved.Revision
	if v.Handle(t.Context(), req).Result != PasswordReady {
		t.Fatal("replace")
	}
	reject(a)
}
