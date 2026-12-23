package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"poweracorn/internal/buildinfo"
	"poweracorn/internal/monitor"
	"poweracorn/internal/setup"
)

func installedFixture(t *testing.T, snap *monitor.Snapshot) (*Server, *http.Cookie) {
	t.Helper()
	s, token := New(func(context.Context) (monitor.Snapshot, error) { return *snap, nil })
	s.password = &passwordRecord{}
	s.sessions[s.bootstrap] = fixtureSession()
	s.names.dir = t.TempDir()
	s.inventory.dir = s.names.dir
	s.settings.dir = s.names.dir
	s.passwordDir = s.names.dir
	return s, &http.Cookie{Name: cookie, Value: token}
}

func fixtureSession() *adminSession {
	now := time.Now().UTC()
	return &adminSession{view: sessionView{ID: token(), Created: now, Active: now}, expires: now.Add(time.Hour)}
}

func installedRequest(method, path, origin string, session *http.Cookie, form url.Values) *http.Request {
	r := httptest.NewRequest(method, "https://"+Host+path, strings.NewReader(form.Encode()))
	r.Header.Set("Origin", origin)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if session != nil {
		r.AddCookie(session)
	}
	return r
}

func TestSaveAndClearInstalledUPSName(t *testing.T) {
	snap := monitor.Snapshot{Source: "nut", Quality: "fresh", Devices: []monitor.Device{{ID: "poweracorn"}}}
	s, session := installedFixture(t, &snap)
	const path = "/api/v1/ups-names"
	const origin = "https://" + Host
	cases := []struct {
		name, id, origin, quality string
		session                   *http.Cookie
		status                    int
	}{
		{"Rack UPS", "poweracorn", origin, "fresh", nil, 401},
		{"Rack UPS", "poweracorn", "https://example.invalid", "fresh", session, 403},
		{"Rack UPS", "poweracorn", origin, "stale", session, 503},
		{"Rack UPS", "other", origin, "fresh", session, 404},
		{"Invalid\nName", "poweracorn", origin, "fresh", session, 400},
		{strings.Repeat("a", 65), "poweracorn", origin, "fresh", session, 400},
		{" Server Rack UPS ", "poweracorn", origin, "fresh", session, 204},
	}
	for _, tc := range cases {
		snap.Quality = tc.quality
		r := installedRequest("POST", path, tc.origin, tc.session, url.Values{"id": {tc.id}, "name": {tc.name}})
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("POST %q: got %d (%s), want %d", tc.name, w.Code, w.Body, tc.status)
		}
	}
	// A new server loads the same persisted names, including while NUT is offline.
	restarted, newSession := installedFixture(t, &snap)
	restarted.names.dir = s.names.dir
	snap.Quality = "offline"
	w := httptest.NewRecorder()
	restarted.ServeHTTP(w, installedRequest("GET", path, "", newSession, nil))
	var names map[string]string
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &names) != nil || names["poweracorn"] != "Server Rack UPS" {
		t.Fatal(w.Code, w.Body)
	}
	snap.Quality = "fresh"
	w = httptest.NewRecorder()
	s.ServeHTTP(w, installedRequest("POST", path, origin, session, url.Values{"id": {"poweracorn"}, "name": {""}}))
	if w.Code != 204 {
		t.Fatal(w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	s.ServeHTTP(w, installedRequest("GET", path, "", session, nil))
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != "{}" {
		t.Fatal(w.Code, w.Body)
	}
}

func TestSetupStoresDisplayNameOnlyAfterVerification(t *testing.T) {
	s, session := installedFixture(t, &monitor.Snapshot{})
	const id = "cedar-river-12345678"
	for _, ready := range []bool{false, true} {
		s.setupUPS = func(_ context.Context, request setup.Request) (setup.Result, error) {
			if request.Device != "0764:0601" {
				t.Fatal(request)
			}
			return setup.Result{Ready: ready, Identifier: id}, nil
		}
		r := installedRequest("POST", "/api/v1/ups-setup", "https://"+Host, session,
			url.Values{"device": {"0764:0601"}, "name": {"Rack UPS"}})
		w := streamRecorder{httptest.NewRecorder()}
		s.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
		names, err := s.names.load()
		if err != nil || (names[id] == "Rack UPS") != ready || names["poweracorn"] != "" {
			t.Fatal(names, err)
		}
	}
}

func TestInstalledModeAndSignOut(t *testing.T) {
	s, session := installedFixture(t, &monitor.Snapshot{})
	w := httptest.NewRecorder()
	s.ServeHTTP(w, installedRequest("GET", "/", "", session, nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `data-mode="installed" data-version="`+buildinfo.Version()+`"`) {
		t.Fatal("missing installed mode", w.Code)
	}
	w = httptest.NewRecorder()
	s.ServeHTTP(w, installedRequest("POST", "/session/sign-out", "https://example.invalid", session, nil))
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	w = httptest.NewRecorder()
	s.ServeHTTP(w, installedRequest("POST", "/session/sign-out", "https://"+Host, session, nil))
	if w.Code != 303 || w.Header().Get("Location") != "/" || len(w.Result().Cookies()) != 1 || w.Result().Cookies()[0].MaxAge != -1 {
		t.Fatal(w.Code, w.Header())
	}
	w = httptest.NewRecorder()
	s.ServeHTTP(w, installedRequest("GET", "/", "", session, nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `data-mode="guest"`) {
		t.Fatal("sign-out did not return to the guest monitor", w.Code)
	}
	w = httptest.NewRecorder()
	s.ServeHTTP(w, installedRequest("GET", "/api/v1/ups-names", "", session, nil))
	if w.Code != 401 {
		t.Fatal("signed out session still works", w.Code)
	}
	demo, _ := fixture()
	w = httptest.NewRecorder()
	demo.ServeHTTP(w, installedRequest("GET", "/api/v1/ups-names", "", nil, nil))
	if w.Code != 404 {
		t.Fatal("UPS names endpoint exposed in simulator", w.Code)
	}
}
