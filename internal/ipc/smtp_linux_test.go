package ipc

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"poweracorn/internal/history"
	"poweracorn/internal/monitor"
	"poweracorn/internal/relay"
)

func TestSMTPTransportPeersAndValidation(t *testing.T) {
	uid := uint32(os.Getuid())
	path := filepath.Join(shortSocketDir(t), "smtp")
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- serveSMTP(ctx, path, uid) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	for end := time.Now().Add(2 * time.Second); ; {
		info, err := os.Stat(path)
		if err == nil && info.Mode().Perm() == 0660 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("missing transport")
		}
		time.Sleep(time.Millisecond)
	}
	// Invalid input must be blocked before DNS or a TCP connection.
	denied := relay.Submission{Endpoint: relay.Endpoint{Host: "127.0.0.1", Port: 587, TLS: "starttls", From: "from@example.org", To: "to@example.org"}}
	if submitSMTP(ctx, path, uid, denied) != relay.Blocked || submitSMTP(ctx, path, uid+1, denied) != relay.Failed {
		t.Fatal("transport validation")
	}
	if submitSMTP(ctx, path+"-missing", uid, denied) != relay.Retry {
		t.Fatal("missing socket")
	}
	for _, tc := range []struct {
		client uint32
		body   string
	}{{uid + 1, submitHeader + "{}"}, {uid, submitHeader + `{"command":"unexpected"}`}, {uid, "invalid"}} {
		l, err := net.ListenUnix("unixpacket", &net.UnixAddr{Name: path + "-peer", Net: "unixpacket"})
		if err != nil {
			t.Fatal(err)
		}
		c, err := net.Dial("unixpacket", path+"-peer")
		if err != nil {
			t.Fatal(err)
		}
		conn, err := l.AcceptUnix()
		if err != nil {
			t.Fatal(err)
		}
		c.SetDeadline(time.Now().Add(time.Second))
		if _, err = c.Write([]byte(tc.body)); err != nil {
			t.Fatal(err)
		}
		smtpRequest(ctx, conn, tc.client)
		var b [32]byte
		if n, _ := c.Read(b[:]); n != 0 {
			t.Fatal("unexpected reply")
		}
		c.Close()
		l.Close()
	}
}
func TestMailActionIPC(t *testing.T) {
	uid := uint32(os.Getuid())
	path := start(t, uid, monitor.Snapshot{}, nil, nil, nil)
	for _, action := range []string{"check", "disable"} {
		status, err := Mail(t.Context(), path, uid, history.MailRequest{Action: action, Revision: "saved"})
		if err != nil || status.State != "configured" {
			t.Fatal(status, err)
		}
	}
	if _, err := Mail(t.Context(), path, uid, history.MailRequest{Action: "test", Revision: "extra"}); err == nil {
		t.Fatal("unexpected test payload")
	}
}
