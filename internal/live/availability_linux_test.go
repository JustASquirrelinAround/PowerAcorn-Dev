package live

import (
	"context"
	"slices"
	"testing"
	"time"

	"poweracorn/internal/history"
	"poweracorn/internal/protection"
)

func TestReachabilityRecovery(t *testing.T) {
	f := fixture(t, "charge", 35)
	path := t.TempDir()
	o := readObservations(path)
	var events []string
	var calls int
	online := true
	probe := func(_ context.Context, dest string) bool {
		if dest != f.plan.Account.Endpoint {
			t.Error("unexpected destination")
		}
		calls++
		return online
	}
	record := func(_ context.Context, ups, name, command, kind, detail string) {
		if command == "" {
			events = append(events, kind)
		}
	}
	f.a.report = record
	tick := func(n int, flags string) {
		for range n {
			f.step(flags, 30, 120)
			f.a.checkLinks(t.Context(), &o, probe, time.Minute)
		}
	}
	expect := func(state string) {
		t.Helper()
		status, err := f.a.control(t.Context(), protection.Request{Action: protection.Devices})
		if err != nil || status.Devices["NAS"].Availability.State != state {
			t.Fatalf("wanted %s: %+v, %v", state, status, err)
		}
	}
	tick(15, "OL")
	if calls != 1 {
		t.Fatal(calls)
	}
	expect("online")
	online = false
	tick(2, "OB")
	f.expect(1, 1)
	expect("sent")
	tick(8, "OB")
	if len(events) != 0 {
		t.Fatal(events)
	}
	tick(5, "OB")
	expect("offline-after-shutdown")
	if err := o.save(path); err != nil {
		t.Fatal(err)
	}
	f.restart()
	f.a.report = record
	o = readObservations(path)
	expect("unknown")
	tick(32, "OL")
	tick(5, "OL")
	online = true
	tick(10, "OL")
	expect("back")
	if !slices.Equal(events, []string{history.DeviceDown, history.StillDown, history.DeviceBack, history.AllBack}) {
		t.Fatal(events)
	}
	tick(2, "OB")
	f.expect(2, 2)
	if err := f.a.off(t.Context(), []string{"NAS"}); err != nil {
		t.Fatal(err)
	}
	before := calls
	tick(20, "OL")
	if calls != before || len(o.Groups) != 0 || len(o.Links) != 0 {
		t.Fatal("off plan retained")
	}
}

func TestRecoveryNeedsFreshRepliesFromEachDevice(t *testing.T) {
	now := time.Unix(1800000000, 0)
	r := &recovery{Restored: now.Add(-time.Minute)}
	o := observations{Links: map[string]*link{"a": {}, "b": {}}, Groups: map[string]*recovery{"ups": r}}
	members := []target{{name: "NAS", endpoint: "a"}, {name: "Router", endpoint: "b"}}
	a, b := o.Links["a"], o.Links["b"]
	a.sample(now, true)
	b.sample(now.Add(-2*time.Minute), true)
	if kind, _ := o.summary("ups", members, now, time.Minute); kind != "" {
		t.Fatal(kind)
	}
	for range 2 {
		b.sample(now, false)
	}
	if b.status(now).State != "unknown" {
		t.Fatal("must wait three misses")
	}
	b.sample(now, false)
	if kind, _ := o.summary("ups", members, now, 2*time.Minute); kind != "" {
		t.Fatal(kind)
	}
	if kind, detail := o.summary("ups", members, now, time.Minute); kind != history.StillDown || detail != "1 of 2 unreachable · Router" {
		t.Fatal(kind, detail)
	}
	if kind, _ := o.summary("ups", members, now, time.Minute); kind != "" {
		t.Fatal("duplicate warning")
	}
	b.sample(now, true)
	if kind, _ := o.summary("ups", members, now, time.Minute); kind != history.AllBack {
		t.Fatal(kind)
	}
	if a.status(now.Add(time.Minute)).State != "unknown" {
		t.Fatal("old reply still online")
	}
	r.power(now, "on battery")
	if kind, _ := o.summary("ups", members, now, time.Minute); kind != "" {
		t.Fatal(kind)
	}
}

func TestNoChecksOutsidePrivatePlans(t *testing.T) {
	for _, ep := range []string{"nas.lan:22", "127.0.0.1:22", "[::1]:22", "192.0.2.1:22", "192.168.1.3:0", "[fd00::1%eth0]:22"} {
		if reachable(t.Context(), ep) {
			t.Fatal(ep)
		}
	}
}
