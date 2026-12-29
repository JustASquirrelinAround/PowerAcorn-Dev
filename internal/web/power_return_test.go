package web

import (
	"context"
	"testing"

	"poweracorn/internal/monitor"
	"poweracorn/internal/protection"
	"poweracorn/internal/setup"
)

func TestPowerReturnAdminOnly(t *testing.T) {
	s, cookie := installedFixture(t, &monitor.Snapshot{})
	configureTestPassword(s, sessionFixturePassword)
	id := "pine-meadow-62451251"
	supported := false
	s.setupUPS = func(_ context.Context, q setup.Request) (setup.Result, error) {
		if q.Operation != setup.SetupStatus {
			t.Fatal(q)
		}
		return setup.Result{Ready: true, Health: &setup.Health{Supply: id, PowerRecovery: supported}}, nil
	}
	calls := 0
	s.DeviceControl = func(_ context.Context, q protection.Request) (protection.Status, error) {
		if q.Action != protection.SetRecovery || !q.Valid() {
			t.Fatal(q)
		}
		calls++
		return protection.Status{Recovery: &protection.RecoveryState{RecoverySettings: *q.Recovery}}, nil
	}
	body := map[string]any{"ups": id, "enabled": true, "waitMinutes": 5, "graceMinutes": 3, "password": sessionFixturePassword}
	if operationsRequest(t, s, nil, "POST", returnPath, sessionTestOrigin, body).Code != 401 {
		t.Fatal("guest")
	}
	check := func(want int) {
		t.Helper()
		w := operationsRequest(t, s, cookie, "POST", returnPath, sessionTestOrigin, body)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	check(400)
	body["confirmed"] = true
	body["waitMinutes"] = 0
	check(400)
	body["waitMinutes"] = 61
	check(400)
	body["waitMinutes"] = 5
	body["command"] = "load.off"
	check(400)
	delete(body, "command")
	check(409)
	supported = true
	body["password"] = "wrong"
	if w := operationsRequest(t, s, cookie, "POST", returnPath, sessionTestOrigin, body); w.Code < 400 || calls != 0 {
		t.Fatal(w.Code, calls)
	}
	body["password"] = sessionFixturePassword
	check(200)
	supported = false
	body["enabled"] = false
	delete(body, "password")
	delete(body, "confirmed")
	check(200)
	if calls != 2 {
		t.Fatal(calls)
	}
}
