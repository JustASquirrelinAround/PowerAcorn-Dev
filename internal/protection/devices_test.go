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
		{Threshold{Trigger: "charge", Limit: 31}, true}, {Threshold{Trigger: "charge", Limit: 30}, false},
		{Threshold{Trigger: "runtime", Limit: 3}, true}, {Threshold{Trigger: "runtime", Limit: 2}, false},
		{Threshold{Trigger: "time-on-battery", Limit: 4}, true}, {Threshold{Trigger: "time-on-battery", Limit: 5}, false},
		{Threshold{Trigger: "low-battery", Limit: 0}, true}, {Threshold{Trigger: "unknown", Limit: 0}, false},
		{Threshold{Trigger: "charge", Limit: 101}, false}, {Threshold{Trigger: "runtime", Limit: 0}, false},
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
	for _, threshold := range []Threshold{{Trigger: "charge", Limit: 31}, {Trigger: "runtime", Limit: 3}, {Trigger: "low-battery", Limit: 0}} {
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

func TestSecondaryTriggerValidation(t *testing.T) {
	v := Threshold{Trigger: "runtime", Limit: 8, SecondaryTrigger: "time-on-battery", SecondaryLimit: 3}
	d := monitor.Device{Flags: "OB", State: "on battery"}
	if !v.UsesTimer() || !v.Met(d, 180) || v.Met(d, 179) {
		t.Fatal(v)
	}
	for _, flag := range []string{"OB FSD", "OL", "OB NOCOMM", "OB OL", ""} {
		d.Flags = flag
		if v.Met(d, 180) {
			t.Fatal(flag)
		}
	}
	for _, invalid := range []Threshold{
		{Trigger: "runtime", Limit: 8, SecondaryTrigger: "runtime", SecondaryLimit: 9},
		{Trigger: "runtime", Limit: 8, SecondaryLimit: 30},
		{Trigger: "runtime", Limit: 8, SecondaryTrigger: "charge", SecondaryLimit: 101},
		{Trigger: "runtime", Limit: 8, SecondaryTrigger: "watts", SecondaryLimit: 10},
	} {
		if invalid.Valid() {
			t.Fatal(invalid)
		}
	}
}
