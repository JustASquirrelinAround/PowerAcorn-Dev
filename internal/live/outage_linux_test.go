package live

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"poweracorn/internal/history"
	"poweracorn/internal/monitor"
	"poweracorn/internal/protection"
	"poweracorn/internal/sshcheck"
)

// Use the actual poll continuity logic and persistence with an injected
// clock, NUT reader and a recorder in place of the SSH transport.
type outage struct {
	t             *testing.T
	db            *sql.DB
	now           time.Time
	m             *monitor.Monitor
	a             *manager
	v             monitor.Device
	other         []monitor.Device
	failRead      bool
	logins, sends int
	outcome       string
	plan          protection.DevicePlan
}

func (f *outage) Read(context.Context) ([]monitor.Device, error) {
	if f.failRead {
		return nil, errors.New("no connection")
	}
	return append([]monitor.Device{f.v}, f.other...), nil
}

func fixture(t *testing.T, trigger string, limit int) *outage {
	t.Helper()
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "devices.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	f := &outage{t: t, db: db, now: time.Unix(1800000000, 0), outcome: unknown}
	f.plan = protection.DevicePlan{Name: "NAS", UPS: "rack", Command: "/sbin/poweroff", Threshold: protection.Threshold{Trigger: trigger, Limit: limit}, Account: sshcheck.Account{User: "ups", Target: sshcheck.Target{Endpoint: "[fd12::2]:22", Fingerprint: "SHA256:" + strings.Repeat("A", 43)}}}
	f.restart()
	if err := f.a.save(t.Context(), record{Plan: f.plan}); err != nil {
		t.Fatal(err)
	}
	f.restart()
	return f
}

func (f *outage) restart() {
	clock := func() time.Time { return f.now }
	f.m = monitor.NewLocalNUT(f, clock)
	f.a = &manager{db: f.db, snapshot: f.m.Snapshot, now: clock, send: func(_ context.Context, r record, claim func() bool) string {
		f.logins++
		if f.outcome == failed || f.outcome == mismatch {
			return f.outcome
		}
		if claim() {
			f.sends++
			return f.outcome
		}
		return ""
	}}
	if err := f.a.load(f.t.Context()); err != nil {
		f.t.Fatal(err)
	}
	f.a.observe(f.t.Context())
}

func (f *outage) step(flags string, charge, runtime int) {
	f.t.Helper()
	f.now = f.now.Add(2 * time.Second)
	f.v = monitor.Device{ID: "rack", Flags: flags, State: "on battery", Charge: &charge, Runtime: &runtime}
	if flags == "OL" {
		f.v.State = "online"
	}
	f.failRead = flags == "gap"
	if err := f.m.Poll(f.t.Context()); (err != nil) != f.failRead {
		f.t.Fatal(err)
	}
	f.a.observe(f.t.Context())
	f.a.jobs.Wait()
}

func (f *outage) battery(count int) {
	for range count {
		f.step("OB DISCHRG", 30, 120)
	}
}
func (f *outage) expect(logins, sends int) {
	f.t.Helper()
	if f.logins != logins || f.sends != sends {
		f.t.Fatalf("got %d connections, %d submissions, want %d and %d", f.logins, f.sends, logins, sends)
	}
}

func TestOutageThresholds(t *testing.T) {
	for _, tc := range []struct {
		kind            string
		limit           int
		flags           string
		charge, runtime int
	}{
		{"charge", 35, "OB", 35, 600}, {"runtime", 4, "OB", 90, 240}, {"low-battery", 0, "OB LB", 90, 600},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			f := fixture(t, tc.kind, tc.limit)
			f.step("OL", 1, 1)
			f.step("OB", 90, 600)
			f.step("OB", 90, 600)
			f.expect(0, 0)
			f.step(tc.flags, tc.charge, tc.runtime)
			f.expect(1, 1)
			f.restart()
			for range 4 {
				f.step(tc.flags, tc.charge, tc.runtime)
			}
			f.expect(1, 1)
			f.step("OL", 1, 1)
			f.step(tc.flags, tc.charge, tc.runtime)
			f.expect(1, 1)
			f.step(tc.flags, tc.charge, tc.runtime)
			f.expect(2, 2)
		})
	}
}

func TestObservedMinutesAcrossRestartAndReadingGap(t *testing.T) {
	for _, gap := range []bool{true, false} {
		f := fixture(t, "time-on-battery", 1)
		f.battery(30) // 58 seconds
		if gap {
			f.step("gap", 0, 0)
		}
		f.now = f.now.Add(2 * time.Hour)
		f.restart()
		f.battery(1)
		f.expect(0, 0)
		f.battery(29)
		f.expect(0, 0)
		f.battery(1)
		f.expect(1, 1)
		f.battery(20)
		f.expect(1, 1)
	}
}

func TestRetryLimitsAndPowerReturn(t *testing.T) {
	f := fixture(t, "charge", 35)
	f.outcome = failed
	f.battery(2)
	f.expect(1, 0)
	f.restart()
	f.battery(12)
	f.expect(1, 0)
	f.battery(1)
	f.expect(2, 0)
	f.step("gap", 0, 0)
	for range 14 {
		f.step("OB", 42, 180)
	}
	f.expect(2, 0)
	f.outcome = unknown
	f.battery(30)
	f.expect(3, 1)
	f.step("OL", 100, 800)
	f.outcome = failed
	f.battery(80)
	f.expect(6, 1)
	f.restart()
	f.battery(40)
	f.expect(6, 1)
	f.step("OL", 100, 800)
	f.battery(2)
	f.step("OL", 100, 800)
	for range 20 {
		f.step("OL", 20, 10)
	}
	f.expect(7, 1)
	f.outcome = mismatch
	f.battery(40)
	f.expect(8, 1)
}

func TestUpdatePreservesSwitchAndAttemptAcrossRenames(t *testing.T) {
	f := fixture(t, "charge", 35)
	f.battery(2)
	f.expect(1, 1)
	changed := f.plan
	changed.Name = "Storage"
	changed.Threshold.Limit = 50
	update := protection.Request{Action: protection.Update, Device: &changed, Names: []string{"NAS"}}
	s, err := f.a.control(t.Context(), update)
	if err != nil || !s.Devices["Storage"].Enabled || s.Devices["NAS"].Enabled {
		t.Fatal(s, err)
	}
	f.restart()
	status, err := f.a.control(t.Context(), protection.Request{Action: protection.Devices})
	if got := status.Devices["Storage"]; err != nil || !got.Enabled || got.UPS != changed.UPS || got.Threshold != changed.Threshold {
		t.Fatal("monitor did not get the current plan after restart", status, err)
	}
	f.battery(4)
	f.expect(1, 1)
	update.Names = []string{"Storage"}
	changed.Account.User = "root"
	if s, err = f.a.control(t.Context(), update); err != nil || !s.Conflict {
		t.Fatal("retargeted a login", s, err)
	}
	f.step("OL", 95, 800)
	f.step("OB", 45, 400)
	f.step("OB", 45, 400)
	f.expect(2, 2)
	if _, err = f.a.control(t.Context(), protection.Request{Action: "reset"}); err != nil {
		t.Fatal(err)
	}
	if s, err = f.a.control(t.Context(), update); err != nil || len(s.Devices) != 0 {
		t.Fatal("edit resurrected a disabled device")
	}
}

func TestSlowLoginRechecksContinuousPower(t *testing.T) {
	for _, change := range []string{"gap", "OL", "OB"} {
		t.Run(change, func(t *testing.T) {
			f := fixture(t, "charge", 35)
			started, release := make(chan struct{}), make(chan struct{})
			f.a.send = func(_ context.Context, _ record, claim func() bool) string {
				close(started)
				<-release
				if claim() {
					f.sends++
					return unknown
				}
				return ""
			}
			f.battery(1)
			f.now = f.now.Add(2 * time.Second)
			if err := f.m.Poll(t.Context()); err != nil {
				t.Fatal(err)
			}
			f.a.observe(t.Context())
			select {
			case <-started:
			case <-time.After(2 * time.Second):
				t.Fatal("login not started")
			}
			for _, flags := range []string{change, "OB", "OB"} {
				f.now = f.now.Add(2 * time.Second)
				f.failRead = flags == "gap"
				f.v.Flags = flags
				f.v.State = "on battery"
				if flags == "OL" {
					f.v.State = "online"
				}
				_ = f.m.Poll(t.Context())
			}
			close(release)
			f.a.jobs.Wait()
			if (f.sends == 1) != (change == "OB") {
				t.Fatal("unexpected delivery after login", f.sends)
			}
		})
	}
}

type credentials struct{ reply sshcheck.Result }

func (v *credentials) Handle(context.Context, sshcheck.KeyRequest) sshcheck.KeyReply {
	return sshcheck.KeyReply{Result: v.reply}
}
func (v *credentials) WithDispatchPassword(sshcheck.Account, [32]byte, func([]byte)) bool {
	return v.reply == sshcheck.PasswordReady
}

func TestActiveCredentialChanges(t *testing.T) {
	f := fixture(t, "charge", 35)
	ctx := t.Context()
	v := &credentials{reply: sshcheck.PasswordReady}
	f.a.vault = v
	status := func(name string) bool {
		r, err := f.a.control(ctx, protection.Request{Action: protection.Devices})
		if err != nil {
			t.Fatal(err)
		}
		return r.Devices[name].Enabled
	}
	q := sshcheck.KeyRequest{Account: f.plan.Account, Purpose: sshcheck.PasswordPurpose, Action: sshcheck.KeyCreate}
	if f.a.keys(ctx, q).Result != sshcheck.PasswordReady || !status("NAS") {
		t.Fatal("password replacement disabled shutdown")
	}
	v.reply = sshcheck.KeyChanged
	q.Action = sshcheck.KeyRemove
	if f.a.keys(ctx, q).Result != sshcheck.KeyChanged || !status("NAS") {
		t.Fatal("stale removal disabled shutdown")
	}
	v.reply = sshcheck.PasswordReady
	changed := f.plan
	changed.Account.User = "backup"
	changed.Account.Endpoint = "192.168.1.4:22"
	update := protection.Request{Action: protection.Update, Names: []string{"NAS"}, Device: &changed}
	if r, err := f.a.control(ctx, update); err != nil || r.Conflict || !status("NAS") {
		t.Fatal("failed verified move", err)
	}
	v.reply = sshcheck.KeyRemoved
	if f.a.keys(ctx, q).Result != sshcheck.KeyRemoved || !status("NAS") {
		t.Fatal("retiring old account disabled new account")
	}
	q.Account = changed.Account
	if f.a.keys(ctx, q).Result != sshcheck.KeyRemoved || status("NAS") {
		t.Fatal("removed active credential without disabling")
	}
	enable := protection.Request{Action: protection.TurnOn, Device: &changed}
	if _, err := f.a.control(ctx, enable); err == nil {
		t.Fatal("enabled with missing credential")
	}
	v.reply = sshcheck.PasswordReady
	if _, err := f.a.control(ctx, enable); err != nil || !status("NAS") {
		t.Fatal(err)
	}
	changed.Name = "Duplicate"
	if r, err := f.a.control(ctx, enable); err != nil || !r.Conflict {
		t.Fatal("duplicate endpoint accepted")
	}
}

func TestShortTimerGapPausesAtMinuteNine(t *testing.T) {
	f := fixture(t, "time-on-battery", 10)
	f.battery(271) // nine observed minutes
	f.step("gap", 0, 0)
	f.battery(1)
	if got := f.a.devices["NAS"].Elapsed; got != 540 {
		t.Fatalf("got %d seconds after recovery", got)
	}
	f.battery(29)
	f.expect(0, 0)
	f.battery(1)
	f.expect(1, 1)
}

func TestBatteryTimerGraceBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name             string
		gap              int
		restart, utility bool
		elapsed          int
	}{
		{"one missed poll", 1, false, false, 58},
		{"eight seconds", 3, false, false, 58},
		{"short gap with restart", 2, true, false, 58},
		{"long gap", 4, false, false, 0},
		{"long gap with restart", 4, true, false, 0},
		{"utility always clears", 1, false, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fixture(t, "time-on-battery", 1)
			f.battery(30)
			for i := 0; i < tc.gap; i++ {
				f.step("gap", 0, 0)
				if i == 0 && tc.restart {
					f.restart()
				}
			}
			if tc.utility {
				f.step("OL", 100, 600)
			}
			f.battery(1)
			f.expect(0, 0)
			d := f.a.devices["NAS"]
			if d.Elapsed != tc.elapsed || !d.GapSince.IsZero() {
				t.Fatalf("elapsed=%d gap=%v", d.Elapsed, d.GapSince)
			}
			f.battery(1)
			if tc.elapsed == 58 {
				f.expect(1, 1)
			} else {
				f.expect(0, 0)
			}
		})
	}
}

func TestStaleSampleCannotAdvanceTimer(t *testing.T) {
	for _, gap := range []time.Duration{6 * time.Second, 10 * time.Second} {
		f := fixture(t, "time-on-battery", 1)
		f.battery(30)
		f.now = f.now.Add(gap)
		f.a.observe(t.Context())
		f.a.jobs.Wait()
		f.expect(0, 0)
		f.battery(1)
		f.expect(0, 0)
		f.battery(1)
		if gap == 6*time.Second {
			f.expect(1, 1)
		} else {
			f.expect(0, 0)
		}
	}
}

func TestMissedObservationDistinguishesUtility(t *testing.T) {
	for _, utility := range []bool{true, false} {
		f := fixture(t, "time-on-battery", 1)
		f.battery(30)
		f.now = f.now.Add(2 * time.Second)
		if utility {
			f.v.State, f.v.Flags = "online", "OL"
		}
		// The monitor saw the poll, but the automation observer skipped it.
		if err := f.m.Poll(t.Context()); err != nil {
			t.Fatal(err)
		}
		f.battery(1)
		f.expect(0, 0)
		f.battery(1)
		if utility {
			f.expect(0, 0)
		} else {
			f.expect(1, 1)
		}
	}
}

func TestFinalReadingLostBeforeSubmission(t *testing.T) {
	f := fixture(t, "charge", 35)
	send := f.a.send
	f.a.send = func(ctx context.Context, r record, claim func() bool) string {
		old := f.a.snapshot
		defer func() { f.a.snapshot = old }()
		reads := 0
		f.a.snapshot = func() monitor.Snapshot {
			reads++
			s := old()
			if reads == 2 {
				s.Quality = "lost"
			}
			return s
		}
		return send(ctx, r, claim)
	}
	f.battery(2)
	f.expect(1, 0)
	if d := f.a.devices["NAS"]; d.Attempted || d.Result == unknown {
		t.Fatal("unsent request recorded as submitted")
	}
	f.restart()
	f.battery(1)
	f.expect(1, 0)
	f.battery(5)
	f.expect(2, 1)
}

func TestRestartTimerContinuity(t *testing.T) {
	for _, pause := range []time.Duration{0, 6 * time.Second, 7 * time.Second, 2 * time.Hour, -time.Minute} {
		f := fixture(t, "time-on-battery", 1)
		f.battery(30)
		f.now = f.now.Add(pause)
		f.restart()
		f.battery(2)
		if pause >= 0 && pause <= 6*time.Second {
			f.expect(1, 1)
		} else {
			f.expect(0, 0)
		}
	}
}

func TestReportOnlyFinalOutcome(t *testing.T) {
	for _, result := range []string{failed, completed, unknown, mismatch} {
		f := fixture(t, "charge", 35)
		f.outcome = result
		var reports []string
		f.a.reportTimed = func(_ context.Context, ups, target, command, kind, outcome string, timing history.ShutdownTiming) {
			if timing.Observed.IsZero() || timing.Dispatch.IsZero() != (result == failed || result == mismatch) {
				t.Error("incorrect timing for", result, timing)
			}
			if target != "NAS" || ups != "rack" || command != f.plan.Command || result != outcome {
				t.Error(target, ups, command, outcome)
			}
			reports = append(reports, kind)
		}
		f.battery(55)
		if len(reports) != 1 {
			t.Fatal(result, reports)
		}
	}
}

func TestIndependentUPSOutages(t *testing.T) {
	f := fixture(t, "charge", 35)
	office := f.plan
	office.Name, office.UPS, office.Account.Endpoint = "Desktop", "office", "[fd12::3]:22"
	if err := f.a.save(t.Context(), record{Plan: office}); err != nil {
		t.Fatal(err)
	}
	f.restart()
	var submitted []string
	f.a.send = func(_ context.Context, r record, claim func() bool) string {
		if claim() {
			submitted = append(submitted, r.Plan.Name)
		}
		return unknown
	}
	phase := func(rack, desk, want string) {
		t.Helper()
		charge := 30
		d := monitor.Device{ID: "office", Flags: desk, Charge: &charge, State: "online"}
		if desk == "OB" {
			d.State = "on battery"
		}
		f.other = []monitor.Device{d}
		if desk == "missing" {
			f.other = nil
		}
		for range 3 {
			f.step(rack, 30, 120)
		}
		if got := strings.Join(submitted, ","); got != want {
			t.Fatalf("rack=%s office=%s: got %q, want %q", rack, desk, got, want)
		}
	}
	phase("OL", "OL", "")
	phase("OB", "OL", "NAS")
	phase("OB", "OB", "NAS,Desktop")
	phase("OL", "OB", "NAS,Desktop")
	phase("OB", "missing", "NAS,Desktop,NAS")
	phase("OB", "OB", "NAS,Desktop,NAS")
	phase("OB", "OL", "NAS,Desktop,NAS")
	phase("OB", "OB", "NAS,Desktop,NAS,Desktop")
}

// Synthetic inputs bracket the reported 8/7 minute thresholds. The
// five-minute field export did not measure the intervening polls.
func TestRapidDischargeAndNetworkPriority(t *testing.T) {
	for _, test := range []struct {
		name                 string
		drop, cancel, forced bool
	}{
		{name: "separate polls"}, {name: "both crossed together", drop: true},
		{name: "power restored", drop: true, cancel: true}, {name: "forced shutdown", drop: true, forced: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := fixture(t, "runtime", 8)
			gateway := f.plan
			gateway.Name = "Gateway"
			gateway.Threshold.Limit = 7
			gateway.Account.Endpoint = "192.168.1.10:22"
			if err := f.a.save(t.Context(), record{Plan: gateway}); err != nil {
				t.Fatal(err)
			}
			f.restart()
			gateway.Router = true
			if _, err := f.a.control(t.Context(), protection.Request{Action: protection.SyncRouter, Device: &gateway}); err != nil {
				t.Fatal(err)
			}
			f.restart()
			var order []string
			var mu sync.Mutex
			f.a.send = func(_ context.Context, r record, claim func() bool) string {
				if !claim() {
					return ""
				}
				mu.Lock()
				defer mu.Unlock()
				order = append(order, r.Plan.Name)
				return completed
			}
			f.step("OL", 100, 2682)
			f.step("OB", 100, 2680)
			f.step("OB", 72, 1477)
			if test.drop {
				f.step("OB", 38, 390)
			} else {
				f.step("OB", 40, 480)
			}
			if strings.Join(order, ",") != "NAS" {
				t.Fatal(order)
			}
			if test.forced {
				f.step("OB LB FSD", 35, 360)
				f.step("OB LB FSD", 34, 330)
				if len(order) != 1 {
					t.Fatal(order)
				}
				return
			}
			if test.cancel {
				f.step("OL", 38, 400)
				if len(order) != 1 {
					t.Fatal(order)
				}
				return
			}
			f.step("OB", 37, 380)
			f.step("OB LB", 35, 360)
			f.step("OB LB FSD", 35, 360)
			if strings.Join(order, ",") != "NAS,Gateway" {
				t.Fatal(order)
			}
		})
	}
}

func TestSecondConditionAndTiming(t *testing.T) {
	f := fixture(t, "runtime", 15)
	f.plan.Threshold.SecondaryTrigger = "charge"
	f.plan.Threshold.SecondaryLimit = 60
	if err := f.a.save(t.Context(), record{Plan: f.plan}); err != nil {
		t.Fatal(err)
	}
	f.restart()
	var timing history.ShutdownTiming
	f.a.reportTimed = func(_ context.Context, _, _, _, _, _ string, v history.ShutdownTiming) { timing = v }
	f.step("OL", 100, 2680)
	f.step("OB", 72, 1477)
	f.step("OB", 60, 1200)
	f.expect(1, 1)
	if timing.Trigger != "charge" || timing.Limit != 60 || *timing.Charge != 60 || *timing.Runtime != 1200 || !timing.Dispatch.Equal(f.now) || !timing.Observed.Equal(f.now) {
		t.Fatalf("%+v", timing)
	}
	f.restart()
	f.step("OB", 58, 800)
	f.step("OB", 51, 760)
	f.expect(1, 1)
	f.step("OL", 60, 800)
	f.step("OB", 80, 870)
	f.step("OB", 75, 830)
	f.expect(2, 2)
}

func TestRetryKeepsFirstQualifyingReading(t *testing.T) {
	f := fixture(t, "runtime", 15)
	f.plan.Threshold.SecondaryTrigger = "charge"
	f.plan.Threshold.SecondaryLimit = 60
	if err := f.a.save(t.Context(), record{Plan: f.plan}); err != nil {
		t.Fatal(err)
	}
	f.restart()
	var timing history.ShutdownTiming
	f.a.reportTimed = func(_ context.Context, _, _, _, _, _ string, v history.ShutdownTiming) { timing = v }
	f.outcome = failed
	f.step("OB", 65, 1300)
	f.step("OB", 60, 1200)
	f.expect(1, 0)
	first := f.now
	f.outcome = completed
	for range 13 {
		f.step("OB", 48, 800)
	}
	f.expect(2, 1)
	if !timing.Observed.Equal(first) || !timing.Dispatch.Equal(f.now) || timing.Trigger != "charge" || *timing.Runtime != 1200 {
		t.Fatal(timing)
	}
}

func TestResultIdentityAcrossOutages(t *testing.T) {
	f := fixture(t, "charge", 35)
	f.outcome = completed
	resultID := func() string {
		t.Helper()
		status, err := f.a.control(t.Context(), protection.Request{Action: protection.Devices})
		d := status.Devices[f.plan.Name]
		if err != nil || d.Result != completed || d.ResultID == "" {
			t.Fatalf("missing completion: %+v, %v", d, err)
		}
		return d.ResultID
	}
	f.battery(3)
	first := resultID()
	f.step("OL", 95, 1500)
	f.restart()
	if first != resultID() {
		t.Fatal("return or restart replayed the previous result")
	}
	f.step("OL", 95, 1500)
	f.battery(3)
	f.expect(2, 2)
	if first == resultID() {
		t.Fatal("two completed commands shared a result ID")
	}
}
