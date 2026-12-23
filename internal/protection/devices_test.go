package protection

import (
	"poweracorn/internal/monitor"
	"testing"
)

func TestDeviceThresholds(t *testing.T) {
	charge, runtime := 31, 180
	d := monitor.Device{State: "on battery", Flags: "OB DISCHRG LB", Charge: &charge, Runtime: &runtime}
	for _, tt := range []struct {
		threshold Threshold
		want      bool
	}{
		{Threshold{"charge", 31}, true}, {Threshold{"charge", 30}, false},
		{Threshold{"runtime", 3}, true}, {Threshold{"runtime", 2}, false},
		{Threshold{"time-on-battery", 4}, true}, {Threshold{"time-on-battery", 5}, false},
		{Threshold{"low-battery", 0}, true}, {Threshold{"unknown", 0}, false},
		{Threshold{"charge", 101}, false}, {Threshold{"runtime", 0}, false},
	} {
		if tt.threshold.Met(d, 240) != tt.want {
			t.Errorf("unexpected result for %+v", tt.threshold)
		}
		for _, bad := range []monitor.Device{
			{}, {State: "online", Flags: "OL LB"}, {State: "on battery", Flags: "OB OL LB"},
			{State: "on battery", Flags: "OB LB", Quality: monitor.DeviceStale},
			{State: "on battery", Flags: "OB LB", Quality: monitor.DriverDisconnected},
		} {
			bad.Charge, bad.Runtime = &charge, &runtime
			if tt.threshold.Met(bad, 240) {
				t.Errorf("triggered on %+v", bad)
			}
		}
	}
	for _, threshold := range []Threshold{{"charge", 31}, {"runtime", 3}, {"low-battery", 0}} {
		if threshold.Met(monitor.Device{State: "on battery", Flags: "OB"}, 240) {
			t.Error("missing reading")
		}
	}
}

func TestEditableDeviceCommand(t *testing.T) {
	for _, v := range []string{"/sbin/poweroff", "sudo -n /usr/syno/sbin/synopoweroff", "/opt/my-nas/stop --now"} {
		if !ValidCommand(v) {
			t.Error(v)
		}
	}
	for _, v := range []string{"", "a;b", "a\nb", "a | b", "$(whoami)"} {
		if ValidCommand(v) {
			t.Error(v)
		}
	}
}
