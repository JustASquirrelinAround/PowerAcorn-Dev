package web

import (
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"poweracorn/internal/history"
	"poweracorn/internal/monitor"
)

func TestPublicFavicon(t *testing.T) {
	const origin = "https://" + Host
	s, code := fixture()
	for _, password := range []*passwordRecord{nil, {}} {
		s.password = password
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", origin+"/", nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), `rel="icon" type="image/png" sizes="48x48" href="/favicon.png"`) ||
			!strings.Contains(w.Header().Get("Content-Security-Policy"), "img-src 'self'") {
			t.Fatal("sign-in page is missing its favicon", w.Code)
		}
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("GET", origin+"/favicon.png", nil))
	decoded, err := png.DecodeConfig(w.Body)
	if err != nil || w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || decoded.Width != 48 || decoded.Height != 48 {
		t.Fatal(w.Code, w.Header(), decoded, err)
	}
	s.password = nil
	session := login(s, code, origin).Result().Cookies()[0]
	r := httptest.NewRequest("GET", origin+"/", nil)
	r.AddCookie(session)
	w = httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `href="/favicon.png"`) {
		t.Fatal("dashboard is missing its favicon", w.Code)
	}
}

func TestInstalledHistoryRequiresAuthentication(t *testing.T) {
	const path = "/api/v1/history"
	s, session := installedFixture(t, &monitor.Snapshot{})
	s.recent = func(context.Context) ([]history.Event, error) {
		return []history.Event{{ID: 1, Device: "rack", Kind: history.OnBattery}}, nil
	}
	for _, tc := range []struct {
		method  string
		session *http.Cookie
		want    int
	}{{"GET", nil, 401}, {"POST", session, 405}, {"GET", session, 200}} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, installedRequest(tc.method, path, "", tc.session, nil))
		if w.Code != tc.want {
			t.Fatal(w.Code, w.Body)
		}
		if tc.want == 200 && !strings.Contains(w.Body.String(), `"kind":"on_battery"`) {
			t.Fatal(w.Body)
		}
	}
	s.recent = func(context.Context) ([]history.Event, error) { return nil, errors.New("private database error") }
	w := httptest.NewRecorder()
	s.ServeHTTP(w, installedRequest("GET", path, "", session, nil))
	if w.Code != 503 || strings.Contains(w.Body.String(), "private database error") {
		t.Fatal(w.Code, w.Body)
	}
}

func fixture() (*Server, string) {
	return New(func(context.Context) (monitor.Snapshot, error) {
		return monitor.Snapshot{Source: "simulation", Quality: "fresh"}, nil
	})
}

func login(s *Server, code, origin string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "https://"+Host+"/session", strings.NewReader("token="+code))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", origin)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func TestReadOnlySession(t *testing.T) {
	s, code := fixture()
	origin := "https://" + Host
	for _, path := range []string{"/api/v1/snapshot", "/api/v1/events"} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", origin+path, nil))
		if w.Code != 401 {
			t.Fatal(path, w.Code)
		}
	}
	if w := login(s, code, "https://example.invalid"); w.Code != 403 {
		t.Fatal(w.Code)
	}
	w := login(s, code, origin)
	if w.Code != 303 {
		t.Fatal(w.Code)
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatal("cookie attributes")
	}
	if w := login(s, code, origin); w.Code != 401 {
		t.Fatal("bootstrap replay")
	}
	r := httptest.NewRequest("GET", origin+"/api/v1/snapshot", nil)
	r.AddCookie(cookies[0])
	w = httptest.NewRecorder()
	s.ServeHTTP(w, r)
	var snap monitor.Snapshot
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &snap) != nil || snap.Source != "simulation" {
		t.Fatal(w.Code)
	}
	r.Method = "POST"
	w = httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 405 {
		t.Fatal("accepted write")
	}
	s.sessions[sessionDigest(r)].expires = time.Now().Add(-time.Minute)
	r.Method = "GET"
	w = httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("expired session")
	}
}

func TestLoginConstraints(t *testing.T) {
	s, code := fixture()
	s.bootstrapUntil = time.Now().Add(-time.Minute)
	if w := login(s, code, "https://"+Host); w.Code != 401 {
		t.Fatal("expired bootstrap accepted")
	}
	for i := 0; i < 10; i++ {
		login(s, "bad", "https://"+Host)
	}
	if w := login(s, code, "https://"+Host); w.Code != 429 {
		t.Fatal("expected rate limit")
	}
	for _, url := range []string{"http://" + Host + "/", "https://example.invalid/"} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", url, nil))
		if w.Code != 403 {
			t.Fatal(url, w.Code)
		}
	}
}

type streamRecorder struct{ *httptest.ResponseRecorder }

func (streamRecorder) SetWriteDeadline(time.Time) error { return nil }

func TestEventsSanitizeUnavailableBackend(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s, code := New(func(context.Context) (monitor.Snapshot, error) {
		cancel()
		return monitor.Snapshot{}, errors.New("internal failure detail")
	})
	origin := "https://" + Host
	session := login(s, code, origin).Result().Cookies()[0]
	r := httptest.NewRequestWithContext(ctx, "GET", origin+"/api/v1/events", nil)
	r.AddCookie(session)
	w := streamRecorder{httptest.NewRecorder()}
	s.ServeHTTP(w, r)
	if w.Code != 200 || !w.Flushed || !strings.Contains(w.Body.String(), `"quality":"offline"`) || strings.Contains(w.Body.String(), "internal failure") {
		t.Fatal(w.Body.String())
	}
}

func TestSampleAccess(t *testing.T) {
	s, c := installedFixture(t, &monitor.Snapshot{})
	const path = "/api/v1/history/samples?device=rack"
	s.Samples = func(ctx context.Context, q history.SampleQuery) (history.Samples, error) {
		id := q.Device
		if id != "rack" {
			t.Fatal(id)
		}
		return history.Samples{Device: id}, nil
	}
	for _, tc := range []struct {
		method string
		cookie *http.Cookie
		want   int
	}{{"GET", nil, 401}, {"POST", c, 405}, {"GET", c, 200}} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, installedRequest(tc.method, path, "", tc.cookie, nil))
		if w.Code != tc.want {
			t.Fatal(w.Code, w.Body)
		}
	}
}

func TestReadingRetentionAccess(t *testing.T) {
	s, c := installedFixture(t, &monitor.Snapshot{})
	configureTestPassword(s, "fixture-pass")
	const origin = "https://" + Host
	current := 1
	s.Samples = func(_ context.Context, q history.SampleQuery) (history.Samples, error) {
		if q.Previous != current {
			return history.Samples{Conflict: true}, nil
		}
		current = q.Retain
		return history.Samples{Retention: current}, nil
	}
	for _, test := range []struct {
		previous, days int
		session        *http.Cookie
		site, password string
		want           int
	}{
		{1, 7, nil, origin, "", 401}, {1, 7, c, "", "", 403}, {1, 2, c, origin, "", 400}, {1, 7, c, origin, "", 200},
		{1, 30, c, origin, "", 409}, {7, 1, c, origin, "fixture-pass", 200},
	} {
		w := operationsRequest(t, s, test.session, "POST", retentionPath, test.site, map[string]any{"previous": test.previous, "days": test.days, "password": test.password})
		if w.Code != test.want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	current = 30
	w := operationsRequest(t, s, c, "POST", retentionPath, origin, map[string]int{"previous": 30, "days": 1})
	if w.Code == 200 || current != 30 {
		t.Fatal("removed readings without confirmation")
	}
}
