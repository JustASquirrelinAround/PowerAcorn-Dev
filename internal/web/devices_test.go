package web

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"poweracorn/internal/history"
	"poweracorn/internal/monitor"
	"poweracorn/internal/protection"
	"poweracorn/internal/setup"
	"poweracorn/internal/sshcheck"
)

func TestShutdownStatusOnlyShowsAdminTheActiveTriggerAndAvailability(t *testing.T) {
	s, cookie := installedFixture(t, &monitor.Snapshot{})
	calls := 0
	s.DeviceControl = func(_ context.Context, q protection.Request) (protection.Status, error) {
		calls++
		if q.Action != protection.Devices {
			t.Fatal(q.Action)
		}
		return protection.Status{Devices: map[string]protection.DeviceState{
			"NAS": {Availability: protection.Availability{State: "online"}, Enabled: true, UPS: "rack", Threshold: protection.Threshold{Trigger: "runtime", Limit: 5}},
		}}, nil
	}
	guest := operationsRequest(t, s, nil, "GET", devicePath, "", nil)
	if guest.Code != http.StatusUnauthorized || calls != 0 || strings.Contains(guest.Body.String(), "NAS") {
		t.Fatal("guest could read the shutdown plan", guest.Code, calls)
	}
	admin := operationsRequest(t, s, cookie, "GET", devicePath, "", nil)
	want := `{"NAS":{"availability":{"state":"online"},"enabled":true,"ups":"rack","threshold":{"trigger":"runtime","limit":5}}}`
	if admin.Code != http.StatusOK || strings.TrimSpace(admin.Body.String()) != want || calls != 1 {
		t.Fatal(admin.Code, admin.Body.String(), calls)
	}
}

func TestLiveWebSwitchUsesSavedRevision(t *testing.T) {
	s, cookie := installedFixture(t, &monitor.Snapshot{})
	configureTestPassword(s, sessionFixturePassword)
	settings := emptyOperations(t)
	settings.Devices["Gateway"] = protectedDevice{UPS: "rack", Adapter: "ssh", Address: "gateway.lan", SSH: &sshSettings{IP: "192.168.1.1", Port: 22, User: "admin", Fingerprint: "SHA256:" + strings.Repeat("A", 43), Shutdown: "/sbin/poweroff"}}
	settings.Shutdown["rack"] = shutdownDraft{Target: "Gateway", Trigger: "time-on-battery", Elapsed: 1}
	if err := writeState(s.settings.dir, settingsFile, settings); err != nil {
		t.Fatal(err)
	}
	revision := settingVersion(settings).Revision
	var calls []string
	s.DeviceControl = func(ctx context.Context, q protection.Request) (protection.Status, error) {
		calls = append(calls, q.Action)
		if q.Action == protection.TurnOn && (q.Device.Account.User != "admin" || q.Device.Account.Endpoint != "192.168.1.1:22" || q.Device.Threshold.Limit != 1 || q.Device.Command != "/sbin/poweroff") {
			t.Fatal(q)
		}
		if !q.Valid() {
			t.Fatal(q)
		}
		return protection.Status{Devices: map[string]protection.DeviceState{"Gateway": {Enabled: q.Action == protection.TurnOn}}}, nil
	}
	request := func(c *http.Cookie, origin string, body any, want int) {
		t.Helper()
		w := operationsRequest(t, s, c, "POST", devicePath, origin, body)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	stop := map[string]any{"enabled": false, "name": "Gateway"}
	request(nil, sessionTestOrigin, stop, 401)
	request(cookie, "https://other.invalid", stop, 403)
	request(cookie, sessionTestOrigin, stop, 200)
	enable := map[string]any{"name": "Gateway", "enabled": true, "revision": "old", "password": sessionFixturePassword}
	request(nil, sessionTestOrigin, enable, 401)
	request(cookie, "https://other.invalid", enable, 403)
	request(cookie, sessionTestOrigin, enable, 409)
	enable["revision"] = revision
	enable["command"] = "unsafe"
	request(cookie, sessionTestOrigin, enable, 400)
	delete(enable, "command")
	enable["password"] = "wrong"
	request(cookie, sessionTestOrigin, enable, 401)
	enable["password"] = sessionFixturePassword
	request(cookie, sessionTestOrigin, enable, 200)
	if strings.Join(calls, ",") != "device-off,device-on" {
		t.Fatal(calls)
	}
	for _, path := range []string{"/api/v1/automation/test-mode", "/api/v1/automation/simulate", "/api/v1/automation/rehearsals"} {
		if w := operationsRequest(t, s, cookie, "POST", path, sessionTestOrigin, enable); w.Code < 400 {
			t.Fatal(path, w.Code)
		}
	}
}

func TestEditingOnlyUpdatesAffectedDevices(t *testing.T) {
	s, _ := installedFixture(t, &monitor.Snapshot{})
	old, next := emptyOperations(t), emptyOperations(t)
	for _, name := range []string{"Storage", "Gateway"} {
		d := protectedDevice{UPS: "rack", Adapter: "ssh", SSH: &sshSettings{User: "ups", Shutdown: "/sbin/poweroff"}}
		old.Devices[name] = d
		next.Devices[name] = d
	}
	var calls []protection.Request
	s.DeviceControl = func(_ context.Context, q protection.Request) (protection.Status, error) {
		calls = append(calls, q)
		return protection.Status{Devices: map[string]protection.DeviceState{"Storage": {Enabled: true}}}, nil
	}
	post := func(path string) {
		t.Helper()
		if _, _, ok := s.syncDevices(httptest.NewRecorder(), httptest.NewRequest("POST", path, nil), old, next, nil); !ok {
			t.Fatal("could not update devices")
		}
	}
	post(settingsPath)
	if len(calls) != 0 {
		t.Fatal("unrelated edit stopped devices")
	}
	d := next.Devices["Storage"]
	d.Threshold = &protection.Threshold{Trigger: "runtime", Limit: 4}
	next.Devices["Storage"] = d
	post(settingsPath)
	post(restorePath)
	if len(calls) != 3 || calls[1].Action != protection.Update || strings.Join(calls[1].Names, ",") != "Storage" || calls[2].Action != "reset" {
		t.Fatal(calls)
	}
}

func wizardLogin(t *testing.T, s *Server, cookie *http.Cookie, edit deviceEdit, target sshSettings, want sshcheck.Result) string {
	t.Helper()
	state, err := s.settings.load()
	if err != nil {
		t.Fatal(err)
	}
	w := operationsRequest(t, s, cookie, "POST", sshLoginPath, sessionTestOrigin, map[string]any{"from": edit.From, "revision": state.Revision, "ip": target.IP, "port": target.Port, "user": target.User, "sshPassword": edit.SSHPassword})
	var reply struct {
		Result                  sshcheck.Result
		LoginCheck, Fingerprint string
	}
	if w.Code != 200 || strings.Contains(w.Body.String(), edit.SSHPassword) || json.Unmarshal(w.Body.Bytes(), &reply) != nil || reply.Result != want || reply.Fingerprint != fixtureFingerprint || (reply.LoginCheck != "") != (want == sshcheck.Authenticated) {
		t.Fatalf("unexpected login response, status %d result %s", w.Code, reply.Result)
	}
	return reply.LoginCheck
}

func TestActiveDeviceEdits(t *testing.T) {
	s, cookie := installedFixture(t, &monitor.Snapshot{})
	configureTestPassword(s, sessionFixturePassword)
	data := emptyOperations(t)
	data.Devices["Storage"] = protectedDevice{Adapter: "ssh", Address: "nas.lan", UPS: "rack", SSH: &sshSettings{IP: "192.168.1.20", User: "ups", Port: 22, Fingerprint: fixtureFingerprint, Shutdown: "sudo -n /sbin/poweroff"}}
	if err := writeState(s.settings.dir, settingsFile, data); err != nil {
		t.Fatal(err)
	}
	var updates []string
	s.DeviceControl = func(_ context.Context, q protection.Request) (protection.Status, error) {
		if !q.Valid() {
			t.Fatal(q.Action)
		}
		name := "Storage"
		if q.Device != nil {
			name = q.Device.Name
		}
		if q.Action != protection.Devices {
			updates = append(updates, q.Action)
			if q.Action == protection.TurnOff {
				return protection.Status{}, nil
			}
		}
		return protection.Status{Devices: map[string]protection.DeviceState{name: {Enabled: true}, "NAS": {Enabled: true}}}, nil
	}
	post := func(edit deviceEdit, modify func(*protectedDevice), want int) string {
		t.Helper()
		state, err := s.settings.load()
		if err != nil {
			t.Fatal(err)
		}
		d := state.Settings.Devices[edit.From]
		modify(&d)
		delete(state.Settings.Devices, edit.From)
		state.Settings.Devices[edit.To] = d
		w := operationsRequest(t, s, cookie, "POST", settingsPath, sessionTestOrigin, map[string]any{"settings": state.Settings, "revision": state.Revision, "edit": edit})
		if w.Code != want || strings.Contains(w.Body.String(), "fixture-secret") || strings.Contains(w.Body.String(), sessionFixturePassword) {
			t.Fatalf("status %d, want %d or secret in response", w.Code, want)
		}
		return w.Body.String()
	}
	edit := deviceEdit{From: "Storage", To: "NAS"}
	post(edit, func(d *protectedDevice) { d.Threshold = &protection.Threshold{Trigger: "runtime", Limit: 7} }, 200)
	edit.From = "NAS"
	change := func(d *protectedDevice) { d.SSH.Shutdown = "sudo -S /sbin/poweroff" }
	post(edit, change, 409)
	edit.Password = "invalid"
	post(edit, change, 401)
	edit.Password = sessionFixturePassword
	post(edit, change, 200)
	edit.Password = ""
	address := func(d *protectedDevice) { d.Address = "storage.lan" }
	post(edit, address, 409)
	edit.Password = sessionFixturePassword
	post(edit, address, 200)
	edit.SSHPassword = "fixture-secret"
	move := func(d *protectedDevice) { d.SSH.IP = "FD12:0::2"; d.SSH.User = "backup" }
	const version = "abcdef0123456789abcdef0123456789"
	var removed []string
	result := sshcheck.Changed
	s.sshKey = func(_ context.Context, q sshcheck.KeyRequest) (sshcheck.KeyReply, error) {
		if !q.Valid() {
			t.Fatal(q.Action)
		}
		if q.Action != sshcheck.Discover && q.Purpose != sshcheck.PasswordPurpose {
			return sshcheck.KeyReply{Result: sshcheck.KeyMissing}, nil
		}
		switch q.Action {
		case sshcheck.Discover:
			return sshcheck.KeyReply{Result: sshcheck.Discovered, Fingerprint: fixtureFingerprint}, nil
		case sshcheck.KeyCreate:
			if q.Endpoint != "[fd12::2]:22" || string(q.Secret) != edit.SSHPassword {
				t.Fatal("wrong binding")
			}
		case sshcheck.TestLogin:
			if q.Fingerprint != fixtureFingerprint || q.Expected != "" || string(q.Secret) != edit.SSHPassword {
				t.Fatal("different pin or revision")
			}
			return sshcheck.KeyReply{Result: result}, nil
		case sshcheck.KeyRemove:
			removed = append(removed, q.User)
			return sshcheck.KeyReply{Result: sshcheck.KeyRemoved}, nil
		}
		return sshcheck.KeyReply{Result: sshcheck.PasswordReady, Revision: version}, nil
	}
	s.setupUPS = func(_ context.Context, q setup.Request) (setup.Result, error) {
		if q.SSH.Endpoint != "[fd12::2]:22" {
			t.Fatal(q.SSH)
		}
		return setup.Result{Ready: true, Issue: "created"}, nil
	}
	newTarget := sshSettings{IP: "FD12:0::2", User: "backup", Port: 22}
	edit.LoginCheck = wizardLogin(t, s, cookie, edit, newTarget, sshcheck.Changed)
	post(edit, move, 409)
	if len(removed) != 0 || len(updates) != 3 {
		t.Fatal(removed, updates)
	}
	result = sshcheck.Authenticated
	edit.LoginCheck = wizardLogin(t, s, cookie, edit, newTarget, result)
	post(edit, move, 200)
	if strings.Join(removed, ",") != "ups" {
		t.Fatal(removed)
	}
	edit.Password, edit.SSHPassword = "", ""
	if got := post(edit, func(d *protectedDevice) { d.SSH.Shutdown = "" }, 200); !strings.Contains(got, `"shutdownOff":["NAS"]`) {
		t.Fatal("missing switch warning")
	}
	if strings.Join(updates, ",") != "device-update,device-update,device-update,device-update,device-off" {
		t.Fatal(updates)
	}
}

func TestPermissionCheckUsesSavedCommand(t *testing.T) {
	s, cookie := installedFixture(t, &monitor.Snapshot{})
	data := emptyOperations(t)
	const command = "sudo -S /sbin/poweroff"
	data.Devices["NAS"] = protectedDevice{Adapter: "ssh", Address: "nas.lan", UPS: "rack", SSH: &sshSettings{IP: "fd12::2", User: "ups", Port: 22, Fingerprint: fixtureFingerprint, Shutdown: command}}
	if err := writeState(s.settings.dir, settingsFile, data); err != nil {
		t.Fatal(err)
	}
	calls := 0
	s.sshKey = func(_ context.Context, q sshcheck.KeyRequest) (sshcheck.KeyReply, error) {
		calls++
		if !q.Valid() || q.Action != sshcheck.KeyCheckCommand || q.Draft != command || q.Endpoint != "[fd12::2]:22" {
			t.Fatal(q.Action)
		}
		return sshcheck.KeyReply{Result: sshcheck.Authenticated, Permission: sshcheck.Allowed}, nil
	}
	q := map[string]string{"action": "check-command", "name": "NAS", "purpose": "password", "expected": "abcdef0123456789abcdef0123456789", "revision": settingVersion(data).Revision}
	w := operationsRequest(t, s, cookie, "POST", sshKeyPath, sessionTestOrigin, q)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"permission":"allowed"`) {
		t.Fatal(w.Code, w.Body.String())
	}
	q["command"] = "/bin/other"
	if w = operationsRequest(t, s, cookie, "POST", sshKeyPath, sessionTestOrigin, q); w.Code != 400 || calls != 1 {
		t.Fatal(w.Code, calls)
	}
}

func TestNetworkRoleSurvivesSettingsRoundTrip(t *testing.T) {
	s, cookie := installedFixture(t, &monitor.Snapshot{})
	state, err := s.settings.load()
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []bool{true, false} {
		state.Settings.Devices["Office switch"] = protectedDevice{Router: &role, Address: "gateway.lan", UPS: "rack", Adapter: "ssh", SSH: &sshSettings{IP: "192.168.1.1", Port: 22, User: "ups", Fingerprint: fixtureFingerprint, Shutdown: "/sbin/poweroff"}}
		w := operationsRequest(t, s, cookie, "POST", settingsPath, sessionTestOrigin, state)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		state, err = s.settings.load()
		if err != nil {
			t.Fatal(err)
		}
		if got := state.Settings.Devices["Office switch"].Router; got == nil || *got != role {
			t.Fatalf("lost saved choice %v", role)
		}
	}
}

func TestDeviceWizardCredentialLifecycle(t *testing.T) {
	s, cookie := installedFixture(t, &monitor.Snapshot{})
	const original = "abcdef0123456789abcdef0123456789"
	const rotated = "0123456789abcdef0123456789abcdef"
	const other = "SHA256:BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBA"
	pin := fixtureFingerprint
	var steps []string
	var revision string
	reject := true
	s.setupUPS = func(_ context.Context, q setup.Request) (setup.Result, error) {
		if q.SSH == nil || q.SSH.Endpoint != "192.168.1.20:22" || q.SSH.Fingerprint != fixtureFingerprint {
			t.Fatal("unexpected target")
		}
		steps = append(steps, q.Operation)
		return setup.Result{Ready: true, Issue: "created"}, nil
	}
	s.sshKey = func(_ context.Context, q sshcheck.KeyRequest) (sshcheck.KeyReply, error) {
		if !q.Valid() {
			t.Fatal(q.Action)
		}
		if q.Action == sshcheck.Discover {
			if len(q.Secret) != 0 || q.Fingerprint != "" {
				t.Fatal("discovery must be anonymous")
			}
			steps = append(steps, "discover")
			return sshcheck.KeyReply{Result: sshcheck.Discovered, Fingerprint: pin}, nil
		}
		if q.Fingerprint != fixtureFingerprint || q.Purpose != sshcheck.PasswordPurpose {
			t.Fatal("wrong binding")
		}
		if q.Action == sshcheck.TestLogin {
			if string(q.Secret) != " fixture-only " || q.Draft != "" {
				t.Fatal("wrong login input")
			}
			steps = append(steps, "login")
			return sshcheck.KeyReply{Result: sshcheck.Authenticated}, nil
		}
		if q.Action == sshcheck.KeyCreate {
			steps = append(steps, "create")
			if reject {
				return sshcheck.KeyReply{Result: sshcheck.VaultUnavailable}, nil
			}
			if q.Expected != revision || string(q.Secret) != " fixture-only " {
				t.Fatal("wrong input")
			}
			if revision == "" {
				revision = original
			} else {
				revision = rotated
			}
		} else if q.Action == sshcheck.KeyStatus {
			steps = append(steps, "status")
		} else {
			t.Fatal(q.Action)
		}
		return sshcheck.KeyReply{Result: sshcheck.PasswordReady, Revision: revision}, nil
	}
	save := func(edit deviceEdit, device protectedDevice, want int, trace string) {
		t.Helper()
		steps = nil
		state, err := s.settings.load()
		if err != nil {
			t.Fatal(err)
		}
		state.Settings.Devices[edit.To] = device
		w := operationsRequest(t, s, cookie, "POST", settingsPath, sessionTestOrigin, map[string]any{"settings": state.Settings, "revision": state.Revision, "edit": edit})
		if w.Code != want || strings.Contains(w.Body.String(), "fixture-only") || strings.Join(steps, ",") != trace {
			t.Fatalf("status %d, steps %v, wanted %d %s", w.Code, steps, want, trace)
		}
		if want == 200 && !strings.Contains(w.Body.String(), fixtureFingerprint) {
			t.Fatal("missing server pin")
		}
	}
	device := protectedDevice{Adapter: "ssh", Address: "nas.lan", UPS: "rack", SSH: &sshSettings{IP: "192.168.1.20", Port: 22, User: "ups", Shutdown: "/sbin/poweroff", Fingerprint: other, Guide: "QNAP NAS · QTS"}}
	edit := deviceEdit{To: "NAS", SSHPassword: " fixture-only "}
	save(edit, device, 409, "")
	edit.LoginCheck = wizardLogin(t, s, cookie, edit, *device.SSH, sshcheck.Authenticated)
	if strings.Join(steps, ",") != "discover,login" {
		t.Fatal(steps)
	}
	save(edit, device, 409, "") // browser-supplied pin differs
	device.SSH.Fingerprint = fixtureFingerprint
	altered := edit
	altered.SSHPassword = "changed"
	save(altered, device, 409, "")
	device.SSH.User = "another"
	save(edit, device, 409, "")
	device.SSH.User = "ups"
	save(edit, device, 409, "approve-ssh,create,revoke-ssh")
	reject = false
	save(edit, device, 200, "approve-ssh,create")
	state, err := s.settings.load()
	if err != nil || state.Settings.Devices["NAS"].SSH.Fingerprint != fixtureFingerprint || state.Settings.Devices["NAS"].SSH.Guide != device.SSH.Guide {
		t.Fatal("wrong saved fingerprint")
	}
	device.SSH.Fingerprint = fixtureFingerprint
	edit.From = "NAS"
	edit.Expected = rotated
	save(edit, device, 409, "") // previous settings revision
	edit.LoginCheck = wizardLogin(t, s, cookie, edit, *device.SSH, sshcheck.Authenticated)
	save(edit, device, 409, "approve-ssh,status,revoke-ssh")
	edit.Expected = original
	save(edit, device, 200, "approve-ssh,status,create")
	if revision != rotated {
		t.Fatal("password not replaced")
	}
	edit.SSHPassword = "invalid\nsecret"
	save(edit, device, 409, "")
	pin = other
	device.SSH.User = "another"
	state, _ = s.settings.load()
	w := operationsRequest(t, s, cookie, "POST", sshLoginPath, sessionTestOrigin, map[string]any{"revision": state.Revision, "ip": device.SSH.IP, "port": 22, "user": "someone", "sshPassword": "different"})
	if w.Code != 409 || strings.Join(steps, ",") != "discover" {
		t.Fatal("sent password after saved key changed", w.Code, steps)
	}
}

func TestManualShutdownRequiresCurrentAdminAndSavedDevice(t *testing.T) {
	s, cookie := installedFixture(t, &monitor.Snapshot{})
	configureTestPassword(s, sessionFixturePassword)
	settings := emptyOperations(t)
	settings.Devices["Gateway"] = protectedDevice{UPS: "rack", Adapter: "ssh", Address: "router.lan", SSH: &sshSettings{IP: "192.168.1.20", Port: 2222, User: "backup", Fingerprint: "SHA256:" + strings.Repeat("A", 43), Shutdown: "/sbin/poweroff"}}
	settings.Devices["Client"] = protectedDevice{UPS: "rack", Adapter: "native-nut", Address: "desktop.lan"}
	if err := writeState(s.settings.dir, settingsFile, settings); err != nil {
		t.Fatal(err)
	}
	revision := settingVersion(settings).Revision
	calls := 0
	s.DeviceControl = func(_ context.Context, q protection.Request) (protection.Status, error) {
		calls++
		if !q.Valid() || q.Action != protection.TestShutdown || q.Device.Name != "Gateway" || q.Device.Account.Endpoint != "192.168.1.20:2222" || q.Device.Account.User != "backup" || q.Device.Command != "/sbin/poweroff" || q.Device.UPS != "rack" {
			t.Fatal("did not use saved plan")
		}
		if calls > 1 {
			return protection.Status{}, context.DeadlineExceeded
		}
		return protection.Status{Test: &protection.TestResult{Kind: history.ShutdownOK, Detail: "Shutdown command completed."}}, nil
	}
	input := map[string]string{"name": "Gateway", "revision": revision, "password": sessionFixturePassword}
	request := func(method, origin string, c *http.Cookie, want int) {
		t.Helper()
		body, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, "https://"+Host+devicePath+"-test", bytes.NewReader(body))
		r.Header.Set("Origin", origin)
		if c != nil {
			r.AddCookie(c)
		}
		w := streamRecorder{httptest.NewRecorder()}
		s.ServeHTTP(w, r)
		if w.Code != want || strings.Contains(w.Body.String(), sessionFixturePassword) || want == 200 && !strings.Contains(w.Body.String(), history.ShutdownOK) {
			t.Fatal(w.Code, w.Body)
		}
	}
	post := func(want int) { t.Helper(); request("POST", sessionTestOrigin, cookie, want) }
	request("POST", sessionTestOrigin, nil, 401)
	request("GET", sessionTestOrigin, cookie, 405)
	request("POST", "https://other.invalid", cookie, 403)
	input["command"] = "override"
	post(400)
	delete(input, "command")
	input["password"] = "wrong"
	post(401)
	input["password"] = sessionFixturePassword
	input["revision"] = "old"
	post(409)
	input["revision"] = revision
	input["name"] = "Client"
	post(409)
	input["name"] = "Gateway"
	s.settings.mu.Lock()
	post(409)
	s.settings.mu.Unlock()
	if calls != 0 {
		t.Fatal("rejected requests reached automation")
	}
	post(200)
	delete(input, "password")
	post(401)
	input["password"] = sessionFixturePassword
	post(502)
	if calls != 2 {
		t.Fatal("unexpected number of submissions", calls)
	}
	events, err := s.readAudit()
	if err != nil || len(events) < 3 || events[len(events)-1].Success || events[len(events)-1].Action != protection.TestShutdown || !events[len(events)-3].Success {
		t.Fatal("test outcomes missing from security activity")
	}
}

func TestUnsavedLoginRequiresAdminAndCurrentSettings(t *testing.T) {
	s, cookie := installedFixture(t, &monitor.Snapshot{})
	state, err := s.settings.load()
	if err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"ip": "192.168.1.12", "port": 22, "user": "ups", "revision": state.Revision, "sshPassword": " fixture-only "}
	calls := 0
	s.sshKey = func(_ context.Context, q sshcheck.KeyRequest) (sshcheck.KeyReply, error) {
		calls++
		if q.Action == sshcheck.Discover {
			return sshcheck.KeyReply{Result: sshcheck.Discovered, Fingerprint: fixtureFingerprint}, nil
		}
		if q.Action != sshcheck.TestLogin || q.Draft != "" || string(q.Secret) != " fixture-only " || q.Fingerprint != fixtureFingerprint {
			t.Fatal("unexpected login")
		}
		return sshcheck.KeyReply{Result: sshcheck.PasswordInterrupted}, nil
	}
	post := func(session *http.Cookie, origin string, code, n int) {
		t.Helper()
		w := operationsRequest(t, s, session, "POST", sshLoginPath, origin, body)
		if w.Code != code || calls != n || strings.Contains(w.Body.String(), "fixture-only") || strings.Contains(w.Body.String(), "loginCheck") {
			t.Fatal(w.Code, calls)
		}
	}
	post(nil, sessionTestOrigin, 401, 0)
	post(cookie, "https://invalid.example", 403, 0)
	body["revision"] = "stale"
	post(cookie, sessionTestOrigin, 409, 0)
	body["revision"] = state.Revision
	body["ip"] = "127.0.0.1"
	post(cookie, sessionTestOrigin, 400, 0)
	body["ip"] = "192.168.1.12"
	body["shutdown"] = "/sbin/poweroff"
	post(cookie, sessionTestOrigin, 400, 0)
	delete(body, "shutdown")
	post(cookie, sessionTestOrigin, 200, 2)
	body["fingerprint"] = "SHA256:" + strings.Repeat("B", 42) + "A"
	post(cookie, sessionTestOrigin, 409, 3)
	after, err := s.settings.load()
	if err != nil || after.Revision != state.Revision {
		t.Fatal("draft was persisted")
	}
}

func TestPermissionReviewRequiresExactVerifiedLogin(t *testing.T) {
	s, cookie := installedFixture(t, &monitor.Snapshot{})
	current, err := s.settings.load()
	if err != nil {
		t.Fatal(err)
	}
	const command = "shutdown.exe /s /f /t 0"
	const password = " fixture-only "
	calls := 0
	s.sshKey = func(_ context.Context, q sshcheck.KeyRequest) (sshcheck.KeyReply, error) {
		calls++
		if q.Action == sshcheck.Discover {
			return sshcheck.KeyReply{Result: sshcheck.Discovered, Fingerprint: fixtureFingerprint}, nil
		}
		if q.Action == sshcheck.TestLogin {
			return sshcheck.KeyReply{Result: sshcheck.Authenticated}, nil
		}
		if !q.Valid() || q.Action != sshcheck.TestPermission || q.Draft != command || q.Fingerprint != fixtureFingerprint || string(q.Secret) != password {
			t.Fatal("wrong review request")
		}
		return sshcheck.KeyReply{Result: sshcheck.Authenticated, Permission: sshcheck.Allowed}, nil
	}
	target := sshSettings{IP: "192.168.1.12", Port: 22, User: "ups"}
	receipt := wizardLogin(t, s, cookie, deviceEdit{SSHPassword: password}, target, sshcheck.Authenticated)
	input := map[string]any{"ip": target.IP, "port": target.Port, "user": target.User, "sshPassword": password, "revision": current.Revision, "fingerprint": fixtureFingerprint, "command": command, "loginCheck": receipt}
	for key, bad := range map[string]any{"ip": "192.168.1.13", "port": 2222, "user": "other", "sshPassword": "other", "fingerprint": "", "loginCheck": "", "revision": "other", "command": "bad|command"} {
		saved := input[key]
		input[key] = bad
		w := operationsRequest(t, s, cookie, "POST", sshLoginPath, sessionTestOrigin, input)
		if w.Code < 400 || calls != 2 {
			t.Fatalf("accepted modified %s: %d, calls %d", key, w.Code, calls)
		}
		input[key] = saved
	}
	w := operationsRequest(t, s, cookie, "POST", sshLoginPath, sessionTestOrigin, input)
	if w.Code != 200 || calls != 3 || strings.TrimSpace(w.Body.String()) != `{"result":"authenticated","permission":"allowed"}` {
		t.Fatal("permission review failed", w.Code, calls)
	}
	after, err := s.settings.load()
	if err != nil || current.Revision != after.Revision {
		t.Fatal("review changed settings")
	}
}

func TestStartupSyncsOnlyExplicitNetworkProviders(t *testing.T) {
	s, _ := installedFixture(t, &monitor.Snapshot{})
	settings := emptyOperations(t)
	threshold := protection.Threshold{Trigger: "runtime", Limit: 10, SecondaryTrigger: "charge", SecondaryLimit: 50}
	yes, no := true, false
	for name, role := range map[string]*bool{"Office": &yes, "Router": &no, "Gateway": nil} {
		settings.Devices[name] = protectedDevice{Router: role, Threshold: &threshold, UPS: "rack", Adapter: "ssh", Address: "gateway.lan", SSH: &sshSettings{IP: "192.168.1.1", Port: 22, User: "admin", Fingerprint: fixtureFingerprint, Shutdown: "/sbin/poweroff"}}
	}
	if err := writeState(s.settings.dir, settingsFile, settings); err != nil {
		t.Fatal(err)
	}
	calls := 0
	s.DeviceControl = func(_ context.Context, q protection.Request) (protection.Status, error) {
		calls++
		if q.Action != protection.SyncRouter || !q.Valid() || !q.Device.Router || q.Device.Name != "Office" || q.Device.Threshold != threshold {
			t.Fatal("unexpected startup action", q.Action)
		}
		return protection.Status{}, nil
	}
	if !s.syncNetworkRoles(t.Context()) || calls != 1 {
		t.Fatal("expected only the explicit network role to be sent", calls)
	}
}
