package history

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"poweracorn/internal/secret"
)

func TestRotateRouteOffline(t *testing.T) {
	ctx := t.Context()
	old, err := secret.Cipher(bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	next, err := secret.Cipher(bytes.Repeat([]byte{2}, 32))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "history.db")
	if RotateRoute(ctx, path, old, next) == nil {
		t.Fatal("created missing database")
	}
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	j := Journal{Seal: old}
	j.recorder.Store(&Recorder{Store: store})
	if _, err = store.loadRoute(ctx, old, false); err != nil {
		t.Fatal(err)
	}
	req := savedRequest()
	status, err := j.Mail(ctx, req)
	if err != nil || status.Result != "saved" {
		t.Fatal(err, status)
	}
	store.Close()
	if RotateRoute(ctx, path, next, nil) == nil || RotateRoute(ctx, path, old, nil) != nil {
		t.Fatal("preflight")
	}
	if err = RotateRoute(ctx, path, old, next); err != nil {
		t.Fatal(err)
	}
	if err = RotateRoute(ctx, path, old, next); err != nil {
		t.Fatal("resume", err)
	}
	if RotateRoute(ctx, path, old, nil) == nil {
		t.Fatal("old master still works")
	}
	store, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	rev, err := store.loadRoute(ctx, next, false)
	if err != nil || rev != status.Revision || store.mail.current.credentials != *req.Credentials {
		t.Fatal("lost credentials or route binding", err)
	}
	if _, err = store.db.Exec("UPDATE smtp_route SET sealed=zeroblob(70)"); err != nil {
		t.Fatal(err)
	}
	if RotateRoute(ctx, path, old, next) == nil {
		t.Fatal("tampered ciphertext")
	}
}

func TestUnavailableMasterKeepsQueuedMail(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	path := filepath.Join(t.TempDir(), "queue.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	s.binding = "bound"
	now := time.Now()
	if err = s.save(ctx, []Event{{key: "original", Device: "rack", Kind: OnBattery, At: now}}, now); err != nil {
		t.Fatal(err)
	}
	s.Close()
	j := Journal{InvalidMail: true}
	done := make(chan struct{})
	go func() { defer close(done); j.Run(ctx, path) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(3 * time.Second)
	for j.Status() != Recording && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	result, err := j.Mail(ctx, MailRequest{Action: "status"})
	if err != nil || result.State != "invalid" || len(result.Deliveries) != 1 || result.Deliveries[0].Status != "queued" {
		t.Fatal(err, result)
	}
}
