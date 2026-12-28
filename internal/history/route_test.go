package history

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"poweracorn/internal/relay"
	"poweracorn/internal/secret"
)

func savedRequest() MailRequest {
	return MailRequest{Action: "save", Revision: "new", Credentials: &relay.Credentials{Username: "account-fixture", Password: "fixture-secret-value"},
		Route: &Route{Endpoint: relay.Endpoint{Host: "smtp.example.org", Port: 587, TLS: "starttls", From: "a@example.org", To: "b@example.org", Authenticate: true},
			Devices: []string{"rack"}, Events: []string{OnBattery, CommunicationLost}, Cooldown: 60}}
}

func TestEncryptedRoute(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "history.db")
	key, err := secret.Cipher(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	j := &Journal{Seal: key}
	open := func() *Store {
		s, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		binding, err := s.loadRoute(ctx, j.Seal, false)
		if err != nil {
			t.Fatal(err)
		}
		if err = s.prepareMail(ctx, binding); err != nil {
			t.Fatal(err)
		}
		j.recorder.Store(&Recorder{Store: s})
		return s
	}
	action := func(req MailRequest) MailStatus {
		result, err := j.Mail(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(result)
		for _, secret := range []string{"account-fixture", "fixture-secret-value", "credentials", "username", "password"} {
			if bytes.Contains(b, []byte(secret)) {
				t.Fatal("credential in status")
			}
		}
		return result
	}
	s := open()
	req := savedRequest()
	saved := action(req)
	if saved.Result != "saved" || saved.Revision == "new" || saved.Route == nil || action(req).Result != "stale" {
		t.Fatal(saved)
	}
	var sealed []byte
	if err := s.db.QueryRow("SELECT sealed FROM smtp_route").Scan(&sealed); err != nil || bytes.Contains(sealed, []byte(req.Credentials.Password)) || bytes.Contains(sealed, []byte(req.Route.Endpoint.Host)) {
		t.Fatal("exposed profile", err)
	}
	now := time.Now()
	events := []Event{{At: now, Device: "office", Kind: OnBattery, key: "office"}, {At: now, Device: "rack", Kind: LowBattery, key: "unselected"},
		{At: now, Device: "rack", Kind: OnBattery, key: "one"}, {At: now.Add(time.Second), Device: "rack", Kind: OnBattery, key: "repeated"}, {At: now, Kind: CommunicationLost, key: "server"}}
	if err = s.save(ctx, events, now); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = open()
	status := action(MailRequest{Action: "status"})
	if status.Revision != saved.Revision || len(status.Deliveries) != 2 {
		t.Fatal(status)
	}
	j.Submit = func(ctx context.Context, sub relay.Submission) string {
		if sub.Credentials != *req.Credentials || sub.Endpoint != req.Route.Endpoint {
			t.Fatal("route lost")
		}
		if sub.Message == nil {
			return relay.Connected
		}
		if sub.Message.ID != "one" || action(MailRequest{Action: "disable", Revision: saved.Revision}).Result != "busy" {
			t.Fatal("changed in flight")
		}
		return relay.Accepted
	}
	check := MailRequest{Action: "check", Revision: saved.Revision}
	if action(check).Result != relay.Connected || action(check).Result != "limited" {
		t.Fatal("bad check")
	}
	if err = s.send(ctx, j, now); err != nil {
		t.Fatal(err)
	}
	req.Revision = saved.Revision
	req.Route.Endpoint.To = "different@example.org"
	changed := action(req)
	if changed.Deliveries[0].Status != "cancelled" || changed.Deliveries[1].Status != "accepted" {
		t.Fatal(changed)
	}
	disabled := action(MailRequest{Action: "disable", Revision: changed.Revision})
	if disabled.State != "disabled" || disabled.Route != nil {
		t.Fatal(disabled)
	}
	s.Close()
	s = open()
	if s.binding != "" || s.mail.locked {
		t.Fatal("disabled route reactivated")
	}
	req.Revision = disabled.Revision
	if action(req).Result != "saved" {
		t.Fatal("could not re-enable")
	}
	if _, err = s.db.Exec("UPDATE smtp_route SET revision='tampered'"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = open()
	if !s.mail.locked || s.binding != "" || action(req).Result != "locked" {
		t.Fatal("tampered binding")
	}
}

func TestMailRouteRejectsBadFields(t *testing.T) {
	for _, edit := range []func(*MailRequest){
		func(m *MailRequest) { m.Route.Events = nil }, func(m *MailRequest) { m.Route.Events = []string{"unexpected"} },
		func(m *MailRequest) { m.Route.Cooldown = -1 }, func(m *MailRequest) { m.Route.Devices = []string{"rack", "rack"} },
		func(m *MailRequest) { m.Route.Endpoint.Authenticate = false }, func(m *MailRequest) { m.Credentials.Password = "bad\nvalue" },
		func(m *MailRequest) { m.Action = "test" }, func(m *MailRequest) { m.Credentials = nil },
	} {
		m := savedRequest()
		edit(&m)
		if m.Valid() {
			t.Fatal("invalid request")
		}
	}
}

func TestRecoveryMailIsOptional(t *testing.T) {
	req := savedRequest()
	req.Route.Events = []string{AllBack, StillDown}
	req.Route.RecoveryMinutes = 12
	if !req.Valid() {
		t.Fatal("invalid filters")
	}
	s := &Store{}
	j := &Journal{}
	j.recorder.Store(&Recorder{Store: s})
	if j.RecoveryDelay() != 5*time.Minute {
		t.Fatal("default wait")
	}
	event := Event{Device: "rack", Kind: StillDown}
	if selected, _ := s.selected(t.Context(), nil, event); selected {
		t.Fatal("local relay received new alert by default")
	}
	s.mail.current.route = req.Route
	if j.RecoveryDelay() != 12*time.Minute {
		t.Fatal("configured wait")
	}
	if selected, _ := s.selected(t.Context(), nil, event); !selected {
		t.Fatal("missing recovery alert")
	}
	event.Device = "other"
	if selected, _ := s.selected(t.Context(), nil, event); selected {
		t.Fatal("wrong UPS")
	}
	req.Route.RecoveryMinutes = 121
	if req.Valid() {
		t.Fatal("unbounded wait")
	}
}
