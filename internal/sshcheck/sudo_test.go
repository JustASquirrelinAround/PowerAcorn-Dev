package sshcheck

import (
	"bytes"
	"context"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"poweracorn/internal/secret"
)

func TestSudoTargetSupportsOnlyPlainAbsoluteCommands(t *testing.T) {
	for _, tc := range []struct {
		draft string
		want  sudoTarget
	}{
		{"sudo -n /sbin/poweroff", "/sbin/poweroff"},
		{"/usr/bin/sudo -n -- /usr/sbin/shutdown -h now", "/usr/sbin/shutdown -h now"},
		{"sudo -n poweroff", ""},
		{"sudo -n /sbin//poweroff", ""},
		{"sudo -n /sbin/../poweroff", ""},
		{"sudo -n /", ""},
		{"sudo -n -u root /sbin/poweroff", ""},
		{"sudo -n /bin/false; /sbin/poweroff", ""},
		{"sudo -n /bin/false $(poweroff)", ""},
		{"sudo -n /bin/false\n/sbin/poweroff", ""},
		{"sudo -n /bin/false \"quoted\"", ""},
		{"sudo -n /bin/false " + strings.Repeat("x", 256), ""},
	} {
		if got, ok := SudoTarget(tc.draft); got != tc.want || ok != (tc.want != "") {
			t.Errorf("%q produced %q, eligible %t", tc.draft, got, ok)
		}
	}
	target, ok := SudoTarget("sudo -n /sbin/poweroff")
	if !ok || target.Entry("public-key") != `restrict,command="/usr/bin/sudo -n -l -- /sbin/poweroff" public-key` {
		t.Fatal("entry does not constrain sudo to listing the exact saved command")
	}
}

func TestSudoCheckSendsOnlyInertRequestAndConfirmsExactListing(t *testing.T) {
	host, checkKey := fixtureSigner(t), fixtureSigner(t)
	pin := ssh.FingerprintSHA256(host.PublicKey())
	const target sudoTarget = "/usr/sbin/shutdown -h now"
	for _, tc := range []struct {
		name        string
		fingerprint string
		output      string
		status      uint32
		want        Result
		wantSession bool
	}{
		{"exact listing", pin, string(target) + "\n", 0, SudoListed, true},
		{"previous command", pin, "/sbin/poweroff\n", 0, SudoUnconfirmed, true},
		{"fallback false", pin, "", 1, SudoUnconfirmed, true},
		{"failed with matching output", pin, string(target) + "\n", 1, SudoUnconfirmed, true},
		{"oversized output", pin, strings.Repeat(" ", 1200) + string(target), 0, SudoUnconfirmed, true},
		{"host key mismatch", "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "", 1, Changed, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			listener, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			config := &ssh.ServerConfig{PublicKeyCallback: func(conn ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
				if conn.User() == "ups" && bytes.Equal(key.Marshal(), checkKey.PublicKey().Marshal()) {
					return nil, nil
				}
				return nil, os.ErrPermission
			}}
			config.AddHostKey(host)
			observed := make(chan string, 1)
			go func() {
				conn, err := listener.Accept()
				if err != nil {
					observed <- "accept failed"
					return
				}
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
				server, channels, requests, err := ssh.NewServerConn(conn, config)
				if err != nil {
					observed <- ""
					return
				}
				defer server.Close()
				go ssh.DiscardRequests(requests)
				channel, ok := <-channels
				if !ok || channel.ChannelType() != "session" {
					observed <- "missing session"
					return
				}
				session, received, err := channel.Accept()
				if err != nil {
					observed <- "channel accept failed"
					return
				}
				defer session.Close()
				request, ok := <-received
				var payload struct{ Command string }
				if !ok || request.Type != "exec" || ssh.Unmarshal(request.Payload, &payload) != nil {
					observed <- "non-exec request"
					return
				}
				observed <- payload.Command
				_ = request.Reply(true, nil)
				_, _ = session.Write([]byte(tc.output))
				_, _ = session.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{tc.status}))
			}()
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			got := connect(ctx, Target{Endpoint: listener.Addr().String(), Fingerprint: tc.fingerprint}, "ups",
				&signingProof{Signer: checkKey}, target)
			wantRequest := ""
			if tc.wantSession {
				wantRequest = "/bin/false"
			}
			if request := <-observed; request != wantRequest || got != tc.want {
				t.Fatalf("request %q returned %s, want %q and %s", request, got, wantRequest, tc.want)
			}
		})
	}
}

func TestVaultKeepsSudoAndLoginCredentialsSeparate(t *testing.T) {
	seal, err := secret.Cipher(bytes.Repeat([]byte{42}, 32))
	if err != nil {
		t.Fatal(err)
	}
	v := Vault{dir: t.TempDir(), seal: seal, approved: func(Target) bool { return true }}
	request := KeyRequest{Account: Account{Target: Target{
		Endpoint: "192.168.1.20:22", Fingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	}, User: "ups"}, Action: KeyCreate}
	loginKey := v.Handle(t.Context(), request)
	request.Purpose = SudoKeyPurpose
	checkKey := v.Handle(t.Context(), request)
	if !loginKey.Valid() || !checkKey.Valid() || loginKey.Result != KeyReady || checkKey.Result != KeyReady || loginKey.PublicKey == checkKey.PublicKey {
		t.Fatal("expected independent public keys")
	}
	request.Action, request.Expected, request.Draft = KeyAuthenticate, loginKey.Fingerprint, "sudo -n /sbin/poweroff"
	if got := v.Handle(t.Context(), request); got.Result != KeyChanged {
		t.Fatal("sudo check accepted the login-only key", got.Result)
	}
	request.Action, request.Expected, request.Draft = KeyRemove, checkKey.Fingerprint, ""
	if got := v.Handle(t.Context(), request); got.Result != KeyRemoved {
		t.Fatal("could not remove the sudo check key", got.Result)
	}
	request.Action, request.Expected, request.Purpose = KeyStatus, "", ""
	if got := v.Handle(t.Context(), request); got != loginKey {
		t.Fatal("removing sudo key affected the login key", got.Result)
	}
}
