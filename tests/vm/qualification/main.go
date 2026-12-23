//go:build qualification

// Disposable guest roles. No outside routes, shell or command runner.
package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"

	"crypto/tls"
	"crypto/x509"

	"encoding/json"
	"errors"
	"fmt"

	"net"
	"net/http"

	"os"

	"time"

	"golang.org/x/crypto/ssh"

	"poweracorn/internal/ipc"
	"poweracorn/internal/monitor"

	"poweracorn/internal/sshcheck"
	"poweracorn/internal/web"
)

const ups = "cedar-river-12345678"

func check(err error) {
	if err != nil {
		panic(err)
	}
}
func read(path string) []byte {
	v, err := os.ReadFile(path) // #nosec G304 -- only constant paths in the isolated VM.
	check(err)
	return v
}
func write(path string, v []byte, uid int) {
	check(os.WriteFile(path, v, 0600))
	if uid > 0 {
		check(os.Chown(path, uid, -1))
	} else {
		check(os.Chmod(path, 0644)) // #nosec G302 -- public keys, certificate and reviewed plan only.
	}
}
func key() ed25519.PrivateKey { _, k, err := ed25519.GenerateKey(rand.Reader); check(err); return k }
func setup() {
	check(os.Mkdir("/etc/poweracorn", 0700))
	check(web.Provision("/etc/poweracorn", rand.Text()))
	for _, file := range []string{"localhost.crt", "localhost.key", "password.json", ""} {
		check(os.Chown("/etc/poweracorn/"+file, 4102, -1))
	}

	login := []byte(rand.Text())
	defer clear(login)
	for _, path := range []string{"/etc/poweracorn-credentials", sshcheck.ApprovalDir} {
		check(os.MkdirAll(path, 0750))
		check(os.Chown(path, 0, 4202))
		check(os.Chmod(path, 0750)) // #nosec G302 -- directory traversal for the isolated automation group only.
	}
	master := make([]byte, 32)
	_, err := rand.Read(master)
	check(err)
	check(os.WriteFile(sshcheck.MasterPath, master, 0600))
	clear(master)
	check(os.Chown(sshcheck.MasterPath, 0, 4202))
	check(os.Chmod(sshcheck.MasterPath, 0640)) // #nosec G302 -- same as the installed service.
	const dir = "/var/lib/poweracorn-automation"
	check(os.MkdirAll(dir, 0700))
	vault := sshcheck.OpenVault(dir)
	write("/run/device.login", login, 4104)
	var accounts []sshcheck.Account
	for n := range []string{"NAS", "Gateway"} {
		id := fmt.Sprint(n + 1)
		host := key()
		write("/run/host"+id+".key", host, 4104)
		signer, err := ssh.NewSignerFromKey(host)
		check(err)
		pin := ssh.FingerprintSHA256(signer.PublicKey())

		account := sshcheck.Account{User: "ups" + id, Target: sshcheck.Target{Endpoint: "192.168.97." + id + ":2222", Fingerprint: pin}}
		if sshcheck.HostApprovals().Change(account.Target, true) != "approved" {
			panic("approval failed")
		}
		accounts = append(accounts, account)
		saved := vault.Handle(context.Background(), sshcheck.KeyRequest{Account: account, Purpose: sshcheck.PasswordPurpose, Action: sshcheck.KeyCreate, Secret: login})
		if saved.Result != sshcheck.PasswordReady {
			panic("enrollment failed")
		}
	}
	data, err := json.Marshal(accounts)
	check(err)
	write("/run/accounts.json", data, 0)
	check(os.Chown(dir+"/ssh-keys.json", 4101, -1))
	check(os.Chown(dir, 4101, -1))
}
func device() {
	go serveSSH("1", "sudo -n /usr/syno/sbin/synopoweroff")
	serveSSH("2", "/sbin/poweroff")
}

func serveSSH(id, expected string) {
	signer, err := ssh.NewSignerFromKey(ed25519.PrivateKey(read("/run/host" + id + ".key")))
	check(err)
	cfg := &ssh.ServerConfig{MaxAuthTries: 1}
	login := string(read("/run/device.login"))
	if id == "1" {
		cfg.PasswordCallback = func(m ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if m.User() != "ups1" || string(password) != login {
				return nil, errors.New("wrong login")
			}
			return nil, nil
		}
	} else {
		cfg.KeyboardInteractiveCallback = func(m ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			a, e := ask("", "", []string{"Password:"}, []bool{false})
			if e != nil || len(a) != 1 || a[0] != login || m.User() != "ups2" {
				return nil, errors.New("wrong login")
			}
			return nil, nil
		}
	}
	cfg.AddHostKey(signer)
	l, err := net.Listen("tcp4", "192.168.97."+id+":2222")
	check(err)
	for {
		c, e := l.Accept()
		check(e)
		record(c, cfg, expected)
	}
}

func record(c net.Conn, cfg *ssh.ServerConfig, expected string) {
	defer c.Close()
	check(c.SetDeadline(time.Now().Add(6 * time.Second)))
	server, channels, global, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		return
	}
	defer server.Close()
	go ssh.DiscardRequests(global)
	ch, ok := <-channels
	if !ok || ch.ChannelType() != "session" {
		return
	}
	channel, requests, err := ch.Accept()
	check(err)
	defer channel.Close()
	req, ok := <-requests
	var packet struct{ Command string }
	if !ok || req.Type != "exec" || ssh.Unmarshal(req.Payload, &packet) != nil || packet.Command != expected {
		return
	}
	// Record the account name only. Never execute anything.
	f, err := os.OpenFile("/run/device/received", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	check(err)
	_, err = fmt.Fprintln(f, server.User())
	check(err)
	check(f.Close())
	if server.User() == "ups1" {
		return
	}
	check(req.Reply(true, nil))
	_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
	_ = channel.Close()
	_ = server.Wait()
}

func main() {
	if !bytes.Contains(read("/proc/cmdline"), []byte(" poweracorn.fixture=1 ")) {
		os.Exit(1)
	}
	switch os.Args[1] {
	case "setup":
		setup()
	case "device":
		device()
	case "web":
		for _, path := range []string{sshcheck.MasterPath, "/var/lib/poweracorn-automation/ssh-keys.json", "/run/host1.key"} {
			if _, err := os.ReadFile(path); !os.IsPermission(err) { // #nosec G304 -- fixed paths for denied-read checks.
				panic("web permission")
			}
		}
		s, err := ipc.Fetch(context.Background(), ipc.Socket, 4101)
		check(err)
		if s.Quality != "fresh" || len(s.Devices) != 1 || s.Devices[0].ID != ups {
			panic("web snapshot")
		}
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM(read("/etc/poweracorn/localhost.crt")) {
			panic("certificate")
		}
		client := http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}}}
		resp, err := client.Get("https://127.0.0.1/api/v1/monitor/snapshot")
		check(err)
		defer resp.Body.Close()
		var guest monitor.Snapshot
		check(json.NewDecoder(resp.Body).Decode(&guest))
		if resp.StatusCode != 200 || len(guest.Devices) != 1 || guest.Quality != "fresh" || guest.Devices[0].State != s.Devices[0].State {
			panic("HTTPS monitor")
		}
		fmt.Println("Guest HTTPS and automation IPC agree")
	default:
		panic("unknown role")
	}
}
