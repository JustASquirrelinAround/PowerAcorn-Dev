package history

import (
	"testing"
	"time"

	"poweracorn/internal/monitor"
)

func TestTransfersAfterUncertainStatus(t *testing.T) {
	for _, flags := range []string{"", "WAIT", "OL OB", "INVALID", "OB OFF"} {
		var o observations
		at := time.Now()
		o.observe(sample(at, "online", "OL"), at)
		if len(o.observe(sample(at.Add(time.Second), "unknown", flags), at)) != 0 {
			t.Fatal(flags)
		}
		start := o.observe(sample(at.Add(2*time.Second), "on battery", "OB"), at)
		end := o.observe(sample(at.Add(3*time.Second), "online", "OL"), at)
		if len(start) != 1 || len(end) != 1 || start[0].Kind != OnBattery || !start[0].BeforeGap.Equal(at) || end[0].Kind != UtilityRestored || start[0].Outage.ID == "" || start[0].Outage.ID != end[0].Outage.ID {
			t.Fatal(flags, start, end)
		}
	}
}

func TestFlappingIsBoundedAndRecovers(t *testing.T) {
	var o observations
	at := time.Now()
	var events []Event
	for i := range 1800 {
		now := at.Add(time.Duration(i) * 2 * time.Second)
		snap := sample(now, "online", "OL")
		if i%2 != 0 {
			snap = sample(now, "on battery", "OB")
		}
		events = append(events, o.observe(snap, now)...)
	}
	if len(events) != 6 || events[4].Kind != PowerUnstable || events[5].Kind != OnBattery {
		t.Fatal(len(events))
	}
	now := at.Add(time.Hour)
	if got := o.observe(sample(now, "on battery", "OB LB"), now); len(got) != 1 || got[0].Kind != LowBattery {
		t.Fatal(got)
	}
	for i := range 16 {
		now = now.Add(2 * time.Second)
		got := o.observe(sample(now, "online", "OL"), now)
		if i < 15 && len(got) != 0 || i == 15 && (len(got) != 1 || got[0].Kind != UtilityRestored || !got[0].Outage.Interrupted) {
			t.Fatal(i, got)
		}
	}
}

func TestCooldownAllowsNewOutage(t *testing.T) {
	ctx := t.Context()
	for _, restored := range []bool{false, true} {
		s, err := Open(ctx, t.TempDir()+"/history.db")
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		s.binding = "test"
		route := savedRequest().Route
		route.Cooldown = 3600
		if restored {
			route.Events = append(route.Events, UtilityRestored)
		}
		s.mail.current.route = route
		now := time.Now()
		var batch []Event
		for i, kind := range []string{OnBattery, OnBattery, UtilityRestored, OnBattery} {
			batch = append(batch, Event{At: now.Add(time.Duration(i) * time.Second), Device: "rack", Kind: kind, key: string(rune('A' + i))})
		}
		if err = s.save(ctx, batch, now); err != nil {
			t.Fatal(err)
		}
		var count int
		if err = s.db.QueryRow("SELECT count(*) FROM outbox WHERE kind='on_battery'").Scan(&count); err != nil || count != 2 {
			t.Fatal(count, err)
		}
	}
}

func TestRetryPartialSamplingAndClockCorrection(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir()+"/history.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	r := Recorder{Store: s}
	now := time.Now().Truncate(samplePeriod)
	if err = s.save(ctx, []Event{{At: now, Kind: OnBattery, key: "start"}}, now); err != nil {
		t.Fatal(err)
	}
	charge := 98
	for i, offset := range []time.Duration{0, time.Second, 2 * time.Second, 60 * 24 * time.Hour} {
		at := now.Add(offset)
		snap := sample(at, "online", "OL")
		if i == 0 {
			snap.Quality = "offline"
		}
		snap.Devices[0].Charge = &charge
		if i == 2 {
			snap.Devices = append(snap.Devices, monitor.Device{ID: "desk", Charge: &charge})
		}
		if err = r.Observe(ctx, snap, at); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err = s.db.QueryRow("SELECT count(*) FROM telemetry WHERE bucket=?", now.UnixMilli()).Scan(&count); err != nil || count != 2 {
		t.Fatal(count, err)
	}
	if events, e := s.Recent(ctx, now); e != nil || len(events) != 2 || events[1].Kind != OnBattery {
		t.Fatal(events, e)
	}
}

func TestHistoricalTransfersAcrossAmbiguity(t *testing.T) {
	for _, pair := range [][2]string{{"OL BOOST", "OB"}, {"OL TRIM", "OB"}, {"OL", "OB RB"}, {"OL", "OB FSD"}} {
		var o observations
		at := time.Now()
		o.observe(sample(at, "online", pair[0]), at)
		o.observe(sample(at.Add(time.Second), "unknown", "WAIT"), at)
		start := o.observe(sample(at.Add(2*time.Second), "on battery", pair[1]), at)
		end := o.observe(sample(at.Add(3*time.Second), "online", "OL"), at)
		if len(start) == 0 || len(start) != len(end) || start[0].Kind != OnBattery || !start[0].BeforeGap.Equal(at) || end[0].Kind != UtilityRestored || start[0].Outage.ID == "" || start[0].Outage.ID != end[0].Outage.ID {
			t.Fatal(pair, start, end)
		}
	}
}

func TestFlappingWithAmbiguousReadings(t *testing.T) {
	for _, flags := range []string{"OL TRIM", "OL BOOST"} {
		var o observations
		at := time.Now()
		var events []Event
		for i := range 1816 {
			now := at.Add(time.Duration(i) * 2 * time.Second)
			snap := sample(now, "online", flags)
			if i < 1800 {
				switch i % 4 {
				case 1, 3:
					snap = sample(now, "unknown", "OL OB")
				case 2:
					snap = sample(now, "on battery", "OB")
				}
			}
			events = append(events, o.observe(snap, now)...)
		}
		if len(events) != 7 || events[4].Kind != PowerUnstable || events[6].Kind != UtilityRestored {
			t.Fatal(len(events), flags)
		}
	}
}

func TestUrgentMailCooldownEndsAtRestoration(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir()+"/history.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.binding = "relay"
	r := savedRequest().Route
	r.Events = []string{OnBattery, LowBattery, PowerUnstable}
	r.Cooldown = 3600
	s.mail.current.route = r
	now := time.Now()
	for i, kind := range []string{OnBattery, LowBattery, PowerUnstable, LowBattery, UtilityRestored, OnBattery, LowBattery, PowerUnstable} {
		if err = s.save(ctx, []Event{{At: now.Add(time.Duration(i) * time.Second), Device: "rack", Kind: kind, key: string(rune('a' + i))}}, now); err != nil {
			t.Fatal(err)
		}
	}
	for _, kind := range r.Events {
		var n int
		if err = s.db.QueryRow("SELECT count(*) FROM outbox WHERE kind=?", kind).Scan(&n); err != nil || n != 2 {
			t.Fatal(kind, n, err)
		}
	}
}
