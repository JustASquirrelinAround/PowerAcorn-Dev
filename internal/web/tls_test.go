package web

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestRepairLocalhostCertificate(t *testing.T) {
	dir := t.TempDir()
	const password = "test administrator password"
	if err := Provision(dir, password); err != nil {
		t.Fatal(err)
	}
	certificatePath := filepath.Join(dir, "localhost.crt")
	keyPath := filepath.Join(dir, "localhost.key")
	fresh, err := tls.LoadX509KeyPair(certificatePath, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	template, err := x509.ParseCertificate(fresh.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if template.Subject.CommonName != "localhost" || template.Issuer.CommonName != "localhost" {
		t.Fatal("new certificate needs a subject and issuer")
	}
	template.Subject.CommonName = ""
	template.RawSubject = nil
	key := fresh.PrivateKey.(*ecdsa.PrivateKey)
	legacy, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(certificatePath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: legacy}), 0600); err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	originalKey := read("localhost.key")
	originalPassword := read("password.json")
	if repaired, err := ConfigureWebCertificate(dir, []net.IP{net.IPv4(127, 0, 0, 1), net.IPv4(192, 168, 1, 20)}); err != nil || !repaired {
		t.Fatalf("repair returned %t, %v", repaired, err)
	}
	if !bytes.Equal(originalKey, read("localhost.key")) || !bytes.Equal(originalPassword, read("password.json")) {
		t.Fatal("repair changed the key or password")
	}
	repairedCertificate := read("localhost.crt")
	if repaired, err := ConfigureWebCertificate(dir, []net.IP{net.IPv4(127, 0, 0, 1), net.IPv4(192, 168, 1, 20)}); err != nil || repaired || !bytes.Equal(repairedCertificate, read("localhost.crt")) {
		t.Fatalf("repeated repair returned %t, %v", repaired, err)
	}

	curl, err := exec.LookPath("curl")
	if err != nil {
		t.Skip("curl is required to test the installer HTTPS probe")
	}
	pair, err := tls.LoadX509KeyPair(certificatePath, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{pair}}
	server.StartTLS()
	defer server.Close()
	_, port, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), curl, "--disable", "--noproxy", "*",
		"--cacert", certificatePath, "--max-time", "3", "--fail", "--silent", "--show-error", "https://127.0.0.1:"+port+"/")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("curl rejected the repaired certificate: %v\n%s", err, output)
	}
}

func TestRenewExpiredCertificate(t *testing.T) {
	for _, tc := range []struct {
		name    string
		changed bool
	}{{"same IP", false}, {"new IP", true}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := Provision(dir, "fixture administrator passphrase"); err != nil {
				t.Fatal(err)
			}
			certificatePath := filepath.Join(dir, "localhost.crt")
			keyPath := filepath.Join(dir, "localhost.key")
			pair, err := tls.LoadX509KeyPair(certificatePath, keyPath)
			if err != nil {
				t.Fatal(err)
			}
			key := pair.PrivateKey.(*ecdsa.PrivateKey)
			addresses := []net.IP{net.IPv4(127, 0, 0, 1), net.IPv4(192, 168, 1, 23)}
			expired, _, err := identityWithKey(key, -time.Hour, addresses)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(certificatePath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: expired.Certificate[0]}), 0600); err != nil {
				t.Fatal(err)
			}
			if tc.changed {
				addresses[1] = net.IPv4(192, 168, 1, 24)
			}
			if repaired, err := ConfigureWebCertificate(dir, addresses); err != nil || !repaired {
				t.Fatalf("renewal returned %t, %v", repaired, err)
			}
			renewed, err := tls.LoadX509KeyPair(certificatePath, keyPath)
			if err != nil || time.Until(renewed.Leaf.NotAfter) < 300*24*time.Hour {
				t.Fatal("expected a renewed certificate with the same key", err)
			}
			if renewed.Leaf.VerifyHostname(addresses[1].String()) != nil || (tc.changed && renewed.Leaf.VerifyHostname("192.168.1.23") == nil) || !renewed.PrivateKey.(*ecdsa.PrivateKey).Equal(key) {
				t.Fatal("stale IP or unexpected key rotation")
			}
		})
	}
}

func TestLiveRenewalRequiresInstalledKey(t *testing.T) {
	dir := t.TempDir()
	if err := Provision(dir, "fixture administrator passphrase"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "localhost.crt")
	cert, err := tls.LoadX509KeyPair(path, filepath.Join(dir, "localhost.key"))
	if err != nil {
		t.Fatal(err)
	}
	if next, err := renewedIdentity(dir, &cert); err != nil || next != nil {
		t.Fatal(err)
	}
	if changed, err := ConfigureWebCertificate(dir, []net.IP{net.IPv4(127, 0, 0, 1), net.IPv4(192, 168, 1, 30)}); err != nil || !changed {
		t.Fatal(err)
	}
	next, err := renewedIdentity(dir, &cert)
	if err != nil || next == nil || !certificateHosts(next.Leaf)["192.168.1.30"] {
		t.Fatal(err)
	}
	other, _, err := Identity()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := renewedIdentity(dir, &other); err == nil {
		t.Fatal("accepted key rotation")
	}
	if err := os.WriteFile(path, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := renewedIdentity(dir, next); err == nil {
		t.Fatal("accepted bad certificate")
	}
}

func TestRenewalRefreshesHostChecks(t *testing.T) {
	dir := t.TempDir()
	if err := Provision(dir, "fixture administrator passphrase"); err != nil {
		t.Fatal(err)
	}
	s, cert, _, err := Installed(dir, t.TempDir(), nil, nil, nil, SSHAccess{})
	if err != nil {
		t.Fatal(err)
	}
	cfg := s.renewableTLS(t.Context(), dir, cert, time.Millisecond)
	if _, err = ConfigureWebCertificate(dir, []net.IP{net.IPv4(127, 0, 0, 1), net.IPv4(192, 168, 1, 21)}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(time.Second); ; {
		current, err := cfg.GetCertificate(nil)
		if err != nil {
			t.Fatal(err)
		}
		if current.Leaf != nil && current.Leaf.VerifyHostname("192.168.1.21") == nil {
			s.identityMu.RLock()
			ok := s.allowedHosts["192.168.1.21:443"] && !s.allowedHosts["192.168.1.22"] && s.certificateExpires.Equal(current.Leaf.NotAfter)
			s.identityMu.RUnlock()
			if !ok {
				t.Fatal("stale host checks")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("web did not load certificate")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestRenewalRefusesSymlink(t *testing.T) {
	dir := t.TempDir()
	if err := Provision(dir, "fixture administrator passphrase"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "localhost.crt")
	if err := os.Rename(file, file+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("localhost.crt.saved", file); err != nil {
		t.Fatal(err)
	}
	if _, err := ConfigureWebCertificate(dir, []net.IP{net.IPv4(127, 0, 0, 1)}); err == nil {
		t.Fatal("followed symlink")
	}
}

func TestMachineNameAndIPv6Renewal(t *testing.T) {
	for _, invalid := range []string{"*.lan", "a..b", "10.0.0.1", "a:443", "-edge", "localhost", "host\x00name", "a/b"} {
		if got := machineName(invalid); got != "" {
			t.Fatal(got)
		}
	}
	dir := t.TempDir()
	if err := Provision(dir, "test administrator password"); err != nil {
		t.Fatal(err)
	}
	ips := []net.IP{net.IPv4(127, 0, 0, 1), net.ParseIP("fd00::45")}
	for _, host := range []string{"Ups-1.Home.", "ups-2.home"} {
		name := machineName(host)
		if changed, err := configureCertificate(dir, ips, name); !changed || err != nil {
			t.Fatal(err)
		}
		pair, err := tls.LoadX509KeyPair(filepath.Join(dir, "localhost.crt"), filepath.Join(dir, "localhost.key"))
		if err != nil {
			t.Fatal(err)
		}
		hosts := certificateHosts(pair.Leaf)
		if pair.Leaf.VerifyHostname(name) != nil || pair.Leaf.VerifyHostname("fd00::45") != nil || !hosts[name] || !hosts[name+":443"] || !hosts["[fd00::45]"] || !hosts["[fd00::45]:443"] || hosts["fd00::45"] || hosts["localhost"] || hosts["other.home"] || hosts["ups-1.home"] != (name == "ups-1.home") {
			t.Fatal(hosts)
		}
	}
}
