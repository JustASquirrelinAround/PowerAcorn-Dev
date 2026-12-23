package sshcheck

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"poweracorn/internal/secret"
)

func TestRotateVault(t *testing.T) {
	dir := t.TempDir()
	old, err := secret.Cipher(bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	next, err := secret.Cipher(bytes.Repeat([]byte{2}, 32))
	if err != nil {
		t.Fatal(err)
	}
	v := Vault{dir: dir, seal: old, approved: func(Target) bool { return true }}
	req := KeyRequest{Account: Account{Target: Target{Endpoint: "10.0.0.1:22", Fingerprint: "SHA256:" + strings.Repeat("A", 43)}, User: "test"}, Action: KeyCreate}
	login := v.Handle(t.Context(), req)
	req.Purpose = SudoKeyPurpose
	sudo := v.Handle(t.Context(), req)
	req.Purpose, req.Secret = PasswordPurpose, []byte("fixture value")
	password := v.Handle(t.Context(), req)
	if login.Result != KeyReady || sudo.Result != KeyReady || password.Result != PasswordReady {
		t.Fatal("fixture enrollment")
	}
	before, err := v.load()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "ssh-keys.json")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if RotateVault(dir, next, nil) == nil || RotateVault(dir, old, nil) != nil {
		t.Fatal("key preflight")
	}
	if b, e := os.ReadFile(file); e != nil || !bytes.Equal(b, raw) {
		t.Fatal("preflight changed storage")
	}
	if err = RotateVault(dir, old, next); err != nil {
		t.Fatal(err)
	}
	if RotateVault(dir, old, nil) == nil || RotateVault(dir, next, nil) != nil {
		t.Fatal("wrong key accepted")
	}
	rotated, err := os.ReadFile(file)
	if err != nil || bytes.Contains(rotated, req.Secret) || bytes.Equal(raw, rotated) {
		t.Fatal("bad rotation")
	}
	if err = RotateVault(dir, old, next); err != nil {
		t.Fatal(err)
	}
	if b, e := os.ReadFile(file); e != nil || !bytes.Equal(b, rotated) {
		t.Fatal("resume rewrote records")
	}
	v.seal = next
	req.Action, req.Secret = KeyStatus, nil
	if reply := v.Handle(t.Context(), req); reply.Result != PasswordReady || reply.Revision == password.Revision {
		t.Fatal("stale password revision")
	}
	req.Purpose = ""
	if v.Handle(t.Context(), req) != login {
		t.Fatal("login key changed")
	}
	req.Purpose = SudoKeyPurpose
	if v.Handle(t.Context(), req) != sudo {
		t.Fatal("sudo key changed")
	}
	after, err := v.load()
	if err != nil {
		t.Fatal(err)
	}
	for id, record := range before.Records {
		after.Records[id] = record
		break
	}
	if v.save(after) != nil || RotateVault(dir, old, next) == nil {
		t.Fatal("mixed records accepted")
	}
	for id, record := range before.Records {
		record[4] ^= 1
		before.Records[id] = record
		break
	}
	if v.save(before) != nil || RotateVault(dir, old, next) == nil {
		t.Fatal("tampered record accepted")
	}
}
