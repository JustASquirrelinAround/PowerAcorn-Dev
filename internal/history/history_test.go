package history

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"poweracorn/internal/monitor"
	"poweracorn/internal/relay"
)

func sample(at time.Time, power, flags string) monitor.Snapshot {
	return monitor.Snapshot{Source: "nut", Quality: "fresh", Sampled: at,
		Devices: []monitor.Device{{ID: "rack", State: power, Flags: flags}}}
}

func TestObservePowerAndCommunication(t *testing.T) {
	var observed observations
	start := time.Unix(1_790_000_000, 0)
	for step, tc := range []struct {
		quality, power, flags string
		want                  []string
	}{
		{quality: "offline"},
		{"fresh", "online", "OL", nil},
		{"fresh", "online", "OL LB", nil},
		{"fresh", "on battery", "OB", []string{OnBattery}},
		{"fresh", "on battery", "OB LB", []string{LowBattery}},
		{"fresh", "on battery", "OB LB", nil},
		{"fresh", "online", "OL CHRG", []string{UtilityRestored}},
		{quality: "offline", want: []string{CommunicationLost}},
		{quality: "offline"},
		{"fresh", "on battery", "OB LB", []string{CommunicationRestored, OnBattery, LowBattery}},
		{"fresh", "unknown", "OL OB", nil},
		{"fresh", "online", "OL", []string{UtilityRestored}},
	} {
		now := start.Add(time.Duration(step) * 2 * time.Second)
		snap := sample(now, tc.power, tc.flags)
		snap.Quality = tc.quality
		events := observed.observe(snap, now)
		var kinds []string
		for _, event := range events {
			kinds = append(kinds, event.Kind)
			if !event.At.Equal(now) {
				t.Fatal("wrong observation time", event)
			}
		}
		if !slices.Equal(kinds, tc.want) {
			t.Fatalf("step %d: got %v, want %v", step, kinds, tc.want)
		}
	}
	later := start.Add(time.Minute)
	if got := observed.observe(sample(later, "on battery", "OB"), later); len(got) != 1 ||
		got[0].Kind != OnBattery || !got[0].BeforeGap.Equal(start.Add(22*time.Second)) || !got[0].Outage.Interrupted {
		t.Fatal("missing verified transition across a silent reading gap", got)
	}
	earlier := start.Add(-time.Minute)
	if got := observed.observe(sample(earlier, "online", "OL"), earlier); len(got) != 0 {
		t.Fatal("inferred transition across a clock adjustment", got)
	}
}

func TestObserveDriverLossAndRecoveryIndependently(t *testing.T) {
	var observed observations
	start := time.Unix(1_790_000_000, 0)
	for step, tc := range []struct {
		power, flag string
		quality     monitor.DeviceQuality
		want        []string
	}{
		{"online", "OL", "", nil},
		{"on battery", "OB", monitor.DriverDisconnected, []string{"rack:" + OnBattery, "desk:" + CommunicationLost}},
		{"on battery", "OB", monitor.DeviceStale, nil},
		{"online", "OL", "", []string{"rack:" + UtilityRestored, "desk:" + CommunicationRestored}},
	} {
		now := start.Add(time.Duration(step) * 2 * time.Second)
		snap := sample(now, tc.power, tc.flag)
		// Consistent on-battery and low-battery readings before and after the gap produce no new power event.
		snap.Devices = append(snap.Devices, monitor.Device{ID: "desk", State: "on battery", Flags: "OB LB", Quality: tc.quality})
		var got []string
		for _, event := range observed.observe(snap, now) {
			got = append(got, event.Device+":"+event.Kind)
		}
		if !slices.Equal(got, tc.want) {
			t.Fatalf("step %d: got %v, want %v", step, got, tc.want)
		}
	}
}

func TestVerifiedPowerEventAcrossDriverGap(t *testing.T) {
	var observed observations
	start := time.Unix(1_790_000_000, 0).UTC()
	observed.observe(sample(start, "online", "OL"), start)
	offline := sample(start.Add(2*time.Second), "", "")
	offline.Devices[0].Quality = monitor.DriverDisconnected
	events := observed.observe(offline, offline.Sampled)
	if len(events) != 1 || events[0].Kind != CommunicationLost {
		t.Fatal(events)
	}
	recovered := sample(start.Add(4*time.Second), "on battery", "OB LB")
	events = observed.observe(recovered, recovered.Sampled)
	if len(events) != 3 || events[0].Kind != CommunicationRestored || events[1].Kind != OnBattery ||
		events[2].Kind != LowBattery || !events[1].BeforeGap.Equal(start) ||
		!events[2].BeforeGap.Equal(start) || !events[1].At.Equal(recovered.Sampled) ||
		events[1].Outage.ID == "" || !events[1].Outage.Interrupted || events[2].Outage.ID != events[1].Outage.ID {
		t.Fatal(events)
	}
	if events := observed.observe(recovered, recovered.Sampled); len(events) != 0 {
		t.Fatal("duplicate sample re-recorded a transition", events)
	}
}

func TestUnverifiedGapOrRemovedDeviceStartsNewBaseline(t *testing.T) {
	start := time.Unix(1_790_000_000, 0).UTC()
	for _, tc := range []struct {
		before    string
		after     string
		notListed bool
	}{
		{before: "OL OFF", after: "OB"},
		{before: "OL", after: "OB FSD NOCOMM"},
		{before: "OL", after: "OB", notListed: true},
	} {
		var observed observations
		observed.observe(sample(start, "online", tc.before), start)
		gap := sample(start.Add(2*time.Second), "", "")
		gap.Devices[0].Quality = monitor.DeviceStale
		if tc.notListed {
			gap.Devices[0].Quality = monitor.DeviceNotListed
		}
		observed.observe(gap, gap.Sampled)
		returned := sample(start.Add(4*time.Second), "on battery", tc.after)
		if events := observed.observe(returned, returned.Sampled); len(events) != 1 || events[0].Kind != CommunicationRestored {
			t.Fatal(tc, events)
		}
	}
}

func TestJournalMigratesAndPersistsOutageMinimums(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.db")
	start := time.Unix(1_790_000_000, 0).UTC()
	legacy, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = legacy.Exec(`CREATE TABLE events (id INTEGER PRIMARY KEY AUTOINCREMENT,
		event_key TEXT NOT NULL UNIQUE, observed_at INTEGER NOT NULL, device TEXT NOT NULL,
		kind TEXT NOT NULL, charge INTEGER, runtime INTEGER); PRAGMA user_version = 1;`)
	if err == nil {
		_, err = legacy.Exec("INSERT INTO events (event_key, observed_at, device, kind) VALUES ('legacy', ?, 'rack', 'on_battery')", start.UnixMilli())
	}
	closeErr := legacy.Close()
	if err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	store, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	recorder := Recorder{Store: store}
	now := start
	for i, tc := range []struct {
		power, flags, quality string
		charge, runtime       int
	}{
		{"online", "OL", "fresh", 100, 1200},
		{"on battery", "OB", "fresh", 96, 1000},
		{"on battery", "OB", "fresh", 82, 700},
		{"", "", "offline", 1, 1},
		{"on battery", "OB LB", "fresh", 49, 380},
		{"on battery", "OB LB", "fresh", 42, 440},
		{"online", "OL", "fresh", 39, 1200},
	} {
		now = start.Add(time.Duration(i) * 2 * time.Second)
		snap := sample(now, tc.power, tc.flags)
		snap.Quality = tc.quality
		snap.Devices[0].Charge, snap.Devices[0].Runtime = &tc.charge, &tc.runtime
		if err := recorder.Observe(t.Context(), snap, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	events, err := reopened.Recent(t.Context(), now)
	if err != nil || len(events) != 6 {
		t.Fatal(events, err)
	}
	ended, began, old := events[0], events[4], events[5]
	if ended.Kind != UtilityRestored || began.Kind != OnBattery || ended.Outage.ID == "" || ended.Outage.ID != began.Outage.ID ||
		began.Outage.Interrupted || !ended.Outage.Interrupted || ended.Outage.MinCharge == nil || *ended.Outage.MinCharge != 42 ||
		ended.Outage.MinRuntime == nil || *ended.Outage.MinRuntime != 380 ||
		events[1].Kind != LowBattery || !events[1].BeforeGap.Equal(start.Add(4*time.Second)) ||
		old.Outage.ID != "" || !old.BeforeGap.IsZero() || old.Kind != OnBattery {
		t.Fatal(events)
	}
}

func TestObserveNUTInventoryChangesOnlyAcrossConsecutivePolls(t *testing.T) {
	var observed observations
	start := time.Unix(1_790_000_000, 0)
	for step, tc := range []struct {
		quality string
		ids     []string
		want    []string
	}{
		{"fresh", []string{"rack"}, nil},
		{"fresh", []string{"rack", "desk"}, []string{"desk:" + DeviceAdded}},
		{"fresh", []string{"desk", "rack"}, nil},
		{"fresh", []string{"desk"}, []string{"rack:" + DeviceRemoved}},
		{"offline", nil, []string{":" + CommunicationLost}},
		{"fresh", []string{"rack"}, []string{":" + CommunicationRestored}},
	} {
		now := start.Add(time.Duration(step) * 2 * time.Second)
		snap := monitor.Snapshot{Quality: tc.quality, Sampled: now}
		for _, id := range tc.ids {
			snap.Devices = append(snap.Devices, monitor.Device{ID: id, State: "online", Flags: "OL"})
		}
		var got []string
		for _, event := range observed.observe(snap, now) {
			got = append(got, event.Device+":"+event.Kind)
		}
		if !slices.Equal(got, tc.want) {
			t.Fatalf("step %d: got %v, want %v", step, got, tc.want)
		}
	}
}

func TestObserveStatusFlagsWithoutInventingClearsAcrossGaps(t *testing.T) {
	var observed observations
	start := time.Unix(1_790_000_000, 0)
	for step, tc := range []struct {
		power, flags string
		want         []string
	}{
		{"online", "OL", nil},
		{"on battery", "OB RB OVER BYPASS ALARM FSD", []string{OnBattery, "replace_battery_reported", "overload_reported", "bypass_entered", "alarm_reported", "forced_shutdown_reported"}},
		{"on battery", "OB RB OVER BYPASS ALARM FSD", nil},
		{"unknown", "OFF RB FSD", []string{"overload_cleared", "bypass_left", "alarm_cleared"}},
		{"unknown", "NOCOMM", nil},
		{"online", "OL", nil},
		{"online", "OL RB FSD", []string{"replace_battery_reported", "forced_shutdown_reported"}},
		{"online", "OL", []string{"replace_battery_cleared", "forced_shutdown_cleared"}},
	} {
		now := start.Add(time.Duration(step) * 2 * time.Second)
		var got []string
		for _, event := range observed.observe(sample(now, tc.power, tc.flags), now) {
			if event.Device != "rack" || !ValidKind(event.Kind) {
				t.Fatal(event)
			}
			got = append(got, event.Kind)
		}
		if !slices.Equal(got, tc.want) {
			t.Fatalf("step %d: got %v, want %v", step, got, tc.want)
		}
	}
}

func TestJournalReopensAndRetries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.db")
	store, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	recorder := Recorder{Store: store}
	start := time.Unix(1_790_000_000, 0)
	testEvent := func(step int, source, power, flags string) monitor.Snapshot {
		snap := sample(start.Add(time.Duration(step)*2*time.Second), power, flags)
		snap.Source = source
		charge, runtime := 12, 180
		snap.Devices[0].Charge, snap.Devices[0].Runtime = &charge, &runtime
		return snap
	}
	for _, snap := range []monitor.Snapshot{testEvent(0, "simulation", "on battery", "OB LB"), testEvent(1, "nut", "online", "OL")} {
		if err := recorder.Observe(t.Context(), snap, snap.Sampled); err != nil {
			t.Fatal(err)
		}
	}
	failed, cancel := context.WithCancel(t.Context())
	cancel()
	onBattery := testEvent(2, "nut", "on battery", "OB LB")
	if err := recorder.Observe(failed, onBattery, onBattery.Sampled); err == nil {
		t.Fatal("expected a failed write")
	}
	steady := testEvent(3, "nut", "on battery", "OB LB")
	if err := recorder.Observe(t.Context(), steady, steady.Sampled); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	events, err := reopened.Recent(t.Context(), steady.Sampled)
	if err != nil || len(events) != 2 || events[0].Kind != LowBattery || events[1].Kind != OnBattery ||
		!events[0].At.Equal(onBattery.Sampled) || events[0].Device != "rack" || events[0].Runtime == nil || *events[0].Runtime != 180 ||
		events[0].Charge == nil || *events[0].Charge != 12 {
		t.Fatal(events, err)
	}
	newProcess := Recorder{Store: reopened}
	if err := newProcess.Observe(t.Context(), steady, steady.Sampled); err != nil {
		t.Fatal(err)
	}
	after, err := reopened.Recent(t.Context(), steady.Sampled)
	if err != nil || len(after) != len(events) {
		t.Fatal("startup created a power event", after, err)
	}
}

func TestJournalRetentionAndIdempotency(t *testing.T) {
	store, err := Open(t.Context(), filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Unix(1_790_000_000, 0)
	last := Event{At: now, Device: "rack", Kind: UtilityRestored, key: "latest"}
	batch := []Event{{At: now.Add(-retention - time.Hour), Kind: CommunicationLost, key: "old"}}
	for i := range Limit + 4 {
		batch = append(batch, Event{At: now.Add(-time.Minute), Device: "rack", Kind: OnBattery, key: fmt.Sprint(i)})
	}
	batch = append(batch, last, last)
	if err := store.save(t.Context(), batch, now); err != nil {
		t.Fatal(err)
	}
	events, err := store.Recent(t.Context(), now)
	var count int
	if rowErr := store.db.QueryRow("SELECT count(*) FROM events").Scan(&count); rowErr != nil {
		t.Fatal(rowErr)
	}
	if err != nil || count != Limit || len(events) != Limit || events[0].Kind != UtilityRestored || events[1].Kind != OnBattery {
		t.Fatal(len(events), count, err)
	}
	if events, err := store.Recent(t.Context(), now.Add(retention+time.Hour)); err != nil || len(events) != 0 {
		t.Fatal("returned expired records", events, err)
	}
}

func TestUpgradeHidesRetiredEventsAndSkipsQueuedRehearsals(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now()
	if err = s.save(ctx, []Event{{key: "old", At: now, Device: "rack", Kind: "rehearsal_complete"}, {key: "real", At: now, Device: "rack", Kind: OnBattery}}, now); err != nil {
		t.Fatal(err)
	}
	recent, err := s.Recent(ctx, now)
	if err != nil || len(recent) != 1 || recent[0].Kind != OnBattery {
		t.Fatal(recent, err)
	}
	if _, err = s.db.ExecContext(ctx, `INSERT INTO outbox(event_key,observed_at,device,kind,binding,status,attempts,due) VALUES('old',?,'rack','rehearsal_complete','test','queued',0,0)`, now.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err = s.prepareMail(ctx, "test"); err != nil {
		t.Fatal(err)
	}
	if err = s.deliver(ctx, now, func(context.Context, relay.Message) string { t.Fatal("delivered a retired alert"); return "" }); err != nil {
		t.Fatal(err)
	}
}
