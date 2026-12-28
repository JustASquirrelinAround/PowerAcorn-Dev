package web

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"poweracorn/internal/monitor"
)

func TestInstalledPasswordAndIdentity(t *testing.T) {
	dir := t.TempDir()
	stateDir := t.TempDir()
	password := "a long test passphrase"
	if err := Provision(dir, "short"); err == nil {
		t.Fatal("accepted short password")
	}
	if err := Provision(dir, password); err != nil {
		t.Fatal(err)
	}
	if err := Provision(dir, "another long passphrase"); err == nil {
		t.Fatal("overwrote credential")
	}
	for _, name := range []string{"password.json", "localhost.key", "localhost.crt"} {
		file, err := os.Stat(filepath.Join(dir, name))
		if err != nil || file.Mode().Perm() != 0600 {
			t.Fatal(name, err)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "password.json"))
	if err != nil || strings.Contains(string(data), password) {
		t.Fatal("credential saved incorrectly")
	}
	const host = "192.168.1.42"
	if _, err := ConfigureWebCertificate(dir, []net.IP{net.IPv4(192, 168, 1, 42)}); err != nil {
		t.Fatal(err)
	}
	read := func(context.Context) (monitor.Snapshot, error) { return monitor.Snapshot{Source: "nut"}, nil }
	server, _, fingerprint, err := Installed(dir, stateDir, read, nil, nil, SSHAccess{})
	if err != nil {
		t.Fatal(err)
	}
	second, _, restarted, err := Installed(dir, stateDir, read, nil, nil, SSHAccess{})
	if err != nil || fingerprint != restarted {
		t.Fatal("identity changed", err)
	}

	for _, tc := range []struct {
		url  string
		code int
	}{
		{"https://" + host + "/", http.StatusOK},
		{"https://" + host + ":443/", http.StatusOK},
		{"https://" + host + ":8443/", http.StatusForbidden},
		{"http://" + host + "/", http.StatusForbidden},
		{"https://192.168.1.43/", http.StatusForbidden},
	} {
		response := httptest.NewRecorder()
		server.ServeHTTP(response, httptest.NewRequest(http.MethodGet, tc.url, nil))
		if response.Code != tc.code {
			t.Errorf("GET %s returned %d, want %d", tc.url, response.Code, tc.code)
		}
	}

	authenticate := func(server *Server, value, origin string) *httptest.ResponseRecorder {
		fields := url.Values{"password": {value}}
		request := httptest.NewRequest(http.MethodPost, "https://"+host+"/session", strings.NewReader(fields.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.Header.Set("Origin", origin)
		response := httptest.NewRecorder()
		server.ServeHTTP(response, request)
		return response
	}
	if w := authenticate(server, password, "https://wrong.invalid"); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := authenticate(server, password, "https://"+host+":8443"); w.Code != 403 {
		t.Fatal("accepted login from the legacy origin", w.Code)
	}
	if w := authenticate(server, "wrong test passphrase", "https://"+host); w.Code != 401 ||
		!strings.Contains(w.Body.String(), "Try your current PowerAcorn administrator password.") ||
		!strings.Contains(w.Body.String(), "Forgot password?") ||
		!strings.Contains(w.Body.String(), "signed in as root") ||
		!strings.Contains(w.Body.String(), "sudo poweracorn reset-password") {
		t.Fatal("failed sign-in did not show the installed password guidance", w.Code)
	}
	w := authenticate(server, password, "https://"+host)
	if w.Code != 303 || len(w.Result().Cookies()) != 1 {
		t.Fatal(w.Code)
	}
	request := httptest.NewRequest(http.MethodGet, "https://"+host+"/api/v1/snapshot", nil)
	firstSession := w.Result().Cookies()[0]
	request.AddCookie(firstSession)
	w = httptest.NewRecorder()
	second.ServeHTTP(w, request)
	if w.Code != 401 {
		t.Fatal("restart preserved a session", w.Code)
	}
	if w := authenticate(second, password, "https://"+host); w.Code != 303 {
		t.Fatal(w.Code)
	}

	next := "new local admin passphrase"
	newSession := authenticate(server, password, "https://"+host).Result().Cookies()[0]
	body, err := json.Marshal(map[string]string{"current": password, "next": next, "confirmation": next})
	if err != nil {
		t.Fatal(err)
	}
	change := httptest.NewRequest("POST", "https://"+host+credentialChangePath, strings.NewReader(string(body)))
	change.Header.Set("Origin", "https://"+host)
	change.AddCookie(newSession)
	w = httptest.NewRecorder()
	server.ServeHTTP(w, change)
	cleared := w.Result().Cookies()
	if w.Code != 204 || len(cleared) != 1 || cleared[0].MaxAge != -1 {
		t.Fatal("credential change did not sign out", w.Code)
	}
	for _, session := range []*http.Cookie{firstSession, newSession} {
		request = httptest.NewRequest("GET", "https://"+host+"/api/v1/snapshot", nil)
		request.AddCookie(session)
		w = httptest.NewRecorder()
		server.ServeHTTP(w, request)
		if w.Code != 401 {
			t.Fatal("credential change preserved an old session", w.Code)
		}
	}
	if old := authenticate(server, password, "https://"+host); old.Code != 401 {
		t.Fatal("old password accepted after change", old.Code)
	}

	reloaded, _, _, err := Installed(dir, stateDir, read, nil, nil, SSHAccess{})
	if err != nil {
		t.Fatal(err)
	}
	if old := authenticate(reloaded, password, "https://"+host); old.Code != 401 {
		t.Fatal("service restart accepted original password", old.Code)
	}
	if changed := authenticate(reloaded, next, "https://"+host); changed.Code != 303 {
		t.Fatal("changed password rejected after restart", changed.Code)
	}
	stateFile := filepath.Join(stateDir, rotatedVerifierFile)
	info, err := os.Stat(stateFile)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("administrator verifier must be private", err)
	}
	rotated, err := os.ReadFile(stateFile)
	if err != nil || strings.Contains(string(rotated), next) || strings.Contains(string(rotated), password) {
		t.Fatal("administrator verifier did not protect the password", err)
	}
	initial, err := os.ReadFile(filepath.Join(dir, "password.json"))
	if err != nil || string(initial) != string(data) {
		t.Fatal("credential change modified the installer seed", err)
	}
	if err := os.WriteFile(stateFile, []byte("null"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := Installed(dir, stateDir, read, nil, nil, SSHAccess{}); err == nil {
		t.Fatal("invalid rotated credential fell back to seed")
	}
}
