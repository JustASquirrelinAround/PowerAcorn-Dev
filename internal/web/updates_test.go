package web

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"poweracorn/internal/monitor"
)

type releaseFixture func(*http.Request) (*http.Response, error)

func (f releaseFixture) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestUpdateCheck(t *testing.T) {
	releases := []releaseEntry{{"v1.0.0", false, false}, {"v1.1.0-preview.9", false, true}, {"v1.1.0-preview.22", false, true}, {"v2.0.0", true, false}, {"untrusted", false, false}}
	if tag, newer := latestRelease("1.0.0+abcdef", releases); tag != "v1.0.0" || newer {
		t.Fatal(tag, newer)
	}
	if tag, newer := latestRelease("1.1.0-preview.10+abcd", releases); tag != "v1.1.0-preview.22" || !newer {
		t.Fatal(tag, newer)
	}
	s, c := installedFixture(t, &monitor.Snapshot{})
	calls := 0
	s.releaseTransport = releaseFixture(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != releasesURL || r.Header.Get("Authorization") != "Bearer fixture" || r.Header.Get("Cookie") != "" {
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
