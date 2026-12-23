package sshcheck

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"poweracorn/internal/secret"
)

func TestPasswordEnrollment(t *testing.T) {
	dir := t.TempDir()
	approved := false
	open := func() *Vault {
		seal, err := secret.Cipher(bytes.Repeat([]byte{12}, 32))
		if err != nil {
			t.Fatal(err)
		}
		return &Vault{dir: dir, seal: seal, approved: func(Target) bool { return approved }}
	}
	v := open()
	account := Account{Target: Target{Endpoint: "192.168.1.25:22", Fingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}, User: "upsops"}
	r := KeyRequest{Account: account, Purpose: PasswordPurpose}
	call := func(action KeyAction, expected string, value []byte, want Result) KeyReply {
		t.Helper()
		r.Action, r.Expected, r.Secret = action, expected, value
		got := v.Handle(t.Context(), r)
		if got.Result != want || !got.Valid() {
			t.Fatalf("%s got %s want %s", action, got.Result, want)
		}
		return got
	}
	password := []byte(" space-sensitive fixture ")
	call(KeyStatus, "", nil, KeyMissing)
	call(KeyCreate, "", password, Denied)
	approved = true
	for _, bad := range [][]byte{nil, {}, []byte("a\x00b"), []byte("a\n"), {0xff}, bytes.Repeat([]byte{'a'}, 257)} {
		call(KeyCreate, "", bad, Denied)
	}
	r.Purpose = SudoKeyPurpose
	call(KeyCreate, "", password, Denied)
	r.Purpose = ""
	call(KeyCreate, "", password, Denied)
	call(KeyCreate, "", nil, KeyReady)
	r.Purpose = PasswordPurpose
	saved := call(KeyCreate, "", password, PasswordReady)
	encoded, err := json.Marshal(r)
	if err != nil || bytes.Contains(encoded, []byte("secret")) || bytes.Contains(encoded, password) {
		t.Fatal("ordinary request serialization exposed an SSH credential")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "ssh-keys.json"))
	if err != nil || bytes.Contains(raw, password) || bytes.Contains(raw, []byte(account.User)) {
		t.Fatal("password exposed or missing vault", err)
	}
	v = open()
	if call(KeyStatus, "", nil, PasswordReady) != saved {
		t.Fatal("password did not survive reload")
	}
	call(KeyCreate, "", password, KeyChanged)
	if (KeyReply{Result: KeyMissing, KeyboardInteractive: true}).Valid() {
		t.Fatal("reported a login method without successful authentication")
	}
	call(KeyAuthenticate, strings.Repeat("0", 32), nil, KeyChanged)
	r.Draft = "sudo -n /example"
	call(KeyAuthenticate, saved.Revision, nil, Denied)
	r.Draft = ""
	call(KeyAuthenticate, saved.Revision, password, Denied)
	r.User = "another"
	call(KeyStatus, "", nil, KeyMissing)
	r.Account = account
	r.Endpoint = "192.168.1.26:22"
	call(KeyStatus, "", nil, KeyMissing)
	r.Account = account
	r.Fingerprint = ssh.FingerprintSHA256(fixtureSigner(t).PublicKey())
	call(KeyStatus, "", nil, KeyMissing)
	r.Account = account
	next := call(KeyCreate, saved.Revision, password, PasswordReady)
	if next.Revision == saved.Revision {
		t.Fatal("reused ciphertext revision")
	}
	call(KeyRemove, saved.Revision, nil, KeyChanged)
	call(KeyAuthenticate, saved.Revision, nil, KeyChanged)
	doc, err := v.load()
	if err != nil {
		t.Fatal(err)
	}
	for id, entry := range doc.Records {
		if id != account.binding() {
			entry[0] ^= 1
			if err := v.save(doc); err != nil {
				t.Fatal(err)
			}
			call(KeyStatus, "", nil, VaultUnavailable)
			entry[0] ^= 1
			if err := v.save(doc); err != nil {
				t.Fatal(err)
			}
		}
	}
	approved = false
	call(KeyAuthenticate, next.Revision, nil, Denied)
	call(KeyRemove, next.Revision, nil, KeyRemoved)
	call(KeyCreate, next.Revision, password, Denied)
	approved = true
	call(KeyCreate, next.Revision, password, KeyChanged)
	r.Purpose = ""
	call(KeyStatus, "", nil, KeyReady)
}

// A local SSH server accepts only the test password. No shell or command
// adapter is installed, and any request or channel is a test failure.
func TestPasswordLoginRequiresPinAndPasswordProof(t *testing.T) {
	host := fixtureSigner(t)
	pin := ssh.FingerprintSHA256(host.PublicKey())
	for _, tc := range []struct {
		name, pin   string
		mode        string
		interactive bool
		want        Result
		calls       int32
	}{
		{"verified", pin, "direct", false, Authenticated, 1},
		{"connection dropped before handshake", pin, "drop", false, HandshakeFailed, 0},
		{"cancelled while authenticating", pin, "cancel", false, AuthTimeout, 1},
		{"rejected", pin, "rejected", false, PasswordInterrupted, 1},
		{"another factor", pin, "partial", false, FurtherAuth, 1},
		{"anonymous", pin, "anonymous", false, AuthUnconfirmed, 0},
		{"changed host", "SHA256:" + strings.Repeat("A", 43), "direct", false, Changed, 0},
		{"key only", pin, "key", false, KeyOnly, 0},
		{"automatic prompt", pin, "prompt", true, Authenticated, 1},
		{"prompt alongside public key", pin, "key-prompt", true, Authenticated, 1},
		{"prefer direct when both offered", pin, "both", false, Authenticated, 1},
		{"no fallback after direct rejection", pin, "both-reject", false, PasswordInterrupted, 1},
		{"interactive rejection", pin, "prompt-reject", false, PasswordInterrupted, 1},
		{"final message", pin, "notice", true, Authenticated, 1},
		{"interactive changed host", "SHA256:" + strings.Repeat("A", 43), "prompt", false, Changed, 0},
		{"refuse visible input", pin, "echo", false, UnsupportedPrompt, 0},
		{"refuse otp", pin, "otp", false, UnsupportedPrompt, 0},
		{"refuse multiple prompts", pin, "multi", false, UnsupportedPrompt, 0},
		{"refuse second round", pin, "repeat", false, UnsupportedPrompt, 1},
		{"refuse instructions", pin, "instruction", false, UnsupportedPrompt, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var attempts atomic.Int32
			config := &ssh.ServerConfig{NoClientAuth: tc.mode == "anonymous", PasswordCallback: func(conn ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
				attempts.Add(1)
				if tc.mode == "cancel" {
					cancel()
					return nil, os.ErrPermission
				}
				if tc.mode == "rejected" || tc.mode == "both-reject" || conn.User() != "ups" || string(p) != " test fixture " {
					return nil, os.ErrPermission
				}
				if tc.mode == "partial" {
					return nil, &ssh.PartialSuccessError{Next: ssh.ServerAuthCallbacks{PublicKeyCallback: rejectPublicKey}}
				}
				return nil, nil
			}}
			switch tc.mode {
			case "key":
				config.PasswordCallback = nil
				config.PublicKeyCallback = rejectPublicKey
			case "direct", "rejected", "partial", "anonymous", "drop", "cancel":
			default:
				if tc.mode != "both" && tc.mode != "both-reject" {
					config.PasswordCallback = nil
				}
				if tc.mode == "key-prompt" {
					config.PublicKeyCallback = rejectPublicKey
				}
				config.KeyboardInteractiveCallback = func(_ ssh.ConnMetadata, challenge ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
					if tc.mode == "both" || tc.mode == "both-reject" {
						t.Error("attempted an unsolicited prompt")
					}
					questions, echo := []string{"Password: "}, []bool{tc.mode == "echo"}
					instruction := ""
					switch tc.mode {
					case "otp":
						questions[0] = "OTP:"
					case "instruction":
						instruction = "Enter recovery code"
					case "multi":
						questions, echo = append(questions, "OTP:"), append(echo, false)
					}
					for {
						answers, err := challenge("fixture", instruction, questions, echo)
						if err != nil {
							return nil, err
						}
						if attempts.Add(1) > 1 || len(answers) != 1 || answers[0] != " test fixture " {
							return nil, os.ErrPermission
						}
						if tc.mode == "prompt-reject" {
							return nil, os.ErrPermission
						}
						if tc.mode == "notice" {
							answers, err := challenge("", "message", nil, nil)
							if len(answers) != 0 {
								t.Error("answered informational message")
							}
							return nil, err
						}
						if tc.mode != "repeat" {
							return nil, nil
						}
					}
				}
			}
			config.AddHostKey(host)
			l, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			done := make(chan struct{})
			go func() {
				defer close(done)
				conn, err := l.Accept()
				if err != nil {
					t.Error(err)
					return
				}
				defer conn.Close()
				if tc.mode == "drop" {
					return
				}
				_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
				server, channels, requests, err := ssh.NewServerConn(conn, config)
				if err != nil {
					return
				}
				defer server.Close()
				for channels != nil || requests != nil {
					select {
					case _, ok := <-channels:
						if ok {
							t.Error("unexpected SSH channel")
							return
						}
						channels = nil
					case _, ok := <-requests:
						if ok {
							t.Error("unexpected global request")
							return
						}
						requests = nil
					}
				}
			}()
			account := Account{Target: Target{Endpoint: l.Addr().String(), Fingerprint: tc.pin}, User: "ups"}
			got := passwordLogin(ctx, account, []byte(" test fixture "))
			<-done
			if !got.Valid() || got.Result != tc.want || got.KeyboardInteractive != tc.interactive || attempts.Load() != tc.calls {
				t.Fatalf("result %+v with %d password attempts", got, attempts.Load())
			}
		})
	}
}

func rejectPublicKey(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) {
	return nil, os.ErrPermission
}
