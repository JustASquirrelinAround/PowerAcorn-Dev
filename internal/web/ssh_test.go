package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	gossh "golang.org/x/crypto/ssh"

	"poweracorn/internal/monitor"
	"poweracorn/internal/protection"
	"poweracorn/internal/setup"
	"poweracorn/internal/sshcheck"
)

const fixtureFingerprint = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func TestSSHSettingsAndProtectionCheck(t *testing.T) {
	s, session := installedFixture(t, &monitor.Snapshot{})
	const origin = "https://" + Host
	connection := sshSettings{IP: "192.168.1.20", Port: 2222, User: "upsops", Fingerprint: fixtureFingerprint, Shutdown: "sudo -n /sbin/poweroff"}
	devices := map[string]protectedDevice{"Storage": {Adapter: "ssh", UPS: "rack", Address: "storage.lan", SSH: &connection}}
	blank, err := s.settings.load()
	if err != nil {
		t.Fatal(err)
	}
	blank.Settings.Devices = devices
	var saved settingsRevision
	w := operationsRequest(t, s, session, "POST", settingsPath, origin, settingsRevision{
		Revision: blank.Revision,
		Settings: blank.Settings,
	})
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &saved) != nil || saved.Settings.Devices["Storage"].SSH == nil {
		t.Fatalf("saving SSH settings returned %d %s", w.Code, w.Body)
	}
	var calls int
	s.checkSSH = func(_ context.Context, target sshcheck.Target) (sshcheck.Result, error) {
		calls++
		if target.Endpoint != "192.168.1.20:2222" || target.Fingerprint != fixtureFingerprint {
			t.Fatalf("unexpected target %+v", target)
		}
		return sshcheck.Verified, nil
	}
	valid := map[string]string{"name": "Storage", "revision": saved.Revision}
	for _, test := range []struct {
		cookie *http.Cookie
		origin string
		method string
		body   map[string]string
		want   int
	}{
		{nil, origin, "POST", valid, 401},
		{session, "https://elsewhere.invalid", "POST", valid, 403},
		{session, origin, "GET", valid, 405},
		{session, origin, "POST", map[string]string{"name": "Storage", "revision": "stale"}, 409},
		{session, origin, "POST", map[string]string{"name": "Unknown", "revision": saved.Revision}, 400},
		{session, origin, "POST", map[string]string{"name": "Storage", "revision": saved.Revision, "endpoint": "192.168.1.25:22"}, 400},
		{session, origin, "POST", valid, 200},
	} {
		w := operationsRequest(t, s, test.cookie, test.method, sshCheckPath, test.origin, test.body)
		if w.Code != test.want || w.Code == 200 && !strings.Contains(w.Body.String(), `"result":"verified"`) {
			t.Errorf("SSH check returned %d, want %d: %s", w.Code, test.want, w.Body)
		}
	}
	if calls != 1 {
		t.Fatalf("SSH probe called %d times", calls)
	}
	demo, _ := fixture()
	if w := operationsRequest(t, demo, nil, "POST", sshCheckPath, origin, valid); w.Code != 404 {
		t.Fatal("demo exposes the SSH check", w.Code)
	}
	for _, test := range []sshSettings{
		{IP: "127.0.0.1", Port: 22, User: "upsops", Fingerprint: fixtureFingerprint, Shutdown: "shutdown"},
		{IP: "192.168.1.20", Port: 22, User: "upsops", Fingerprint: fixtureFingerprint, Shutdown: "shutdown; reboot"},
		{IP: "192.168.1.20", Port: 22, User: "upsops", Fingerprint: "unverified", Shutdown: "shutdown"},
	} {
		if test.valid() {
			t.Errorf("accepted invalid SSH settings %+v", test)
		}
	}
}

func TestSSHKeyManagementReauthenticatesAndPreservesBinding(t *testing.T) {
	s, session := installedFixture(t, &monitor.Snapshot{})
	const origin = "https://" + Host
	const password = "fixture passphrase only"
	configureTestPassword(s, password)
	ssh := sshSettings{IP: "192.168.1.20", Port: 22, User: "upsops", Fingerprint: fixtureFingerprint, Shutdown: "sudo -n /sbin/poweroff"}
	data := operationSettings{Devices: map[string]protectedDevice{"Storage": {Adapter: "ssh", UPS: "rack", Address: "storage.lan", SSH: &ssh}}}
	if err := data.validate(); err != nil {
		t.Fatal(err)
	}
	if err := writeState(s.settings.dir, settingsFile, data); err != nil {
		t.Fatal(err)
	}
	revision := settingVersion(data).Revision
	const public = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	key, _, _, _, err := gossh.ParseAuthorizedKey([]byte(public))
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := gossh.FingerprintSHA256(key)
	var actions []sshcheck.KeyAction
	exists := false
	s.sshKey = func(_ context.Context, request sshcheck.KeyRequest) (sshcheck.KeyReply, error) {
		if request.Account != ssh.account() || !request.Valid() {
			t.Fatalf("unexpected key request %+v", request)
		}
		actions = append(actions, request.Action)
		switch request.Action {
		case sshcheck.KeyCreate:
			exists = true
		case sshcheck.KeyRemove:
			exists = false
			return sshcheck.KeyReply{Result: sshcheck.KeyRemoved}, nil
		case sshcheck.KeyAuthenticate:
			return sshcheck.KeyReply{Result: sshcheck.Authenticated}, nil
		}
		if exists {
			return sshcheck.KeyReply{Result: sshcheck.KeyReady, PublicKey: public, Fingerprint: fingerprint}, nil
		}
		return sshcheck.KeyReply{Result: sshcheck.KeyMissing}, nil
	}
	request := func(action, expected, pass string) map[string]string {
		return map[string]string{"name": "Storage", "revision": revision, "action": action, "expected": expected, "password": pass}
	}
	manage := func(cookie *http.Cookie, from string, body any) *httptest.ResponseRecorder {
		t.Helper()
		return operationsRequest(t, s, cookie, "POST", sshKeyPath, from, body)
	}

	for _, test := range []struct {
		cookie *http.Cookie
		from   string
		body   any
		want   int
	}{
		{nil, origin, request("status", "", ""), 401},
		{session, "https://example.invalid", request("status", "", ""), 403},
		{session, origin, request("create", "", "incorrect"), 401},
		{session, origin, request("remove", fingerprint, "incorrect"), 401},
		{session, origin, request("execute", "", ""), 400},
	} {
		if w := manage(test.cookie, test.from, test.body); w.Code != test.want {
			t.Errorf("expected HTTP %d, got %d %s", test.want, w.Code, w.Body)
		}
	}
	if len(actions) != 0 {
		t.Fatalf("unauthorized request reached automation: %v", actions)
	}
	if w := manage(session, origin, request("create", "", "")); w.Code != 200 || !strings.Contains(w.Body.String(), public) || strings.Contains(w.Body.String(), password) {
		t.Fatalf("create returned %d %s", w.Code, w.Body)
	}
	if w := manage(session, origin, request("authenticate", fingerprint, "")); w.Code != 200 || !strings.Contains(w.Body.String(), "authenticated") {
		t.Fatalf("authenticate returned %d %s", w.Code, w.Body)
	}
	if w := operationsRequest(t, s, session, "GET", backupPath, origin, nil); w.Code != 200 || strings.Contains(w.Body.String(), public) || strings.Contains(w.Body.String(), fingerprint) {
		t.Fatalf("backup includes enrollment data: %d %s", w.Code, w.Body)
	}
	removeMapping := settingsRevision{Revision: revision, Settings: emptyOperations(t)}
	if w := operationsRequest(t, s, session, "POST", settingsPath, origin, removeMapping); w.Code != 409 {
		t.Fatalf("removed enrolled mapping: %d %s", w.Code, w.Body)
	}
	if w := manage(session, origin, request("remove", fingerprint, "")); w.Code != 200 {
		t.Fatalf("remove returned %d %s", w.Code, w.Body)
	}
	if w := operationsRequest(t, s, session, "POST", settingsPath, origin, removeMapping); w.Code != 200 {
		t.Fatalf("could not remove unenrolled mapping: %d %s", w.Code, w.Body)
	}
	if w := manage(session, origin, request("status", "", "")); w.Code != 409 {
		t.Fatalf("stale revision returned %d %s", w.Code, w.Body)
	}
}

func TestSudoCheckUsesSavedDraftAndProtectsDedicatedKey(t *testing.T) {
	s, session := installedFixture(t, &monitor.Snapshot{})
	const origin = "https://" + Host
	const draft = "sudo -n /usr/sbin/shutdown -h now"
	connection := sshSettings{IP: "192.168.1.20", Port: 22, User: "upsops", Fingerprint: fixtureFingerprint, Shutdown: draft}
	data := operationSettings{Devices: map[string]protectedDevice{"Storage": {Adapter: "ssh", UPS: "rack", Address: "storage.lan", SSH: &connection}}}
	if err := data.validate(); err != nil {
		t.Fatal(err)
	}
	if err := writeState(s.settings.dir, settingsFile, data); err != nil {
		t.Fatal(err)
	}
	revision := settingVersion(data).Revision
	const public = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	key, _, _, _, err := gossh.ParseAuthorizedKey([]byte(public))
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := gossh.FingerprintSHA256(key)
	runs := 0
	s.sshKey = func(_ context.Context, request sshcheck.KeyRequest) (sshcheck.KeyReply, error) {
		if request.Account != connection.account() || !request.Valid() {
			t.Fatalf("unexpected key request %+v", request)
		}
		if request.Purpose == "" && request.Action == sshcheck.KeyStatus {
			return sshcheck.KeyReply{Result: sshcheck.KeyMissing}, nil
		}
		if request.Purpose != sshcheck.SudoKeyPurpose {
			t.Fatal("expected permission-specific credential")
		}
		if request.Action == sshcheck.KeyAuthenticate {
			runs++
			if request.Draft != draft || request.Expected != fingerprint {
				t.Fatalf("unexpected permission probe %+v", request)
			}
			return sshcheck.KeyReply{Result: sshcheck.SudoListed}, nil
		}
		return sshcheck.KeyReply{Result: sshcheck.KeyReady, PublicKey: public, Fingerprint: fingerprint}, nil
	}
	request := map[string]string{"name": "Storage", "revision": revision, "action": "status", "purpose": sshcheck.SudoKeyPurpose}
	w := operationsRequest(t, s, session, "POST", sshKeyPath, origin, request)
	var status struct {
		Supported bool   `json:"supported"`
		Entry     string `json:"entry"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &status) != nil || !status.Supported ||
		status.Entry != `restrict,command="/usr/bin/sudo -n -l -- /usr/sbin/shutdown -h now" `+public {
		t.Fatalf("unexpected sudo entry %d %s", w.Code, w.Body)
	}
	request["action"], request["expected"] = "authenticate", fingerprint
	request["draft"] = "sudo -n /sbin/poweroff"
	if w := operationsRequest(t, s, session, "POST", sshKeyPath, origin, request); w.Code != 400 || runs != 0 {
		t.Fatalf("client overrode saved draft: %d %s", w.Code, w.Body)
	}
	delete(request, "draft")
	if w := operationsRequest(t, s, session, "POST", sshKeyPath, origin, request); w.Code != 200 || runs != 1 ||
		!strings.Contains(w.Body.String(), string(sshcheck.SudoListed)) {
		t.Fatalf("could not check saved draft: %d %s", w.Code, w.Body)
	}
	if w := operationsRequest(t, s, session, "POST", settingsPath, origin, settingsRevision{Revision: revision, Settings: emptyOperations(t)}); w.Code != 409 {
		t.Fatalf("removed mapping with a dedicated check key: %d %s", w.Code, w.Body)
	}
	connection.Shutdown = "/sbin/poweroff"
	if err := writeState(s.settings.dir, settingsFile, data); err != nil {
		t.Fatal(err)
	}
	request["revision"] = settingVersion(data).Revision
	if w := operationsRequest(t, s, session, "POST", sshKeyPath, origin, request); w.Code != 400 || runs != 1 {
		t.Fatalf("probed an unsupported draft: %d %s", w.Code, w.Body)
	}
}

func emptyOperations(t *testing.T) operationSettings {
	t.Helper()
	var settings operationSettings
	if err := settings.validate(); err != nil {
		t.Fatal(err)
	}
	return settings
}

func TestSSHPasswordStaysOutsideOperationsAndRequiresSavedIdentity(t *testing.T) {
	s, session := installedFixture(t, &monitor.Snapshot{})
	const origin = "https://" + Host
	const admin = "fixture administrator"
	const remote = " fixture device "
	configureTestPassword(s, admin)
	connection := sshSettings{IP: "192.168.1.20", Port: 22, User: "upsops", Fingerprint: fixtureFingerprint}
	data := emptyOperations(t)
	data.Devices["Storage"] = protectedDevice{Adapter: "ssh", UPS: "rack", Address: "storage.lan", SSH: &connection}
	if err := writeState(s.settings.dir, settingsFile, data); err != nil {
		t.Fatal(err)
	}
	revision := settingVersion(data).Revision
	const version = "abcdef0123456789abcdef0123456789"
	calls := 0
	s.sshKey = func(_ context.Context, r sshcheck.KeyRequest) (sshcheck.KeyReply, error) {
		calls++
		if r.Account != connection.account() || r.Draft != "" || !r.Valid() {
			t.Fatal("unexpected credential request")
		}
		if r.Purpose != sshcheck.PasswordPurpose {
			return sshcheck.KeyReply{Result: sshcheck.KeyMissing}, nil
		}
		if r.Action == sshcheck.KeyCreate {
			if string(r.Secret) != remote {
				t.Fatal("incorrect device password")
			}
		} else if len(r.Secret) != 0 {
			t.Fatal("unexpected password sent to automation")
		}
		if r.Action == sshcheck.KeyAuthenticate {
			if r.Expected != version {
				t.Fatal("missing expected password revision")
			}
			return sshcheck.KeyReply{Result: sshcheck.Authenticated, KeyboardInteractive: true}, nil
		}
		return sshcheck.KeyReply{Result: sshcheck.PasswordReady, Revision: version}, nil
	}
	request := map[string]any{"name": "Storage", "revision": revision, "purpose": "password", "action": "create", "sshPassword": remote, "password": admin}
	post := func(cookie *http.Cookie, from string, want int) {
		t.Helper()
		w := operationsRequest(t, s, cookie, "POST", sshKeyPath, from, request)
		if want == 200 && request["action"] == "authenticate" && !strings.Contains(w.Body.String(), `"keyboardInteractive":true`) {
			t.Fatal("missing negotiated method")
		}
		if w.Code != want || strings.Contains(w.Body.String(), remote) || strings.Contains(w.Body.String(), admin) {
			t.Fatalf("unexpected status %d or leaked credential", w.Code)
		}
	}
	post(nil, origin, 401)
	post(session, "https://other", 403)
	request["password"] = "wrong"
	post(session, origin, 401)
	request["password"] = admin
	request["revision"] = "stale"
	post(session, origin, 409)
	request["revision"] = revision
	request["endpoint"] = "192.168.1.22:22"
	post(session, origin, 400)
	delete(request, "endpoint")
	if calls != 0 {
		t.Fatal("rejected requests reached automation")
	}
	delete(request, "password")
	request["keyboardInteractive"] = true
	post(session, origin, 400)
	delete(request, "keyboardInteractive")
	post(session, origin, 200)
	request["action"] = "authenticate"
	request["expected"] = version
	post(session, origin, 400)
	delete(request, "sshPassword")
	post(session, origin, 200)
	request["keyboardInteractive"] = true
	post(session, origin, 400)
	if calls != 2 {
		t.Fatal("expected save and one automatic login request")
	}
	for _, path := range []string{settingsPath, backupPath, auditPath} {
		w := operationsRequest(t, s, session, "GET", path, origin, nil)
		if w.Code != 200 || strings.Contains(w.Body.String(), "fixture") || strings.Contains(w.Body.String(), version) {
			t.Fatalf("credential in %s or unexpected status %d", path, w.Code)
		}
		if path == auditPath && (!strings.Contains(w.Body.String(), "create-ssh-password") || !strings.Contains(w.Body.String(), "authenticate-ssh-password")) {
			t.Fatal("missing security activity")
		}
	}
	remove := settingsRevision{Revision: revision, Settings: emptyOperations(t)}
	if w := operationsRequest(t, s, session, "POST", settingsPath, origin, remove); w.Code != 409 || !strings.Contains(w.Body.String(), "saved SSH password") {
		t.Fatal("orphaned password")
	}
}

func TestApprovalRequiresCurrentSavedHost(t *testing.T) {
	s, cookie := installedFixture(t, &monitor.Snapshot{})
	const origin = "https://" + Host
	const password = "a long fixture passphrase"
	configureTestPassword(s, password)
	conn := sshSettings{IP: "192.168.1.20", Port: 22, User: "ups", Fingerprint: fixtureFingerprint}
	state, _ := s.settings.load()
	state.Settings.Devices = map[string]protectedDevice{"Storage": {Adapter: "ssh", UPS: "rack", Address: "storage.lan", SSH: &conn}}
	save := operationsRequest(t, s, cookie, "POST", settingsPath, origin, state)
	if save.Code != 200 || json.Unmarshal(save.Body.Bytes(), &state) != nil {
		t.Fatal(save.Code)
	}
	calls := 0
	s.setupUPS = func(_ context.Context, req setup.Request) (setup.Result, error) {
		calls++
		if req.Operation != "approve-ssh" || req.SSH == nil || *req.SSH != conn.target() {
			t.Fatal("wrong target")
		}
		return setup.Result{Ready: true}, nil
	}
	for _, test := range []struct {
		origin, password, rev string
		code                  int
	}{
		{"https://outside.invalid", password, state.Revision, 403}, {origin, "incorrect", state.Revision, 401}, {origin, password, "stale", 409}, {origin, "", state.Revision, 200},
	} {
		w := operationsRequest(t, s, cookie, "POST", sshApprovalPath, test.origin, map[string]string{"name": "Storage", "password": test.password, "revision": test.rev, "action": "approve"})
		if w.Code != test.code {
			t.Fatal(w.Code, test.code)
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestUnpinnedMappingIsStorageOnly(t *testing.T) {
	s, session := installedFixture(t, &monitor.Snapshot{})
	const origin = "https://" + Host
	draft := sshSettings{IP: "192.168.1.20", Port: 22, User: "upsops"}
	if !draft.valid() || draft.account().Valid() || draft.target().Valid() {
		t.Fatal("expected storage only")
	}
	for _, bad := range []sshSettings{
		{IP: "127.0.0.1", Port: 22, User: "upsops"},
		{IP: draft.IP, Port: 0, User: "upsops"},
		{IP: draft.IP, Port: 22, User: "-invalid"},
	} {
		if bad.valid() {
			t.Fatal("invalid draft accepted")
		}
	}
	doc, err := s.settings.load()
	if err != nil {
		t.Fatal(err)
	}
	doc.Settings.Devices = map[string]protectedDevice{"Storage": {Adapter: "ssh", UPS: "rack", Address: draft.IP, SSH: &draft}}
	save := func() {
		w := operationsRequest(t, s, session, "POST", settingsPath, origin, doc)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &doc) != nil {
			t.Fatalf("save failed %d %s", w.Code, w.Body)
		}
	}
	save()
	s.checkSSH = func(context.Context, sshcheck.Target) (sshcheck.Result, error) {
		t.Fatal("unexpected host check")
		return "", nil
	}
	s.sshKey = func(context.Context, sshcheck.KeyRequest) (sshcheck.KeyReply, error) {
		t.Fatal("unexpected credential lookup")
		return sshcheck.KeyReply{}, nil
	}
	const password = "a long fixture passphrase"
	configureTestPassword(s, password)
	for _, path := range []string{sshCheckPath, sshKeyPath, sshApprovalPath} {
		body := map[string]string{"name": "Storage", "revision": doc.Revision}
		if path == sshKeyPath {
			body["action"] = "status"
		} else if path == sshApprovalPath {
			body["action"] = "approve"
			body["password"] = password
		}
		if w := operationsRequest(t, s, session, "POST", path, origin, body); w.Code != http.StatusConflict {
			t.Fatalf("unpinned %s returned %d", path, w.Code)
		}
	}
	doc.Settings.Devices["Storage"].SSH.Fingerprint = fixtureFingerprint
	save()
}

func TestConfirmedDeviceRemoval(t *testing.T) {
	for _, scenario := range []string{"ok", "stale", "shared", "off failed", "cleanup failed", "lookup failed"} {
		t.Run(scenario, func(t *testing.T) {
			s, cookie := installedFixture(t, &monitor.Snapshot{})
			data := emptyOperations(t)
			ssh := sshSettings{IP: "192.168.1.20", Port: 22, User: "ups", Fingerprint: fixtureFingerprint, Shutdown: "/sbin/poweroff"}
			data.Devices["NAS"] = protectedDevice{Adapter: "ssh", UPS: "rack", Address: "nas.lan", SSH: &ssh}
			if scenario == "shared" {
				data.Devices["Shared"] = data.Devices["NAS"]
			}
			if err := writeState(s.settings.dir, settingsFile, data); err != nil {
				t.Fatal(err)
			}
			current, err := s.settings.load()
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "stale" {
				current.Revision = "old"
			}
			delete(data.Devices, "NAS")
			off := false
			s.DeviceControl = func(_ context.Context, q protection.Request) (protection.Status, error) {
				if q.Action == protection.Devices || scenario == "off failed" {
					return protection.Status{Devices: map[string]protection.DeviceState{"NAS": {Enabled: true}}}, nil
				}
				if q.Action != protection.TurnOff || strings.Join(q.Names, ",") != "NAS" {
					t.Fatal(q.Action)
				}
				off = true
				return protection.Status{}, nil
			}
			const public = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
			key, _, _, _, err := gossh.ParseAuthorizedKey([]byte(public))
			if err != nil {
				t.Fatal(err)
			}
			fingerprint := gossh.FingerprintSHA256(key)
			const revision = "abcdef0123456789abcdef0123456789"
			var removed []string
			s.sshKey = func(_ context.Context, q sshcheck.KeyRequest) (sshcheck.KeyReply, error) {
				if !q.Valid() || q.Account != ssh.account() || scenario == "shared" || scenario == "stale" {
					t.Fatal("unexpected credential request")
				}
				if q.Action == sshcheck.KeyStatus {
					if scenario == "lookup failed" {
						return sshcheck.KeyReply{Result: sshcheck.Busy}, nil
					}
					if q.Purpose == sshcheck.PasswordPurpose {
						return sshcheck.KeyReply{Result: sshcheck.PasswordReady, Revision: revision}, nil
					}
					return sshcheck.KeyReply{Result: sshcheck.KeyReady, Fingerprint: fingerprint, PublicKey: public}, nil
				}
				expected := fingerprint
				if q.Purpose == sshcheck.PasswordPurpose {
					expected = revision
				}
				if !off || q.Action != sshcheck.KeyRemove || q.Expected != expected {
					t.Fatal("unsafe removal")
				}
				if scenario == "cleanup failed" {
					return sshcheck.KeyReply{Result: sshcheck.KeyChanged}, nil
				}
				removed = append(removed, q.Purpose)
				return sshcheck.KeyReply{Result: sshcheck.KeyRemoved}, nil
			}
			w := operationsRequest(t, s, cookie, "POST", settingsPath, sessionTestOrigin, map[string]any{"settings": data, "revision": current.Revision, "edit": deviceEdit{From: "NAS", Remove: true}})
			after, err := s.settings.load()
			if err != nil {
				t.Fatal(err)
			}
			_, present := after.Settings.Devices["NAS"]
			success := scenario == "ok" || scenario == "shared"
			if (w.Code == 200) != success || present == success || (success && !off) {
				t.Fatal(w.Code, w.Body.String())
			}
			if scenario == "ok" {
				if strings.Join(removed, ",") != ",sudo-list,password" {
					t.Fatal(removed)
				}
			} else if len(removed) > 0 {
				t.Fatal(removed)
			}
		})
	}
}
