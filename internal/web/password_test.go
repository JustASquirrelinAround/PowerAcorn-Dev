package web

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"poweracorn/internal/monitor"
)

func TestPasswordChangeRequirements(t *testing.T) {
	s, session := installedFixture(t, &monitor.Snapshot{})
	*s.password = newPasswordRecord("current passphrase")
	const origin = "https://" + Host
	const good = `{"current":"current passphrase","next":"another passphrase","confirmation":"another passphrase"}`
	for _, tc := range []struct {
		method, origin, body string
		session              *http.Cookie
		want                 int
	}{
		{"POST", origin, good, nil, 401},
		{"POST", "https://wrong.invalid", good, session, 403},
		{"GET", origin, good, session, 405},
		{"POST", origin, `{"current":"current passphrase","next":"abc","confirmation":"abc"}`, session, 400},
		{"POST", origin, `{"current":"current passphrase","next":"another passphrase","confirmation":"different passphrase"}`, session, 400},
		{"POST", origin, `{"current":"current passphrase","next":"current passphrase","confirmation":"current passphrase"}`, session, 400},
		{"POST", origin, `{"current":"wrong password","next":"another passphrase","confirmation":"another passphrase"}`, session, 401},
	} {
		r := httptest.NewRequest(tc.method, origin+credentialChangePath, strings.NewReader(tc.body))
		r.Header.Set("Origin", tc.origin)
		if tc.session != nil {
			r.AddCookie(tc.session)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != tc.want || len(w.Result().Cookies()) != 0 {
			t.Fatalf("%s %s returned %d, want %d", tc.method, tc.origin, w.Code, tc.want)
		}
	}

	s.passwordDir = filepath.Join(t.TempDir(), "missing")
	r := httptest.NewRequest("POST", origin+credentialChangePath, strings.NewReader(good))
	r.Header.Set("Origin", origin)
	r.AddCookie(session)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 503 || !s.valid(r) || !s.password.verify("current passphrase") {
		t.Fatal("write failure changed the credential or session", w.Code)
	}
	s.sessions[sessionDigest(r)].challenge = attemptWindow{count: 10, until: time.Now().Add(time.Minute)}
	r = httptest.NewRequest("POST", origin+credentialChangePath, strings.NewReader(good))
	r.Header.Set("Origin", origin)
	r.AddCookie(session)
	w = httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 429 {
		t.Fatal("password change bypassed attempt limit", w.Code)
	}
}
