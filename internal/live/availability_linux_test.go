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
	probe := func(_ context.Context, dest string, _ bool) probeResult {
		if dest != f.plan.Account.Endpoint {
			t.Error("unexpected destination")
		}
		calls++
		return probeResult{ok: online}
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
		if !reachable(t.Context(), ep, true).deferred {
			t.Fatal(ep)
		}
	}
}

func TestPortFallbackBacksOffWithoutInventingSamples(t *testing.T) {
	f := fixture(t, "charge", 10)
	o := readObservations(t.TempDir())
	var ports, pings int
	alive := true
	probe := func(_ context.Context, _ string, allowed bool) probeResult {
		pings++
		if !allowed {
			return probeResult{deferred: true}
		}
		ports++
		return probeResult{ok: alive, tcp: true}
	}
	tick := func(flags string) {
		f.step(flags, 70, 400)
		f.a.checkLinks(t.Context(), &o, probe, 120*time.Minute)
	}
	var events []string
	f.a.report = func(_ context.Context, _, _, _, kind, _ string) { events = append(events, kind) }
	tick("OL")
	l := o.Links[f.plan.Account.Endpoint]
	first := l.LastSeen
	for range 15 {
		tick("OL")
	}
	if pings != 2 || ports != 1 || l.misses != 0 || l.checked != first || l.LastSeen != first {
		t.Fatal("deferred check refreshed data", ports, pings, l)
	}
	for range 1785 {
		tick("OL")
	}
	if pings != 121 || ports != 8 || l.backoff != maxBackoff {
		t.Fatal("steady power cadence", pings, ports, l.backoff)
	}
	last := l.LastSeen
	alive = false
	for range 40 {
		tick("OB")
	}
	if ports != 8 || pings <= 121 || l.misses != 0 || l.LastSeen != last {
		t.Fatal("expected ping only before shutdown", pings, ports, l)
	}
	f.expect(0, 0)
	for range 31 {
		tick("OL")
	}
	if ports != 11 || l.DownSince.IsZero() || o.Groups["rack"].Restored.IsZero() {
		t.Fatal("restoration did not accelerate checks", ports, l)
	}
	f.now = f.now.Add(120 * time.Minute)
	tick("OL")
	if !slices.Equal(events, []string{history.DeviceDown, history.StillDown}) || !l.checked.Equal(f.now) {
		t.Fatal("late warning", events)
	}
	alive = true
	f.now = f.now.Add(maxBackoff)
	tick("OL")
	if !slices.Equal(events, []string{history.DeviceDown, history.StillDown, history.DeviceBack, history.AllBack}) {
		t.Fatal(events)
	}
}

func TestAvailabilityDefersToAutomaticShutdown(t *testing.T) {
	f := fixture(t, "charge", 35)
	o := readObservations(t.TempDir())
	f.step("OB", 30, 120)
	called := false
	f.a.checkLinks(t.Context(), &o, func(ctx context.Context, _ string, _ bool) probeResult {
		called = true
		f.step("OB", 30, 120)
		if ctx.Err() == nil {
			t.Error("in-flight probe was not canceled")
		}
		return probeResult{ok: true}
	}, time.Minute)
	f.expect(1, 1)
	if !called || !o.Links[f.plan.Account.Endpoint].checked.IsZero() {
		t.Fatal("used a canceled result")
	}
	d := f.a.devices["NAS"]
	d.sending = true
	blocked := func(context.Context, string, bool) probeResult {
		t.Error("probe during shutdown")
		return probeResult{}
	}
	f.a.checkLinks(t.Context(), &o, blocked, time.Minute)
	d.sending, d.Attempted, d.Failures = false, false, 1
	d.RetryAt = f.now.Add(retryDelay)
	f.a.checkLinks(t.Context(), &o, blocked, time.Minute)
}

func TestLastSeenBetweenPortChecks(t *testing.T) {
	f := fixture(t, "charge", 10)
	o := readObservations(t.TempDir())
	check := func(_ context.Context, _ string, allowed bool) probeResult {
		if !allowed {
			return probeResult{deferred: true}
		}
		return probeResult{tcp: true, ok: true}
	}
	tick := func(n int) {
		for range n {
			f.step("OL", 80, 400)
			f.a.checkLinks(t.Context(), &o, check, time.Minute)
		}
	}
	status := func(want string) protection.Availability {
		t.Helper()
		res, err := f.a.control(t.Context(), protection.Request{Action: protection.Devices})
		v := res.Devices["NAS"].Availability
		if err != nil || v.State != want {
			t.Fatalf("want %s, got %+v (%v)", want, v, err)
		}
		return v
	}
	tick(1)
	first := status("online")
	tick(22)
	status("online")
	tick(1)
	if v := status("last-seen"); v.SeenSeconds != 46 || v.Checked != first.Checked || v.LastSeen != first.LastSeen {
		t.Fatal("deferred check changed last reply", v)
	}
	tick(7)
	status("online")
	// After 1+2+4+8 minutes the port interval reaches 15 minutes.
	tick(14 * 30)
	tick(14 * 30)
	if v := status("last-seen"); v.SeenSeconds != 840 {
		t.Fatal(v)
	}
	tick(30)
	status("online")
	f.now = f.now.Add(-time.Minute)
	status("unknown")
	f.now = f.now.Add(3 * time.Minute)
	status("unknown")
}

func TestBatteryFallbackRequiresThisDevicesDispatch(t *testing.T) {
	f := fixture(t, "charge", 35)
	o := readObservations(t.TempDir())
	f.a.report = func(context.Context, string, string, string, string, string) {}
	// A recent manual test or previous outage is not the current dispatch.
	f.a.devices["NAS"].sentAt = f.now
	var ports int
	tick := func(flags string, charge int) {
		f.step(flags, charge, 400)
		f.a.checkLinks(t.Context(), &o, func(_ context.Context, _ string, allowed bool) probeResult {
			if !allowed {
				return probeResult{deferred: true}
			}
			ports++
			return probeResult{tcp: true, ok: true}
		}, time.Minute)
	}
	for range 6 {
		tick("OB", 70)
	}
	tick("gap", 70)
	if ports != 0 {
		t.Fatal("port checked before dispatch")
	}
	for range 8 {
		tick("OB", 30)
	}
	f.expect(1, 1)
	if ports != 1 {
		t.Fatal("expected fallback after dispatch", ports)
	}
	tick("OL", 80)
	if ports != 2 {
		t.Fatal("missing utility check", ports)
	}
	for range 20 {
		tick("OB", 70)
	}
	if ports != 2 {
		t.Fatal("old dispatch enabled port checks in new outage", ports)
	}
	f.expect(1, 1)
}

func TestPortChecksArePerDeviceOnSharedUPS(t *testing.T) {
	f := fixture(t, "charge", 35)
	router := f.plan
	router.Name, router.Account.Endpoint, router.Threshold.Limit = "Router", "[fd12::3]:22", 10
	if err := f.a.save(t.Context(), record{Plan: router}); err != nil {
		t.Fatal(err)
	}
	f.restart()
	f.battery(2)
	f.expect(1, 1)
	o := readObservations(t.TempDir())
	f.a.checkLinks(t.Context(), &o, func(_ context.Context, endpoint string, allowed bool) probeResult {
		if allowed != (endpoint == f.plan.Account.Endpoint) {
			t.Errorf("unexpected port decision for %s: %v", endpoint, allowed)
		}
		return probeResult{ok: true}
	}, time.Minute)
	for _, ep := range []string{router.Account.Endpoint, f.plan.Account.Endpoint} {
		if !o.Links[ep].LastSeen.Equal(f.now) {
			t.Errorf("missing ping for %s", ep)
		}
	}
}
