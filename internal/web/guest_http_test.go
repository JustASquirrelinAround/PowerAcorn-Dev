package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"poweracorn/internal/buildinfo"
	"poweracorn/internal/monitor"
)

func TestHTTPMonitorExposesOnlyGuestReadings(t *testing.T) {
	const ip = "10.0.0.10"
	snapshot := monitor.Snapshot{Source: "nut", Quality: "fresh", Devices: []monitor.Device{
		{ID: "private-rack", State: "online", Flags: "OL", Details: map[string]string{"ups.model": "private-model"},
			Readings: map[string]float64{"output.voltage": 120.5}},
	}}
	dashboard, session := installedFixture(t, &snapshot)
	handler, err := dashboard.HTTPMonitor(ip)
	if err != nil {
		t.Fatal(err)
	}

	request := func(method, host, path, peer string) *http.Request {
		req := httptest.NewRequest(method, "http://"+host+path, nil)
		req.RemoteAddr = peer
		req.AddCookie(session)
		req.Header.Set("Authorization", "Bearer fixture")
		req.Header.Set("X-Forwarded-For", "10.0.0.1")
		return req
	}
	const lan = "10.0.0.5:40001"
	for _, tc := range []struct {
		method, host, path, peer string
		status                   int
		body                     string
	}{
		{"GET", ip, "/", lan, 200, `data-mode="http-monitor" data-version="` + buildinfo.Version() + `"`},
		{"GET", ip + ":80", "/", "100.64.0.1:1234", 200, `data-mode="http-monitor" data-version="` + buildinfo.Version() + `"`},
		{"GET", ip, "/favicon.png", lan, 200, ""},
		{"GET", ip, "/signin.css", lan, 200, ".mast"},
		{"GET", ip, "/nunito-sans-latin.woff2", lan, 200, "wOF2"},
		{"GET", ip, "/theme.js", lan, 200, "poweracorn.theme"},
		{"GET", ip, guestSnapshotPath, lan, 200, `"output.voltage":120.5`},
		{"POST", ip, guestSnapshotPath, lan, 405, ""},
		{"GET", "untrusted.test", "/", lan, 403, ""},
		{"GET", ip + ":443", "/", lan, 403, ""},
		{"GET", ip, "/", "203.0.113.1:1234", 403, ""},
		{"GET", ip, "/", "[fc00::1]:1234", 403, ""},
		{"GET", ip, "/sign-in", lan, 404, ""},
		{"POST", ip, "/session", lan, 405, ""},
		{"POST", ip, "/session/sign-out", lan, 405, ""},
		{"GET", ip, "/api/v1/snapshot", lan, 404, ""},
		{"GET", ip, "/api/v1/history", lan, 404, ""},
		{"GET", ip, diagnosticsPath, lan, 404, ""},
		{"GET", ip, httpMonitorPath, lan, 404, ""},
		{"POST", ip, httpMonitorPath, lan, 405, ""},
		{"GET", ip, settingsPath, lan, 404, ""},
		{"GET", ip, integrationSnapshotPath, lan, 404, ""},
		{"GET", ip, integrationMetricsPath, lan, 404, ""},
		{"POST", ip, "/api/v1/ups-setup", lan, 405, ""},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, request(tc.method, tc.host, tc.path, tc.peer))
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.body) ||
			strings.Contains(w.Body.String(), "private-") || w.Header().Get("Set-Cookie") != "" || w.Header().Get("Location") != "" {
			t.Errorf("%s %s from %s returned %d, want %d with only public data", tc.method, tc.path, tc.peer, w.Code, tc.status)
		}
		if !strings.Contains(w.Header().Get("Content-Security-Policy"), "form-action 'none'") {
			t.Error("HTTP monitor should prohibit form submission")
		}
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dashboard.read = func(context.Context) (monitor.Snapshot, error) {
		cancel()
		return snapshot, nil
	}
	stream := streamRecorder{httptest.NewRecorder()}
	handler.ServeHTTP(stream, request("GET", ip, guestEventsPath, lan).WithContext(ctx))
	if stream.Code != 200 || !stream.Flushed || !strings.Contains(stream.Body.String(), `"id":"UPS 1"`) ||
		strings.Contains(stream.Body.String(), "private-") {
		t.Fatal("HTTP event stream did not deliver projected guest readings", stream.Code, stream.Body.String())
	}
}

func TestHTTPMonitorRejectsUnrestrictedAddresses(t *testing.T) {
	dashboard, _ := installedFixture(t, &monitor.Snapshot{})
	for _, ip := range []string{"0.0.0.0", "192.168.1.10:80", "example.local", "203.0.113.5", "100.128.1.2", "fc00::1"} {
		if _, err := dashboard.HTTPMonitor(ip); err == nil {
			t.Errorf("accepted invalid HTTP monitor address %s", ip)
		}
	}
	if _, err := dashboard.HTTPMonitor("100.100.2.3"); err != nil {
		t.Fatal("rejected a Tailscale IPv4 address", err)
	}
	demo, _ := fixture()
	if _, err := demo.HTTPMonitor("192.168.1.10"); err == nil {
		t.Fatal("enabled the installed HTTP monitor in the simulator")
	}
}
