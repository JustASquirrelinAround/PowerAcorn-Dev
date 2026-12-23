package sshcheck

import (
	"bytes"
	"crypto/ed25519"
	"encoding/pem"

	"golang.org/x/crypto/ssh"
)

// Import only an unencrypted, dedicated OpenSSH Ed25519 login key. Never
// forward a PEM document, passphrase or arbitrary key type to automation.
func ImportSeed(data []byte) []byte {
	defer clear(data)
	if len(data) > 2048 || !bytes.HasPrefix(data, []byte("-----BEGIN OPENSSH PRIVATE KEY-----")) {
		return nil
	}
	block, rest := pem.Decode(data)
	if block == nil {
		return nil
	}
	defer clear(block.Bytes)
	if block.Type != "OPENSSH PRIVATE KEY" || len(block.Headers) != 0 || len(bytes.TrimSpace(rest)) != 0 {
		return nil
	}
	raw, err := ssh.ParseRawPrivateKey(data)
	key, ok := raw.(*ed25519.PrivateKey)
	if err != nil || !ok || key == nil || len(*key) != ed25519.PrivateKeySize {
		return nil
	}
	defer clear(*key)
	derived := ed25519.NewKeyFromSeed((*key)[:ed25519.SeedSize])
	defer clear(derived)
	if !bytes.Equal(derived, *key) {
		return nil
	}
	return derived.Seed()
}
