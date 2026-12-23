package web

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"poweracorn/internal/monitor"
)

func TestHTTPMonitorSettingsSwitchListener(t *testing.T) {
	s, session := installedFixture(t, &monitor.Snapshot{})
	var sockets []net.Listener
	control := &httpMonitorControl{dashboard: s, dir: s.passwordDir, listen: func(network, address string) (net.Listener, error) {
		if network != "tcp4" {
			t.Fatalf("unexpected network %s", network)
		}
		switch address {
		case "192.168.1.150:80", "192.168.1.151:80":
			listener, err := net.Listen("tcp4", "127.0.0.1:0")
			sockets = append(sockets, listener)
			return listener, err
		case "192.168.1.152:80":
			return nil, syscall.EADDRINUSE
		case "192.168.1.153:80":
			return nil, syscall.EADDRNOTAVAIL
		default:
			t.Fatalf("unexpected listener %s", address)
			return nil, syscall.EINVAL
		}
	}}
	s.httpMonitor = control
	t.Cleanup(control.start(t.Context(), ""))
	const origin = "https://" + Host
	call := func(method, body, from string, session *http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+httpMonitorPath, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", from)
		if session != nil {
			r.AddCookie(session)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s got %d, want %d: %s", method, body, w.Code, want, w.Body.String())
		}
		return w
	}
	check := func(w *httptest.ResponseRecorder, wanted httpMonitorStatus) {
		t.Helper()
		var status httpMonitorStatus
		if err := json.Unmarshal(w.Body.Bytes(), &status); err != nil || status != wanted {
			t.Fatalf("got %+v, want %+v (%v)", status, wanted, err)
		}
	}
	const enable = `{"address":"192.168.1.150","revision":0}`
	call("GET", "", "", nil, 401)
	call("POST", enable, origin, nil, 401)
	call("POST", enable, "https://other.test", session, 403)
	call("POST", `{"address":"0.0.0.0","revision":0}`, origin, session, 400)
	call("POST", `{"revision":0}`, origin, session, 400)
	check(call("GET", "", "", session, 200), httpMonitorStatus{State: "off"})
	check(call("POST", enable, origin, session, 200), httpMonitorStatus{"192.168.1.150", "listening", 1})
	call("POST", `{"address":"","revision":0}`, origin, session, 409)
	call("POST", `{"address":"192.168.1.152","revision":1}`, origin, session, 409)
	call("POST", `{"address":"192.168.1.153","revision":1}`, origin, session, 422)
	check(call("GET", "", "", session, 200), httpMonitorStatus{"192.168.1.150", "listening", 1})

	broken := filepath.Join(t.TempDir(), "missing")
	control.mu.Lock()
	control.dir = broken
	control.mu.Unlock()
	call("POST", `{"address":"192.168.1.151","revision":1}`, origin, session, 503)
	assertMonitorSocket(t, sockets[0], true)
	assertMonitorSocket(t, sockets[1], false)
	control.mu.Lock()
	control.dir = s.passwordDir
	control.mu.Unlock()
	check(call("POST", `{"address":"192.168.1.151","revision":1}`, origin, session, 200), httpMonitorStatus{"192.168.1.151", "listening", 2})
	assertMonitorSocket(t, sockets[0], false)
	assertMonitorSocket(t, sockets[2], true)
	persisted, err := control.loadAddress("")
	if err != nil || persisted != "192.168.1.151" {
		t.Fatalf("address did not persist: %q, %v", persisted, err)
	}
	check(call("POST", `{"address":"","revision":2}`, origin, session, 200), httpMonitorStatus{State: "off", Revision: 3})
	assertMonitorSocket(t, sockets[2], false)

	restarted := &httpMonitorControl{dashboard: s, dir: s.passwordDir}
	t.Cleanup(restarted.start(t.Context(), "192.168.1.150"))
	if restarted.status.State != "off" {
		t.Fatal("an old environment file overrode the saved off setting")
	}
}

func assertMonitorSocket(t *testing.T, listener net.Listener, open bool) {
	t.Helper()
	socket, err := net.DialTimeout("tcp4", listener.Addr().String(), time.Second)
	if socket != nil {
		_ = socket.Close()
	}
	if (err == nil) != open {
		t.Fatalf("socket on %s open=%t, want %t", listener.Addr(), err == nil, open)
	}
}

func TestHTTPMonitorStartupUsesLegacyOnlyWithoutSavedState(t *testing.T) {
	s, _ := installedFixture(t, &monitor.Snapshot{})
	const legacy = "192.168.1.150"
	listenCalls := 0
	listen := func(_, address string) (net.Listener, error) {
		listenCalls++
		if address != legacy+":80" {
			t.Fatal(address)
		}
		return nil, syscall.EADDRINUSE
	}
	c := &httpMonitorControl{dashboard: s, dir: s.passwordDir, listen: listen}
	t.Cleanup(c.start(t.Context(), legacy))
	if c.status.Address != legacy || c.status.State != "port-in-use" || listenCalls != 1 {
		t.Fatalf("did not try the previous configuration: %+v", c.status)
	}
	if err := os.WriteFile(filepath.Join(s.passwordDir, httpMonitorFile), []byte(`{"broken":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	c = &httpMonitorControl{dashboard: s, dir: s.passwordDir, listen: listen}
	t.Cleanup(c.start(t.Context(), legacy))
	if c.status.State != "invalid" || listenCalls != 1 {
		t.Fatal("an invalid saved setting fell back to the previous configuration")
	}
}
