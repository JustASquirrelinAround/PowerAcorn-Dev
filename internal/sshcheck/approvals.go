package sshcheck

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"syscall"
)

const ApprovalDir = "/var/lib/poweracorn-ssh-approvals"

// Host policy always takes precedence, even when empty or unreadable. App
// grants are root-owned, bound to both address and pin, and reveal neither.
type Approvals struct {
	Policy, Dir string
	Owner       uint32
}

func HostApprovals() Approvals { return Approvals{Allowlist, ApprovalDir, 0} }

func (a Approvals) managed() bool { _, err := os.Lstat(a.Policy); return !os.IsNotExist(err) }

func (a Approvals) dir() (*os.Root, error) {
	info, err := os.Lstat(a.Dir)
	if err != nil || !info.IsDir() || info.Sys().(*syscall.Stat_t).Uid != a.Owner || info.Mode().Perm()&0022 != 0 {
		return nil, errors.New("unsafe approvals directory")
	}
	return os.OpenRoot(a.Dir)
}

func grantName(target Target) string {
	digest := sha256.Sum256([]byte(target.Endpoint + "\x00" + target.Fingerprint))
	return hex.EncodeToString(digest[:])
}

// Pinned requires a stored approval for this exact identity. The manual
// endpoint list alone never provides evidence of which key belongs there.
func (a Approvals) Pinned(t Target) bool {
	return t.Valid() && !a.managed() && a.hasGrant(t)
}

func (a Approvals) Approved(t Target) bool {
	approved, _ := a.Access(t)
	return approved
}

// Access reports the effective policy for a saved, pinned device. A manual
// endpoint permission cannot serve as evidence of a trusted host identity.
func (a Approvals) Access(t Target) (approved, manual bool) {
	if !t.Valid() {
		return false, false
	}
	if a.managed() {
		return allowed(a.Policy, t.Endpoint, a.Owner), true
	}
	return a.hasGrant(t), false
}

func (a Approvals) hasGrant(t Target) bool {
	root, err := a.dir()
	if err != nil {
		return false
	}
	defer root.Close()
	fi, err := root.Lstat(grantName(t))
	return err == nil && fi.Mode().IsRegular() && fi.Mode().Perm() == 0600 && fi.Size() == 0 && fi.Sys().(*syscall.Stat_t).Uid == a.Owner && fi.Sys().(*syscall.Stat_t).Nlink == 1
}

func (a Approvals) Change(t Target, approve bool) string {
	if !t.Valid() {
		return "invalid"
	}
	if a.managed() {
		return "host-policy"
	}
	root, err := a.dir()
	if err != nil {
		return "unavailable"
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return "unavailable"
	}
	defer dir.Close()
	if syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return "unavailable"
	}
	name := grantName(t)
	if approve {
		if a.Approved(t) {
			return "approved"
		}
		entries, err := dir.ReadDir(129)
		if (err != nil && !errors.Is(err, io.EOF)) || len(entries) >= 128 {
			return "unavailable"
		}
		file, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return "unavailable"
		}
		if errors.Join(file.Sync(), file.Close(), dir.Sync()) == nil && a.Approved(t) {
			return "approved"
		}
	} else {
		if err := root.Remove(name); err != nil && !os.IsNotExist(err) {
			return "unavailable"
		}
		if dir.Sync() == nil && !a.Approved(t) {
			return "revoked"
		}
	}
	return "unavailable"
}

// LockDelivery holds the same directory lock as a grant/revocation for the
// final approval read and the bounded SSH exec exchange.
func (a Approvals) LockDelivery() (*os.File, error) {
	root, err := a.dir()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(dir.Fd()), syscall.LOCK_SH|syscall.LOCK_NB); err != nil {
		_ = dir.Close()
		return nil, err
	}
	return dir, nil
}
