package sshcheck

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"poweracorn/internal/secret"
)

// WithDispatchPassword never crosses IPC. Check the exact account,
// approval and ciphertext revision again before using a saved login.
func (v *Vault) WithDispatchPassword(a Account, revision [32]byte, use func([]byte)) bool {
	if v.seal == nil || !a.Valid() || !v.approved(a.Target) || secret.RotationPending(MasterPath) {
		return false
	}
	doc, err := v.load()
	if err != nil {
		return false
	}
	hash := sha256.Sum256([]byte(PasswordPurpose + ":" + a.binding()))
	binding := hex.EncodeToString(hash[:])
	sealed, ok := doc.Records[binding]
	if !ok || sha256.Sum256([]byte(passwordRevision(sealed))) != revision {
		return false
	}
	plain, err := v.seal.Open(nil, nil, sealed, passwordAAD(binding))
	defer clear(plain)
	password := bytes.TrimRight(plain, "\x00")
	if err != nil || len(plain) != maxPassword || !validSecret(password) {
		return false
	}
	if use != nil {
		use(password)
	}
	return true
}
