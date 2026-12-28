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

func TestBetaPreferenceAcrossOnePointZero(t *testing.T) {
	dir := t.TempDir()
	check := func(current string, beta bool) {
		t.Helper()
		got, err := BetaUpdates(dir, current)
		if err != nil || got != beta {
			t.Fatalf("%s: CLI beta = %t, want %t (%v)", current, got, beta, err)
		}
		status, err := readUpdates(dir, current)
		if err != nil || status.Beta != beta {
			t.Fatal(current, status, err)
		}
	}
	check("0.1.0-preview.41+abc", true)
	check("1.0.0-preview.42", true)
	check("1.0.0", false)
	check("1.1.0-preview.50", false)
	if err := writeState(dir, updateFile, map[string]any{"automatic": false, "tag": "v1.1.0-preview.50", "newer": true}); err != nil {
		t.Fatal(err)
	}
	check("0.1.0-preview.41", true)
	check("1.0.0", false)
	early, err := readUpdates(dir, "0.1.0-preview.41")
	if err != nil || early.Automatic || !early.Newer {
		t.Fatal(early, err)
	}
	if err := writeState(dir, updateFile, savedUpdates{early, true}); err != nil {
		t.Fatal(err)
	}
	check("1.0.0+abc", false)
	check("1.0.1", false)
	stable, err := readUpdates(dir, "1.0.0")
	if err != nil || stable.Automatic || stable.Newer || stable.Tag != "" {
		t.Fatal(stable, err)
	}
	stable.setBeta(true)
	if err := writeState(dir, updateFile, savedUpdates{stable, false}); err != nil {
		t.Fatal(err)
	}
	check("1.0.0+abc", true)
	check("1.0.1-preview.50", true)
	check("1.0.1", true)
}

func TestChangeBetaUpdates(t *testing.T) {
	s, c := installedFixture(t, &monitor.Snapshot{})
	s.loadUpdates()
	origin := "https://" + Host
	change := func(settings map[string]bool) {
		t.Helper()
		w := operationsRequest(t, s, c, "POST", updateStatusPath, origin, settings)
		if w.Code != 200 {
			t.Fatal(w.Body)
		}
	}
	const onlyBetas = `[{"tag_name":"v0.1.0-preview.44","prerelease":true}]`
	body := onlyBetas
	var duringCheck func()
	s.releaseTransport = releaseFixture(func(r *http.Request) (*http.Response, error) {
		if duringCheck != nil {
			duringCheck()
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	now := time.Now().UTC()
	s.checkIfDue(t.Context(), now)
	if !s.updates.status.Newer {
		t.Fatal("expected a preview")
	}
	change(map[string]bool{"beta": false})
	s.loadUpdates()
	if status := s.updates.status; !status.Automatic || status.Beta || status.Newer || status.Tag != "" || !status.Checked.IsZero() {
		t.Fatal("unexpected retained beta result", status)
	}
	s.checkIfDue(t.Context(), now)
	if status := s.updates.status; status.Tag != "" || status.Failed || status.Checked.IsZero() {
		t.Fatal("only previews should be a successful check", status)
	}
	body = `[{"tag_name":"v1.2.0-preview.44","prerelease":true},{"tag_name":"v1.0.0"}]`
	check := func() int { return operationsRequest(t, s, c, "POST", updatesPath, origin, map[string]string{}).Code }
	change(map[string]bool{"automatic": false})
	if check() != 200 || s.updates.status.Tag != "v1.0.0" {
		t.Fatal(s.updates.status)
	}
	change(map[string]bool{"beta": true})
	s.loadUpdates()
	// A pre-1.0 installation must take the stable transition first.
	if s.updates.status.Automatic || check() != 200 || s.updates.status.Tag != "v1.0.0" {
		t.Fatal(s.updates.status)
	}
	body = onlyBetas
	if check() != 200 || s.updates.status.Tag != "v0.1.0-preview.44" {
		t.Fatal(s.updates.status)
	}
	duringCheck = func() { change(map[string]bool{"beta": false}) }
	if check() != http.StatusConflict || s.updates.status.Newer {
		t.Fatal("stale manual result")
	}
	change(map[string]bool{"automatic": true, "beta": true})
	s.checkIfDue(t.Context(), now)
	if s.updates.status.Newer || s.updates.status.Beta {
		t.Fatal("stale scheduled result")
	}
}

func TestUpgradeSelectionAcrossStableTransition(t *testing.T) {
	dir := t.TempDir()
	releases := []updates.Release{{Tag: "v0.1.0-preview.42", Preview: true}}
	check := func(current, want string) {
		t.Helper()
		beta, err := BetaUpdates(dir, current)
		if err != nil {
			t.Fatal(err)
		}
		selected := updates.Latest(current, beta, releases)
		if selected.Tag != want || (want != "" && !updates.Newer(current, want)) {
			t.Fatal(current, beta, selected, want)
		}
	}
	check("0.1.0-preview.41", "v0.1.0-preview.42")
	early, err := readUpdates(dir, "0.1.0-preview.42")
	if err != nil {
		t.Fatal(err)
	}
	early.setBeta(false)
	if err := writeState(dir, updateFile, savedUpdates{early, true}); err != nil {
		t.Fatal(err)
	}
	check("0.1.0-preview.41", "")
	releases = append(releases, updates.Release{Tag: "v1.0.0"}, updates.Release{Tag: "v1.0.1-preview.44", Preview: true})
	check("0.1.0-preview.42", "v1.0.0")
	early.setBeta(true)
	if err := writeState(dir, updateFile, savedUpdates{early, true}); err != nil {
		t.Fatal(err)
	}
	check("0.1.0-preview.42", "v1.0.0")
	if beta, err := BetaUpdates(dir, "1.0.0"); err != nil || beta {
		t.Fatal(beta, err)
	}
	stable, err := readUpdates(dir, "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	stable.setBeta(true)
	if err := writeState(dir, updateFile, savedUpdates{stable, false}); err != nil {
		t.Fatal(err)
	}
	check("1.0.0", "v1.0.1-preview.44")
	releases = append(releases, updates.Release{Tag: "v1.0.1"})
	check("1.0.1-preview.44", "v1.0.1")
}
