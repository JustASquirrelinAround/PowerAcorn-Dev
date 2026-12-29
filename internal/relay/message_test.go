package relay

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
	"time"

	"poweracorn/ui"
)

// Read the wire format as a mail client would. NextPart decodes quoted-printable.
func messageParts(t *testing.T, raw []byte, event Message) (string, string) {
	t.Helper()
	for _, line := range bytes.Split(raw, []byte("\r\n")) {
		if len(line) > 998 || bytes.ContainsAny(line, "\r\n") {
			t.Fatal("invalid SMTP line")
		}
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	subject := strings.ReplaceAll(event.Kind, "_", " ")
	if event.Kind == "shutdown_completed" {
		subject = "Shutdown command accepted"
	}
	if strings.HasPrefix(event.Detail, "Manual test · ") {
		subject = "Manual test - " + subject
	}
	date, err := msg.Header.Date()
	if err != nil || !date.Equal(event.At.Truncate(time.Second)) ||
		msg.Header.Get("Subject") != "PowerAcorn - "+subject ||
		msg.Header.Get("Message-ID") != "<"+event.ID+"@poweracorn.local>" ||
		msg.Header.Get("MIME-Version") != "1.0" {
		t.Fatal("unexpected headers", msg.Header)
	}
	group := func(header, want string, body io.Reader) *multipart.Reader {
		t.Helper()
		typ, params, err := mime.ParseMediaType(header)
		if err != nil || typ != want || params["boundary"] == "" || (typ == "multipart/related" && params["type"] != "text/html") {
			t.Fatal("invalid multipart header", header)
		}
		return multipart.NewReader(body, params["boundary"])
	}
	next := func(r *multipart.Reader, want string) *multipart.Part {
		t.Helper()
		p, err := r.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		typ, params, err := mime.ParseMediaType(p.Header.Get("Content-Type"))
		if err != nil || typ != want || (strings.HasPrefix(typ, "text/") && params["charset"] != "utf-8") {
			t.Fatal("unexpected part", p.Header)
		}
		return p
	}
	read := func(r io.Reader) string {
		t.Helper()
		data, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	alternatives := group(msg.Header.Get("Content-Type"), "multipart/alternative", msg.Body)
	plain := read(next(alternatives, "text/plain"))
	part := next(alternatives, "multipart/related")
	related := group(part.Header.Get("Content-Type"), "multipart/related", part)
	html := read(next(related, "text/html"))
	logo := next(related, "image/png")
	id := logo.Header.Get("Content-ID")
	if len(id) < 3 || id[0] != '<' || id[len(id)-1] != '>' || !strings.Contains(html, `src="cid:`+id[1:len(id)-1]+`"`) ||
		logo.Header.Get("Content-Disposition") != "inline" || logo.Header.Get("Content-Transfer-Encoding") != "base64" ||
		read(base64.NewDecoder(base64.StdEncoding, logo)) != ui.PowerMarkPNG() {
		t.Fatal("missing or mismatched inline logo")
	}
	for _, r := range []*multipart.Reader{related, alternatives} {
		if _, err := r.NextPart(); err != io.EOF {
			t.Fatal("unexpected additional content", err)
		}
	}
	for _, s := range []string{"http:", "https:", "<script", "ZgotmplZ"} {
		if strings.Contains(html, s) {
			t.Fatalf("unexpected HTML %q", s)
		}
	}
	return plain, html
}

func TestNotificationEmail(t *testing.T) {
	cfg, err := New("sender@example.org", "operator@example.org", "relay.example.org")
	if err != nil {
		t.Fatal(err)
	}
	zero, charge, runtime, low := 0, 75, 3661, 120
	for _, tc := range []struct {
		event             Message
		plain, rich, omit []string
	}{
		{
			event: Message{Kind: "shutdown_completed", Device: "rack", Target: "NAS", Detail: "Shutdown command completed."},
			plain: []string{"Shutdown command accepted", "This does not confirm power is off."},
			rich:  []string{"Shutdown command accepted", "This does not confirm power is off."},
			omit:  []string{"completed", "Manual test"},
		},
		{
			event: Message{Kind: "shutdown_completed", Device: "rack", Target: "NAS", Detail: "Manual test · Shutdown command completed."},
			plain: []string{"Manual test · Shutdown command accepted."},
			rich:  []string{"Manual shutdown test", "Manual test · Shutdown command accepted."},
			omit:  []string{"completed"},
		},
		{
			event: Message{Kind: "shutdown_uncertain", Device: "rack", Target: "NAS <2>", Detail: "Check device"},
			plain: []string{"NAS <2>", "Check device"},
			rich:  []string{"NAS &lt;2&gt;", "Check device", "Shutdown sent"},
			omit:  []string{"Battery charge"},
		},
		{
			event: Message{Kind: "shutdown_uncertain", Device: "rack", Target: "Router", Detail: "Manual test · No response"},
			plain: []string{"Manual test", "won’t retry this test"},
			rich:  []string{"Manual shutdown test", "won’t retry this test"},
			omit:  []string{"during this outage"},
		},
		{
			event: Message{Kind: "battery_review", Device: "rack", Detail: "2027-04-01"},
			plain: []string{"2027-04-01"},
			rich:  []string{"Battery review due", "2027-04-01"},
		},
		{
			event: Message{Kind: "test"},
			plain: []string{"PowerAcorn test message", "operator@example.org"},
			rich:  []string{"Test email", "Email delivery confirmed", cfg.from, cfg.to, "Requested"},
			omit:  []string{"Battery charge", "Estimated runtime", "Local NUT server"},
		},
		{
			event: Message{Kind: "on_battery", Device: "café</td><script>\n", Charge: &zero, Runtime: &zero, MinRuntime: &low, Interrupted: true},
			plain: []string{"Battery charge: 0%", "Estimated runtime: 0 seconds"},
			rich:  []string{"Switched to battery", `café&lt;/td&gt;&lt;script&gt;\n`, "0%", "0 s"},
			omit:  []string{"Lowest", "gap in readings"},
		},
		{
			event: Message{Kind: "utility_restored", Charge: &charge, Runtime: &runtime, MinCharge: &zero, MinRuntime: &low, Interrupted: true},
			plain: []string{"3661 seconds", "Lowest observed runtime: 120 seconds", "gap in readings"},
			rich:  []string{"Utility power restored", "75%", "1 h 1 min 1 s", "Lowest readings", "0%", "2 min", "gap in readings"},
			omit:  []string{},
		},
		{
			event: Message{Kind: "communication_lost"},
			plain: []string{"Local NUT server"},
			rich:  []string{"Local NUT server", "NUT communication lost"},
			omit:  []string{"Battery charge", "Estimated runtime", "Lowest"},
		},
		{
			event: Message{Kind: "new_event", Runtime: &low},
			plain: []string{"new event"},
			rich:  []string{"new event", "2 min"},
			omit:  []string{"Battery charge"},
		},
	} {
		t.Run(tc.event.Kind, func(t *testing.T) {
			m := tc.event
			m.ID = "queue_45-01"
			m.At = time.Date(2026, 1, 15, 18, 36, 0, 0, time.FixedZone("UTC+1", 3600))
			raw, err := cfg.render(m)
			if err != nil {
				t.Fatal(err)
			}
			plain, html := messageParts(t, raw, m)
			for _, s := range tc.plain {
				if !strings.Contains(plain, s) {
					t.Errorf("missing %q from plain text", s)
				}
			}
			for _, s := range append(tc.rich, "PowerAcorn", "15 Jan 2026 · 17:36:00 UTC") {
				if !strings.Contains(html, s) {
					t.Errorf("missing %q from HTML", s)
				}
			}
			for _, s := range tc.omit {
				if strings.Contains(plain, s) || strings.Contains(html, s) {
					t.Errorf("unexpected %q", s)
				}
			}
		})
	}
}

func TestRejectInvalidMessageFields(t *testing.T) {
	cfg := Config{from: "sender@example.org", to: "operator@example.org"}
	for _, m := range []Message{
		{Kind: "test\r\nBcc: x@example.org", ID: "id"},
		{Kind: "test", ID: "id>\r\nBcc: x@example.org"},
		{Kind: "on_battery", ID: "id", Device: strings.Repeat("x", 129)},
	} {
		if _, err := cfg.render(m); err == nil {
			t.Fatal("invalid message accepted")
		}
	}
	cfg.to += "\r\nBcc: x@example.org"
	if _, err := cfg.render(Message{Kind: "test", ID: "id"}); err == nil {
		t.Fatal("invalid recipient accepted")
	}
}
