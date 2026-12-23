package live

import (
	"context"
	"crypto/sha256"
	"net"
	"time"

	"golang.org/x/crypto/ssh"
	"poweracorn/internal/sshcheck"
)

const completed = "Shutdown command completed."
const failed = "Could not connect. Check the address and SSH login."
const mismatch = "SSH host key changed. Check the device before reconnecting."

func (a *manager) deliver(ctx context.Context, r record, claim func() bool) string {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	account := r.Plan.Account
	// Bind only this connection to the ciphertext revision. Offline key
	// rotation re-encrypts the same password. Recheck this revision before claiming
	// delivery so a concurrent edit invalidates the old login.
	result := "Check the saved SSH password and host key."
	key := a.vault.Handle(ctx, sshcheck.KeyRequest{Action: sshcheck.KeyStatus, Purpose: sshcheck.PasswordPurpose, Account: account})
	if key.Result != sshcheck.PasswordReady {
		return result
	}
	revision := sha256.Sum256([]byte(key.Revision))
	a.vault.WithDispatchPassword(account, revision, func(password []byte) {
		conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", account.Endpoint)
		if err != nil {
			result = failed
			return
		}
		blocked := false
		result = sendSSH(ctx, conn, r, password, func() bool {
			lock, err := sshcheck.HostApprovals().LockDelivery()
			if err != nil {
				blocked = true
				return false
			}
			defer lock.Close()
			blocked = !a.vault.WithDispatchPassword(account, revision, nil)
			return !blocked && claim()
		})
		if blocked {
			result = failed
		}
	})
	return result
}

func sendSSH(ctx context.Context, conn net.Conn, r record, password []byte, claim func() bool) string {
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if !r.Plan.Valid() {
		return failed
	}
	login, used, _ := sshcheck.PasswordAuth(password)
	account := r.Plan.Account
	changed := false
	config := &ssh.ClientConfig{User: account.User, HostKeyAlgorithms: sshcheck.HostAlgorithms(), AuthCallback: login, HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
		if ssh.FingerprintSHA256(k) != account.Fingerprint {
			changed = true
			return unavailable
		}
		return nil
	}}
	c, ch, req, err := ssh.NewClientConn(conn, account.Endpoint, config)
	if err != nil {
		if changed {
			return mismatch
		}
		return failed
	}
	client := ssh.NewClient(c, ch, req)
	defer client.Close()
	if !*used {
		return failed
	}
	session, err := client.NewSession()
	if err != nil {
		return failed
	}
	defer session.Close()
	command, err := sshcheck.PrepareCommand(session, r.Plan.Command, password)
	if err != nil {
		return failed
	}
	if ctx.Err() != nil {
		return failed
	}
	if !claim() {
		return ""
	}
	if session.Start(command) != nil {
		return unknown
	}
	if err := session.Wait(); err != nil {
		if _, ok := err.(*ssh.ExitError); ok {
			return "The device rejected the shutdown command."
		}
		return unknown
	}
	return completed
}
