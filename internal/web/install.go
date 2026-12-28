package web

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
	"poweracorn/internal/history"
	"poweracorn/internal/ipc"
	"poweracorn/internal/monitor"
	"poweracorn/internal/tempfiles"
)

const InstalledHTTPSPort = "443"

// #nosec G101 -- The markup declares a password input and contains no credential.
const passwordForm = `<!doctype html><html lang="en">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Sign in · PowerAcorn</title><link rel="icon" type="image/png" sizes="48x48" href="/favicon.png"><script src="/theme.js"></script><link rel="stylesheet" href="/signin.css"></head>
<body><header class="mast"><div><strong>PowerAcorn</strong></div></header><main class="signin"><section>
<h1>Sign in to PowerAcorn</h1>
<form method="post" action="/session">
<label for="password">Administrator password</label>
<input id="password" type="password" name="password" required maxlength="256" autocomplete="current-password">
<button>Sign in</button></form>
` + monitorReturnLink + `
<details class="context-help"><summary>Forgot password?</summary><div>
<p>Open a terminal on the Linux server running PowerAcorn. Ask its administrator for help if you don’t have access.</p>
<p><code translate="no">sudo poweracorn reset-password</code></p>
<p>Already signed in as root? Run <code translate="no">poweracorn reset-password</code> instead.</p>
<p>Enter the new password twice. This signs out every browser and keeps your UPS settings. Leave the PowerAcorn web service running.</p>
</div></details></section></main></body></html>`

type passwordRecord struct {
	Salt [16]byte
	Hash [32]byte
}

func passwordKey(password string, salt [16]byte) []byte {
	return argon2.IDKey([]byte(password), salt[:], 3, 64*1024, 2, 32)
}

func (p *passwordRecord) verify(password string) bool {
	return len(password) >= 12 && len(password) <= 256 &&
		subtle.ConstantTimeCompare(p.Hash[:], passwordKey(password, p.Salt)) == 1
}

func validPassword(password string) bool {
	return len(password) >= 12 && len(password) <= 256 && strings.TrimSpace(password) != ""
}

func newPasswordRecord(password string) passwordRecord {
	var record passwordRecord
	rand.Read(record.Salt[:])
	copy(record.Hash[:], passwordKey(password, record.Salt))
	return record
}

// Provision writes initial credentials into a private, newly created staging directory.
func Provision(dir, password string) error {
	if !validPassword(password) {
		return errors.New("password must contain 12 to 256 bytes and at least one non-space character")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	credential, err := json.Marshal(newPasswordRecord(password))
	if err != nil {
		return err
	}
	cert, _, err := identity(365 * 24 * time.Hour)
	if err != nil {
		return err
	}
	key, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		return err
	}
	for _, file := range []struct {
		name string
		data []byte
	}{
		{"password.json", credential},
		{"localhost.crt", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]})},
		{"localhost.key", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key})},
	} {
		f, err := root.OpenFile(file.name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, writeErr := f.Write(file.data)
		if err := errors.Join(writeErr, f.Close()); err != nil {
			return err
		}
	}
	return nil
}

func Installed(dir, stateDir string, read func(context.Context) (monitor.Snapshot, error), recent func(context.Context) ([]history.Event, error), health func(context.Context) (string, error), sshAccess SSHAccess) (*Server, tls.Certificate, string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, tls.Certificate{}, "", err
	}
	defer root.Close()
	tempfiles.Sweep(stateDir, ".web-state-")
	record, err := loadPassword(root, stateDir)
	if err != nil {
		return nil, tls.Certificate{}, "", err
	}
	public, err := root.ReadFile("localhost.crt")
	if err != nil {
		return nil, tls.Certificate{}, "", err
	}
	private, err := root.ReadFile("localhost.key")
	if err != nil {
		return nil, tls.Certificate{}, "", err
	}
	cert, err := tls.X509KeyPair(public, private)
	if err != nil {
		return nil, tls.Certificate{}, "", err
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return nil, tls.Certificate{}, "", err
	}
	if time.Now().After(leaf.NotAfter) {
		return nil, tls.Certificate{}, "", errors.New("localhost certificate expired")
	}
	if !managedDNSNames(leaf) {
		return nil, tls.Certificate{}, "", errors.New("unexpected dashboard DNS names")
	}
	server := newServer(read)
	server.allowedHosts, server.recent, server.automationHealth = certificateHosts(leaf), recent, health
	server.certificateExpires, server.password, server.passwordDir = leaf.NotAfter.UTC(), &record, stateDir
	server.setupUPS, server.checkSSH, server.sshKey = ipc.Setup, sshAccess.Check, sshAccess.Key
	server.names = nameStore{dir: stateDir}
	server.inventory = inventoryStore{dir: stateDir}
	server.settings = settingsStore{dir: stateDir}
	server.monitorAccess.load(stateDir)
	server.loadUpdates()
	return server, cert, fmt.Sprintf("%X", sha256.Sum256(cert.Certificate[0])), nil
}

func certificateHosts(leaf *x509.Certificate) map[string]bool {
	hosts := make(map[string]bool, 2*len(leaf.IPAddresses))
	for _, address := range leaf.IPAddresses {
		host := address.String()
		if address.To4() == nil {
			host = "[" + host + "]"
		}
		hosts[host] = true
		hosts[net.JoinHostPort(address.String(), InstalledHTTPSPort)] = true
	}
	if managedDNSNames(leaf) && len(leaf.DNSNames) == 2 {
		name := leaf.DNSNames[1]
		hosts[name] = true
		hosts[net.JoinHostPort(name, InstalledHTTPSPort)] = true
	}
	return hosts
}
