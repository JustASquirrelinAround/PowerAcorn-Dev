package monitor

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRemoteNUTRequiresMutualTLS(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"ups.example.test"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, template, template, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	tlsCert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv, Leaf: cert}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	for _, test := range []struct {
		name, reply string
		auth        tls.ClientAuthType
		ok          bool
	}{
		{"ups.example.test", "OK STARTTLS\n", tls.RequireAndVerifyClientCert, true},
		{"other.example.test", "OK STARTTLS\n", tls.RequireAndVerifyClientCert, false},
		{"ups.example.test", "OK STARTTLS\n", tls.NoClientCert, false},
		{"ups.example.test", "ERR UNKNOWN\n", tls.RequireAndVerifyClientCert, false},
	} {
		a, b := net.Pipe()
		go func() {
			defer b.Close()
			var req [9]byte
			if _, e := io.ReadFull(b, req[:]); e != nil || string(req[:]) != "STARTTLS\n" {
				return
			}
			fmt.Fprint(b, test.reply)
			server := tls.Server(b, &tls.Config{Certificates: []tls.Certificate{tlsCert}, ClientAuth: test.auth, ClientCAs: roots, MinVersion: tls.VersionTLS12})
			if server.Handshake() == nil {
				fmt.Fprintln(server, "ready")
			}
		}()
		remote, e := remoteTLS(t.Context(), a, test.name, roots, &tlsCert)
		if (e == nil) != test.ok {
			t.Fatal(test.name, e)
		}
		if test.ok {
			var reply [6]byte
			if _, e = io.ReadFull(remote, reply[:]); e != nil || string(reply[:]) != "ready\n" {
				t.Fatal("server did not confirm client")
			}
			_ = remote.Close()
		}
	}
	dir := t.TempDir()
	key, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	pair := append(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), ca...)
	for name, data := range map[string][]byte{"nut-client": pair, "nut-ca": ca, "nut-remote": []byte(`{"address":"192.168.1.20","serverName":"ups.example.test","ups":"rack","alias":"remote_rack"}`)} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := NewNUT(time.Now).WithRemote(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "nut-client"), 0644); err != nil {
		t.Fatal(err)
	}
	if NewNUT(time.Now).WithRemote(dir) == nil {
		t.Fatal("accepted public credential")
	}
}

func TestRemoteSelectionAndIsolation(t *testing.T) {
	profile := remoteProfile{"192.168.1.2", "host.lan", "rack", "remote_rack"}
	for _, ip := range []string{"127.0.0.1", "8.8.8.8", "::1", "host.lan", "169.254.169.254", "10.0.0.2:80"} {
		profile.Address = ip
		if profile.valid() {
			t.Fatal("invalid address", ip)
		}
	}
	local := true
	remote := true
	reader := joinedReader{alias: profile.Alias, local: testReader(func(context.Context) ([]Device, error) {
		if !local {
			return nil, errors.New("offline")
		}
		return []Device{{ID: "local", State: "online", Flags: "OL"}}, nil
	}), remote: func(ctx context.Context) ([]Device, error) {
		if !remote {
			return nil, errors.New("offline")
		}
		return wire("BEGIN LIST UPS\nUPS private \"private\"\nUPS rack \"rack\"\nEND LIST UPS\n", "BEGIN LIST VAR rack\nVAR rack ups.status \"OB\"\nEND LIST VAR rack\n").read(ctx, "rack")
	}}
	list, err := reader.Read(t.Context())
	if err != nil || len(list) != 2 || !list[1].Remote || list[1].ID != "remote_rack" || list[1].VerifiedPower() != "on battery" {
		t.Fatal(list, err)
	}
	local = false
	list, err = reader.Read(t.Context())
	if err != nil || list[0].HasReadings() || !list[1].HasReadings() {
		t.Fatal(list, err)
	}
	local = true
	remote = false
	list, err = reader.Read(t.Context())
	if err != nil || !list[0].HasReadings() || list[1].HasReadings() {
		t.Fatal(list, err)
	}
}

func TestRemoteHasIndependentCapacity(t *testing.T) {
	reader := joinedReader{alias: "remote_desk", local: testReader(func(context.Context) ([]Device, error) {
		devices := make([]Device, maxUPS)
		for i := range devices {
			devices[i].ID = fmt.Sprintf("local%d", i)
		}
		return devices, nil
	}), remote: func(context.Context) ([]Device, error) { return []Device{{State: "online", Flags: "OL"}}, nil }}
	devices, err := reader.Read(t.Context())
	if err != nil || len(devices) != maxUPS+1 || !devices[maxUPS].Remote || devices[maxUPS].ID != "remote_desk" {
		t.Fatal(len(devices), err)
	}
}
