package web

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"poweracorn/internal/monitor"
	"poweracorn/internal/protection"
)

func operationsRequest(t *testing.T, s *Server, session *http.Cookie, method, path, origin string, data any) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(method, "https://"+Host+path, bytes.NewReader(body))
	r.Header.Set("Origin", origin)
	if session != nil {
		r.AddCookie(session)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func configureTestPassword(s *Server, password string) {
	s.password.Salt[0] = 42
	copy(s.password.Hash[:], passwordKey(password, s.password.Salt))
}

func TestOperationsSettingsRestoreAndConflicts(t *testing.T) {
	s, session := installedFixture(t, &monitor.Snapshot{})
	const password = "fixture passphrase only"
	const origin = "https://" + Host
	configureTestPassword(s, password)
	request := func(method, path string, data any) *httptest.ResponseRecorder {
		return operationsRequest(t, s, session, method, path, origin, data)
	}
	if w := operationsRequest(t, s, nil, "GET", settingsPath, origin, nil); w.Code != 401 {
		t.Fatal(w.Code)
	}
	var baseline settingsRevision
	if w := request("GET", settingsPath, nil); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &baseline) != nil {
		t.Fatal(w.Code, w.Body)
	}
	update := settingsRevision{Revision: baseline.Revision, Settings: operationSettings{
		Batteries:     map[string]batteryRecord{"rack": {Installed: "2026-10-01", Review: "2027-10-01"}},
		Devices:       map[string]protectedDevice{"Storage": {Address: "storage.lan", UPS: "rack", Adapter: "ssh"}},
		Shutdown:      map[string]shutdownDraft{"rack": {Target: "Storage", Runtime: 5}},
		Recovery:      map[string]recoveryDraft{"rack": {Target: "Storage", Stability: 5, Charge: 50}},
		Notifications: []string{"on_battery", "communication_lost"},
	}}
	if w := operationsRequest(t, s, session, "POST", settingsPath, "https://other.invalid", update); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := request("POST", settingsPath, map[string]any{"revision": baseline.Revision, "settings": map[string]any{"shutdown": map[string]any{"rack": map[string]any{"armed": true}}}}); w.Code != 400 {
		t.Fatal("accepted unsupported arming flag", w.Code)
	}
	if w := request("POST", settingsPath, update); w.Code != 400 {
		t.Fatal("accepted impossible budget", w.Code)
	}
	update.Settings.Shutdown["rack"] = shutdownDraft{Target: "Storage", Runtime: 8}
	var saved settingsRevision
	if w := request("POST", settingsPath, update); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &saved) != nil || saved.Revision == baseline.Revision {
		t.Fatal(w.Code, w.Body)
	}
	if w := request("POST", settingsPath, update); w.Code != 409 {
		t.Fatal("accepted stale revision", w.Code)
	}
	if err := s.names.save("rack", "Office"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.inventory.save([]inventoryDevice{{ID: "rack", Model: "Fixture"}}); err != nil {
		t.Fatal(err)
	}
	backup := request("GET", backupPath, nil)
	var export settingsBackup
	if backup.Code != 200 || json.Unmarshal(backup.Body.Bytes(), &export) != nil || export.Version != 2 || !strings.Contains(backup.Header().Get("Content-Disposition"), "attachment") ||
		strings.Contains(backup.Body.String(), password) || export.Names["rack"] != "Office" || len(export.Inventory) != 1 || export.Settings.Batteries["rack"].Review != "2027-10-01" {
		t.Fatal(backup.Code, backup.Body)
	}
	clear := settingsRevision{Revision: saved.Revision, Settings: baseline.Settings}
	if w := request("POST", settingsPath, clear); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	input := map[string]any{"revision": baseline.Revision, "backup": export, "password": "wrong password"}
	if w := request("POST", restorePath, input); w.Code != 401 {
		t.Fatal("restored without reauthentication", w.Code)
	}
	input["password"] = password
	s.names.dir = t.TempDir()
	s.inventory.dir = s.names.dir
	if w := request("POST", restorePath, input); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	names, _ := s.names.load()
	inv, _ := s.inventory.load()
	if names["rack"] != "Office" || len(inv) != 1 || inv[0].Model != "Fixture" {
		t.Fatal(names, inv)
	}
	export.Names["rack"] = "Older"
	export.Inventory[0].Model = "Older model"
	if !s.mergeInventory(&export) || export.Names["rack"] != "Office" || export.Inventory[0].Model != "Fixture" {
		t.Fatal("overwrote local records")
	}
	export.Inventory = append(export.Inventory, export.Inventory[0])
	if export.valid() {
		t.Fatal("accepted duplicate inventory")
	}
	restarted := settingsStore{dir: s.settings.dir}
	result, err := restarted.load()
	if err != nil || result.Revision != saved.Revision || result.Settings.Recovery["rack"].Charge != 50 {
		t.Fatal(result, err)
	}
}

func TestOperationsValidatesReferencesAndDates(t *testing.T) {
	for _, data := range []operationSettings{
		{Devices: map[string]protectedDevice{"Host": {Address: "https://host.invalid/", UPS: "rack", Adapter: "ssh"}}},
		{Batteries: map[string]batteryRecord{"rack": {Installed: "2026-02-30"}}},
		{Batteries: map[string]batteryRecord{"rack": {Installed: "2026-10-01", Review: "2026-09-01"}}},
		{Shutdown: map[string]shutdownDraft{"rack": {Target: "Unknown", Runtime: 5}}},
		{Notifications: []string{"communication_lost", "communication_lost"}},
		{Notifications: []string{"run_command"}},
	} {
		if err := data.validate(); err == nil {
			t.Fatal("accepted invalid operations settings", data)
		}
	}
}

func TestShutdownTriggerValidation(t *testing.T) {
	for _, tc := range []struct {
		policy shutdownDraft
		valid  bool
	}{
		{shutdownDraft{Runtime: 5}, true},
		{shutdownDraft{Runtime: 5, Work: 2, Reserve: 2}, true},
		{shutdownDraft{Runtime: 5, Work: 2}, false},
		{shutdownDraft{Runtime: 5, Work: 2, Reserve: 121}, false},
		{shutdownDraft{Trigger: "runtime", Runtime: 120}, true},
		{shutdownDraft{Trigger: "charge", Charge: 20}, true},
		{shutdownDraft{Trigger: "low-battery"}, true},
		{shutdownDraft{Trigger: "time-on-battery", Elapsed: 5}, true},
		{shutdownDraft{Trigger: "time-on-battery", Elapsed: 0}, false},
		{shutdownDraft{Trigger: "runtime", Runtime: 5, Elapsed: 5}, false},
		{shutdownDraft{Trigger: "charge", Charge: 101}, false},
		{shutdownDraft{Trigger: "low-battery", Runtime: 5}, false},
		{shutdownDraft{Trigger: "charge", Runtime: 5, Charge: 20}, false},
		{shutdownDraft{Trigger: "command"}, false},
	} {
		tc.policy.Target = "Host"
		data := operationSettings{
			Devices:  map[string]protectedDevice{"Host": {Address: "host.lan", UPS: "rack", Adapter: "ssh"}},
			Shutdown: map[string]shutdownDraft{"rack": tc.policy},
		}
		if err := data.validate(); (err == nil) != tc.valid {
			t.Errorf("validation of %+v returned %v", tc.policy, err)
		}
	}
}

func TestIntegrationTokenScopeAndRotation(t *testing.T) {
	charge := 83
	snapshot := monitor.Snapshot{Source: "nut", Quality: "fresh", Devices: []monitor.Device{{ID: "rack", Charge: &charge}}}
	s, session := installedFixture(t, &snapshot)
	const password = "fixture passphrase only"
	const origin = "https://" + Host
	configureTestPassword(s, password)
	change := func(action, value string) *httptest.ResponseRecorder {
		return operationsRequest(t, s, session, "POST", integrationAdminPath, origin, map[string]string{"action": action, "password": value})
	}
	read := func(method, path, value string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, origin+path, nil)
		r.Header.Set("Authorization", "Bearer "+value)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}
	if w := change("rotate", "wrong password"); w.Code != 401 {
		t.Fatal(w.Code)
	}
	create := func() string {
		t.Helper()
		var status integrationStatus
		w := change("rotate", password)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &status) != nil || !status.Active || len(status.Token) != 43 {
			t.Fatal("could not obtain fixture token", w.Code)
		}
		return status.Token
	}
	first := create()
	if w := operationsRequest(t, s, session, "POST", monitorAccessPath, origin, map[string]any{"requireSignIn": true, "revision": 0}); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if w := read("GET", integrationSnapshotPath, first); w.Code != 200 || !strings.Contains(w.Body.String(), `"id":"rack"`) {
		t.Fatal(w.Code, w.Body)
	}
	if w := read("GET", settingsPath, first); w.Code != 401 {
		t.Fatal("token could access settings", w.Code)
	}
	if w := read("POST", integrationSnapshotPath, first); w.Code != 405 {
		t.Fatal("write method allowed", w.Code)
	}
	if w := read("GET", integrationMetricsPath, "invalid"); w.Code != 401 {
		t.Fatal("metrics accepted an invalid token", w.Code)
	}
	if w := read("GET", integrationMetricsPath, first); w.Code != 200 || !strings.Contains(w.Body.String(), `poweracorn_ups_battery_charge_percent{ups="rack"} 83`) {
		t.Fatal(w.Code, w.Body)
	}
	snapshot.Quality = "stale"
	if w := read("GET", integrationMetricsPath, first); w.Code != 200 || !strings.Contains(w.Body.String(), "poweracorn_nut_fresh 0") || strings.Contains(w.Body.String(), `ups="rack"`) {
		t.Fatal("metrics retained stale values", w.Code, w.Body)
	}
	stored, err := os.ReadFile(filepath.Join(s.settings.dir, integrationFile))
	if err != nil || strings.Contains(string(stored), first) {
		t.Fatal("token was stored as plaintext", err)
	}
	status := operationsRequest(t, s, session, "GET", integrationAdminPath, origin, nil)
	if status.Code != 200 || strings.Contains(status.Body.String(), first) || strings.Contains(status.Body.String(), `"hash"`) {
		t.Fatal("credential exposed by status endpoint", status.Code)
	}
	second := create()
	if w := read("GET", integrationSnapshotPath, first); w.Code != 401 {
		t.Fatal("rotated token remained active", w.Code)
	}
	if w := read("GET", integrationSnapshotPath, second); w.Code != 200 {
		t.Fatal(w.Code)
	}
	var credential integrationCredential
	if err := readState(s.settings.dir, integrationFile, &credential); err != nil {
		t.Fatal(err)
	}
	credential.Expires = time.Now().Add(-time.Minute)
	if err := writeState(s.settings.dir, integrationFile, credential); err != nil {
		t.Fatal(err)
	}
	if w := read("GET", integrationSnapshotPath, second); w.Code != 401 {
		t.Fatal("expired token remained active", w.Code)
	}
}

func TestIncompleteSettingsCannotEraseRecords(t *testing.T) {
	s, session := installedFixture(t, &monitor.Snapshot{})
	const password = "fixture passphrase only"
	configureTestPassword(s, password)
	data := operationSettings{Batteries: map[string]batteryRecord{"rack": {Installed: "2026-10-01"}}}
	if err := data.validate(); err != nil {
		t.Fatal(err)
	}
	if err := writeState(s.settings.dir, settingsFile, data); err != nil {
		t.Fatal(err)
	}
	rev := settingVersion(data).Revision
	for _, path := range []string{settingsPath, restorePath} {
		payload := map[string]any{"revision": rev}
		if path == restorePath {
			payload["password"] = password
			payload["backup"] = map[string]int{"version": 1}
		}
		if w := operationsRequest(t, s, session, "POST", path, "https://"+Host, payload); w.Code != 400 {
			t.Fatalf("missing settings on %s got %d", path, w.Code)
		}
	}
	for _, bad := range []any{nil, map[string]any{}, map[string]any{"batteries": nil, "devices": map[string]any{}, "recovery": map[string]any{}, "shutdown": map[string]any{}, "notifications": []string{}}} {
		for _, path := range []string{restorePath, settingsPath} {
			payload := map[string]any{"revision": rev, "settings": bad}
			if path == restorePath {
				payload = map[string]any{"revision": rev, "password": password, "backup": map[string]any{"version": 1, "settings": bad}}
			}
			if w := operationsRequest(t, s, session, "POST", path, "https://"+Host, payload); w.Code != 400 {
				t.Errorf("incomplete settings on %s got %d", path, w.Code)
			}
			if after, err := s.settings.load(); err != nil || after.Revision != rev {
				t.Fatal("lost saved records", err)
			}
		}
	}
}

func TestGroupDraftRejectsDuplicatesAndWrongSources(t *testing.T) {
	for _, test := range []struct {
		names []string
		valid bool
	}{
		{nil, true}, {[]string{"Storage"}, true}, {[]string{"Host"}, false}, {[]string{"Storage", "Storage"}, false}, {[]string{"Remote"}, false}, {[]string{"Unknown"}, false},
	} {
		data := operationSettings{Devices: map[string]protectedDevice{
			"Host": {Address: "host.lan", UPS: "rack", Adapter: "ssh"}, "Storage": {Address: "storage.lan", UPS: "rack", Adapter: "native-nut"}, "Remote": {Address: "remote.lan", UPS: "elsewhere", Adapter: "ssh"}},
			Shutdown: map[string]shutdownDraft{"rack": {Target: "Host", Runtime: 5, Additional: test.names}}}
		if (data.validate() == nil) != test.valid {
			t.Fatal(test.names)
		}
	}
}

func TestRestoreAcrossInstallations(t *testing.T) {
	const origin = "https://" + Host
	source, user := installedFixture(t, &monitor.Snapshot{})
	dest, admin := installedFixture(t, &monitor.Snapshot{})
	configureTestPassword(source, "old server passphrase")
	configureTestPassword(dest, "replacement passphrase")
	if err := source.names.save("rack", "Old name"); err != nil {
		t.Fatal(err)
	}
	if _, err := source.inventory.save([]inventoryDevice{{ID: "rack", Model: "Old model"}, {ID: "office", Model: "Office"}}); err != nil {
		t.Fatal(err)
	}
	base, err := source.settings.load()
	if err != nil {
		t.Fatal(err)
	}
	base.Settings.Devices["Storage"] = protectedDevice{Address: "storage.lan", UPS: "rack", Adapter: "ssh", Threshold: &protection.Threshold{Trigger: "charge", Limit: 31}}
	base.Settings.Batteries["office"] = batteryRecord{Installed: "2025-01-01"}
	base.Settings.Notifications = []string{"on_battery"}
	if w := operationsRequest(t, source, user, "POST", settingsPath, origin, base); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	b := operationsRequest(t, source, user, "GET", backupPath, origin, nil)
	if b.Code != 200 || strings.Contains(b.Body.String(), "passphrase") {
		t.Fatal("export", b.Code)
	}
	if err := dest.names.save("rack", "Local rack"); err != nil {
		t.Fatal(err)
	}
	if _, err := dest.inventory.save([]inventoryDevice{{ID: "rack", Model: "Local model"}}); err != nil {
		t.Fatal(err)
	}
	current, err := dest.settings.load()
	if err != nil {
		t.Fatal(err)
	}
	resets := 0
	dest.DeviceControl = func(_ context.Context, r protection.Request) (protection.Status, error) {
		if r.Action != "reset" {
			t.Fatalf("unexpected action: %s", r.Action)
		}
		resets++
		return protection.Status{}, nil
	}
	input := map[string]any{"revision": current.Revision, "backup": json.RawMessage(b.Body.Bytes()), "password": "replacement passphrase"}
	if w := operationsRequest(t, dest, admin, "POST", restorePath, origin, input); w.Code != 200 || resets != 1 {
		t.Fatal(w.Code, w.Body, resets)
	}
	reloaded, err := dest.settings.load()
	if err != nil || reloaded.Settings.Devices["Storage"].Threshold == nil || reloaded.Settings.Devices["Storage"].Threshold.Limit != 31 || reloaded.Settings.Batteries["office"].Installed != "2025-01-01" || len(reloaded.Settings.Notifications) != 1 {
		t.Fatal(reloaded, err)
	}
	merged, err := dest.exportSettings(reloaded.Settings)
	if err != nil || merged.Names["rack"] != "Local rack" || len(merged.Inventory) != 2 || (merged.Inventory[0].Model != "Local model" && merged.Inventory[1].Model != "Local model") {
		t.Fatal(merged, err)
	}
	if !dest.password.verify("replacement passphrase") {
		t.Fatal("changed destination credentials")
	}
}
