package web

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"poweracorn/internal/monitor"
)

func TestMonitorAccessControlsBothListenersAndRevokesOpenStreams(t *testing.T) {
	snap := monitor.Snapshot{Source: "nut", Quality: "fresh", Devices: []monitor.Device{{ID: "rack", State: "online", Flags: "OL"}}}
	s, session := installedFixture(t, &snap)
	const origin = "https://" + Host
	const address = "192.168.1.42"
	httpMonitor, err := s.HTTPMonitor(address)
	if err != nil {
		t.Fatal(err)
	}
	httpPage := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "http://"+address+path, nil)
		r.RemoteAddr = "192.168.1.43:56789"
		httpMonitor.ServeHTTP(w, r)
		return w
	}
	guestPage := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, installedRequest("GET", path, "", nil, nil))
		return w
	}
	if w := httpPage(guestSnapshotPath); w.Code != 200 || !strings.Contains(w.Body.String(), "UPS 1") {
		t.Fatal(w.Code, w.Body)
	}
	server := httptest.NewTLSServer(s)
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, "GET", server.URL+guestEventsPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Host = Host
	response, err := server.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	stream := bufio.NewReader(response.Body)
	line, err := stream.ReadString('\n')
	if err != nil || response.StatusCode != 200 || !strings.Contains(line, "UPS 1") {
		t.Fatal(response.StatusCode, line, err)
	}
	if _, err := stream.ReadString('\n'); err != nil {
		t.Fatal(err)
	}

	data := map[string]any{"requireSignIn": true, "revision": 0}
	for _, tc := range []struct {
		session *http.Cookie
		origin  string
		status  int
	}{
		{nil, origin, 401}, {session, "https://other.invalid", 403}, {session, origin, 200}, {session, origin, 409},
	} {
		w := operationsRequest(t, s, tc.session, "POST", monitorAccessPath, tc.origin, data)
		if w.Code != tc.status {
			t.Fatalf("monitor access returned %d, want %d: %s", w.Code, tc.status, w.Body)
		}
	}
	if _, err := stream.ReadByte(); !errors.Is(err, io.EOF) {
		t.Fatalf("open guest stream should close on a privacy change, got %v", err)
	}
	for _, path := range []string{guestSnapshotPath, guestEventsPath} {
		if w := guestPage(path); w.Code != 401 {
			t.Fatalf("request for %s returned %d", path, w.Code)
		}
	}
	for _, path := range []string{"/", guestSnapshotPath, guestEventsPath} {
		if w := httpPage(path); w.Code != 403 {
			t.Fatalf("plain HTTP request for %s returned %d", path, w.Code)
		}
	}
	if w := guestPage("/"); w.Code != 200 || !strings.Contains(w.Body.String(), "Administrator password") ||
		strings.Contains(w.Body.String(), "Back to UPS monitor") {
		t.Fatal(w.Code, w.Body)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, installedRequest("GET", "/api/v1/snapshot", "", session, nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "rack") {
		t.Fatal(w.Code, w.Body)
	}
	var restarted monitorAccess
	restarted.load(s.passwordDir)
	if !restarted.required() || restarted.guestPermit() != nil {
		t.Fatal("privacy requirement did not persist")
	}
	data = map[string]any{"requireSignIn": false, "revision": 1}
	if w := operationsRequest(t, s, session, "POST", monitorAccessPath, origin, data); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	for _, w := range []*httptest.ResponseRecorder{httpPage(guestSnapshotPath), guestPage(guestSnapshotPath)} {
		if w.Code != 200 || !strings.Contains(w.Body.String(), "UPS 1") {
			t.Fatal(w.Code, w.Body)
		}
	}
}

func TestMonitorAccessInvalidSavedValueFailsClosed(t *testing.T) {
	dir := t.TempDir()
	if err := writeState(dir, monitorAccessFile, nil); err != nil {
		t.Fatal(err)
	}
	var restored monitorAccess
	restored.load(dir)
	if !restored.required() {
		t.Fatal("invalid monitor access setting allowed guests")
	}
}
func TestGuestNameOptIn(t *testing.T) {
	snap := monitor.Snapshot{Source: "nut", Quality: "fresh", Devices: []monitor.Device{{ID: "secret-id", Details: map[string]string{"ups.model": "restricted"}}}}
	s, admin := installedFixture(t, &snap)
	if err := s.names.save("secret-id", "Study"); err != nil {
		t.Fatal(err)
	}
	if s.guestView(snap).Devices[0].ID != "UPS 1" {
		t.Fatal("name shared by default")
	}
	for i, share := range []bool{true, false} {
		old := s.monitorAccess.guestPermit()
		w := operationsRequest(t, s, admin, "POST", monitorAccessPath, "https://"+Host, map[string]any{"requireSignIn": false, "revision": i, "showNames": share})
		var loaded monitorAccess
		loaded.load(s.passwordDir)
		if w.Code != 200 || loaded.status.ShowNames != share || s.monitorAccess.writeGuest(old, func() bool { return true }) {
			t.Fatal(w.Code, loaded.status)
		}
		got := s.guestView(snap).Devices[0]
		if strings.Contains(got.ID, "Study") != share || strings.Contains(got.ID, "secret-id") || got.Details != nil {
			t.Fatal(got)
		}
	}
}
