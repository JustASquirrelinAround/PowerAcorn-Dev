package web

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"poweracorn/internal/monitor"
	"poweracorn/internal/updates"
)

type releaseFixture func(*http.Request) (*http.Response, error)

func (f releaseFixture) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestUpdateCheck(t *testing.T) {
	s, c := installedFixture(t, &monitor.Snapshot{})
	calls := 0
	s.releaseTransport = releaseFixture(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != updates.ReleasesURL || r.Header.Get("Authorization") != "Bearer fixture" || r.Header.Get("Cookie") != "" {
			t.Fatal("unexpected GitHub request")
		}
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://other.invalid/"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	for _, tc := range []struct {
		cookie *http.Cookie
		origin string
		code   int
	}{{nil, "https://" + Host, 401}, {c, "https://other.invalid", 403}, {c, "https://" + Host, 502}} {
		w := operationsRequest(t, s, tc.cookie, "POST", updatesPath, tc.origin, map[string]string{"token": "fixture"})
		if w.Code != tc.code || strings.Contains(w.Body.String(), "fixture") {
			t.Fatal(w.Code, w.Body)
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestReleaseListResponse(t *testing.T) {
	s, c := installedFixture(t, &monitor.Snapshot{})
	for _, tc := range []struct {
		status     int
		body, want string
	}{
		{404, "", `"private":true`},
		{200, `[{"tag_name":"v1.2.4","draft":true},{"tag_name":"v1.2.3"},{"tag_name":"v1.2.2"}]`, `"tag":"v1.2.3"`},
	} {
		s.releaseTransport = releaseFixture(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get("Authorization") != "" {
				t.Fatal("unexpected token")
			}
			return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})
		w := operationsRequest(t, s, c, "POST", updatesPath, "https://"+Host, map[string]string{})
		if w.Code != 200 || !strings.Contains(w.Body.String(), tc.want) {
			t.Fatal(w.Code, w.Body)
		}
	}
}

func TestUpdateSchedule(t *testing.T) {
	s, c := installedFixture(t, &monitor.Snapshot{})
	s.loadUpdates()
	now := time.Now().UTC()
	calls, code := 0, 200
	s.releaseTransport = releaseFixture(func(r *http.Request) (*http.Response, error) {
		calls++
		body := `[{"tag_name":"v1.0.0","body":"One change\n### Install or update\nInstructions"}]`
		if r.Header.Get("Authorization") != "" {
			body = `[{"tag_name":"v2.0.0","body":"Private"}]`
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	s.checkIfDue(t.Context(), now)
	s.loadUpdates()
	s.checkIfDue(t.Context(), now.Add(23*time.Hour))
	status := s.updates.status
	if calls != 1 || !status.Automatic || status.Failed || !status.Newer || status.Notes != "One change" {
		t.Fatal(calls, status)
	}
	code = 503
	s.checkIfDue(t.Context(), now.Add(24*time.Hour))
	s.loadUpdates()
	s.checkIfDue(t.Context(), now.Add(25*time.Hour))
	if calls != 2 || !s.updates.status.Failed || s.updates.status.Tag != "v1.0.0" {
		t.Fatal(calls, s.updates.status)
	}
	origin := "https://" + Host
	for _, tc := range []struct {
		method, origin string
		cookie         *http.Cookie
		code           int
	}{
		{"GET", origin, nil, 401}, {"GET", origin, c, 200}, {"PUT", origin, c, 405}, {"POST", "https://other.invalid", c, 403}, {"POST", origin, c, 200},
	} {
		w := operationsRequest(t, s, tc.cookie, tc.method, updateStatusPath, tc.origin, map[string]bool{"automatic": false})
		if w.Code != tc.code {
			t.Fatal(tc, w.Code, w.Body)
		}
	}
	s.loadUpdates()
	s.checkIfDue(t.Context(), now.Add(80*time.Hour))
	if calls != 2 || s.updates.status.Automatic {
		t.Fatal("opt-out lost")
	}
	code = 200
	for _, token := range []string{"", "fixture"} {
		w := operationsRequest(t, s, c, "POST", updatesPath, origin, map[string]string{"token": token})
		if w.Code != 200 {
			t.Fatal(w.Body)
		}
	}
	s.loadUpdates()
	if calls != 4 || s.updates.status.Automatic || s.updates.status.Failed || s.updates.status.Notes != "One change" {
		t.Fatal(calls, s.updates.status)
	}
}
