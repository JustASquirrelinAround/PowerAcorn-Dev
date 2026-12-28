package history

import (
	"context"
	"fmt"
	"path/filepath"
	"poweracorn/internal/monitor"
	"testing"
	"time"
)

func TestSampleHistory(t *testing.T) {
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "samples.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var j Journal
	r := &Recorder{Store: s}
	j.recorder.Store(r)
	now := time.Now().Truncate(samplePeriod).Add(-samplePeriod)
	for _, offset := range []time.Duration{-25 * time.Hour, -2 * samplePeriod, -samplePeriod, 0, time.Second} {
		at := now.Add(offset)
		snap := sample(at, "online", "OL")
		charge := 0
		snap.Devices[0].Charge = &charge
		snap.Devices = append(snap.Devices, monitor.Device{ID: "absent", Quality: monitor.DeviceStale, Charge: &charge})
		if offset == -samplePeriod {
			snap.Quality = "offline"
		}
		if err = r.Observe(t.Context(), snap, at); err != nil {
			t.Fatal(err)
		}
	}
	saved, err := j.Samples(t.Context(), SampleQuery{Device: "", Days: 1})
	if err != nil || len(saved.Devices) != 1 || saved.Device != "rack" || len(saved.Readings) != 2 || saved.Readings[0].Charge == nil || *saved.Readings[0].Charge != 0 || saved.Readings[0].Load != nil {
		t.Fatal(saved, err)
	}
	other, err := j.Samples(t.Context(), SampleQuery{Device: "absent", Days: 1})
	if err != nil || len(other.Readings) != 0 {
		t.Fatal(other, err)
	}
}

func TestRemoteIncludedInFullSampleFleet(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "samples.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	r := &Recorder{Store: store}
	var j Journal
	j.recorder.Store(r)
	now := time.Now()
	snap := monitor.Snapshot{Source: "nut", Quality: "fresh", Sampled: now}
	charge := 95
	for i := range 64 {
		snap.Devices = append(snap.Devices, monitor.Device{ID: fmt.Sprintf("local%d", i), Charge: &charge})
	}
	snap.Devices = append(snap.Devices, monitor.Device{ID: "remote_office", Remote: true, Charge: &charge})
	if err = r.Observe(ctx, snap, now); err != nil {
		t.Fatal(err)
	}
	samples, err := j.Samples(ctx, SampleQuery{Device: "remote_office", Days: 1})
	if err != nil || len(samples.Devices) != 65 || samples.Devices[64] != "remote_office" || len(samples.Readings) != 1 {
		t.Fatal(err, samples)
	}
}

func TestHourlySamplesRetentionAndRecovery(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "readings.db")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	var journal Journal
	r := &Recorder{Store: store}
	journal.recorder.Store(r)
	for _, q := range []SampleQuery{{Days: 2}, {Retain: 0}, {Previous: 7, Retain: 5}, {Retain: 30, Previous: 7, Device: "rack"}, {Days: 1, Previous: 1, Retain: 30}} {
		if _, err := journal.Samples(ctx, q); err == nil {
			t.Fatal("invalid query", q)
		}
	}
	if status, err := journal.Samples(ctx, SampleQuery{Previous: 1, Retain: 30}); err != nil || status.Retention != 30 {
		t.Fatal(status, err)
	}
	if status, err := journal.Samples(ctx, SampleQuery{Previous: 1, Retain: 7}); err != nil || !status.Conflict {
		t.Fatal("stale edit accepted", err)
	}
	now := time.Now().Truncate(time.Hour).Add(-time.Hour)
	observe := func(at time.Time, charge int) {
		snap := sample(at, "online", "OL")
		snap.Devices[0].Charge = &charge
		if e := r.recordSamples(ctx, snap, at, at); e != nil {
			t.Fatal(e)
		}
	}
	observe(now.Add(-10*sampleWindow), 90)
	observe(now.Add(-2*sampleWindow), 75)
	observe(now, 80)
	observe(now.Add(5*time.Minute), 81)
	store.Close()
	store, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	r.Store = store
	for days, n := range map[int]int{1: 2, 7: 2, 30: 3} {
		result, e := journal.Samples(ctx, SampleQuery{Days: days})
		if e != nil || len(result.Readings) != n || result.Retention != 30 || days > 1 && *result.Readings[n-1].Charge != 80 {
			t.Fatal(result, e)
		}
	}
	if _, e := journal.Samples(ctx, SampleQuery{Previous: 30, Retain: 7}); e != nil {
		t.Fatal(e)
	}
	if _, e := journal.Samples(ctx, SampleQuery{Previous: 7, Retain: 30}); e != nil {
		t.Fatal(e)
	}
	if result, e := journal.Samples(ctx, SampleQuery{Days: 30}); e != nil || len(result.Readings) != 2 {
		t.Fatal("pending trim bypass", result, e)
	}
	observe(now.Add(10*time.Minute), 82)
	var count int
	if err = store.db.QueryRowContext(ctx, "SELECT count(*) FROM telemetry_hourly").Scan(&count); err != nil || count != 2 {
		t.Fatal(err, count)
	}
	if _, e := journal.Samples(ctx, SampleQuery{Previous: 30, Retain: 1}); e != nil {
		t.Fatal(e)
	}
	observe(now.Add(15*time.Minute), 83)
	if err = store.db.QueryRowContext(ctx, "SELECT count(*) FROM telemetry_hourly").Scan(&count); err != nil || count != 0 {
		t.Fatal(err, count)
	}
}

func TestSamplesRetryAfterDatabaseStallAndClockJump(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "busy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	r := &Recorder{Store: store}
	var journal Journal
	journal.recorder.Store(r)
	if _, err = journal.Samples(ctx, SampleQuery{Previous: 1, Retain: 7}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(-time.Hour)
	snap := sample(now, "online", "OL")
	charge := 90
	snap.Devices[0].Charge = &charge
	held, err := store.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	timeout, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
	defer cancel()
	err = r.Observe(timeout, snap, now)
	held.Close()
	if err != context.DeadlineExceeded {
		t.Fatal(err)
	}
	for _, at := range []time.Time{now, now.Add(40 * sampleWindow), now} {
		snap.Sampled = at
		if err = r.Observe(ctx, snap, at); err != nil {
			t.Fatal(err)
		}
	}
	for _, days := range []int{1, 7} {
		result, err := journal.Samples(ctx, SampleQuery{Days: days})
		if err != nil || len(result.Readings) != 1 || !result.Readings[0].At.Equal(now.Truncate(time.Millisecond)) {
			t.Fatal(days, result, err)
		}
	}
}

func TestContinuousMonitoringRetention(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "continuous.db")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	r := &Recorder{Store: store}
	var j Journal
	j.recorder.Store(r)
	if v, err := j.Samples(ctx, SampleQuery{Previous: 1, Retain: 7}); err != nil || v.Retention != 7 {
		t.Fatal(v, err)
	}
	end := time.Now().Truncate(time.Hour)
	// Ten days of five-minute intervals from two independent supplies.
	for at := end.Add(-10 * sampleWindow); !at.After(end); at = at.Add(samplePeriod) {
		snap := sample(at, "online", "OL")
		charge := 90 + at.Minute()%10
		snap.Devices[0].Charge = &charge
		office := snap.Devices[0]
		office.ID = "office"
		snap.Devices = append(snap.Devices, office)
		// Advance elapsed time with the simulated clock. A wall clock
		// jump alone deliberately cannot trigger retention.
		r.clock, r.elapsedFrom = at, time.Now()
		if err := r.Observe(ctx, snap, at); err != nil {
			t.Fatal(err)
		}
	}
	store.Close()
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	for _, id := range []string{"rack", "office"} {
		var raw, hourly int
		if err := reopened.db.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM telemetry WHERE device=?), (SELECT count(*) FROM telemetry_hourly WHERE device=?)", id, id).Scan(&raw, &hourly); err != nil || raw != 288 || hourly != 168 {
			t.Fatal(id, raw, hourly, err)
		}
	}
	var bytes int64
	if err := reopened.db.QueryRowContext(ctx, "SELECT page_count * page_size FROM pragma_page_count, pragma_page_size").Scan(&bytes); err != nil || bytes > 4<<20 {
		t.Fatal(bytes, err)
	}
	t.Logf("ten simulated days, two UPS devices: %d SQLite bytes", bytes)
}
