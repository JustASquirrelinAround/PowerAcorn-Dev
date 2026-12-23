package sshcheck

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"
	"poweracorn/internal/secret"
)

func TestApprovalPrecedenceAndPin(t *testing.T) {
	a := Approvals{Dir: t.TempDir(), Policy: filepath.Join(t.TempDir(), "policy"), Owner: uint32(os.Geteuid())}
	target := Target{"192.168.2.8:22", ssh.FingerprintSHA256(fixtureSigner(t).PublicKey())}
	changed := Target{target.Endpoint, ssh.FingerprintSHA256(fixtureSigner(t).PublicKey())}
	if a.Approved(target) || a.Change(target, true) != "approved" || !a.Approved(target) || a.Approved(changed) {
		t.Fatal("pin not enforced")
	}
	if a.Change(target, false) != "revoked" || a.Approved(target) {
		t.Fatal("failed to revoke")
	}
	if a.Change(target, true) != "approved" {
		t.Fatal("failed to reapprove")
	}
	if err := os.WriteFile(a.Policy, []byte("192.168.1.2:22\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if a.Approved(target) || a.Change(changed, true) != "host-policy" {
		t.Fatal("bypassed host policy")
	}
	if err := os.WriteFile(a.Policy, []byte(target.Endpoint), 0600); err != nil {
		t.Fatal(err)
	}
	if !a.Approved(target) {
		t.Fatal("host policy ignored")
	}
	if err := os.Chmod(a.Policy, 0666); err != nil {
		t.Fatal(err)
	}
	if a.Approved(target) {
		t.Fatal("unsafe policy")
	}
}

func TestImportDedicatedLoginKey(t *testing.T) {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pemKey, err := ssh.MarshalPrivateKey(private, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	encoded := pem.EncodeToMemory(pemKey)
	seed := ImportSeed(bytes.Clone(encoded))
	if !bytes.Equal(seed, private.Seed()) || ImportSeed(append(bytes.Clone(encoded), 'x')) != nil || ImportSeed([]byte("invalid")) != nil {
		t.Fatal("key validation")
	}
	seal, err := secret.Cipher(bytes.Repeat([]byte{44}, 32))
	if err != nil {
		t.Fatal(err)
	}
	v := Vault{dir: t.TempDir(), seal: seal, approved: func(Target) bool { return true }}
	r := KeyRequest{Account: Account{Target: Target{"192.168.1.20:22", ssh.FingerprintSHA256(fixtureSigner(t).PublicKey())}, User: "ups"}, Action: KeyImport, Secret: seed}
	reply := v.Handle(t.Context(), r)
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil || reply.Result != KeyReady || reply.Fingerprint != ssh.FingerprintSHA256(signer.PublicKey()) {
		t.Fatal("import failed")
	}
	if v.Handle(t.Context(), r).Result != KeyChanged {
		t.Fatal("overwrote existing key")
	}
	r.Purpose = SudoKeyPurpose
	if r.Valid() {
		t.Fatal("import allowed for sudo")
	}
	ciphertext, err := os.ReadFile(filepath.Join(v.dir, "ssh-keys.json"))
	if err != nil || bytes.Contains(ciphertext, seed) {
		t.Fatal("storage isolation")
	}
}

func TestDeliveryAndApprovalChangesDoNotOverlap(t *testing.T) {
	a := Approvals{Dir: t.TempDir(), Policy: filepath.Join(t.TempDir(), "absent"), Owner: uint32(os.Geteuid())}
	target := Target{"192.168.2.8:22", ssh.FingerprintSHA256(fixtureSigner(t).PublicKey())}
	if a.Change(target, true) != "approved" {
		t.Fatal("setup")
	}
	lock, err := a.LockDelivery()
	if err != nil {
		t.Fatal(err)
	}
	if a.Change(target, false) != "unavailable" || !a.Approved(target) {
		t.Fatal("changed during final check")
	}
	if lock.Close() != nil || a.Change(target, false) != "revoked" {
		t.Fatal("did not release")
	}
}
