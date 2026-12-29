package setup

import (
	"context"
	"testing"
	"time"

	"poweracorn/internal/monitor"
)

func TestPowerReturnNativeChecks(t *testing.T) {
	s, req := nativeFixture(t)
	ctx := t.Context()
	if r := s.Handle(ctx, req); !r.Ready {
		t.Fatal(r)
	}
	id := req.Identifier
	before := config(t, s, "upsmon.conf")
	calls := 0
	s.requestFSD = func(context.Context) error { calls++; return nil }
	caps := &Capabilities{Commands: []string{"load.off", "load.on"}}
	s.InspectUPS = func(context.Context, string) (*Capabilities, error) { return caps, nil }
	health := func() *Health { return s.Handle(ctx, Request{Operation: SetupStatus}).Health }
	if health().PowerRecovery {
		t.Fatal("unsafe command combination")
	}
	caps.Commands = []string{"shutdown.return"}
	h := health()
	if !h.PowerRecovery {
		t.Fatalf("%+v", h)
	}
	h.Drivers = append(h.Drivers, h.Drivers[0])
	if s.supportsReturn(ctx, h) {
		t.Fatal("multiple drivers")
	}
	snap := monitor.Snapshot{Sampled: time.Now(), Quality: "fresh", Source: "nut", Devices: []monitor.Device{{ID: id, State: "online", Flags: "OL"}}}
	s.ReadUPS = func(context.Context, []string) (monitor.Snapshot, error) { return snap, nil }
	if s.Handle(ctx, Request{Operation: "power-recovery", Identifier: id}).Ready || s.RequestReturn(ctx, "poweracorn") {
		t.Fatal("unexpected request")
	}
	for _, flags := range []string{"OB", "OL LB", "OL FSD", "OL ALARM", ""} {
		snap.Devices[0].Flags = flags
		if s.RequestReturn(ctx, id) {
			t.Fatal(flags)
		}
	}
	snap.Devices[0].Flags = "OL"
	snap.Sampled = time.Now().Add(-10 * time.Second)
	if s.RequestReturn(ctx, id) {
		t.Fatal("stale")
	}
	snap.Sampled = time.Now()
	if calls != 0 || !s.RequestReturn(ctx, id) || calls != 1 {
		t.Fatal(calls)
	}
	caps.Commands = nil
	if s.RequestReturn(ctx, id) || calls != 1 || config(t, s, "upsmon.conf") != before {
		t.Fatal("lost capability or modified config")
	}
}
