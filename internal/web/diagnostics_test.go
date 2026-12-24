package web

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"poweracorn/internal/buildinfo"
	"poweracorn/internal/history"
	"poweracorn/internal/monitor"
	"poweracorn/internal/setup"
)

func TestDiagnosticsStatusRequiresSessionAndRetainsIndependentHealth(t *testing.T) {
	s, session := installedFixture(t, &monitor.Snapshot{})
	s.automationHealth = func(context.Context) (string, error) { return history.Unavailable, nil }
	s.setupUPS = func(_ context.Context, req setup.Request) (setup.Result, error) {
		if req.Operation != setup.SetupStatus {
			t.Fatal(req)
		}
		return setup.Result{}, errors.New("fixture sensitive host path")
	}
	for _, tc := range []struct {
		method string
		cookie *http.Cookie
		want   int
	}{
		{"GET", nil, 401}, {"POST", session, 405}, {"GET", session, 200},
	} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, installedRequest(tc.method, diagnosticsPath, "", tc.cookie, nil))
		if w.Code != tc.want || strings.Contains(w.Body.String(), "fixture sensitive host path") {
			t.Fatalf("diagnostics returned %d: %s", w.Code, w.Body)
		}
		if w.Code == 200 && (!strings.Contains(w.Body.String(), `"history":"unavailable"`) ||
			!strings.Contains(w.Body.String(), `"build"`) || strings.Contains(w.Body.String(), `"setup"`)) {
			t.Fatal(w.Body)
		}
	}
}

func TestBuildInfoRequiresSession(t *testing.T) {
	s, session := installedFixture(t, &monitor.Snapshot{})
	w := httptest.NewRecorder()
	s.ServeHTTP(w, installedRequest("GET", buildInfoPath, "", nil, nil))
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
	w = httptest.NewRecorder()
	s.ServeHTTP(w, installedRequest("GET", buildInfoPath, "", session, nil))
	var info buildinfo.Info
	if err := json.Unmarshal(w.Body.Bytes(), &info); w.Code != 200 || err != nil || info.Version != buildinfo.Current().Version ||
		info.Architecture != runtime.GOOS+"/"+runtime.GOARCH || info.Toolchain != runtime.Version() {
		t.Fatal(w.Code, w.Body, err)
	}
	digest, err := hex.DecodeString(info.SHA256)
	if runtime.GOOS == "linux" && (err != nil || len(digest) != 32) {
		t.Fatal("expected executable SHA-256", info.SHA256, err)
	}
}

func TestAboutMetadata(t *testing.T) {
	if got := distribution("ID=example\nPRETTY_NAME=\"Example 13\"\nSECRET=hidden"); got != "Example 13" {
		t.Fatal(got)
	}
	if got := distribution("PRETTY_NAME='Linux 1'"); got != "Linux 1" {
		t.Fatal(got)
	}
	if got := distribution("ID=example"); got != "" {
		t.Fatal(got)
	}
	s, session := installedFixture(t, &monitor.Snapshot{})
	for _, path := range []string{buildInfoPath, diagnosticsPath} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, installedRequest("GET", path, "", session, nil))
		if w.Code != 200 || strings.Contains(w.Body.String(), `"components"`) != (path == buildInfoPath) {
			t.Fatalf("wrong component visibility for %s (%d)", path, w.Code)
		}
	}
}
