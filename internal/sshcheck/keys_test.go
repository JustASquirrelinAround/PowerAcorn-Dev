package sshcheck

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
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

func fixtureSigner(t *testing.T) ssh.Signer {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

func TestVaultBindsEncryptedKeyAndSupportsReplacement(t *testing.T) {
	dir := t.TempDir()
	master := bytes.Repeat([]byte{42}, 32)
	approved := true
	open := func(key []byte) *Vault {
		seal, err := secret.Cipher(key)
		if err != nil {
			t.Fatal(err)
		}
		return &Vault{dir: dir, seal: seal, approved: func(Target) bool { return approved }}
	}
	vault := open(master)
	account := Account{Target: Target{Endpoint: "192.168.1.20:22", Fingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}, User: "ups"}
	request := KeyRequest{Account: account}
	call := func(action KeyAction, expected string, want Result) KeyReply {
		t.Helper()
		request.Action, request.Expected = action, expected
		reply := vault.Handle(t.Context(), request)
		if reply.Result != want || !reply.Valid() {
			t.Fatalf("%s returned %+v; want %s", action, reply, want)
		}
		return reply
	}
	call(KeyStatus, "", KeyMissing)
	approved = false
	call(KeyCreate, "", Denied)
	approved = true
	created := call(KeyCreate, "", KeyReady)
	disk := filepath.Join(dir, "ssh-keys.json")
	ciphertext, err := os.ReadFile(disk)
	if err != nil || strings.Contains(string(ciphertext), created.PublicKey) || strings.Contains(string(ciphertext), account.User) {
		t.Fatal("the vault file exposed key metadata", err)
	}
	vault = open(master)
	if key := call(KeyStatus, "", KeyReady); key != created {
		t.Fatal("reopening changed the saved key")
	}
	if key := call(KeyCreate, "", KeyReady); key != created {
		t.Fatal("retrying create changed the saved key")
	}
	other := request.Account
	other.User = "other"
	request.Account = other
	call(KeyStatus, "", KeyMissing)
	request.Account = account

	document, err := vault.load()
	if err != nil {
		t.Fatal(err)
	}
	sealed := document.Records[account.binding()]
	document.Records[other.binding()] = sealed
	if err := vault.save(document); err != nil {
		t.Fatal(err)
	}
	request.Account = other
	call(KeyStatus, "", VaultUnavailable)
	request.Account = account
	vault = open(bytes.Repeat([]byte{23}, 32))
	call(KeyStatus, "", VaultUnavailable)
	if err := os.WriteFile(disk, ciphertext, 0600); err != nil {
		t.Fatal(err)
	}

	vault = open(master)
	approved = false
	call(KeyAuthenticate, created.Fingerprint, Denied)
	call(KeyRemove, account.Fingerprint, KeyChanged)
	call(KeyRemove, created.Fingerprint, KeyRemoved)
	approved = true
	replacement := call(KeyCreate, "", KeyReady)
	if replacement.Fingerprint == created.Fingerprint {
		t.Fatal("replacement reused the removed key")
	}
	call(KeyRemove, created.Fingerprint, KeyChanged)

	contents, err := os.ReadFile(disk)
	if err != nil || json.Unmarshal(contents, &document) != nil {
		t.Fatal("could not read the replacement vault", err)
	}
	document.Records[account.binding()][0] ^= 1
	if err := vault.save(document); err != nil {
		t.Fatal(err)
	}
	call(KeyStatus, "", VaultUnavailable)
}

func TestMasterKeyRequiresPrivateOwnershipAndExactSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "master")
	owner := uint32(os.Geteuid())
	if err := os.WriteFile(path, make([]byte, 32), 0640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0640); err != nil {
		t.Fatal(err)
	}
	key, err := secret.ReadMaster(path, owner)
	if err != nil || len(key) != 32 {
		t.Fatal(err)
	}
	if _, err := secret.ReadMaster(path, owner+1); err == nil {
		t.Fatal("accepted master key with wrong owner")
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := secret.ReadMaster(path, owner); err == nil {
		t.Fatal("accepted world-readable master key")
	}
}

func TestAccountCheckVerifiesHostAndRequiresKeySignature(t *testing.T) {
	host, accountKey, otherKey := fixtureSigner(t), fixtureSigner(t), fixtureSigner(t)
	fingerprint := ssh.FingerprintSHA256(host.PublicKey())
	for _, tc := range []struct {
		name      string
		pin       string
		key       ssh.Signer
		allowNone bool
		want      Result
		wantAuth  bool
	}{
		{"correct account key", fingerprint, accountKey, false, Authenticated, true},
		{"wrong account key", fingerprint, otherKey, false, AuthUnconfirmed, true},
		{"server permits none", fingerprint, accountKey, true, AuthUnconfirmed, false},
		{"changed host key", "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", accountKey, false, Changed, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requested atomic.Bool
			config := &ssh.ServerConfig{
				NoClientAuth: tc.allowNone,
				PublicKeyCallback: func(conn ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
					requested.Store(true)
					if conn.User() != "ups" || !bytes.Equal(accountKey.PublicKey().Marshal(), key.Marshal()) {
						return nil, os.ErrPermission
					}
					return nil, nil
				},
			}
			config.AddHostKey(host)
			listener, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			attempts := make(chan int, 1)
			go func() {
				conn, err := listener.Accept()
				if err != nil {
					attempts <- -1
					return
				}
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(time.Second))
				server, channels, requests, err := ssh.NewServerConn(conn, config)
				count := 0
				if err == nil {
					defer server.Close()
					for channels != nil || requests != nil {
						select {
						case channel, ok := <-channels:
							if !ok {
								channels = nil
								continue
							}
							count++
							_ = channel.Reject(ssh.Prohibited, "fixture forbids sessions")
						case request, ok := <-requests:
							if !ok {
								requests = nil
								continue
							}
							count++
							_ = request.Reply(false, nil)
						}
					}
				}
				attempts <- count
			}()
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			got := authenticate(ctx, Target{Endpoint: listener.Addr().String(), Fingerprint: tc.pin}, "ups", tc.key)
			if got != tc.want || requested.Load() != tc.wantAuth {
				t.Errorf("check returned %s, key requested %t, want %s and %t", got, requested.Load(), tc.want, tc.wantAuth)
			}
			if count := <-attempts; count != 0 {
				t.Errorf("check attempted %d channels or requests", count)
			}
		})
	}
}
