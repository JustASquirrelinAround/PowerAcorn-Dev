// Package relay delivers fixed messages through verified SMTP relays.
package relay

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"regexp"
	"strings"
	"time"
)

const (
	Accepted  = "accepted"
	Retry     = "retry"
	Failed    = "failed"
	Uncertain = "uncertain"
)

type Config struct{ from, to, name string }

var simpleAddress = regexp.MustCompile(`^[a-zA-Z0-9_+.-]+@[a-zA-Z0-9.-]+$`)
var dnsName = regexp.MustCompile(`^[a-zA-Z0-9.-]+$`)

func validAddress(address string) bool {
	if len(address) > 254 || !simpleAddress.MatchString(address) {
		return false
	}
	parsed, err := mail.ParseAddress(address)
	return err == nil && parsed.Address == address
}

func New(from, to, name string) (Config, error) {
	if from == "" && to == "" && name == "" {
		return Config{}, nil
	}
	if !validAddress(from) || !validAddress(to) || len(name) > 253 || !dnsName.MatchString(name) {
		return Config{}, errors.New("invalid local mail configuration")
	}
	return Config{from, to, name}, nil
}

// A changed destination must never inherit an earlier recipient's pending alerts.
func (c Config) Binding() string {
	if c.name == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(c.from+"\x00"+c.to+"\x00"+c.name)))
}

type Message struct {
	Target, Detail                         string
	Charge, Runtime, MinCharge, MinRuntime *int
	Interrupted                            bool
	ID                                     string
	At                                     time.Time
	Kind                                   string
	Device                                 string
}

type limitedConn struct {
	net.Conn
	input io.Reader
}

func bounded(conn net.Conn, n int64) net.Conn { return limitedConn{conn, io.LimitReader(conn, n)} }

func (c limitedConn) Read(p []byte) (int, error) { return c.input.Read(p) }

func (c Config) Send(ctx context.Context, msg Message) string {
	if c.name == "" {
		return Failed
	}
	dialer := net.Dialer{Timeout: 5 * time.Second}
	raw, err := dialer.DialContext(ctx, "tcp4", "127.0.0.1:465")
	if err != nil {
		return Retry
	}
	defer raw.Close()
	return c.sendTLS(ctx, raw, nil, msg)
}

func (c Config) sendTLS(ctx context.Context, raw net.Conn, roots *x509.CertPool, msg Message) string {
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	defer stop()
	conn := tls.Client(raw, &tls.Config{ServerName: c.name, RootCAs: roots, MinVersion: tls.VersionTLS12})
	if conn.SetDeadline(time.Now().Add(8*time.Second)) != nil || conn.HandshakeContext(ctx) != nil {
		return Retry
	}
	return c.submit(bounded(conn, 32<<10), msg)
}

func outcome(err error, ambiguous bool) string {
	var reply *textproto.Error
	if errors.As(err, &reply) {
		if reply.Code >= 500 {
			return Failed
		}
		if reply.Code >= 400 {
			return Retry
		}
	}
	if ambiguous {
		return Uncertain
	}
	return Retry
}

var safeEvent = regexp.MustCompile(`^[a-z_]{1,48}$`)
var safeID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func (c Config) submit(conn net.Conn, msg Message) string {
	if !safeEvent.MatchString(msg.Kind) || !safeID.MatchString(msg.ID) {
		return Failed
	}
	client, err := smtp.NewClient(conn, c.name)
	if err != nil {
		return outcome(err, false)
	}
	defer client.Close()
	return c.writeMessage(client, msg)
}

func (c Config) writeMessage(client *smtp.Client, msg Message) string {
	message, err := c.render(msg)
	if err != nil {
		return Failed
	}
	if err := client.Mail(c.from); err != nil {
		return outcome(err, false)
	}
	if err := client.Rcpt(c.to); err != nil {
		return outcome(err, false)
	}
	body, err := client.Data()
	if err != nil {
		return outcome(err, false)
	}
	_, err = body.Write(message)
	if err != nil {
		return Retry
	}
	if err = body.Close(); err != nil {
		return outcome(err, true)
	}
	return Accepted
}

// Measurements come only from the journal row matching the delivery key.
// Omit unavailable readings and distinguish interrupted outage coverage.
func (m Message) readings() string {
	var text strings.Builder
	if m.Charge != nil {
		fmt.Fprintf(&text, "Battery charge: %d%%\r\n", *m.Charge)
	}
	if m.Runtime != nil {
		fmt.Fprintf(&text, "Estimated runtime: %d seconds\r\n", *m.Runtime)
	}
	if m.Kind == "utility_restored" {
		if m.Interrupted {
			text.WriteString("There was a gap in readings during this outage.\r\n")
		}
		if m.MinCharge != nil {
			fmt.Fprintf(&text, "Lowest observed charge: %d%%\r\n", *m.MinCharge)
		}
		if m.MinRuntime != nil {
			fmt.Fprintf(&text, "Lowest observed runtime: %d seconds\r\n", *m.MinRuntime)
		}
	}
	return text.String()
}
