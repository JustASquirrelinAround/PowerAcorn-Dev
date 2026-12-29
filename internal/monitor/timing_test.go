package monitor

import "testing"

func TestDriverTimingReadings(t *testing.T) {
	d := Device{}
	for k, v := range map[string]string{"driver.version.data": "CyberPower HID 0.8", "ups.delay.start": "30", "ups.delay.shutdown": "20", "ups.mfr": "CPS"} {
		if !reportedKey(k) {
			t.Fatal(k)
		}
		d.addReportedVariable(k, v)
		if d.Details[k] != v {
			t.Fatal(d)
		}
	}
	for _, v := range []string{"-1", "NaN", "10.1", "2147483648", "0s"} {
		d.addReportedVariable("ups.delay.start", v)
		if d.Details["ups.delay.start"] != "30" {
			t.Fatal(v)
		}
	}
	if reportedKey("driver.parameter.offdelay") || len(ElectricalReadings(map[string]float64{"ups.delay.start": 5})) != 0 {
		t.Fatal("driver settings in public readings")
	}
}
