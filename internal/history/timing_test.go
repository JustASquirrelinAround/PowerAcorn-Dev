package history

import (
	"testing"
	"time"
)

func TestRestartRecoversOutageWithoutInventingDuration(t *testing.T) {
	ctx := t.Context()
	path := t.TempDir() + "/events.db"
	start := time.Now().UTC().Truncate(samplePeriod).Add(-time.Hour)
	write := func(r *Recorder, seconds int, flags string, charge, runtime int) {
		t.Helper()
		at := start.Add(time.Duration(seconds) * time.Second)
		state := "on battery"
		if flags == "OL" {
			state = "online"
		}
		snap := sample(at, state, flags)
		snap.Devices[0].Charge = &charge
		snap.Devices[0].Runtime = &runtime
		if err := r.Observe(ctx, snap, at); err != nil {
			t.Fatal(err)
		}
	}
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	r := &Recorder{Store: store}
	write(r, 0, "OL", 100, 2682)
	write(r, 2, "OB", 100, 2680)
	write(r, 4, "OB", 98, 2400)
	write(r, 6, "OB", 95, 2360)
	write(r, 8, "OB LB", 35, 360)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	r = &Recorder{Store: store}
	write(r, 40, "OB OL", 42, 1000)
	write(r, 45, "OL", 72, 2381)
	write(r, 47, "OL", 72, 2381)
	write(r, 60, "OL", 73, 2370)
	write(r, 350, "OL", 74, 2400)
	events, err := store.Recent(ctx, time.Now())
	if err != nil || len(events) != 3 {
		t.Fatalf("%+v %v", events, err)
	}
	last := events[0]
	if last.Kind != UtilityRestored || last.Outage.ID != events[2].Outage.ID || !last.Outage.Interrupted || last.BeforeGap.IsZero() || *last.Outage.MinCharge != 35 || *last.Outage.MinRuntime != 360 {
		t.Fatal(last)
	}
	j := &Journal{}
	j.recorder.Store(r)
	samples, err := j.Samples(ctx, SampleQuery{Days: 1})
	if err != nil {
		t.Fatal(err)
	}
	periods := []int{0, 5, 5, 15, 15, 0}
	if len(samples.Readings) != len(periods) {
		t.Fatalf("%+v", samples.Readings)
	}
	for i, period := range periods {
		if samples.Readings[i].Period != period {
			t.Fatal(samples.Readings)
		}
	}
	r = &Recorder{Store: store}
	write(r, 370, "OL", 75, 2420)
	events, err = store.Recent(ctx, time.Now())
	if err != nil || len(events) != 3 {
		t.Fatal("duplicate restoration", events, err)
	}
}

func TestShutdownTimingPersists(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir()+"/events.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	j := &Journal{}
	j.recorder.Store(&Recorder{Store: store})
	now := time.Now().UTC()
	charge, runtime := 39, 478
	timing := ShutdownTiming{Observed: now.Add(-time.Second), Dispatch: now, Trigger: "runtime", Limit: 8, Charge: &charge, Runtime: &runtime}
	j.TimedShutdown(ctx, "rack", "Storage", "/sbin/poweroff", ShutdownOK, "Shutdown command completed.", timing)
	rows, err := store.Recent(ctx, now)
	if err != nil || len(rows) != 1 || rows[0].Timing == nil {
		t.Fatal(rows, err)
	}
	got := *rows[0].Timing
	if !got.Observed.Equal(timing.Observed) || !got.Dispatch.Equal(now) || *got.Charge != charge || *got.Runtime != runtime || got.Trigger != "runtime" || got.Limit != 8 {
		t.Fatal(got)
	}
}

func TestRapidSamplesBoundedAndReturnInSameInterval(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir()+"/events.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	start := time.Now().UTC().Truncate(samplePeriod).Add(-time.Hour)
	// Fill the rapid buffer without advancing the recorder clock.
	_, err = store.db.ExecContext(ctx, `WITH RECURSIVE points(n) AS (
		VALUES (1) UNION ALL SELECT n+1 FROM points WHERE n<720
	) INSERT INTO telemetry_rapid(device,bucket,at,period,charge)
	  SELECT 'rack', ?1-n*5000, ?1-n*5000, 5, 60 FROM points`, start.UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	r := &Recorder{Store: store}
	for i, flags := range []string{"OL", "OB", "OL"} {
		at := start.Add(time.Duration(i) * 2 * time.Second)
		state := "online"
		if i == 1 {
			state = "on battery"
		}
		snap := sample(at, state, flags)
		charge := 50 - i
		snap.Devices[0].Charge = &charge
		if err := r.Observe(ctx, snap, at); err != nil {
			t.Fatal(err)
		}
	}
	j := &Journal{}
	j.recorder.Store(r)
	series, err := j.Samples(ctx, SampleQuery{Days: 1})
	if err != nil || len(series.Readings) != 721 {
		t.Fatal(err, len(series.Readings))
	}
	for i, period := range []int{0, 5, 15} {
		point := series.Readings[718+i]
		if point.Period != period || *point.Charge != 50-i {
			t.Fatal(point)
		}
	}
}

func TestRestartCancelsObsoleteOutageMail(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir()+"/events.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.prepareMail(ctx, "fixture"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	r := &Recorder{Store: store}
	for i, flags := range []string{"OL", "OB", "OL"} {
		at := now.Add(time.Duration(i) * time.Second)
		state := "online"
		if i == 1 {
			state = "on battery"
		}
		if i == 2 {
			r = &Recorder{Store: store}
		}
		if err := r.Observe(ctx, sample(at, state, flags), at); err != nil {
			t.Fatal(err)
		}
	}
	for kind, want := range map[string]string{OnBattery: "cancelled", UtilityRestored: "queued"} {
		var count int
		var status string
		if err := store.db.QueryRowContext(ctx, "SELECT count(*), min(status) FROM outbox WHERE kind=?", kind).Scan(&count, &status); err != nil || count != 1 || status != want {
			t.Fatal(kind, count, status, err)
		}
	}
}
