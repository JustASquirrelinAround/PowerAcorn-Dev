package main

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"poweracorn/internal/history"
	"poweracorn/internal/secret"
	"poweracorn/internal/sshcheck"
)

const keyDirectory = "/etc/poweracorn-credentials"
const automationDirectory = "/var/lib/poweracorn-automation"

var errRotationPending = errors.New("key rotation incomplete. Preserve both keys and repeat the same rotate-key command to finish rotation")
var errRotationUnsafe = errors.New("check the installed automation account, key ownership and permissions")
var errRotationBusy = errors.New("stop only poweracorn-automation.service during a maintenance window before rotating a key")

func masterName(name string) string {
	switch name {
	case "ssh":
		return "ssh-master.key"
	case "smtp":
		return "smtp-master.key"
	}
	return ""
}

// Both service and maintainer lock the same root-owned directory inode.
// The worker inherits this file description, even if the parent is killed.
func lockCredentials(path string, exclusive bool) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY, 0) // #nosec G304 -- Fixed credential directory.
	if err != nil {
		return nil, err
	}
	mode := syscall.LOCK_SH
	if exclusive {
		mode = syscall.LOCK_EX
	}
	if syscall.Flock(int(f.Fd()), mode|syscall.LOCK_NB) != nil {
		_ = f.Close()
		return nil, errRotationBusy
	}
	return f, nil
}

func groupNumber(name string) (uint32, error) {
	g, err := user.LookupGroup(name)
	if err != nil {
		return 0, errRotationUnsafe
	}
	n, err := strconv.ParseUint(g.Gid, 10, 32)
	if err != nil || n == 0 {
		return 0, errRotationUnsafe
	}
	return uint32(n), nil
}

func safeMaster(path string, owner, gid int) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0640 || info.Size() != 32 {
		return false
	}
	st := info.Sys().(*syscall.Stat_t)
	return st.Nlink == 1 && int(st.Uid) == owner && int(st.Gid) == gid
}

// Only key files are touched as root. The automation account validates
// and re-encrypts its own data. Never open its SQLite database as root.
func rotateKey(ctx context.Context, purpose string) error {
	if os.Getuid() != 0 || os.Geteuid() != 0 || masterName(purpose) == "" {
		return errors.New("usage as root: poweracorn rotate-key ssh|smtp")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// Also reject older running releases that predate the directory lock.
	check := exec.CommandContext(ctx, "/usr/bin/systemctl", "show", "--property=ActiveState", "--value", "poweracorn-automation.service")
	check.Env = []string{"LANG=C"}
	state, err := check.Output()
	if err != nil || strings.TrimSpace(string(state)) != "inactive" {
		return errRotationBusy
	}
	account, err := uid("poweracorn-automation")
	web, webErr := uid("poweracorn-web")
	gid, groupErr := groupNumber("poweracorn-secrets")
	if err != nil || webErr != nil || account == 0 || account == web || groupErr != nil {
		return errRotationUnsafe
	}
	dir, err := lockCredentials(keyDirectory, true)
	if err != nil {
		return err
	}
	defer dir.Close()
	worker := func(stage string) error {
		cmd := exec.CommandContext(ctx, "/proc/self/exe", "credential-worker", purpose, stage) // #nosec G204 -- Closed operation and stage, same binary, no shell.
		cmd.Dir = "/"
		cmd.Env = []string{"LANG=C"}
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: account, Gid: gid, Groups: []uint32{}}}
		cmd.ExtraFiles = []*os.File{dir}
		return cmd.Run()
	}
	if err = publishKey(dir, purpose, int(gid), worker); err != nil {
		return err
	}
	fmt.Printf("Rotated the %s master key. Start poweracorn-automation.service and check the saved connection.\n", purpose)
	return nil
}

func publishKey(dir *os.File, purpose string, gid int, worker func(string) error) error {
	info, err := dir.Stat()
	if err != nil || masterName(purpose) == "" || !info.IsDir() || info.Mode().Perm() != 0750 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() || int(info.Sys().(*syscall.Stat_t).Gid) != gid {
		return errRotationUnsafe
	}
	for _, other := range []string{"ssh", "smtp"} {
		if other != purpose && secret.RotationPending(filepath.Join(dir.Name(), masterName(other))) {
			return fmt.Errorf("%s: %w", other, errRotationPending)
		}
	}
	path := filepath.Join(dir.Name(), masterName(purpose))
	if !safeMaster(path, os.Geteuid(), gid) {
		return errRotationUnsafe
	}
	next := path + ".next"
	if _, err = os.Lstat(next); os.IsNotExist(err) {
		if worker("check") != nil {
			return errors.New("could not verify stored credentials. Check the selected store and its original key")
		}
		file, err := os.CreateTemp(dir.Name(), ".rotate-*")
		if err != nil {
			return err
		}
		defer os.Remove(file.Name())
		defer file.Close()
		key := make([]byte, 32)
		defer clear(key)
		rand.Read(key)
		if _, err = file.Write(key); err != nil {
			return err
		}
		if file.Chown(-1, gid) != nil || file.Chmod(0640) != nil || file.Sync() != nil || file.Close() != nil || os.Rename(file.Name(), next) != nil {
			return errRotationUnsafe
		}
	}
	if !safeMaster(next, os.Geteuid(), gid) || dir.Sync() != nil || worker("apply") != nil || worker("verify") != nil || os.Rename(next, path) != nil {
		return errRotationPending
	}
	return dir.Sync()
}

func rotationWorker(ctx context.Context, purpose, stage string) error {
	if _, err := peer("automation", "web"); err != nil || os.Getuid() == 0 || os.Geteuid() == 0 || masterName(purpose) == "" || (stage != "check" && stage != "apply" && stage != "verify") {
		return errRotationUnsafe
	}
	lock := os.NewFile(3, "rotation lock")
	if lock == nil {
		return errRotationUnsafe
	}
	defer lock.Close()
	got, err := lock.Stat()
	want, statErr := os.Lstat(keyDirectory)
	if err != nil || statErr != nil || !os.SameFile(got, want) || syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errRotationUnsafe
	}
	syscall.Umask(0077)
	path := filepath.Join(keyDirectory, masterName(purpose))
	load := func(path string) (cipher.AEAD, error) {
		key, err := secret.ReadMaster(path, 0)
		if err != nil {
			return nil, err
		}
		defer clear(key)
		return secret.Cipher(key)
	}
	if stage == "verify" {
		path += ".next"
	}
	current, err := load(path)
	if err != nil {
		return err
	}
	var next cipher.AEAD
	if stage == "apply" {
		next, err = load(path + ".next")
		if err != nil {
			return err
		}
	}
	if purpose == "smtp" {
		return history.RotateRoute(ctx, automationDirectory+"/history.db", current, next)
	}
	if _, err = os.Lstat(automationDirectory + "/ssh-keys.json"); err != nil {
		return err
	}
	return sshcheck.RotateVault(automationDirectory, current, next)
}
