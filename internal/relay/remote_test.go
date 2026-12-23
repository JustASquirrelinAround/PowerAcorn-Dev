package relay

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"net"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestDestinationPolicy(t *testing.T) {
	for _, tc := range []struct {
		host        string
		private, ok bool
	}{
		{"smtp.example.net", false, true}, {"192.168.1.2", true, true}, {"8.8.8.8", false, true},
		{"127.0.0.1", false, false}, {"169.254.169.254", true, false}, {"169.254.169.254", false, false},
		{"10.0.0.1", false, false}, {"8.8.8.8", true, false}, {"100.64.0.1", false, false}, {"::ffff:127.0.0.1", false, false},
		{"bad..org", false, false}, {"a.com\r\nMAIL", false, false}, {"user@smtp.example", false, false}, {"240.0.0.1", false, false},
	} {
		e := Endpoint{Host: tc.host, Private: tc.private, Port: 587, TLS: "starttls", From: "a@example.org", To: "b@example.org"}
		if e.Valid() != tc.ok {
			t.Error(tc.host)
		}
		e.Port = 22
		if e.Valid() {
			t.Fatal("unexpected port")
		}
		e.Port = 25
		e.TLS = "off"
		if e.Valid() {
			t.Fatal("plaintext option")
		}
	}
}

func TestRemoteExchange(t *testing.T) {
	fixture := httptest.NewTLSServer(nil)
	fixture.Close()
	roots := x509.NewCertPool()
	roots.AddCert(fixture.Certificate())
	for _, tc := range []struct {
		mode, method, want string
		submit             bool
	}{
		{"implicit", "PLAIN", Connected, false}, {"starttls", "LOGIN", Connected, false},
		{"implicit", "PLAIN", Accepted, true}, {"starttls", "PLAIN", Accepted, true},
		{"starttls", "none", TLSFailure, false}, {"implicit", "wrong-host", TLSFailure, false},
		{"starttls", "reject", AuthFailure, false}, {"implicit", "XOAUTH2", AuthFailure, false},
	} {
		t.Run(tc.mode+tc.method, func(t *testing.T) {
			a, b := net.Pipe()
			defer a.Close()
			b.SetDeadline(time.Now().Add(3 * time.Second))
			done := make(chan struct{})
			var received strings.Builder
			sub := Submission{Endpoint: Endpoint{Host: "example.com", TLS: tc.mode, Port: 465, From: "sender@example.org", To: "admin@example.org", Authenticate: true}, Credentials: Credentials{"test-user", "fixture"}}
			if tc.method == "wrong-host" {
				sub.Endpoint.Host = "mismatch.example"
			}
			if tc.submit {
				sub.Message = &Message{ID: "test", Kind: "test", At: time.Now()}
			}
			go func() {
				defer close(done)
				defer b.Close()
				var r *bufio.Reader
				expect := func(want string) {
					t.Helper()
					line, err := r.ReadString('\n')
					if err != nil || strings.TrimSpace(line) != want {
						t.Error("unexpected SMTP exchange")
						return
					}
				}
				if tc.mode == "starttls" {
					r = bufio.NewReader(b)
					fmt.Fprint(b, "220 ready\r\n")
					expect("EHLO localhost")
					if tc.method == "none" {
						fmt.Fprint(b, "250 no extensions\r\n")
						if _, err := r.ReadString('\n'); err == nil {
							t.Error("sent plaintext after STARTTLS refusal")
						}
						return
					}
					fmt.Fprint(b, "250-local\r\n250 STARTTLS\r\n")
					expect("STARTTLS")
					fmt.Fprint(b, "220 begin\r\n")
				}
				secure := tls.Server(b, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: fixture.TLS.Certificates})
				if err := secure.Handshake(); err != nil {
					if tc.method != "wrong-host" {
						t.Error(err)
					}
					return
				}
				if tc.mode == "implicit" {
					fmt.Fprint(secure, "220 ready\r\n")
				}
				r = bufio.NewReader(secure)
				expect("EHLO localhost")
				method := tc.method
				if method == "reject" {
					method = "PLAIN"
				}
				fmt.Fprintf(secure, "250-local\r\n250 AUTH %s\r\n", method)
				encode := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
				switch method {
				case "PLAIN":
					expect("AUTH PLAIN " + encode("\x00test-user\x00fixture"))
				case "LOGIN":
					expect("AUTH LOGIN")
					for _, val := range []string{"test-user", "fixture"} {
						fmt.Fprint(secure, "334 VXNlcjo=\r\n")
						expect(encode(val))
					}
				default:
					return
				}
				if tc.method == "reject" {
					fmt.Fprint(secure, "535 rejected\r\n")
					return
				}
				fmt.Fprint(secure, "235 success\r\n")
				if !tc.submit {
					if _, err := r.ReadString('\n'); err == nil {
						t.Error("connection check sent mail")
					}
					return
				}
				expect("MAIL FROM:<sender@example.org>")
				fmt.Fprint(secure, "250 ok\r\n")
				expect("RCPT TO:<admin@example.org>")
				fmt.Fprint(secure, "250 ok\r\n")
				expect("DATA")
				fmt.Fprint(secure, "354 go\r\n")
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if line == ".\r\n" {
						break
					}
					received.WriteString(line)
				}
				fmt.Fprint(secure, "250 accepted\r\n")
			}()
			got := sub.exchange(t.Context(), a, roots)
			a.Close()
			<-done
			if tc.submit {
				messageParts(t, []byte(received.String()), *sub.Message)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSummaryReadings(t *testing.T) {
	zero := 0
	msg := Message{Kind: "utility_restored", MinCharge: &zero, Interrupted: true}
	text := msg.readings()
	if !strings.Contains(text, "gap") || !strings.Contains(text, "0%") || strings.Contains(text, "runtime") {
		t.Fatal(text)
	}
	msg.Kind = "test"
	if msg.readings() != "" {
		t.Fatal("outage included in test email")
	}
}

func TestRemoteAddressPinnedAndRechecked(t *testing.T) {
	sub := Submission{Endpoint: Endpoint{Host: "smtp.example.org", Port: 587, TLS: "starttls", From: "a@example.org", To: "b@example.org"}}
	public := netip.MustParseAddr("8.8.8.8")
	lan := netip.MustParseAddr("10.1.1.1")
	for _, tc := range []struct {
		private bool
		ips     []netip.Addr
		want    string
		addr    string
	}{
		{false, []netip.Addr{public, lan}, Blocked, ""},
		{true, []netip.Addr{public, lan}, Blocked, ""},
		{false, []netip.Addr{public}, Retry, "8.8.8.8:587"},
		{true, []netip.Addr{lan}, Retry, "10.1.1.1:587"},
		{false, nil, Retry, ""},
	} {
		sub.Endpoint.Private = tc.private
		calls := 0
		target := ""
		got := sub.run(t.Context(), func(ctx context.Context, network, host string) ([]netip.Addr, error) {
			calls++
			if network != "ip4" || host != "smtp.example.org" {
				t.Fatal("unexpected resolution")
			}
			return tc.ips, nil
		}, func(ctx context.Context, network, addr string) (net.Conn, error) {
			target = addr
			return nil, context.Canceled
		})
		if got != tc.want || target != tc.addr || calls != 1 {
			t.Fatal(tc, got, target, calls)
		}
	}
}
