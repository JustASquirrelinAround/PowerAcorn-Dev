package sshcheck

import (
	"bytes"
	"crypto/cipher"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"strings"
)

// RotateVault runs only in an offline automation-account worker. Passing
// nil as next performs a read-only preflight. A crash after publishing the
// vault can leave it entirely under next, which is safe to resume.
func RotateVault(dir string, current, next cipher.AEAD) error {
	v := &Vault{dir: dir}
	doc, err := v.load()
	if err != nil {
		return err
	}
	invalid := errors.New("cannot authenticate SSH credential storage")
	previous, replaced := false, false
	for binding, record := range doc.Records {
		if _, err := hex.DecodeString(binding); err != nil || len(binding) != 64 || strings.ToLower(binding) != binding {
			return invalid
		}
		aad := keyAAD(binding)
		password := len(record) == maxPassword+current.Overhead()
		if password {
			aad = passwordAAD(binding)
		}
		plain, err := current.Open(nil, nil, record, aad)
		if err != nil && next != nil {
			plain, err = next.Open(nil, nil, record, aad)
			replaced = true
		} else {
			previous = true
		}
		if err != nil || previous && replaced || password && !validSecret(bytes.TrimRight(plain, "\x00")) || !password && len(plain) != ed25519.SeedSize {
			clear(plain)
			return invalid
		}
		if next != nil && previous {
			doc.Records[binding] = next.Seal(nil, nil, plain, aad) // #nosec G407 -- GCMWithRandomNonce prepends its own nonce.
		}
		clear(plain)
	}
	if next == nil {
		return nil
	}
	if !previous {
		// A previous apply may have stopped between rename and directory sync.
		return v.syncDir()
	}
	if err = v.save(doc); err != nil {
		return err
	}
	return RotateVault(dir, next, nil)
}
