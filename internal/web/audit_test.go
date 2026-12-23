package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"poweracorn/internal/monitor"
)

func TestSecurityActivityAndInventoryRemoval(t *testing.T) {
	s, c := installedFixture(t, &monitor.Snapshot{})
	const pass = "private test passphrase"
	const origin = "https://" + Host
	configureTestPassword(s, pass)
	saved := inventoryDevice{ID: "office", Model: "Tower"}
	if _, err := s.inventory.save([]inventoryDevice{saved, {ID: "rack"}}); err != nil {
		t.Fatal(err)
	}
	request := func(cookie *http.Cookie, source string, device inventoryDevice, pw string) int {
		return operationsRequest(t, s, cookie, "POST", "/api/v1/ups-inventory", source, map[string]any{"device": device, "password": pw}).Code
	}
	if request(nil, origin, saved, pass) != 401 || request(c, "https://other", saved, pass) != 403 || request(c, origin, saved, "wrong") != 401 || request(c, origin, inventoryDevice{ID: "office"}, pass) != 409 {
		t.Fatal("missing review guards")
	}
	if request(c, origin, saved, pass) != 200 {
		t.Fatal("forget failed")
	}
	left, err := s.inventory.load()
	if err != nil || len(left) != 1 || left[0].ID != "rack" {
		t.Fatal(left, err)
	}
	for _, pw := range []string{"wrong", pass} {
		r := installedRequest("POST", "/session", origin, nil, url.Values{"password": {pw}})
		r.Header.Set("X-Forwarded-For", "10.0.0.8")
		s.ServeHTTP(httptest.NewRecorder(), r)
	}
	read := func(c *http.Cookie, method string) *httptest.ResponseRecorder {
		return operationsRequest(t, s, c, method, auditPath, origin, nil)
	}
	if read(nil, "GET").Code != 401 || read(c, "POST").Code != 405 {
		t.Fatal("activity endpoint permissions")
	}
	w := read(c, "GET")
	var events []securityEvent
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &events) != nil || len(events) != 4 || !events[0].Success || events[1].Success || events[1].Actor != "anonymous" || events[2].Action != "forget-ups" {
		t.Fatal(w.Code, w.Body)
	}
	for _, value := range []string{pass, "wrong", "10.0.0.8", c.Value} {
		if strings.Contains(w.Body.String(), value) {
			t.Fatal("sensitive activity entry")
		}
	}
	entries := make([]securityEvent, auditLimit)
	if err := writeState(s.passwordDir, auditFile, entries); err != nil {
		t.Fatal(err)
	}
	s.audit(installedRequest("GET", "/", origin, c, nil), "sign-in", true)
	if saved, err := s.readAudit(); err != nil || len(saved) != auditLimit || saved[len(saved)-1].Action != "sign-in" {
		t.Fatal(err)
	}
}

func TestAnonymousFailuresCannotEvictPrivilegedActivity(t *testing.T) {
	records := []securityEvent{{Actor: "root", Action: "reset-password"}, {Actor: "administrator", Action: "restore-settings"}}
	for range 1000 {
		records = retainActivity(records, securityEvent{Actor: "anonymous"})
	}
	if len(records) > auditLimit || records[0].Actor != "root" || records[1].Actor != "administrator" {
		t.Fatal("lost privileged history")
	}
}
