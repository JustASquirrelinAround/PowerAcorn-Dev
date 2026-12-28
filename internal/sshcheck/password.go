package sshcheck

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"unicode/utf8"
)

const (
	PasswordPurpose        = "password"
	PasswordReady   Result = "password-ready"
	maxPassword            = 256
)

func validPasswordRevision(value string) bool {
	_, err := hex.DecodeString(value)
	return len(value) == 32 && err == nil
}

func validSecret(value []byte) bool {
	return len(value) > 0 && len(value) <= maxPassword && utf8.Valid(value) && !bytes.ContainsAny(value, "\x00\r\n")
}

func (r KeyRequest) validPasswordAction() bool {
	if r.Action == KeyCheckCommand {
		return ValidCommand(r.Draft) && r.Secret == nil && validPasswordRevision(r.Expected)
	}
	if r.Action == TestPermission {
		return r.Expected == "" && validSecret(r.Secret) && ValidCommand(r.Draft)
	}
	if r.Draft != "" {
		return false
	}
	if r.Action == TestLogin {
		return r.Expected == "" && validSecret(r.Secret)
	}
	if r.Action == KeyCreate {
		return validSecret(r.Secret) && (r.Expected == "" || validPasswordRevision(r.Expected))
	}
	if r.Secret != nil {
		return false
	}
	switch r.Action {
	case KeyStatus:
		return r.Expected == ""
	case KeyRemove, KeyAuthenticate:
		return validPasswordRevision(r.Expected)
	default:
		return false
	}
}

// Derive the revision from randomized ciphertext, never from a password hash.
func passwordRevision(sealed []byte) string {
	sum := sha256.Sum256(sealed)
	return hex.EncodeToString(sum[:16])
}

func passwordAAD(binding string) []byte {
	return []byte("poweracorn:ssh:password:" + vaultKeyID + ":" + binding)
}

func (v *Vault) password(ctx context.Context, doc keyDocument, binding string, r KeyRequest) KeyReply {
	result := func(value Result) KeyReply { return KeyReply{Result: value} }
	aad := passwordAAD(binding)
	sealed, exists := doc.Records[binding]
	if !exists {
		if r.Action != KeyCreate {
			return result(KeyMissing)
		}
		if r.Expected != "" {
			return result(KeyChanged)
		}
		if len(doc.Records) >= maxRecords {
			return result(VaultFull)
		}
	} else {
		plain, err := v.seal.Open(nil, nil, sealed, aad)
		defer clear(plain)
		password := bytes.TrimRight(plain, "\x00")
		if err != nil || len(plain) != maxPassword || !validSecret(password) {
			return result(VaultUnavailable)
		}
		revision := passwordRevision(sealed)
		if r.Action == KeyStatus {
			return KeyReply{Result: PasswordReady, Revision: revision}
		}
		if r.Expected != revision {
			return result(KeyChanged)
		}
		switch r.Action {
		case KeyRemove:
			delete(doc.Records, binding)
			if v.save(doc) != nil {
				return result(VaultUnavailable)
			}
			return result(KeyRemoved)
		case KeyCheckCommand:
			return checkLoginCommand(ctx, r.Account, password, r.Draft)
		case KeyAuthenticate:
			return passwordLogin(ctx, r.Account, password)
		}
	}
	// A fixed-size record keeps the password length out of the vault metadata.
	var padded [maxPassword]byte
	defer clear(padded[:])
	copy(padded[:], r.Secret)
	sealed = v.seal.Seal(nil, nil, padded[:], aad) // #nosec G407 -- NewGCMWithRandomNonce prepends a fresh nonce.
	doc.Records[binding] = sealed
	if v.save(doc) != nil {
		return result(VaultUnavailable)
	}
	return KeyReply{Result: PasswordReady, Revision: passwordRevision(sealed)}
}
