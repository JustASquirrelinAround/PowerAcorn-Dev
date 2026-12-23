package web

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"poweracorn/internal/monitor"
	"poweracorn/internal/setup"
	"poweracorn/internal/sshcheck"
)

func TestSystemHostPin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hosts")
	uid := uint32(os.Geteuid())
	device := sshSettings{IP: "192.168.1.20", Port: 2222, User: "backup"}
	makeKey := func(b byte) ssh.PublicKey {
		k, err := ssh.NewPublicKey(ed25519.PublicKey(bytes.Repeat([]byte{b}, 32)))
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	key := makeKey(1)
	record := func(k ssh.PublicKey) string { return "[192.168.1.20]:2222 " + string(ssh.MarshalAuthorizedKey(k)) }
	good := record(key)
	for _, bad := range []string{
		strings.Replace(good, ":2222", ":22", 1), strings.Replace(good, "[192.168.1.20]:2222", "192.168.1.20", 1),
		"* " + string(ssh.MarshalAuthorizedKey(key)), good + record(makeKey(2)), good + "@revoked " + good,
		good + "malformed", good + strings.Repeat("#", 256<<10),
	} {
		if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if systemHostPin(path, uid, device) != "" {
			t.Fatal("accepted untrusted or conflicting record")
		}
	}
	if err := os.WriteFile(path, []byte(good), 0600); err != nil {
		t.Fatal(err)
	}
	if systemHostPin(path, uid, device) != ssh.FingerprintSHA256(key) || systemHostPin(path, uid+1, device) != "" {
		t.Fatal("wrong owner or identity")
	}
	if err := os.Symlink(path, path+".link"); err != nil {
		t.Fatal(err)
	}
	if systemHostPin(path+".link", uid, device) != "" {
		t.Fatal("accepted symlink")
	}
	if err := os.Chmod(path, 0666); err != nil {
		t.Fatal(err)
	}
	if systemHostPin(path, uid, device) != "" {
		t.Fatal("accepted unsafe permissions")
	}
}

func TestSuggestSSHIdentityRequiresApprovedExactMapping(t *testing.T) {
	s, session := installedFixture(t, &monitor.Snapshot{})
	const origin = "https://" + Host
	draft := sshSettings{IP: "192.168.1.20", Port: 22, User: "backup"}
	approved := draft
	approved.User = "other"
	approved.Fingerprint = fixtureFingerprint
	data := emptyOperations(t)
	for name, entry := range map[string]*sshSettings{"New": &draft, "Existing": &approved} {
		data.Devices[name] = protectedDevice{Adapter: "ssh", UPS: "rack", Address: entry.IP, SSH: entry}
	}
	if err := writeState(s.settings.dir, settingsFile, data); err != nil {
		t.Fatal(err)
	}
	rev := settingVersion(data).Revision
	calls := 0
	s.setupUPS = func(_ context.Context, req setup.Request) (setup.Result, error) {
		calls++
		if req.Operation != "ssh-pin-status" || req.SSH == nil || *req.SSH != approved.target() {
			t.Fatal("unexpected IPC")
		}
		return setup.Result{Ready: calls == 1}, nil
	}
	post := func(name, revision string, want int) identityHint {
		t.Helper()
		w := operationsRequest(t, s, session, "POST", sshIdentityPath, origin, map[string]string{"name": name, "revision": revision})
		var hint identityHint
		if w.Code != want || want == 200 && json.Unmarshal(w.Body.Bytes(), &hint) != nil {
			t.Fatalf("%s got %d", name, w.Code)
		}
		return hint
	}
	for _, test := range []struct {
		from   string
		status int
	}{{origin, 401}, {"https://outside.invalid", 403}} {
		cookie := session
		if test.status == 401 {
			cookie = nil
		}
		if w := operationsRequest(t, s, cookie, "POST", sshIdentityPath, test.from, nil); w.Code != test.status {
			t.Fatal(w.Code)
		}
	}
	post("New", "stale", 409)
	post("Existing", rev, 400)
	if calls != 0 {
		t.Fatal("lookup reached helper")
	}
	if post("New", rev, 200) != (identityHint{fixtureFingerprint, "approved"}) || post("New", rev, 200) != (identityHint{}) {
		t.Fatal("approval not checked")
	}
	other := approved
	other.Fingerprint = "SHA256:" + strings.Repeat("B", 42) + "A"
	data.Devices["Conflict"] = protectedDevice{Adapter: "ssh", UPS: "rack", Address: other.IP, SSH: &other}
	if s.identityHint(t.Context(), draft, data.Devices) != (identityHint{}) || calls != 2 {
		t.Fatal("conflict was not rejected")
	}
}

func TestCombinedPasswordApproval(t *testing.T) {
	s, session := installedFixture(t, &monitor.Snapshot{})
	const origin = "https://" + Host
	const admin = "admin fixture password"
	configureTestPassword(s, admin)
	connection := sshSettings{IP: "192.168.1.20", Port: 22, User: "backup", Fingerprint: fixtureFingerprint}
	data := emptyOperations(t)
	data.Devices["Storage"] = protectedDevice{Adapter: "ssh", UPS: "rack", Address: connection.IP, SSH: &connection}
	if err := writeState(s.settings.dir, settingsFile, data); err != nil {
		t.Fatal(err)
	}
	revision := settingVersion(data).Revision
	var actions []string
	var status setup.Result
	s.setupUPS = func(_ context.Context, req setup.Request) (setup.Result, error) {
		if req.Operation == "revoke-ssh" && req.SSH != nil && *req.SSH == connection.target() {
			actions = append(actions, "revoke")
			return setup.Result{Ready: true}, nil
		}
		if req.Operation != "approve-ssh" || req.SSH == nil || *req.SSH != connection.target() {
			t.Fatal("wrong approval")
		}
		actions = append(actions, "approve")
		return status, nil
	}
	s.sshKey = func(_ context.Context, req sshcheck.KeyRequest) (sshcheck.KeyReply, error) {
		if req.Account != connection.account() || req.Purpose != "password" || string(req.Secret) != "test device" || req.Action != "create" {
			t.Fatal("wrong credential request")
		}
		actions = append(actions, "save")
		return sshcheck.KeyReply{Result: sshcheck.PasswordReady, Revision: strings.Repeat("a", 32)}, nil
	}
	body := map[string]any{"name": "Storage", "revision": revision, "purpose": "password", "action": "create", "password": admin, "sshPassword": "test device", "approveHost": true}
	post := func(want int, order string) {
		t.Helper()
		actions = nil
		w := operationsRequest(t, s, session, "POST", sshKeyPath, origin, body)
		if w.Code != want || strings.Join(actions, ",") != order || strings.Contains(w.Body.String(), admin) || strings.Contains(w.Body.String(), "test device") {
			t.Fatal(w.Code, actions)
		}
	}
	body["password"] = "incorrect"
	post(401, "")
	body["password"] = admin
	body["revision"] = "stale"
	post(409, "")
	body["revision"] = revision
	body["action"] = "authenticate"
	post(400, "")
	body["action"] = "create"
	body["sshPassword"] = ""
	post(400, "")
	body["sshPassword"] = "test device"
	post(503, "approve")
	status = setup.Result{Ready: true, Issue: "approved"}
	post(200, "approve,save")
	s.sshKey = func(context.Context, sshcheck.KeyRequest) (sshcheck.KeyReply, error) {
		actions = append(actions, "failed")
		return sshcheck.KeyReply{}, context.DeadlineExceeded
	}
	post(503, "approve,failed")
	status.Issue = "created"
	post(503, "approve,failed,revoke")
}

func TestSSHApprovalUsesActiveAdministratorSession(t *testing.T) {
	s, _ := installedFixture(t, &monitor.Snapshot{})
	configureTestPassword(s, sessionFixturePassword)
	login := loginFrom(s, "192.168.1.50:51234", sessionFixturePassword, nil)
	if login.Code != 303 {
		t.Fatal("expected administrator sign-in")
	}
	cookie := login.Result().Cookies()[0]
	connection := sshSettings{IP: "192.168.1.20", Port: 2222, User: "backup", Fingerprint: fixtureFingerprint}
	data := emptyOperations(t)
	data.Devices["Storage"] = protectedDevice{Adapter: "ssh", UPS: "rack", Address: connection.IP, SSH: &connection}
	if err := writeState(s.settings.dir, settingsFile, data); err != nil {
		t.Fatal(err)
	}
	revision := settingVersion(data).Revision
	var calls []string
	s.setupUPS = func(_ context.Context, req setup.Request) (setup.Result, error) {
		if req.SSH == nil || *req.SSH != connection.target() {
			t.Fatal("wrong host")
		}
		calls = append(calls, req.Operation)
		if req.Operation == "ssh-access-status" {
			return setup.Result{Issue: "host-policy"}, nil
		}
		return setup.Result{Ready: true}, nil
	}
	s.sshKey = func(_ context.Context, req sshcheck.KeyRequest) (sshcheck.KeyReply, error) {
		if req.Account != connection.account() || req.Purpose != "password" || string(req.Secret) != "test device" {
			t.Fatal("incorrect account")
		}
		calls = append(calls, "vault")
		return sshcheck.KeyReply{Result: sshcheck.PasswordReady, Revision: strings.Repeat("a", 32)}, nil
	}
	const origin = sessionTestOrigin
	query := map[string]string{"name": "Storage", "revision": revision, "action": "status"}
	for _, test := range []struct {
		from, revision string
		want           int
	}{
		{"https://other.invalid", revision, 403}, {origin, "stale", 409},
	} {
		query["revision"] = test.revision
		if w := operationsRequest(t, s, cookie, "POST", sshApprovalPath, test.from, query); w.Code != test.want || len(calls) != 0 {
			t.Fatal("invalid status request reached helper", w.Code)
		}
	}
	query["revision"] = revision
	w := operationsRequest(t, s, cookie, "POST", sshApprovalPath, origin, query)
	var result struct {
		Approved, Manual bool
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Approved || !result.Manual || strings.Join(calls, ",") != "ssh-access-status" {
		t.Fatal("invalid approval state", w.Code, result, calls)
	}
	calls = nil
	body := map[string]any{"name": "Storage", "revision": revision, "purpose": "password", "action": "create", "sshPassword": "test device", "approveHost": true}
	if w := operationsRequest(t, s, nil, "POST", sshKeyPath, origin, body); w.Code != 401 || len(calls) != 0 {
		t.Fatal("missing administrator session accepted", w.Code)
	}
	r := installedRequest("POST", sshKeyPath, origin, cookie, nil)
	session := s.sessions[sessionDigest(r)]
	session.view.Created = time.Now().Add(-time.Hour)
	session.view.Active = time.Now().Add(-15 * time.Minute)
	if w := operationsRequest(t, s, cookie, "POST", sshKeyPath, origin, body); w.Code != 200 || strings.Join(calls, ",") != "approve-ssh,vault" {
		t.Fatal("active administrator could not approve and save", w.Code, calls)
	}
	calls = nil
	query["action"] = "revoke"
	if w := operationsRequest(t, s, cookie, "POST", sshApprovalPath, origin, query); w.Code != 200 || strings.Join(calls, ",") != "revoke-ssh" {
		t.Fatal("active administrator could not revoke access", w.Code, calls)
	}
	calls = nil
	session.view.Active = time.Now().Add(-sessionIdle)
	if w := operationsRequest(t, s, cookie, "POST", sshKeyPath, origin, body); w.Code != 401 || len(calls) != 0 {
		t.Fatal("expired session accepted", w.Code)
	}
}

func TestFirstUseReadsOnlyUnpinnedDeviceAndBlocksConflicts(t *testing.T) {
	s, session := installedFixture(t, &monitor.Snapshot{})
	draft := sshSettings{IP: "192.168.1.20", Port: 22, User: "ups"}
	d := emptyOperations(t)
	d.Devices["New"] = protectedDevice{Adapter: "ssh", UPS: "rack", Address: draft.IP, SSH: &draft}
	calls := 0
	s.sshKey = func(_ context.Context, q sshcheck.KeyRequest) (sshcheck.KeyReply, error) {
		calls++
		if q.Action != sshcheck.Discover || q.Account != draft.account() || !q.Valid() {
			t.Fatalf("unexpected discovery request %+v", q)
		}
		return sshcheck.KeyReply{Result: sshcheck.Discovered, Fingerprint: fixtureFingerprint}, nil
	}
	post := func(want int) {
		t.Helper()
		if err := writeState(s.settings.dir, settingsFile, d); err != nil {
			t.Fatal(err)
		}
		w := operationsRequest(t, s, session, "POST", sshIdentityPath, "https://"+Host, map[string]any{"name": "New", "firstUse": true, "revision": settingVersion(d).Revision})
		if w.Code != want || want == 200 && !strings.Contains(w.Body.String(), fixtureFingerprint) {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	post(200)
	other := draft
	other.Fingerprint = "SHA256:" + strings.Repeat("B", 42) + "A"
	other.User = "other"
	d.Devices["Old"] = protectedDevice{Adapter: "ssh", UPS: "rack", Address: other.IP, SSH: &other}
	post(409)
	draft.Fingerprint = other.Fingerprint
	post(400)
	if calls != 2 {
		t.Fatal(calls)
	}
}
