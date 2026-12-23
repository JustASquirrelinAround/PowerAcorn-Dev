package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"poweracorn/internal/monitor"
	"poweracorn/internal/setup"
)

func TestSetupRequiresSessionAndOrigin(t *testing.T) {
	for _, tc := range []struct {
		name, method, origin, body string
		authenticated              bool
		want                       int
	}{
		{"scan without session", "GET", "", "", false, http.StatusUnauthorized},
		{"apply without session", "POST", "https://" + Host, "device=051d%3A0002", false, http.StatusUnauthorized},
		{"cross-origin", "POST", "https://example.invalid", "device=051d%3A0002", true, http.StatusForbidden},
		{"missing origin", "POST", "", "device=051d%3A0002", true, http.StatusForbidden},
		{"no device", "POST", "https://" + Host, "", true, http.StatusBadRequest},
		{"name with newline", "POST", "https://" + Host, "device=051d%3A0002&name=A%0AB", true, http.StatusBadRequest},
		// The recorder does not support write deadlines, so a valid request stops before calling the helper.
		{"apply with session and no password", "POST", "https://" + Host, "device=051d%3A0002", true, http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, token := New(nil)
			s.password = &passwordRecord{}
			r := httptest.NewRequest(tc.method, "https://"+Host+"/api/v1/ups-setup", strings.NewReader(tc.body))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("Origin", tc.origin)
			if tc.authenticated {
				s.sessions[s.bootstrap] = fixtureSession()
				r.AddCookie(&http.Cookie{Name: cookie, Value: token})
			}
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatalf("got %d (%s), want %d", w.Code, strings.TrimSpace(w.Body.String()), tc.want)
			}
			if w.Header().Get("X-PowerAcorn-Error") != "1" || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") {
				t.Fatalf("setup error was not marked as a PowerAcorn message: %v", w.Header())
			}
		})
	}
}

func TestStartOverRequiresReauthentication(t *testing.T) {
	s, session := installedFixture(t, &monitor.Snapshot{})
	const password = "a long fixture passphrase"
	s.password.Salt[0] = 42
	copy(s.password.Hash[:], passwordKey(password, s.password.Salt))
	if err := s.names.save("poweracorn", "Office UPS"); err != nil {
		t.Fatal(err)
	}
	var requests []setup.Request
	s.setupUPS = func(_ context.Context, request setup.Request) (setup.Result, error) {
		requests = append(requests, request)
		return setup.Result{Ready: true, Identifier: "poweracorn"}, nil
	}
	const origin = "https://" + Host
	for _, tc := range []struct {
		method, origin, id, password string
		signedIn                     bool
		want                         int
	}{
		{"GET", "", "", "", false, 401},
		{"GET", "", "", "", true, 200},
		{"POST", origin, "poweracorn", password, false, 401},
		{"POST", "https://example.invalid", "poweracorn", password, true, 403},
		{"POST", origin, "../poweracorn", password, true, 400},
		{"POST", origin, "poweracorn", "", true, 401},
		{"POST", origin, "poweracorn", "wrong password", true, 401},
		{"POST", origin, "poweracorn", password, true, 200},
	} {
		var sent *http.Cookie
		if tc.signedIn {
			sent = session
		}
		r := installedRequest(tc.method, resetSetupPath, tc.origin, sent, url.Values{"identifier": {tc.id}, "password": {tc.password}})
		w := streamRecorder{httptest.NewRecorder()}
		s.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Fatalf("%s: status %d, expected %d (%s)", tc.method, w.Code, tc.want, w.Body)
		}
	}
	if len(requests) != 2 || !reflect.DeepEqual(requests[0], setup.Request{Operation: setup.ResetPreview}) ||
		!reflect.DeepEqual(requests[1], setup.Request{Operation: setup.ResetApply, Identifier: "poweracorn"}) {
		t.Fatal(requests)
	}
	if names, err := s.names.load(); err != nil || len(names) != 0 {
		t.Fatal(names, err)
	}
}

func TestRecoveryRequiresAdministratorConfirmationAndKeepsStatusReadOnly(t *testing.T) {
	s, session := installedFixture(t, &monitor.Snapshot{})
	const password = "a long fixture passphrase"
	configureTestPassword(s, password)
	const id = "cedar-river-12345678"
	var requests []setup.Request
	s.setupUPS = func(_ context.Context, req setup.Request) (setup.Result, error) {
		requests = append(requests, req)
		return setup.Result{Ready: true, Identifier: id}, nil
	}
	for _, tc := range []struct {
		method, origin, password string
		signedIn                 bool
		status                   int
	}{
		{"GET", "", "", false, 401},
		{"GET", "", "", true, 200},
		{"POST", "https://outside.invalid", password, true, 403},
		{"POST", "https://" + Host, "wrong", true, 401},
		{"POST", "https://" + Host, password, true, 200},
	} {
		var sent *http.Cookie
		if tc.signedIn {
			sent = session
		}
		req := installedRequest(tc.method, recoverSetupPath, tc.origin, sent, url.Values{"identifier": {id}, "password": {tc.password}})
		w := streamRecorder{httptest.NewRecorder()}
		s.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Fatal(w.Code, tc.status, w.Body)
		}
	}
	if len(requests) != 2 || !reflect.DeepEqual(requests[0], setup.Request{Operation: setup.SetupStatus}) ||
		!reflect.DeepEqual(requests[1], setup.Request{Operation: setup.Recover, Identifier: id}) {
		t.Fatal(requests)
	}
}

func TestGroupSetupNamesAndReview(t *testing.T) {
	s, c := installedFixture(t, &monitor.Snapshot{})
	const origin = "https://" + Host
	const password = "test recovery phrase"
	configureTestPassword(s, password)
	ids := []string{"olive-field-12345678", "pine-hill-23456789"}
	tokens := []string{"051d:0002:" + strings.Repeat("a", 32), "051d:0002:" + strings.Repeat("b", 32)}
	calls := 0
	s.setupUPS = func(_ context.Context, req setup.Request) (setup.Result, error) {
		calls++
		if req.Operation == "" {
			if req.Device != tokens[0] || !reflect.DeepEqual(req.Additional, tokens[1:]) {
				t.Fatal("wrong driver group")
			}
		} else if req.Operation != setup.ResetApply || req.Identifier != ids[0] || !reflect.DeepEqual(req.Additional, ids[1:]) {
			t.Fatal("wrong reset group")
		}
		return setup.Result{Ready: true, Identifier: ids[0], Additional: ids[1:]}, nil
	}
	post := func(path string, params url.Values) int {
		w := streamRecorder{httptest.NewRecorder()}
		s.ServeHTTP(w, installedRequest("POST", path, origin, c, params))
		return w.Code
	}
	const path = "/api/v1/ups-setup"
	for _, bad := range []url.Values{
		{"device": tokens, "name": {"one"}},
		{"device": {tokens[0], tokens[0]}},
		{"device": {"051d:0002:bad"}},
		{"device": tokens, "name": {"one", "two\nthree"}},
	} {
		if post(path, bad) != 400 || calls != 0 {
			t.Fatal("accepted ambiguous input")
		}
	}
	if post(path, url.Values{"device": tokens, "name": {"Rack", "Office"}}) != 200 {
		t.Fatal("group rejected")
	}
	if names, err := s.names.load(); err != nil || names[ids[0]] != "Rack" || names[ids[1]] != "Office" {
		t.Fatal(names, err)
	}
	if post(resetSetupPath, url.Values{"identifier": ids, "password": {password}}) != 200 || calls != 2 {
		t.Fatal("reset rejected")
	}
	if names, err := s.names.load(); err != nil || len(names) > 0 {
		t.Fatal(names, err)
	}
}

func TestNativeSetupBoundaries(t *testing.T) {
	s, cookie := installedFixture(t, &monitor.Snapshot{})
	const password = "a long fixture passphrase"
	configureTestPassword(s, password)
	var requests []setup.Request
	s.setupUPS = func(_ context.Context, req setup.Request) (setup.Result, error) {
		requests = append(requests, req)
		return setup.Result{Ready: true}, nil
	}
	const origin = "https://" + Host
	for _, tc := range []struct {
		cookie                            *http.Cookie
		method, origin, confirm, password string
		code                              int
	}{
		{nil, "GET", "", "", "", 401}, {cookie, "GET", "", "", "", 200},
		{cookie, "POST", "https://outside.invalid", "local-primary", password, 403},
		{cookie, "POST", origin, "", password, 400}, {cookie, "POST", origin, "local-primary", "wrong", 401}, {cookie, "POST", origin, "local-primary", password, 200},
	} {
		r := installedRequest(tc.method, nativeSetupPath, tc.origin, tc.cookie, url.Values{"identifier": {"poweracorn"}, "password": {tc.password}, "confirm": {tc.confirm}})
		w := streamRecorder{httptest.NewRecorder()}
		s.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Fatal(w.Code, tc.code, w.Body)
		}
	}
	if !reflect.DeepEqual(requests, []setup.Request{{Operation: setup.NativeReview}, {Operation: setup.NativeApply, Identifier: "poweracorn"}}) {
		t.Fatal(requests)
	}
}

func TestDeviceChangesAndCapabilities(t *testing.T) {
	s, cookie := installedFixture(t, &monitor.Snapshot{})
	const origin = "https://" + Host
	const password = "a long fixture passphrase"
	const extra = "cedar-river-12345678"
	configureTestPassword(s, password)
	var requests []setup.Request
	s.setupUPS = func(_ context.Context, req setup.Request) (setup.Result, error) {
		requests = append(requests, req)
		return setup.Result{Ready: true, Identifier: extra}, nil
	}
	for _, tc := range []struct {
		session      *http.Cookie
		method, path string
		data         url.Values
		code         int
	}{
		{nil, "GET", capabilitiesPath + "?id=poweracorn", nil, 401},
		{cookie, "GET", capabilitiesPath + "?id=poweracorn%0A", nil, 400},
		{cookie, "POST", capabilitiesPath, nil, 405},
		{cookie, "GET", capabilitiesPath + "?id=poweracorn", nil, 200},
		{cookie, "GET", usbChangePath, nil, 200},
		{cookie, "POST", usbChangePath, url.Values{"action": {"tune"}, "identifier": {extra}, "previous": {""}, "poll": {"99"}}, 400},
		{cookie, "POST", usbChangePath, url.Values{"action": {"tune"}, "identifier": {extra}, "previous": {""}, "poll": {"3"}}, 200},
		{cookie, "POST", usbChangePath, url.Values{"action": {"add"}, "identifier": {"poweracorn"}, "name": {"New"}, "device": {"051d:0002"}}, 200},
		{cookie, "POST", usbChangePath, url.Values{"action": {"remove"}, "identifier": {"poweracorn", extra}, "remove": {extra}, "password": {"bad"}}, 401},
		{cookie, "POST", usbChangePath, url.Values{"action": {"remove"}, "identifier": {"poweracorn", extra}, "remove": {extra}, "password": {password}}, 200},
	} {
		w := streamRecorder{httptest.NewRecorder()}
		s.ServeHTTP(w, installedRequest(tc.method, tc.path, origin, tc.session, tc.data))
		if w.Code != tc.code {
			t.Fatal(tc.path, tc.code, w.Code, w.Body)
		}
	}
	if !reflect.DeepEqual(requests, []setup.Request{
		{Operation: setup.Inspect, Identifier: "poweracorn"},
		{Operation: setup.USBReview},
		{Operation: setup.USBTune, Identifier: extra, Device: "3", Additional: []string{""}},
		{Operation: setup.USBAdd, Identifier: "poweracorn", Device: "051d:0002", Additional: []string{}},
		{Operation: setup.USBRemove, Identifier: extra, Additional: []string{"poweracorn"}},
	}) {
		t.Fatal(requests)
	}
}

func TestShareRequiresRestrictedNetworkAndAdmin(t *testing.T) {
	s, session := installedFixture(t, &monitor.Snapshot{})
	const password = "fixture passphrase only"
	configureTestPassword(s, password)
	calls := 0
	s.setupUPS = func(_ context.Context, q setup.Request) (setup.Result, error) {
		calls++
		if q.Operation != setup.ShareApply || q.Identifier != "poweracorn" || q.Share == nil || !q.Share.Valid() {
			t.Fatal("invalid request")
		}
		return setup.Result{Ready: true}, nil
	}
	for _, tc := range []struct {
		origin, confirm, pass string
		status                int
	}{
		{"", "restricted-network", password, 403}, {"https://" + Host, "", password, 400}, {"https://" + Host, "restricted-network", "", 401}, {"https://" + Host, "restricted-network", password, 200},
	} {
		r := installedRequest("POST", shareSetupPath, tc.origin, session, url.Values{"identifier": {"poweracorn"}, "address": {"192.168.0.9"}, "token": {strings.Repeat("a", 48)}, "confirm": {tc.confirm}, "password": {tc.pass}})
		w := streamRecorder{httptest.NewRecorder()}
		s.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatal(w.Code, w.Body)
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestRetiredPrimaryNeedsExplicitConfirmation(t *testing.T) {
	s, c := installedFixture(t, &monitor.Snapshot{})
	configureTestPassword(s, "fixture retire")
	var calls int
	s.setupUPS = func(_ context.Context, req setup.Request) (setup.Result, error) {
		if !reflect.DeepEqual(req, setup.Request{Operation: setup.RetireNative, Identifier: "poweracorn"}) {
			t.Fatal(req.Operation)
		}
		calls++
		return setup.Result{Ready: true}, nil
	}
	const origin = "https://" + Host
	for _, test := range []struct {
		session                   *http.Cookie
		origin, confirm, password string
		want                      int
	}{
		{nil, origin, "retired-primary", "fixture retire", 401},
		{c, "", "retired-primary", "fixture retire", 403},
		{c, origin, "local-primary", "fixture retire", 400},
		{c, origin, "retired-primary", "wrong", 401},
		{c, origin, "retired-primary", "fixture retire", 200},
	} {
		w := streamRecorder{httptest.NewRecorder()}
		r := installedRequest("POST", retirePath, test.origin, test.session, url.Values{"identifier": {"poweracorn"}, "confirm": {test.confirm}, "password": {test.password}})
		s.ServeHTTP(w, r)
		if w.Code != test.want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestPairedUSBRemovalBlocked(t *testing.T) {
	const extra = "cedar-river-12345678"
	const pass = "fixture passphrase only"
	s, session := installedFixture(t, &monitor.Snapshot{})
	configureTestPassword(s, pass)
	s.setupUPS = func(context.Context, setup.Request) (setup.Result, error) {
		t.Fatal("removed a secondary supply in use")
		return setup.Result{}, nil
	}
	for _, recovery := range []bool{true, false} {
		data := emptyOperations(t)
		data.Devices["NAS"] = protectedDevice{UPS: "poweracorn", Adapter: "native-nut", Address: "storage.lan"}
		if recovery {
			data.Recovery["poweracorn"] = recoveryDraft{Target: "NAS", Charge: 50, Stability: 5, SecondSupply: extra}
		} else {
			data.Shutdown["poweracorn"] = shutdownDraft{Target: "NAS", Runtime: 8, SecondSupply: extra}
		}
		if err := writeState(s.settings.dir, settingsFile, data); err != nil {
			t.Fatal(err)
		}
		w := streamRecorder{httptest.NewRecorder()}
		s.ServeHTTP(w, installedRequest("POST", usbChangePath, "https://"+Host, session, url.Values{"action": {"remove"}, "identifier": {"poweracorn", extra}, "remove": {extra}, "password": {pass}}))
		if w.Code != http.StatusConflict {
			t.Fatal(w.Code, w.Body)
		}
	}
}
