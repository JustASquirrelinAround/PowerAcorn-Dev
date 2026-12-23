package sshcheck

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestAllowlistRequiresExactApprovedPrivateEndpoint(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "targets")
	uid := uint32(os.Getuid())
	if err := os.WriteFile(path, []byte("# Approved equipment\n192.168.1.20:2222 # storage\n"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{"192.168.1.20:2222", "192.168.1.20:22", "192.168.1.21:2222", "127.0.0.1:2222"} {
		if got := allowed(path, address, uid); got != (address == "192.168.1.20:2222") {
			t.Errorf("approval for %s = %t", address, got)
		}
	}
	if allowed(path, "192.168.1.20:2222", uid+1) {
		t.Fatal("accepted allowlist belonging to another user")
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if allowed(link, "192.168.1.20:2222", uid) {
		t.Fatal("followed a symlink")
	}
	if err := os.Chmod(path, 0666); err != nil { // #nosec G302 -- Intentionally unsafe test fixture.
		t.Fatal(err)
	}
	if allowed(path, "192.168.1.20:2222", uid) {
		t.Fatal("accepted writable allowlist")
	}
}

func TestProbeVerifiesIdentityBeforeAuthentication(t *testing.T) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	var attemptedAuth atomic.Bool
	config := &ssh.ServerConfig{
		NoClientAuth: true, // #nosec G106 -- Fixture instruments the authentication boundary only.
		NoClientAuthCallback: func(ssh.ConnMetadata) (*ssh.Permissions, error) {
			attemptedAuth.Store(true)
			return nil, nil
		},
	}
	config.AddHostKey(signer)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	fingerprint := ssh.FingerprintSHA256(signer.PublicKey())
	for _, test := range []struct {
		fingerprint string
		want        Result
	}{
		{fingerprint, Verified}, {"", Discovered},
		{"SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", Changed},
	} {
		closed := make(chan error, 1)
		go func() {
			conn, err := listener.Accept()
			if err != nil {
				closed <- err
				return
			}
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(time.Second))
			server, _, _, err := ssh.NewServerConn(conn, config)
			if server != nil {
				_ = server.Close()
			}
			closed <- err
		}()
		var result Result
		if test.want == Discovered {
			reply := discover(t.Context(), Account{Target: Target{Endpoint: listener.Addr().String()}, User: "admin"})
			if !reply.Valid() || reply.Fingerprint != fingerprint {
				t.Fatal(reply)
			}
			result = reply.Result
		} else {
			result = probe(t.Context(), Target{Endpoint: listener.Addr().String(), Fingerprint: test.fingerprint})
		}
		if result != test.want {
			t.Errorf("probe = %s, want %s", result, test.want)
		}
		if err := <-closed; err == nil || attemptedAuth.Load() {
			t.Fatal("probe continued to authentication")
		}
	}
}

func TestProbeHonorsDeadlineWithoutSSHResponse(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if result := probe(ctx, Target{Endpoint: listener.Addr().String()}); result != Unavailable {
		t.Fatal(result)
	}
}
