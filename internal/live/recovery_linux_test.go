package live

import (
	"context"
	"slices"
	"testing"
	"time"

	"poweracorn/internal/history"
	"poweracorn/internal/protection"
)

func (f *outage) online(n int) {
	for range n {
		f.step("OL", 70, 900)
	}
}

func (f *outage) recoverySetting(on bool, wait, grace int) {
	f.t.Helper()
	r, err := f.a.control(f.t.Context(), protection.Request{Action: protection.SetRecovery, Recovery: &protection.RecoverySettings{UPS: "rack", Enabled: on, Wait: wait, Grace: grace}})
	if err != nil || r.Recovery == nil || r.Recovery.Enabled != on {
		f.t.Fatal(err, r)
	}
	f.a.jobs.Wait()
}

func TestPowerReturnWaitsAndConsumesOnce(t *testing.T) {
	f := fixture(t, "charge", 35)
	var events []string
	calls := 0
	attach := func() {
		f.a.requestReturn = func(_ context.Context, id string) bool { calls++; return id == "rack" }
		f.a.report = func(_ context.Context, _, _, _, kind, _ string) { events = append(events, kind) }
	}
	attach()
	f.outcome = completed
	f.online(1)
	f.battery(2)
	f.online(152)
	if calls != 0 || f.a.recovery.Enabled {
		t.Fatal("default must be off")
	}
	f.recoverySetting(true, 5, 5)
	f.battery(2)
	f.online(149)
	f.step("gap", 0, 0)
	f.online(149)
	f.restart()
	attach()
	f.online(150)
	if calls != 0 || f.a.recovery.Phase != "scheduled" || !f.a.recovery.Due.Equal(f.now.Add(2*time.Second)) {
		t.Fatal(calls, f.a.recovery)
	}
	f.online(1)
	if calls != 1 || !slices.Contains(events, history.RecoveryScheduled) || !slices.Contains(events, history.RecoveryCancelled) || !slices.Contains(events, history.RecoveryRequested) {
		t.Fatal(calls, events)
	}
	f.restart()
	attach()
	f.online(170)
	if calls != 1 || f.a.recovery.Phase != "failed" {
		t.Fatal("unexpected retry or no timeout", calls, f.a.recovery)
	}
}

func TestPowerReturnRequiresFreshCompletePlan(t *testing.T) {
	for _, name := range []string{"login failed", "uncertain", "cancel", "low", "forced", "missed trigger", "reboot", "expired", "grace", "interrupted", "new failure", "no handoff"} {
		t.Run(name, func(t *testing.T) {
			f := fixture(t, "charge", 35)
			calls := 0
			handoff := func(context.Context, string) bool { calls++; return false }
			f.a.requestReturn = handoff
			f.online(1)
			f.recoverySetting(true, 1, 2)
			f.outcome = completed
			if name == "login failed" {
				f.outcome = failed
			}
			if name == "uncertain" {
				f.outcome = unknown
			}
			f.battery(2)
			f.online(2)
			switch name {
			case "new failure":
				f.outcome = unknown
				f.battery(2)
				f.expect(2, 2)
			case "cancel":
				f.recoverySetting(false, 1, 2)
			case "low":
				f.step("OB LB", 10, 50)
			case "forced":
				f.step("OL FSD", 30, 120)
			case "missed trigger":
				other := f.plan
				other.Name = "Router"
				f.a.devices[other.Name] = &device{record: record{Plan: other}}
			case "reboot":
				old := f.a.recovery
				old.Boot = "other boot"
				if err := f.a.storeReturn(t.Context(), old); err != nil {
					t.Fatal(err)
				}
				f.restart()
				f.a.requestReturn = handoff
			case "expired":
				f.now = f.now.Add(3 * time.Hour)
			case "interrupted":
				f.online(25)
				f.battery(1)
				f.online(29)
			case "grace":
				f.online(57)
			}
			if calls != 0 {
				t.Fatal("early request")
			}
			f.online(180)
			want := 0
			if name == "grace" || name == "no handoff" || name == "interrupted" {
				want = 1
			}
			if calls != want || (want == 1 && f.a.recovery.Phase != "failed") {
				t.Fatal(calls, f.a.recovery)
			}
		})
	}
}

func TestPowerReturnRequiresAutomaticAcceptanceBeforeNativeShutdown(t *testing.T) {
	for _, kind := range []string{"manual", "low battery", "late reply"} {
		t.Run(kind, func(t *testing.T) {
			f := fixture(t, "charge", 35)
			calls := 0
			f.a.requestReturn = func(context.Context, string) bool { calls++; return true }
			f.online(1)
			f.recoverySetting(true, 1, 1)
			f.outcome = completed
			want := 0
			switch kind {
			case "manual":
				if got := f.a.testShutdown(t.Context(), f.plan); got.Test.Kind != history.ShutdownOK {
					t.Fatal(got.Test)
				}
			case "low battery":
				f.step("OB LB", 20, 180)
				f.step("OB LB", 20, 180)
			case "late reply":
				want = 1
				f.a.send = func(ctx context.Context, _ record, claim func() bool) string {
					if !claim() {
						return ""
					}
					f.now = f.now.Add(2 * time.Second)
					f.v.State, f.v.Flags = "online", "OL"
					if err := f.m.Poll(ctx); err != nil {
						t.Error(err)
					}
					f.a.observe(ctx)
					return completed
				}
				f.battery(2)
			}
			f.online(35)
			if calls != want {
				t.Fatal(calls, f.a.recovery)
			}
		})
	}
}
