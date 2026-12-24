package monitor

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

type testReader func(context.Context) ([]Device, error)

func (r testReader) Read(ctx context.Context) ([]Device, error) { return r(ctx) }

func TestStableUtilityRestartsAfterGapsAndFaults(t *testing.T) {
	now := time.Unix(100000, 0)
	flags := "OL"
	var readErr error
	reader := testReader(func(context.Context) ([]Device, error) {
		return []Device{{ID: "rack", Flags: flags, State: state(flags)}}, readErr
	})
	m := newMonitor(reader, func() time.Time { return now }, "nut")
	read := func(delta time.Duration, nextFlags string, want *int) {
		t.Helper()
		now = now.Add(delta)
		flags = nextFlags
		if err := m.Poll(t.Context()); err != nil {
			t.Fatal(err)
		}
		got := m.Snapshot().Devices[0].StableUtility
		if (got == nil) != (want == nil) || (got != nil && *got != *want) {
			t.Fatalf("%s after %s returned %v, want %v", flags, delta, got, want)
		}
	}
	zero, two, four := 0, 2, 4
	read(0, "OL", &zero)
	read(2*time.Second, "OL CHRG", &two)
	read(2*time.Second, "OL", &four)
	read(2*time.Second, "OL ALARM", nil)
	read(2*time.Second, "OL", &zero)
	read(2*time.Second, "OL OB", nil)
	read(2*time.Second, "OL", &zero)
	read(2*time.Second, "OL", &two)
	read(11*time.Second, "OL", &zero)
	read(2*time.Second, "OL", &two)
	read(-time.Second, "OL", &zero)
	readErr = errors.New("fixture disconnected")
	if err := m.Poll(t.Context()); err == nil {
		t.Fatal("expected poll failure")
	}
	readErr = nil
	read(2*time.Second, "OL", &zero)
}

func TestCycle(t *testing.T) {
	now := time.Unix(100000, 0)
	sim := &Simulator{Scenario: "cycle"}
	m := New(Protocol{sim.Connect}, func() time.Time { return now })
	if m.Snapshot().Quality != "waiting" {
		t.Fatal("unpolled sample marked current")
	}
	for _, state := range []string{"online", "on battery", "on battery", "offline", "online"} {
		m.Poll(t.Context())
		s := m.Snapshot()
		if state == "offline" {
			if s.Quality != "offline" || len(s.Devices) != 0 {
				t.Fatal(s)
			}
			continue
		}
		if len(s.Devices) != 2 || s.Devices[0].Charge == nil || s.Devices[0].Runtime == nil || *s.Devices[1].Runtime != 3600 {
			t.Fatal("missing simulator telemetry", s)
		}
		if s.Quality != "fresh" || len(s.Devices) != 2 || s.Devices[0].State != state || s.Devices[1].State != "online" || s.Source != "simulation" {
			t.Fatal(s)
		}
		now = now.Add(11 * time.Second)
		if stale := m.Snapshot(); stale.Quality != "stale" || len(stale.Devices) != 0 {
			t.Fatal(stale)
		}
	}
}

func TestPowerState(t *testing.T) {
	for _, flags := range []string{"", "LB", "OL OB", "FSD", "OBLB"} {
		if state(flags) != "unknown" {
			t.Errorf("accepted %q", flags)
		}
	}
	if state("OB LB") != "on battery" || state("OL CHRG") != "online" || state("OB NEW") != "on battery" {
		t.Fatal("combined flags lost")
	}
}

func wire(lines ...string) Protocol {
	return Protocol{func(context.Context) (net.Conn, error) {
		c, s := net.Pipe()
		go func() {
			defer s.Close()
			scan := bufio.NewScanner(s)
			for _, line := range lines {
				if !scan.Scan() {
					return
				}
				if _, err := fmt.Fprint(s, line); err != nil {
					return
				}
			}
		}()
		return c, nil
	}}
}

func TestProtocolRejectsIncompleteOrAmbiguousData(t *testing.T) {
	const ups = "BEGIN LIST UPS\nUPS desk \"Desk\"\nEND LIST UPS\n"
	for _, r := range []Protocol{
		wire("ERR DATA-STALE\n"),
		wire("BEGIN LIST UPS\nUPS ../desk \"Desk\"\nEND LIST UPS\n"),
		wire(ups, "BEGIN LIST VAR desk\nVAR desk ups.status \"OB\"\n"),
		wire(ups, "BEGIN LIST VAR desk\nVAR other ups.status \"OB\"\nEND LIST VAR desk\n"),
		wire(ups, "BEGIN LIST VAR desk\nVAR desk ups.status \"OB\"\nVAR desk ups.status \"OL\"\nEND LIST VAR desk\n"),
	} {
		if _, err := r.Read(t.Context()); err == nil {
			t.Error("accepted invalid snapshot")
		}
	}
}

func TestMissingAndMalformedValues(t *testing.T) {
	devices, err := wire("BEGIN LIST UPS\nUPS desk \"Desk\"\nEND LIST UPS\n", "BEGIN LIST VAR desk\nVAR desk battery.runtime \"bad\"\nVAR desk battery.charge \"101\"\nEND LIST VAR desk\n").Read(t.Context())
	if err != nil || len(devices) != 1 || devices[0].Charge != nil || devices[0].Runtime != nil || devices[0].State != "unknown" {
		t.Fatal(devices, err)
	}
}

func FuzzPowerState(f *testing.F) {
	for _, s := range []string{"OL", "OB LB", "LB", "OL OB", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		switch state(s) {
		case "unknown", "online", "on battery":
		default:
			t.Fatal(s)
		}
	})
}

func TestElectricalTelemetry(t *testing.T) {
	for _, tc := range []struct {
		load, volts string
		valid       bool
	}{
		{"100.5", "0", true}, {"NaN", "+Inf", false}, {"-2", "unknown", false},
	} {
		vars := "BEGIN LIST VAR desk\nVAR desk ups.load \"" + tc.load + "\"\nVAR desk input.voltage \"" + tc.volts + "\"\nEND LIST VAR desk\n"
		devices, err := wire("BEGIN LIST UPS\nUPS desk \"Desk\"\nEND LIST UPS\n", vars).Read(t.Context())
		if err != nil || len(devices) != 1 {
			t.Fatal(devices, err)
		}
		d := devices[0]
		if tc.valid {
			if d.Load == nil || *d.Load != 100.5 || d.Voltage == nil || *d.Voltage != 0 {
				t.Fatal(d)
			}
		} else if d.Load != nil || d.Voltage != nil {
			t.Fatal(d)
		}
	}
}

func TestReportedReadingsAreTypedAndAllowlisted(t *testing.T) {
	const ups = "BEGIN LIST UPS\nUPS desk \"Desk\"\nEND LIST UPS\n"
	vars := `BEGIN LIST VAR desk
VAR desk ups.status "OL CHRG"
VAR desk input.frequency "59.7"
VAR desk input.current "3.8"
VAR desk output.voltage "0"
VAR desk output.current "2.7"
VAR desk output.frequency "NaN"
VAR desk ups.realpower "170.4"
VAR desk ups.power "-1"
VAR desk ups.realpower.nominal "900"
VAR desk battery.voltage "26.8"
VAR desk battery.current "-1.2"
VAR desk battery.runtime.low "120"
VAR desk battery.charge.low "101"
VAR desk battery.temperature "-4.2"
VAR desk ups.temperature "-300"
VAR desk device.model "Tower UPS"
VAR desk ups.mfr "Lab UPS"
VAR desk device.mfr "Fallback manufacturer"
VAR desk ups.firmware "first\nsecond"
VAR desk ups.beeper.status "enabled"
VAR desk ups.test.result "Done and passed"
VAR desk ups.serial "ABC123"
VAR desk driver.parameter.password "fixture-credential"
VAR desk driver.parameter.port "fixture-network-address"
END LIST VAR desk
`
	devices, err := wire(ups, vars).Read(t.Context())
	if err != nil || len(devices) != 1 {
		t.Fatal(devices, err)
	}
	d := devices[0]
	if d.State != "online" || d.Flags != "OL CHRG" {
		t.Fatal(d)
	}
	wantReadings := map[string]float64{"input.frequency": 59.7, "input.current": 3.8, "output.voltage": 0, "output.current": 2.7,
		"ups.realpower": 170.4, "battery.current": -1.2,
		"ups.realpower.nominal": 900, "battery.voltage": 26.8, "battery.runtime.low": 120, "battery.temperature": -4.2}
	if len(d.Readings) != len(wantReadings) {
		t.Fatal(d.Readings)
	}
	for key, want := range wantReadings {
		if value, ok := d.Readings[key]; !ok || value != want {
			t.Fatalf("%s = %v, want %v", key, value, want)
		}
	}
	wantDetails := map[string]string{"ups.model": "Tower UPS", "ups.mfr": "Lab UPS", "ups.beeper.status": "enabled", "ups.test.result": "Done and passed"}
	if len(d.Details) != len(wantDetails) {
		t.Fatal(d.Details)
	}
	for key, want := range wantDetails {
		if d.Details[key] != want {
			t.Fatalf("%s = %q, want %q", key, d.Details[key], want)
		}
	}
}

func TestStatusDetailsDoNotChangeReportedPowerOrWeakenVerification(t *testing.T) {
	for _, tc := range []struct{ raw, state, shown, verified string }{
		{"OL OB", "unknown", "OL OB", ""},
		{"OB LB FSD", "on battery", "OB LB FSD", ""},
		{"OFF", "unknown", "OFF", ""},
		{"OL NOCOMM", "online", "OL NOCOMM", ""},
		{"OL WAIT", "online", "OL WAIT", ""},
		{"OL HB TEST ECO", "online", "OL HB TEST ECO", ""},
		{"OL XYZ", "online", "OL XYZ", ""},
		{"OL unexpected", "unknown", "", ""},
		{"OL\nOB", "unknown", "", ""},
		{"OL " + strings.Repeat("A", 17), "unknown", "", ""},
		{strings.Repeat("OL ", 33), "unknown", "", ""},
		{"  OL    CHRG  ", "online", "OL CHRG", "online"},
		{"OB LB DISCHRG", "on battery", "OB LB DISCHRG", "on battery"},
	} {
		vars := fmt.Sprintf("BEGIN LIST VAR desk\nVAR desk ups.status %q\nEND LIST VAR desk\n", tc.raw)
		devices, err := wire("BEGIN LIST UPS\nUPS desk \"Desk\"\nEND LIST UPS\n", vars).Read(t.Context())
		if err != nil || len(devices) != 1 || devices[0].State != tc.state || devices[0].Flags != tc.shown || devices[0].VerifiedPower() != tc.verified {
			t.Fatalf("%q produced %+v, %v", tc.raw, devices, err)
		}
	}
}

func TestProtocolAcceptsLargerVariableListsWithinLimit(t *testing.T) {
	const ups = "BEGIN LIST UPS\nUPS desk \"Desk\"\nEND LIST UPS\n"
	for _, entries := range []int{80, maxVariables, maxVariables + 1, 1200} {
		var vars strings.Builder
		vars.WriteString("BEGIN LIST VAR desk\n")
		for i := range entries - 1 {
			fmt.Fprintf(&vars, "VAR desk driver.parameter.extra%d \"unused\"\n", i)
		}
		vars.WriteString("VAR desk output.voltage \"230\"\nEND LIST VAR desk\n")
		devices, err := wire(ups, vars.String()).Read(t.Context())
		if err != nil || len(devices) != 1 || len(devices[0].Readings) != 1 || devices[0].Readings["output.voltage"] != 230 {
			t.Fatalf("%d NUT variables: %+v, %v", entries, devices, err)
		}
	}
}

func TestLocalNUTReader(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	commands := make(chan []string, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		scan := bufio.NewScanner(conn)
		var seen []string
		for scan.Scan() {
			command := scan.Text()
			seen = append(seen, command)
			switch command {
			case "LIST UPS":
				fmt.Fprint(conn, "BEGIN LIST UPS\nUPS desk \"Desk UPS\"\nEND LIST UPS\n")
			case "LIST VAR desk":
				reply(conn, "desk", "OL", 100, 900, 32, 230)
			default:
				commands <- seen
				return
			}
		}
		commands <- seen
	}()
	monitor := newNUT(listener.Addr().String(), time.Now)
	monitor.Poll(t.Context())
	snapshot := monitor.Snapshot()
	if snapshot.Source != "nut" || snapshot.Quality != "fresh" || len(snapshot.Devices) != 1 || snapshot.Devices[0].ID != "desk" {
		t.Fatal(snapshot)
	}
	select {
	case seen := <-commands:
		if len(seen) != 2 || seen[0] != "LIST UPS" || seen[1] != "LIST VAR desk" {
			t.Fatal(seen)
		}
	case <-time.After(time.Second):
		t.Fatal("NUT exchange did not close")
	}
	listener.Close()
	monitor.Poll(t.Context())
	if snapshot := monitor.Snapshot(); snapshot.Quality != "offline" || snapshot.Source != "nut" || len(snapshot.Devices) != 0 {
		t.Fatal(snapshot)
	}
}

func TestPollKeepsOtherUPSReadingsWhenADriverFails(t *testing.T) {
	const listed = "BEGIN LIST UPS\nUPS desk \"Desk\"\nUPS rack \"Rack\"\nEND LIST UPS\n"
	const rack = "BEGIN LIST VAR rack\nVAR rack ups.status \"OB\"\nVAR rack battery.charge \"99.5\"\nVAR rack battery.runtime \"1200.5\"\nEND LIST VAR rack\n"
	for _, tc := range []struct {
		reply   string
		quality DeviceQuality
	}{
		{"ERR DRIVER-NOT-CONNECTED\n", DriverDisconnected},
		{"ERR DATA-STALE\n", DeviceStale},
		{"ERR UNKNOWN-UPS\n", DeviceNotListed},
		{"ERR ACCESS-DENIED\n", DeviceUnavailable},
		{"BEGIN LIST VAR desk\nVAR desk ups.status bad\nEND LIST VAR desk\n", DeviceUnavailable},
		{"BEGIN LIST VAR desk\n" + strings.Repeat("VAR desk key \"unused\"\n", 1000) + "END LIST VAR desk\n", DeviceUnavailable},
	} {
		m := newMonitor(wire(listed, tc.reply, rack), time.Now, "nut")
		if err := m.Poll(t.Context()); err != nil {
			t.Fatal(err)
		}
		snapshot := m.Snapshot()
		if snapshot.Quality != "fresh" || len(snapshot.Devices) != 2 {
			t.Fatal(snapshot)
		}
		failed, live := snapshot.Devices[0], snapshot.Devices[1]
		if failed.ID != "desk" || failed.Quality != tc.quality || failed.State != "unknown" || failed.Charge != nil || failed.OnBatteryTime != nil {
			t.Fatal(failed)
		}
		if live.ID != "rack" || !live.HasReadings() || live.State != "on battery" || live.Charge == nil || *live.Charge != 99 ||
			live.Runtime == nil || *live.Runtime != 1200 || live.OnBatteryTime == nil || *live.OnBatteryTime != 0 {
			t.Fatal(live)
		}
	}
	if devices, err := wire(listed, "ERR DATA-STALE\n", "invalid\n").Read(t.Context()); err == nil || devices != nil {
		t.Fatal("malformed exchange published a partial success", devices, err)
	}
}

func TestBatteryDecimalsStayInRange(t *testing.T) {
	const ups = "BEGIN LIST UPS\nUPS desk \"Desk\"\nEND LIST UPS\n"
	for _, tc := range []struct {
		charge, runtime      string
		wantCharge, wantTime int
	}{
		{"100.0", "0.2", 100, 0}, {"0.9", "3600.9", 0, 3600}, {"100.1", "2147483648", -1, -1},
		{"-1.0", "-0.2", -1, -1}, {"NaN", "+Inf", -1, -1},
	} {
		vars := fmt.Sprintf("BEGIN LIST VAR desk\nVAR desk battery.charge %q\nVAR desk battery.runtime %q\nEND LIST VAR desk\n", tc.charge, tc.runtime)
		devices, err := wire(ups, vars).Read(t.Context())
		if err != nil || len(devices) != 1 {
			t.Fatal(devices, err)
		}
		for _, reading := range []struct {
			value *int
			want  int
		}{{devices[0].Charge, tc.wantCharge}, {devices[0].Runtime, tc.wantTime}} {
			if reading.value == nil && reading.want != -1 || reading.value != nil && *reading.value != reading.want {
				t.Fatal("unexpected battery reading for", tc.charge, tc.runtime)
			}
		}
	}
}

func TestDriverLossResetsOnlyTheAffectedPowerTimer(t *testing.T) {
	now := time.Unix(100000, 0)
	var deskQuality DeviceQuality
	m := newMonitor(testReader(func(context.Context) ([]Device, error) {
		return []Device{
			{ID: "desk", Quality: deskQuality, State: "on battery", Flags: "OB"},
			{ID: "rack", State: "on battery", Flags: "OB"},
		}, nil
	}), func() time.Time { return now }, "nut")
	for step, quality := range []DeviceQuality{"", DriverDisconnected, ""} {
		deskQuality = quality
		if err := m.Poll(t.Context()); err != nil {
			t.Fatal(err)
		}
		devices := m.Snapshot().Devices
		desk, rack := devices[0].OnBatteryTime, devices[1].OnBatteryTime
		if rack == nil || *rack != step*2 || (quality == "" && (desk == nil || *desk != 0)) || (quality != "" && desk != nil) {
			t.Fatalf("unexpected power timers at step %d: %+v", step, devices)
		}
		now = now.Add(2 * time.Second)
	}
}

func TestObservedBatteryTimeUsesOnlyConsecutiveVerifiedSamples(t *testing.T) {
	now := time.Unix(100000, 0)
	flags := "OB"
	present := true
	m := newMonitor(testReader(func(context.Context) ([]Device, error) {
		if !present {
			return nil, nil
		}
		return []Device{{ID: "rack", Flags: flags, State: state(flags)}}, nil
	}), func() time.Time { return now }, "nut")

	const absent = -1
	check := func(seconds int, next string, want int) {
		t.Helper()
		now = now.Add(time.Duration(seconds) * time.Second)
		flags = next
		if err := m.Poll(t.Context()); err != nil {
			t.Fatal(err)
		}
		readings := m.Snapshot().Devices
		got := absent
		if len(readings) == 1 && readings[0].OnBatteryTime != nil {
			got = *readings[0].OnBatteryTime
		}
		if got != want {
			t.Fatalf("battery time for %q after %ds = %d, want %d", flags, seconds, got, want)
		}
	}
	check(0, "OB", 0)
	check(2, "OB DISCHRG LB", 2)
	check(2, "LB", absent)
	check(2, "OB", 0)
	check(2, "OB OVER", absent)
	check(2, "OB", 0)
	check(11, "OB", 0)
	check(2, "OB", 2)
	check(2, "OL", absent)
	check(2, "OB", 0)
	check(-2, "OB", 0)
	check(2, "OB", 2)
	present = false
	check(2, "", absent)
	present = true
	check(2, "OB", 0)
}

func TestAdjacentBatteryPoll(t *testing.T) {
	now := time.Now()
	flags := "OB"
	m := newMonitor(testReader(func(context.Context) ([]Device, error) {
		return []Device{{ID: "rack", State: state(flags), Flags: flags}}, nil
	}), func() time.Time { return now }, "nut")
	poll := func(next string) Device {
		flags = next
		now = now.Add(2 * time.Second)
		if err := m.Poll(t.Context()); err != nil {
			t.Fatal(err)
		}
		return m.Snapshot().Devices[0]
	}
	first := poll("OB RB")
	second := poll("OB ALARM")
	if !second.NextBatteryPoll(first) || poll("OB LB RB").NextBatteryPoll(first) {
		t.Fatal("poll sequence")
	}
	for _, bad := range []string{"OB OL", "OB FSD", "OB NOCOMM", "OB WAIT", "OB OFF", "OB BYPASS", "OB ALARM TEST"} {
		if poll(bad).VerifiedPower() != "" {
			t.Fatal(bad)
		}
	}
}

func TestRuntimeReferenceFollowsUtilityAcrossAnOutage(t *testing.T) {
	for _, source := range []string{"nut", "simulation"} {
		t.Run(source, func(t *testing.T) {
			now := time.Unix(100000, 0)
			var input []Device
			m := newMonitor(testReader(func(context.Context) ([]Device, error) {
				return input, nil
			}), func() time.Time { return now }, source)
			poll := func(flags string, seconds, want int) {
				t.Helper()
				now = now.Add(2 * time.Second)
				rack := Device{ID: "rack", Flags: flags, State: state(flags)}
				if seconds >= 0 {
					rack.Runtime = &seconds
				}
				desk := 900
				input = []Device{rack, {ID: "desk", Flags: "OL", State: "online", Runtime: &desk}}
				if err := m.Poll(t.Context()); err != nil {
					t.Fatal(err)
				}
				devices := m.Snapshot().Devices
				if devices[0].Runtime != rack.Runtime || devices[1].RuntimeReference == nil || *devices[1].RuntimeReference != desk {
					t.Fatalf("live runtime or other UPS changed: %+v", devices)
				}
				ref := devices[0].RuntimeReference
				if ref == nil {
					if want != 0 {
						t.Fatalf("%s %d: missing reference, want %d", flags, seconds, want)
					}
				} else if *ref != want || want == 0 {
					t.Fatalf("%s %d: reference %d, want %d (0 means absent)", flags, seconds, *ref, want)
				}
			}
			poll("OB", 700, 0)
			poll("OL", 1600, 1600)
			poll("OL", 1620, 1620)
			poll("OL", 3600, 1620)
			poll("OB DISCHRG", 1080, 1620)
			poll("OB", -1, 1620)
			poll("OB", 2100, 1620)
			poll("OB LB", 120, 1620)
			poll("OL CHRG", 200, 200)
			poll("OB", 170, 200)
			now = now.Add(freshWindow)
			poll("OB", 150, 0)
			poll("OL", 500, 500)
			poll("OL OB", 600, 0)
			poll("OB", 100, 0)
			poll("OL", 0, 0)
			poll("OL", -1, 0)
		})
	}
}

func TestDriverVersions(t *testing.T) {
	d := Device{}
	for _, k := range []string{"driver.version", "driver.version.internal", "driver.parameter.password"} {
		d.addReportedVariable(k, "2.8.3")
	}
	if len(d.Details) != 2 || d.Details["driver.version"] != "2.8.3" || d.Details["driver.version.internal"] != "2.8.3" {
		t.Fatal(d.Details)
	}
}
