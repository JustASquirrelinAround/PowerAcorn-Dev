package monitor

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"regexp"
	"strings"
	"time"
)

// Remote monitoring is opt-in at the host. It cannot supply a device to the
// local setup helper, hold a NUT monitor login, or issue a command.
type remoteProfile struct {
	Address    string `json:"address"`
	ServerName string `json:"serverName"`
	UPS        string `json:"ups"`
	Alias      string `json:"alias"`
}

var remoteID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var tlsName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]{0,251}[a-zA-Z0-9]$`)
var errRemote = errors.New("remote NUT credentials or connection unavailable")

func (p remoteProfile) valid() bool {
	ip, e := netip.ParseAddr(p.Address)
	return e == nil && ip.Is4() && ip.IsPrivate() && ip.String() == p.Address && tlsName.MatchString(p.ServerName) && !strings.Contains(p.ServerName, "..") && remoteID.MatchString(p.UPS) && remoteID.MatchString(p.Alias) && strings.HasPrefix(p.Alias, "remote_") && len(p.Alias) > 7
}

func credential(root *os.Root, name string) ([]byte, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 32768 || info.Mode().Perm()&0077 != 0 {
		return nil, errRemote
	}
	return root.ReadFile(name)
}

// WithRemote reads systemd's read-only credentials directory once at start.
// The three files and any TLS errors never cross the automation boundary.
func (m *Monitor) WithRemote(directory string) error {
	if m.latest.Source != "nut" {
		return errRemote
	}
	if directory == "" {
		return nil
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return errRemote
	}
	defer root.Close()
	data, err := credential(root, "nut-remote")
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return errRemote
	}
	var p remoteProfile
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&p) != nil || decoder.Decode(new(any)) != io.EOF || !p.valid() {
		return errRemote
	}
	ca, err := credential(root, "nut-ca")
	roots := x509.NewCertPool()
	if err != nil || !roots.AppendCertsFromPEM(ca) {
		return errRemote
	}
	pair, err := credential(root, "nut-client")
	if err != nil {
		return errRemote
	}
	defer clear(pair)
	cert, err := tls.X509KeyPair(pair, pair)
	if err != nil {
		return errRemote
	}
	remote := Protocol{Connect: func(ctx context.Context) (net.Conn, error) {
		conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp4", net.JoinHostPort(p.Address, "3493"))
		if err != nil {
			return nil, errRemote
		}
		return remoteTLS(ctx, conn, p.ServerName, roots, &cert)
	}}
	m.reader = &joinedReader{local: m.reader, alias: p.Alias, remote: func(ctx context.Context) ([]Device, error) { return remote.read(ctx, p.UPS) }}
	return nil
}

func remoteTLS(ctx context.Context, conn net.Conn, name string, roots *x509.CertPool, cert *tls.Certificate) (net.Conn, error) {
	ok := false
	defer func() {
		if !ok {
			_ = conn.Close()
		}
	}()
	if conn.SetDeadline(time.Now().Add(2*time.Second)) != nil {
		return nil, errRemote
	}
	if _, err := io.WriteString(conn, "STARTTLS\n"); err != nil {
		return nil, errRemote
	}
	const ack = "OK STARTTLS\n"
	var reply [len(ack)]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil || string(reply[:]) != ack {
		return nil, errRemote
	}
	requested := false
	client := tls.Client(conn, &tls.Config{MinVersion: tls.VersionTLS12, ServerName: name, RootCAs: roots,
		GetClientCertificate: func(info *tls.CertificateRequestInfo) (*tls.Certificate, error) {
			if err := info.SupportsCertificate(cert); err != nil {
				return nil, errRemote
			}
			requested = true
			return cert, nil
		}})
	if client.HandshakeContext(ctx) != nil || !requested {
		return nil, errRemote
	}
	ok = true
	return client, nil
}

type joinedReader struct {
	local     Reader
	alias     string
	remote    func(context.Context) ([]Device, error)
	lastLocal []string
}

// One poller owns the reader. Both endpoints have independent deadlines.
// A failed endpoint contributes no old measurements or power evidence.
func (j *joinedReader) Read(ctx context.Context) ([]Device, error) {
	remote := make(chan Device, 1)
	go func() {
		c, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		devices, err := j.remote(c)
		d := Device{State: "unknown", Quality: DriverDisconnected}
		if err == nil && c.Err() == nil && len(devices) == 1 {
			d = devices[0]
		}
		d.ID = j.alias
		d.Remote = true
		remote <- d
	}()
	devices, err := j.local.Read(ctx)
	d := <-remote
	if err != nil {
		if !d.HasReadings() {
			return nil, err
		}
		devices = nil
		for _, id := range j.lastLocal {
			devices = append(devices, Device{ID: id, State: "unknown", Quality: DriverDisconnected})
		}
	} else {
		var ids []string
		for _, item := range devices {
			if item.ID == j.alias {
				return nil, errors.New("ambiguous remote UPS alias")
			}
			ids = append(ids, item.ID)
		}
		j.lastLocal = ids
	}
	return append(devices, d), nil
}
