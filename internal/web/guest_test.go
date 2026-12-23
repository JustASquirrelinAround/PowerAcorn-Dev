package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"poweracorn/internal/buildinfo"
	"poweracorn/internal/monitor"
)

func TestGuestMonitor(t *testing.T) {
	charge, runtime, reference, load, voltage := 82, 985, 1620, 24.5, 122.2
	snap := monitor.Snapshot{Source: "nut", Quality: "fresh", Sampled: time.Now().UTC(), Devices: []monitor.Device{
		{ID: "private-rack", State: "on battery", Flags: "OB LB", Charge: &charge, Runtime: &runtime, RuntimeReference: &reference, Load: &load, Voltage: &voltage,
			Details: map[string]string{"ups.model": "private-model"}, StableUtility: &runtime, OnBatteryTime: &runtime,
			Readings: map[string]float64{"ups.temperature": 33.1, "output.current": 2.2, "battery.current": -1.4, "private-value": 10}},
	}}
	s, session := installedFixture(t, &snap)
	for _, tc := range []struct {
		path, wantText string
	}{
		{"/", `data-mode="guest" data-version="` + buildinfo.Version() + `"`},
		{"/sign-in", "Administrator password"},
	} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, installedRequest("GET", tc.path, "", nil, nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), tc.wantText) || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s returned %d without expected page", tc.path, w.Code)
		}
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, installedRequest("GET", guestSnapshotPath, "", nil, nil))
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	assertGuestReadings(t, w.Body.String())

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.read = func(context.Context) (monitor.Snapshot, error) {
		cancel()
		return snap, nil
	}
	stream := streamRecorder{httptest.NewRecorder()}
	s.ServeHTTP(stream, installedRequest("GET", guestEventsPath, "", nil, nil).WithContext(ctx))
	if stream.Code != 200 || !stream.Flushed {
		t.Fatal("guest stream did not flush", stream.Code)
	}
	assertGuestReadings(t, strings.TrimSpace(strings.TrimPrefix(stream.Body.String(), "data: ")))

	full := httptest.NewRecorder()
	s.ServeHTTP(full, installedRequest("GET", "/api/v1/snapshot", "", session, nil))
	if full.Code != 200 || !strings.Contains(full.Body.String(), "private-rack") {
		t.Fatal("guest projection affected the signed-in snapshot")
	}
	for _, path := range []string{"/api/v1/snapshot", "/api/v1/events", "/api/v1/history", "/api/v1/ups-names",
		"/api/v1/ups-inventory", "/api/v1/nut-import", "/api/v1/ups-setup", resetSetupPath, settingsPath, backupPath,
		restorePath, integrationAdminPath, integrationSnapshotPath, integrationMetricsPath, credentialChangePath} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, installedRequest("GET", path, "", nil, nil))
		if w.Code != 401 {
			t.Errorf("guest reached %s with status %d", path, w.Code)
		}
	}
}

func assertGuestReadings(t *testing.T, data string) {
	t.Helper()
	var got monitor.Snapshot
	if strings.Contains(data, "private-") || json.Unmarshal([]byte(data), &got) != nil ||
		got.Quality != "fresh" || got.Sampled.IsZero() || len(got.Devices) != 1 {
		t.Fatalf("unexpected guest readings %s", data)
	}
	device := got.Devices[0]
	if device.ID != "UPS 1" || device.State != "on battery" || device.Flags != "OB LB" || device.Charge == nil || *device.Charge != 82 ||
		device.Runtime == nil || *device.Runtime != 985 || device.RuntimeReference == nil || *device.RuntimeReference != 1620 ||
		device.Load == nil || device.Voltage == nil || device.Details != nil || device.StableUtility != nil || device.OnBatteryTime != nil ||
		len(device.Readings) != 3 || device.Readings["ups.temperature"] != 33.1 || device.Readings["output.current"] != 2.2 ||
		device.Readings["battery.current"] != -1.4 {
		t.Fatalf("unexpected guest device %+v", device)
	}
}

func TestGuestAndMetricsKeepOnlyCurrentDeviceReadings(t *testing.T) {
	charge := 80
	snap := monitor.Snapshot{Source: "nut", Quality: "fresh", Sampled: time.Now().UTC(), Devices: []monitor.Device{
		{ID: "private-rack", State: "online", Flags: "OL CHRG", Charge: &charge},
		{ID: "private-desk", State: "on battery", Quality: monitor.DriverDisconnected, Flags: "OB", Charge: &charge},
		{ID: "private-shelf", State: "on battery", Flags: "OB LB"},
		{ID: "private-lab", State: "unknown", Flags: "OL OB VENDOR"},
	}}
	guest := guestSnapshot(snap)
	if len(guest.Devices) != 4 || guest.Devices[0].ID != "UPS 1" || guest.Devices[0].Quality != monitor.DriverDisconnected ||
		guest.Devices[0].Charge != nil || guest.Devices[0].Flags != "" || guest.Devices[0].State != "unknown" ||
		guest.Devices[2].ID != "UPS 3" || guest.Devices[2].Charge == nil {
		t.Fatal(guest)
	}
	w := httptest.NewRecorder()
	writeMetrics(w, snap)
	metrics := w.Body.String()
	if !strings.Contains(metrics, `poweracorn_ups_fresh{ups="private-desk"} 0`) ||
		!strings.Contains(metrics, `poweracorn_ups_fresh{ups="private-rack"} 1`) ||
		!strings.Contains(metrics, `poweracorn_ups_battery_charge_percent{ups="private-rack"} 80`) ||
		!strings.Contains(metrics, `poweracorn_ups_on_battery{ups="private-rack"} 0`) ||
		!strings.Contains(metrics, `poweracorn_ups_on_battery{ups="private-shelf"} 1`) ||
		!strings.Contains(metrics, `poweracorn_ups_low_battery{ups="private-shelf"} 1`) ||
		!strings.Contains(metrics, `poweracorn_ups_low_battery{ups="private-rack"} 0`) ||
		!strings.Contains(metrics, `poweracorn_ups_status{ups="private-shelf",flag="LB"} 1`) ||
		!strings.Contains(metrics, `poweracorn_ups_status{ups="private-rack",flag="LB"} 0`) ||
		strings.Contains(metrics, `poweracorn_ups_on_battery{ups="private-lab"}`) ||
		strings.Contains(metrics, `poweracorn_ups_status{ups="private-desk"`) ||
		strings.Contains(metrics, `poweracorn_ups_low_battery{ups="private-desk"}`) ||
		strings.Contains(metrics, "VENDOR") ||
		strings.Contains(metrics, `poweracorn_ups_battery_charge_percent{ups="private-desk"}`) {
		t.Fatal(metrics)
	}
}

func TestGuestAccessIsInstalledReadOnlyHTTPS(t *testing.T) {
	demo, _ := fixture()
	for _, path := range []string{guestSnapshotPath, guestEventsPath} {
		w := httptest.NewRecorder()
		demo.ServeHTTP(w, installedRequest("GET", path, "", nil, nil))
		if w.Code != http.StatusNotFound {
			t.Fatalf("simulator served %s with status %d", path, w.Code)
		}
	}
	s, _ := installedFixture(t, &monitor.Snapshot{})
	for _, request := range []struct {
		method, url string
		want        int
	}{
		{"GET", "https://other.invalid" + guestSnapshotPath, 403},
		{"GET", "http://" + Host + guestSnapshotPath, 403},
		{"POST", "https://" + Host + guestSnapshotPath, 405},
		{"POST", "https://" + Host + guestEventsPath, 405},
	} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(request.method, request.url, nil))
		if w.Code != request.want {
			t.Errorf("%s %s returned %d", request.method, request.url, w.Code)
		}
	}
}
