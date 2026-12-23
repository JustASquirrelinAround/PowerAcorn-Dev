package relay

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/netip"
	"net/smtp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Endpoint is the public part of a reviewed SMTP route. Credentials are
// deliberately absent from status replies and logs.
type Endpoint struct {
	Host         string `json:"host"`
	Port         int    `json:"port"`
	TLS          string `json:"tls"`
	Private      bool   `json:"private"`
	From         string `json:"from"`
	To           string `json:"to"`
	Authenticate bool   `json:"authenticate"`
}

type Credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type Submission struct {
	Endpoint    Endpoint
	Credentials Credentials
	Message     *Message // nil checks TLS and login without submitting a message
}

const (
	Connected   = "connected"
	Blocked     = "blocked"
	TLSFailure  = "tls-error"
	AuthFailure = "auth-error"
)

func (e Endpoint) Valid() bool {
	if !validAddress(e.From) || !validAddress(e.To) || e.TLS != "implicit" && e.TLS != "starttls" {
		return false
	}
	switch e.Port {
	case 25, 465, 587, 2525:
	default:
		return false
	}
	if ip, err := netip.ParseAddr(e.Host); err == nil {
		return e.allowed(ip)
	}
	if len(e.Host) > 253 || !dnsName.MatchString(e.Host) || !strings.Contains(e.Host, ".") {
		return false
	}
	for _, part := range strings.Split(e.Host, ".") {
		if len(part) == 0 || len(part) > 63 || part[0] == '-' || part[len(part)-1] == '-' {
			return false
		}
	}
	return strings.Trim(e.Host, "0123456789.") != ""
}

func (e Endpoint) Accepts(c Credentials) bool {
	if !e.Authenticate {
		return c == (Credentials{})
	}
	for _, v := range []string{c.Username, c.Password} {
		if len(v) > 256 || strings.TrimSpace(v) == "" || !utf8.ValidString(v) || strings.IndexFunc(v, unicode.IsControl) >= 0 {
			return false
		}
	}
	return true
}

var reserved = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("168.63.129.16/32"),
}

func (e Endpoint) allowed(ip netip.Addr) bool {
	if !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() != e.Private {
		return false
	}
	for _, prefix := range reserved {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

// Resolve once per connection, reject mixed answers and dial a validated
// literal. TLS still verifies the administrator's original hostname.
func (s Submission) Run(ctx context.Context) string {
	return s.run(ctx, net.DefaultResolver.LookupNetIP, (&net.Dialer{Timeout: 3 * time.Second}).DialContext)
}

func (s Submission) run(ctx context.Context, resolve func(context.Context, string, string) ([]netip.Addr, error), dial func(context.Context, string, string) (net.Conn, error)) string {
	if !s.Endpoint.Valid() || !s.Endpoint.Accepts(s.Credentials) {
		return Blocked
	}
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	ips, err := resolve(ctx, "ip4", s.Endpoint.Host)
	if err != nil || len(ips) == 0 {
		return Retry
	}
	for _, ip := range ips {
		if !s.Endpoint.allowed(ip.Unmap()) {
			return Blocked
		}
	}
	addr := net.JoinHostPort(ips[0].Unmap().String(), strconv.Itoa(s.Endpoint.Port))
	raw, err := dial(ctx, "tcp4", addr)
	if err != nil {
		return Retry
	}
	defer raw.Close()
	return s.exchange(ctx, raw, nil)
}

func (s Submission) exchange(ctx context.Context, raw net.Conn, roots *x509.CertPool) string {
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	defer stop()
	if raw.SetDeadline(time.Now().Add(7*time.Second)) != nil {
		return Retry
	}
	e := s.Endpoint
	conf := &tls.Config{ServerName: e.Host, MinVersion: tls.VersionTLS12, RootCAs: roots}
	var conn net.Conn = bounded(raw, 128<<10)
	if e.TLS == "implicit" {
		secure := tls.Client(conn, conf)
		if err := secure.HandshakeContext(ctx); err != nil {
			return tlsOutcome(err)
		}
		conn = secure
	}
	client, err := smtp.NewClient(conn, e.Host)
	if err != nil {
		return outcome(err, false)
	}
	defer client.Close()
	if e.TLS == "starttls" {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return TLSFailure
		}
		if err := client.StartTLS(conf); err != nil {
			return tlsOutcome(err)
		}
	} else if err := client.Hello("localhost"); err != nil {
		return outcome(err, false)
	}
	state, ok := client.TLSConnectionState()
	if !ok || len(state.VerifiedChains) == 0 {
		return TLSFailure
	}
	if e.Authenticate {
		_, modes := client.Extension("AUTH")
		methods := strings.Fields(strings.ToUpper(modes))
		var auth smtp.Auth
		switch {
		case slices.Contains(methods, "PLAIN"):
			auth = smtp.PlainAuth("", s.Credentials.Username, s.Credentials.Password, e.Host)
		case slices.Contains(methods, "LOGIN"):
			auth = &login{c: s.Credentials, host: e.Host}
		default:
			return AuthFailure
		}
		if err := client.Auth(auth); err != nil {
			if outcome(err, false) == Retry {
				return Retry
			}
			return AuthFailure
		}
	}
	if s.Message == nil {
		return Connected
	}
	return (Config{e.From, e.To, e.Host}).writeMessage(client, *s.Message)
}

func tlsOutcome(err error) string {
	var network net.Error
	if errors.As(err, &network) && network.Timeout() {
		return Retry
	}
	return TLSFailure
}

type login struct {
	c    Credentials
	host string
	step int
}

func (l *login) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS || server.Name != l.host {
		return "", nil, errors.New("unverified SMTP connection")
	}
	return "LOGIN", nil, nil
}
func (l *login) Next(_ []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	l.step++
	switch l.step {
	case 1:
		return []byte(l.c.Username), nil
	case 2:
		return []byte(l.c.Password), nil
	default:
		return nil, errors.New("unexpected authentication challenge")
	}
}
