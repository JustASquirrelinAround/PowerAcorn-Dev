package relay

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRelay(t *testing.T) {
	for _, value := range []string{"", "foo", "a@example.org\r\nBcc: x@example.org", "admin <a@example.org>", "a@example.org,b@example.org"} {
		if _, err := New("sender@example.org", value, "relay.lan"); err == nil {
			t.Fatal(value)
		}
	}
	config, err := New("sender@example.org", "admin@example.org", "relay.lan")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ reply, want string }{{"250 received", Accepted}, {"450 busy", Retry}, {"550 rejected", Failed}, {"", Uncertain}} {
		client, server := net.Pipe()
		client.SetDeadline(time.Now().Add(2 * time.Second))
		server.SetDeadline(time.Now().Add(2 * time.Second))
		received := make(chan string, 1)
		go func() {
			defer server.Close()
			r := bufio.NewReader(server)
			fmt.Fprint(server, "220 local SMTP\r\n")
			for _, command := range []string{"EHLO localhost", "MAIL FROM:<sender@example.org>", "RCPT TO:<admin@example.org>", "DATA"} {
				line, _ := r.ReadString('\n')
				if strings.TrimSpace(line) != command {
					received <- line
					return
				}
				if command == "DATA" {
					fmt.Fprint(server, "354 send data\r\n")
				} else {
					fmt.Fprint(server, "250 ok\r\n")
				}
			}
			var message string
			for {
				line, err := r.ReadString('\n')
				if err != nil || line == ".\r\n" {
					break
				}
				message += line
			}
			received <- message
			if tc.reply != "" {
				fmt.Fprint(server, tc.reply+"\r\n")
			}
		}()
		event := Message{ID: "abc", Kind: "on_battery", Device: "rack", At: time.Now()}
		got := config.submit(client, event)
		client.Close()
		body := <-received
		plain, html := messageParts(t, []byte(body), event)
		if got != tc.want || !strings.Contains(plain, "UPS \"rack\"") || !strings.Contains(html, "Switched to battery") {
			t.Fatal(tc, got)
		}
	}
}

func TestRelayRequiresTrustedTLSName(t *testing.T) {
	fixture := httptest.NewTLSServer(nil)
	fixture.Close()
	trusted := x509.NewCertPool()
	trusted.AddCert(fixture.Certificate())
	for _, tc := range []struct {
		name  string
		roots *x509.CertPool
		want  string
	}{
		{"example.com", trusted, Failed},
		{"example.com", x509.NewCertPool(), Retry},
		{"attacker.invalid", trusted, Retry},
	} {
		client, server := net.Pipe()
		done := make(chan struct{})
		go func() {
			defer close(done)
			defer server.Close()
			server.SetDeadline(time.Now().Add(3 * time.Second))
			secure := tls.Server(server, &tls.Config{Certificates: fixture.TLS.Certificates, MinVersion: tls.VersionTLS12})
			if secure.Handshake() == nil {
				// A permanent SMTP response distinguishes a verified TLS channel from a failed handshake.
				fmt.Fprint(secure, "554 relay unavailable\r\n")
			}
		}()
		config, err := New("sender@example.org", "admin@example.org", tc.name)
		if err != nil {
			t.Fatal(err)
		}
		got := config.sendTLS(t.Context(), client, tc.roots, Message{ID: "one", Kind: "test"})
		client.Close()
		<-done
		if got != tc.want {
			t.Fatalf("TLS name %q returned %q, want %q", tc.name, got, tc.want)
		}
	}
}
