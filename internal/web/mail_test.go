package web

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"poweracorn/internal/history"
	"poweracorn/internal/monitor"
)

func TestMailPermissions(t *testing.T) {
	s, c := installedFixture(t, &monitor.Snapshot{})
	const origin = "https://" + Host
	calls := 0
	s.Mail = func(ctx context.Context, req history.MailRequest) (history.MailStatus, error) {
		result := history.MailStatus{State: "configured"}
		if req.Action == "test" {
			calls++
			result.Test = "queued"
			if calls > 1 {
				result.Test = "limited"
			}
		}
		return result, nil
	}
	post := func(session *http.Cookie, source string, body any) int {
		return operationsRequest(t, s, session, "POST", mailPath, source, body).Code
	}
	test := map[string]string{"action": "test"}
	if post(nil, origin, test) != 401 || post(c, "https://other", test) != 403 || post(c, origin, map[string]string{"action": "test", "to": "other"}) != 400 || calls != 0 {
		t.Fatal("missing mail test guards")
	}
	if post(c, origin, test) != 200 || post(c, origin, test) != 429 || calls != 2 {
		t.Fatal("mail test failed")
	}
}

func relaySaveRequest() map[string]any {
	return map[string]any{
		"action": "save", "revision": "new",
		"credentials": map[string]string{"username": "fixture-user", "password": "example-only"},
		"route":       map[string]any{"endpoint": map[string]any{"host": "smtp.example.org", "port": 465, "tls": "implicit", "from": "mail@example.org", "to": "ops@example.org", "authenticate": true}, "events": []string{"on_battery"}, "devices": []string{}},
	}
}

func TestMailConfigurationSession(t *testing.T) {
	const origin = "https://" + Host
	for _, change := range []map[string]any{
		relaySaveRequest(),
		{"action": "disable", "revision": "saved"},
	} {
		action := change["action"].(string)
		t.Run(action, func(t *testing.T) {
			s, c := installedFixture(t, &monitor.Snapshot{})
			calls := 0
			s.Mail = func(_ context.Context, req history.MailRequest) (history.MailStatus, error) {
				calls++
				if req.Action != action || req.Revision != change["revision"] {
					t.Fatal("unexpected change")
				}
				return history.MailStatus{Result: "saved"}, nil
			}
			post := func(session *http.Cookie, source string, want int) {
				t.Helper()
				w := operationsRequest(t, s, session, "POST", mailPath, source, change)
				if w.Code != want {
					t.Fatalf("got HTTP %d, want %d", w.Code, want)
				}
			}
			post(nil, origin, http.StatusUnauthorized)
			post(c, "", http.StatusForbidden)
			post(c, "https://other", http.StatusForbidden)
			change["password"] = "unexpected"
			post(c, origin, http.StatusBadRequest)
			delete(change, "password")
			if calls != 0 {
				t.Fatal("rejected request reached mail service")
			}
			post(c, origin, http.StatusOK)
			records, err := s.readAudit()
			if err != nil || len(records) != 1 || records[0].Action != action+"-mail" || !records[0].Success {
				t.Fatal("missing activity record", err)
			}
			s.sessions[s.bootstrap].expires = time.Now().Add(-time.Minute)
			post(c, origin, http.StatusUnauthorized)
			if calls != 1 {
				t.Fatal("expected exactly one authorized change")
			}
		})
	}
}

func TestRelaySaveAndCheckResults(t *testing.T) {
	s, c := installedFixture(t, &monitor.Snapshot{})
	const origin = "https://" + Host
	response := "saved"
	s.Mail = func(ctx context.Context, req history.MailRequest) (history.MailStatus, error) {
		if req.Action == "save" && (req.Credentials == nil || req.Credentials.Password != "example-only") {
			t.Fatal("bad SMTP fields")
		}
		return history.MailStatus{State: "configured", Result: response, Route: req.Route}, nil
	}
	data := relaySaveRequest()
	delete(data, "credentials")
	if w := operationsRequest(t, s, c, "POST", mailPath, origin, data); w.Code != http.StatusBadRequest {
		t.Fatal("accepted authenticated relay without SMTP credentials")
	}
	w := operationsRequest(t, s, c, "POST", mailPath, origin, relaySaveRequest())
	if w.Code != 200 || strings.Contains(w.Body.String(), "example-only") || strings.Contains(w.Body.String(), "fixture-user") {
		t.Fatal("save or redaction failed", w.Code)
	}
	for value, code := range map[string]int{"limited": 429, "busy": 409, "locked": 409, "stale": 409, "connected": 200} {
		response = value
		if w = operationsRequest(t, s, c, "POST", mailPath, origin, map[string]string{"action": "check", "revision": "a"}); w.Code != code {
			t.Fatal(value, w.Code)
		}
	}
}

func TestReviewSchedulerUsesSavedDatesOnly(t *testing.T) {
	s, c := installedFixture(t, &monitor.Snapshot{})
	current, err := s.settings.load()
	if err != nil {
		t.Fatal(err)
	}
	current.Settings.Batteries = map[string]batteryRecord{"rack": {Review: "2027-09-01"}, "other": {Installed: "2026-02-01"}}
	if err := writeState(s.settings.dir, settingsFile, current.Settings); err != nil {
		t.Fatal(err)
	}
	var calls int
	s.Mail = func(_ context.Context, req history.MailRequest) (history.MailStatus, error) {
		calls++
		if !req.Valid() || req.Action != history.ReviewBatteries || len(req.Reviews) != 1 || req.Reviews["rack"] != "2027-09-01" {
			t.Fatal("invalid scheduler request")
		}
		return history.MailStatus{}, nil
	}
	injected := history.MailRequest{Action: history.ReviewBatteries, Reviews: map[string]string{"other": "2026-02-02"}}
	if w := operationsRequest(t, s, c, "POST", mailPath, "https://"+Host, injected); w.Code != 400 || calls != 0 {
		t.Fatal(w.Code, calls)
	}
	if err := s.syncReviews(t.Context()); err != nil || calls != 1 {
		t.Fatal(err, calls)
	}
}
