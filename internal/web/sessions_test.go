package web

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"poweracorn/internal/monitor"
)

const sessionTestOrigin = "https://" + Host
const sessionFixturePassword = "fixture admin passphrase"

func loginFrom(s *Server, address, password string, existing *http.Cookie) *httptest.ResponseRecorder {
	r := installedRequest("POST", "/session", sessionTestOrigin, existing, url.Values{"password": {password}})
	r.RemoteAddr = address
	r.Header.Set("X-Forwarded-For", "192.168.1.50")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func TestSignInIsolationAndIndependentConfirmation(t *testing.T) {
	s, session := installedFixture(t, &monitor.Snapshot{})
	configureTestPassword(s, sessionFixturePassword)
	for i := range 100 {
		w := loginFrom(s, "192.168.1.49:51234", "", nil)
		want := http.StatusUnauthorized
		if i >= 10 {
			want = http.StatusTooManyRequests
		}
		if w.Code != want {
			t.Fatalf("attempt %d returned %d, want %d", i, w.Code, want)
		}
	}
	if w := loginFrom(s, "192.168.1.49:51235", sessionFixturePassword, nil); w.Code != 429 {
		t.Fatal("changing the source port bypassed the limit", w.Code)
	}
	if w := loginFrom(s, "192.168.1.50:51234", sessionFixturePassword, nil); w.Code != 303 {
		t.Fatal("another client was throttled", w.Code)
	}
	for range cap(s.signInHash) {
		s.signInHash <- struct{}{}
	}
	for i := range 32 {
		if w := loginFrom(s, fmt.Sprintf("10.%d.1.1:4123", i), sessionFixturePassword, nil); w.Code != http.StatusServiceUnavailable {
			t.Fatal("unbounded password workers", w.Code)
		}
	}
	r := installedRequest("POST", credentialChangePath, sessionTestOrigin, session, nil)
	r.RemoteAddr = "192.168.1.49:51234"
	w := httptest.NewRecorder()
	if !s.reauthenticate(w, r, sessionFixturePassword) {
		t.Fatal("anonymous traffic blocked password confirmation", w.Code)
	}
	<-s.signInHash
	if w := loginFrom(s, "10.9.1.1:4123", sessionFixturePassword, nil); w.Code != http.StatusSeeOther {
		t.Fatal("sign-in did not recover", w.Code)
	}
	<-s.signInHash
}

func TestPasswordHashDoesNotHoldSessionMutex(t *testing.T) {
	s, _ := installedFixture(t, &monitor.Snapshot{})
	configureTestPassword(s, sessionFixturePassword)
	done := make(chan int, 1)
	r := installedRequest("POST", "/session", sessionTestOrigin, nil, nil)
	go func() {
		_, status := s.checkPassword(r, sessionFixturePassword, false)
		done <- status
	}()
	deadline := time.After(5 * time.Second)
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for len(s.signInHash) == 0 {
		select {
		case <-deadline:
			t.Fatal("password verification did not start")
		case status := <-done:
			t.Fatalf("sign-in finished before observing hash slot, status %d", status)
		case <-tick.C:
		}
	}
	if !s.mu.TryLock() {
		t.Fatal("verification blocked the session mutex")
	}
	s.mu.Unlock()
	if status := <-done; status != 200 {
		t.Fatal(status)
	}
}

func TestMultipleSessionsListAndRevoke(t *testing.T) {
	s, first := installedFixture(t, &monitor.Snapshot{})
	configureTestPassword(s, sessionFixturePassword)
	w := loginFrom(s, "192.168.1.50:5001", sessionFixturePassword, nil)
	if w.Code != 303 || len(w.Result().Cookies()) != 1 {
		t.Fatal(w.Code)
	}
	second := w.Result().Cookies()[0]
	read := func(c *http.Cookie) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, installedRequest("GET", sessionsPath, "", c, nil))
		return w
	}
	if w := read(nil); w.Code != 401 {
		t.Fatal("unauthenticated request listed sessions", w.Code)
	}
	w = read(first)
	var views []sessionView
	if err := json.Unmarshal(w.Body.Bytes(), &views); w.Code != 200 || err != nil || len(views) != 2 ||
		!views[0].Current || views[1].Current || views[1].Address != "192.168.1.50" ||
		strings.Contains(w.Body.String(), first.Value) || strings.Contains(w.Body.String(), second.Value) {
		t.Fatal(w.Code, w.Body, err)
	}
	target := map[string]string{"id": views[1].ID}
	if w := operationsRequest(t, s, first, "POST", sessionsPath, "https://elsewhere.invalid", target); w.Code != 403 {
		t.Fatal("cross-origin sign-out accepted", w.Code)
	}
	if w := operationsRequest(t, s, first, "POST", sessionsPath, sessionTestOrigin, target); w.Code != 200 {
		t.Fatal("session revoke failed", w.Code)
	}
	if w := read(second); w.Code != 401 {
		t.Fatal("revoked session retained access", w.Code)
	}
	if w := read(first); w.Code != 200 {
		t.Fatal("revocation ended the calling session", w.Code)
	}
}

func TestIdleSessionIgnoresMonitorPollsAndHasAnAbsoluteLimit(t *testing.T) {
	s, session := installedFixture(t, &monitor.Snapshot{})
	r := installedRequest("GET", "/api/v1/snapshot", "", session, nil)
	record := s.sessions[sessionDigest(r)]
	previous := time.Now().Add(-sessionIdle + time.Minute)
	record.view.Active = previous
	s.ServeHTTP(httptest.NewRecorder(), r)
	if !record.view.Active.Equal(previous) {
		t.Fatal("background telemetry kept the session active")
	}
	s.ServeHTTP(httptest.NewRecorder(), installedRequest("GET", sessionsPath, "", session, nil))
	if !record.view.Active.After(previous) {
		t.Fatal("authenticated activity did not extend the session")
	}
	record.expires = time.Now().Add(-time.Second)
	if s.valid(r) {
		t.Fatal("activity extended the absolute session lifetime")
	}
	record = fixtureSession()
	record.view.Active = time.Now().Add(-sessionIdle - time.Second)
	s.sessions[sessionDigest(r)] = record
	if s.valid(r) {
		t.Fatal("idle session accepted")
	}
}

func TestPublicRequestPressureLeavesAdminCapacity(t *testing.T) {
	s, session := installedFixture(t, &monitor.Snapshot{})
	for range cap(s.publicRequests) {
		s.publicRequests <- struct{}{}
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, installedRequest("GET", "/", "", nil, nil))
	if w.Code != 503 {
		t.Fatal("public request pool did not enforce its limit", w.Code)
	}
	w = httptest.NewRecorder()
	s.ServeHTTP(w, installedRequest("GET", "/api/v1/snapshot", "", session, nil))
	if w.Code != 200 {
		t.Fatal("public traffic consumed signed-in capacity", w.Code)
	}
	for _, path := range []string{"/sign-in", integrationMetricsPath, integrationSnapshotPath} {
		w = httptest.NewRecorder()
		s.ServeHTTP(w, installedRequest("GET", path, "", nil, nil))
		if w.Code != 200 && w.Code != 401 {
			t.Fatal(path, w.Code)
		}
	}
	for range cap(s.loginRequests) - 2 {
		s.loginRequests <- struct{}{}
	}
	configureTestPassword(s, "long private password")
	w = httptest.NewRecorder()
	s.ServeHTTP(w, installedRequest("POST", "/session", "https://"+Host, nil, url.Values{"password": {"long private password"}}))
	if w.Code != 303 {
		t.Fatal(w.Code)
	}

}

func TestGuestPeerBudgetsApplyBeforeReading(t *testing.T) {
	s, _ := installedFixture(t, &monitor.Snapshot{})
	peer := netip.MustParseAddr("192.168.1.49")
	r := installedRequest("GET", "/", "", nil, nil)
	r.RemoteAddr = "192.168.1.49:51234"
	for range publicRequestsPerPeer {
		if !s.publicPeers.acquire(peer, publicRequestsPerPeer) {
			t.Fatal("public peer exhausted early")
		}
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 429 {
		t.Fatal("public peer limit not applied", w.Code)
	}
	handler, err := s.HTTPMonitor("192.168.1.42")
	if err != nil {
		t.Fatal(err)
	}
	plain := httptest.NewRequest("GET", "http://192.168.1.42/", nil)
	plain.RemoteAddr = r.RemoteAddr
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, plain)
	if w.Code != 429 {
		t.Fatal("HTTP monitor had a separate peer budget", w.Code)
	}
	for range publicRequestsPerPeer {
		s.publicPeers.release(peer)
	}
	for range guestStreamsPerPeer {
		if !s.guestPeers.acquire(peer, guestStreamsPerPeer) {
			t.Fatal("guest peer exhausted early")
		}
	}
	for _, server := range []http.Handler{s, handler} {
		target := installedRequest("GET", guestEventsPath, "", nil, nil)
		if server != s {
			target = httptest.NewRequest("GET", "http://192.168.1.42"+guestEventsPath, nil)
		}
		target.RemoteAddr = r.RemoteAddr
		w := httptest.NewRecorder()
		server.ServeHTTP(w, target)
		if w.Code != 429 {
			t.Fatal("guest stream peer limit not applied", w.Code)
		}
	}
}

type heldForm struct {
	io.ReadCloser
	reading chan struct{}
}

func (f *heldForm) Read(b []byte) (int, error) {
	select {
	case <-f.reading:
	default:
		close(f.reading)
	}
	return f.ReadCloser.Read(b)
}
func TestIncompleteFormsDoNotUseSignInWorkers(t *testing.T) {
	s, _ := installedFixture(t, &monitor.Snapshot{})
	configureTestPassword(s, sessionFixturePassword)
	for i := range cap(s.loginRequests) {
		r := installedRequest("POST", "/session", sessionTestOrigin, nil, url.Values{"password": {"slow"}})
		r.RemoteAddr = fmt.Sprintf("192.168.1.%d:5555", 10+i/2)
		reader, writer := io.Pipe()
		form := &heldForm{reader, make(chan struct{})}
		r.Body = form
		done := make(chan struct{})
		go func() { defer close(done); s.ServeHTTP(httptest.NewRecorder(), r) }()
		defer func() { writer.Close(); <-done }()
		select {
		case <-form.reading:
		case <-done:
			t.Fatal("unexpected early response")
		case <-time.After(time.Second):
			t.Fatal("form stalled")
		}
	}
	if w := loginFrom(s, "192.168.1.99:51234", sessionFixturePassword, nil); w.Code != http.StatusSeeOther {
		t.Fatal(w.Code)
	}
}

func TestIPv6PrivacyAddressesShareQuota(t *testing.T) {
	s, _ := installedFixture(t, &monitor.Snapshot{})
	configureTestPassword(s, sessionFixturePassword)
	now := time.Now()
	for i := 1; i <= 1000; i++ {
		peer := netip.MustParseAddr(fmt.Sprintf("2001:db8:1:42::%x", i))
		if s.allowSignInLocked(peer, now) != (i <= 10) {
			t.Fatalf("unexpected attempt limit at address %d", i)
		}
		if s.guestPeers.acquire(peer, guestStreamsPerPeer) != (i <= guestStreamsPerPeer) {
			t.Fatalf("unexpected guest stream limit at address %d", i)
		}
	}
	if len(s.signInAttempts) != 1 || len(s.guestPeers.active) != 1 {
		t.Fatal("privacy addresses consumed multiple slots")
	}
	s.guestPeers.release(netip.MustParseAddr("2001:db8:1:42::1"))
	s.guestPeers.release(netip.MustParseAddr("2001:db8:1:42::2"))
	if len(s.guestPeers.active) != 0 {
		t.Fatal("IPv6 quota leaked after disconnect")
	}
	if w := loginFrom(s, "[2001:db8:1:42:abcd::1]:4433", sessionFixturePassword, nil); w.Code != http.StatusTooManyRequests {
		t.Fatal("address rotation bypassed sign-in limit", w.Code)
	}
	const other = "2001:db8:1:43::1234"
	w := loginFrom(s, "["+other+"]:4433", sessionFixturePassword, nil)
	if w.Code != http.StatusSeeOther {
		t.Fatal("another prefix was throttled", w.Code)
	}
	for _, session := range s.sessions {
		if session.view.Address == other {
			return
		}
	}
	t.Fatal("session lost the full peer address")
}

func TestQuotaKeyCanonicalization(t *testing.T) {
	for input, expected := range map[string]string{
		"::ffff:192.0.2.1": "192.0.2.1",
		"192.0.2.2":        "192.0.2.2",
		"fe80::1234%eth0":  "fe80::",
	} {
		if quotaKey(netip.MustParseAddr(input)) != netip.MustParseAddr(expected) {
			t.Errorf("incorrect quota key for %s", input)
		}
	}
}

func TestCapacityReturnsAfterSaturation(t *testing.T) {
	var peers peerSlots
	ip := func(i int) netip.Addr { return netip.AddrFrom4([4]byte{10, byte(i / 256), byte(i % 256), 1}) }
	for i := range maxTrackedPeers {
		if !peers.acquire(ip(i), 2) {
			t.Fatal("premature saturation")
		}
	}
	if peers.acquire(ip(maxTrackedPeers), 2) || !peers.acquire(ip(0), 2) {
		t.Fatal("lost per-peer accounting")
	}
	peers.release(ip(1))
	if !peers.acquire(ip(maxTrackedPeers), 2) {
		t.Fatal("slot did not return")
	}
	s := &Server{signInAttempts: make(map[netip.Addr]attemptWindow)}
	now := time.Now()
	for i := range maxSignInClients {
		if !s.allowSignInLocked(ip(i), now) {
			t.Fatal(i)
		}
	}
	if s.allowSignInLocked(ip(maxSignInClients), now) || !s.allowSignInLocked(ip(maxSignInClients), now.Add(time.Minute)) {
		t.Fatal("client table did not expire")
	}
}
