package setup

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"poweracorn/internal/monitor"
)

func usbFixture(t *testing.T, s Service, port, vendor, product, serial string) {
	t.Helper()
	for _, name := range []string{port, port + ":1.0"} {
		if err := os.MkdirAll(filepath.Join(s.USB, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for file, value := range map[string]string{port + "/idVendor": vendor, port + "/idProduct": product, port + "/serial": serial, port + ":1.0/bInterfaceClass": "03"} {
		if err := os.WriteFile(filepath.Join(s.USB, file), []byte(value+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func matchingPair(t *testing.T) (Service, Request) {
	t.Helper()
	s := fixture(t)
	usbFixture(t, s, "1-2", "051d", "0002", "First_Unit")
	usbFixture(t, s, "1-3", "051d", "0002", "Second-Unit")
	scan := s.Handle(t.Context(), Request{})
	data, _ := json.Marshal(scan)
	if len(scan.Devices) != 2 || strings.Contains(string(data), "Unit") || !strings.Contains(scan.Devices[0].Label, "1-2") || scan.Devices[0].ID == scan.Devices[1].ID {
		t.Fatal("ambiguous or exposed serial")
	}
	return s, Request{Device: scan.Devices[1].ID, Additional: []string{scan.Devices[0].ID}}
}

func TestUSBSameModelReviewAndFullReset(t *testing.T) {
	s, req := matchingPair(t)
	ctx := t.Context()
	original := config(t, s, "ups.conf")
	installed := s.Handle(ctx, req)
	if !installed.Ready || len(installed.Additional) != 1 || installed.Identifier == installed.Additional[0] {
		t.Fatal(installed)
	}
	text := config(t, s, "ups.conf")
	for _, section := range []string{"[" + installed.Identifier + "]", `serial = "^Second-Unit$"`, "[" + installed.Additional[0] + "]", `serial = "^First_Unit$"`} {
		_, rest, ok := strings.Cut(text, section)
		if !ok {
			t.Fatal("missing or misordered section")
		}
		text = rest
	}
	review := s.Handle(ctx, Request{Operation: ResetPreview})
	if !review.Ready || review.Identifier != installed.Identifier || !slices.Equal(review.Additional, installed.Additional) {
		t.Fatal(review)
	}
	reset := Request{Operation: ResetApply, Identifier: review.Identifier}
	if s.Handle(ctx, reset).Ready {
		t.Fatal("accepted incomplete group")
	}
	reset.Additional = review.Additional
	read := s.ReadUPS
	s.ReadUPS = func(ctx context.Context, ids []string) (monitor.Snapshot, error) {
		snap, err := read(ctx, ids)
		snap.Devices[1].State = "on battery"
		snap.Devices[1].Flags = "OB"
		return snap, err
	}
	if s.Handle(ctx, reset).Ready {
		t.Fatal("reset on battery")
	}
	s.ReadUPS = read
	run := s.Run
	stopped := false
	s.Run = func(ctx context.Context, args ...string) (string, error) {
		if args[0] == "stop" {
			stopped = true
			if !slices.Equal(args, []string{"stop", serverUnit, driverUnit(installed.Identifier), driverUnit(installed.Additional[0])}) {
				t.Fatal(args)
			}
			return "", nil
		}
		return run(ctx, args...)
	}
	if result := s.Handle(ctx, reset); !result.Ready || !stopped || config(t, s, "ups.conf") != original {
		t.Fatal(result)
	}
}

func TestUSBRejectsAmbiguousAndStaleSelection(t *testing.T) {
	for _, serial := range []string{"", "first_unit", " trailing ", "extra\n", `a.*`, "X\n[another]", "bad\"value", strings.Repeat("x", 65)} {
		s, req := matchingPair(t)
		usbFixture(t, s, "1-3", "051d", "0002", serial)
		scan := s.Handle(t.Context(), Request{})
		if len(scan.Devices) != 0 || scan.Issue != "ambiguous-usb" || s.Handle(t.Context(), req).Ready || s.Handle(t.Context(), Request{Device: "051d:0002"}).Ready {
			t.Fatal("accepted unsafe selection")
		}
	}
	s, req := matchingPair(t)
	usbFixture(t, s, "1-3", "051d", "0002", "Replacement")
	if s.Handle(t.Context(), req).Ready {
		t.Fatal("accepted replaced hardware")
	}
	req.Device = req.Additional[0]
	if s.Handle(t.Context(), req).Ready {
		t.Fatal("duplicate selection")
	}
}

func TestUSBGroupRollbackOnSecondDriverFailure(t *testing.T) {
	s, req := matchingPair(t)
	before := config(t, s, "ups.conf")
	run := s.Run
	var started, stopped []string
	s.Run = func(ctx context.Context, args ...string) (string, error) {
		switch args[0] {
		case "start":
			started = append(started, args[1])
			if len(started) == 2 {
				return "", errors.New("second driver failed")
			}
		case "stop":
			stopped = args[1:]
			return "", nil
		}
		return run(ctx, args...)
	}
	if result := s.Handle(t.Context(), req); result.Ready || result.Issue != "driver-start" || len(started) != 2 || !slices.Equal(started, stopped) || config(t, s, "ups.conf") != before || !strings.Contains(config(t, s, "nut.conf"), "MODE=none") {
		t.Fatal(result, started, stopped)
	}
}

func TestInterruptedUSBGroupRequiresAllUnits(t *testing.T) {
	for _, active := range []bool{false, true} {
		s, req := matchingPair(t)
		run := s.Run
		s.Run = func(ctx context.Context, args ...string) (string, error) {
			if args[0] == "start" || args[0] == "stop" {
				return "", errors.New("interrupted")
			}
			return run(ctx, args...)
		}
		if result := s.Handle(t.Context(), req); result.Issue != "rollback" {
			t.Fatal(result)
		}
		intent, err := s.pendingIntent()
		if err != nil || intent == nil || len(intent.Additional) != 1 {
			t.Fatal(err)
		}
		mixed := true
		s.Run = func(_ context.Context, args ...string) (string, error) {
			if args[0] != "show" {
				t.Fatal(args)
			}
			if args[3] == monitorUnit {
				return "inactive", nil
			}
			if mixed && args[3] == driverUnit(intent.Additional[0].ID) {
				return "active", nil
			}
			if active && !mixed {
				return "active", nil
			}
			return "inactive", nil
		}
		review := s.Handle(t.Context(), Request{Operation: SetupStatus})
		recover := Request{Operation: Recover, Identifier: review.Identifier}
		if s.Handle(t.Context(), recover).Ready {
			t.Fatal("partial review")
		}
		recover.Additional = review.Additional
		if s.Handle(t.Context(), recover).Ready {
			t.Fatal("mixed service states")
		}
		mixed = false
		if result := s.Handle(t.Context(), recover); !result.Ready || (result.Issue == "setup-completed") != active {
			t.Fatal(result)
		}
	}
}

func TestUSBGroupRequiresOneCompleteFreshSample(t *testing.T) {
	s := fixture(t)
	plan := usbPlan{{ID: "one"}, {ID: "two"}}
	read := s.ReadUPS
	for _, bad := range []string{"missing", "stale", "wrong source", "duplicate", "extra", "bad driver"} {
		s.ReadUPS = func(ctx context.Context, ids []string) (monitor.Snapshot, error) {
			snap, err := read(ctx, ids)
			switch bad {
			case "missing":
				snap.Devices = snap.Devices[:1]
			case "stale":
				snap.Quality = "stale"
			case "wrong source":
				snap.Source = "simulation"
			case "duplicate":
				snap.Devices[1].ID = "one"
			case "extra":
				snap.Devices = append(snap.Devices, monitor.Device{ID: "three"})
			case "bad driver":
				snap.Devices[1].Quality = "offline"
			}
			return snap, err
		}
		if s.verified(t.Context(), plan, false) {
			t.Fatal(bad)
		}
	}
}

func TestUSBGroupLimit(t *testing.T) {
	s := fixture(t)
	for port, product := range map[string]string{"1-3": "0003", "1-4": "0004", "1-5": "0005", "1-6": "0006"} {
		usbFixture(t, s, port, "051d", product, "")
	}
	req := Request{Device: "051d:0002", Additional: []string{"051d:0003", "051d:0004", "051d:0005", "051d:0006"}}
	if s.Handle(t.Context(), req).Ready {
		t.Fatal("configured more than four devices")
	}
	req.Additional = req.Additional[:3]
	result := s.Handle(t.Context(), req)
	if !result.Ready || len(result.Additional) != 3 {
		t.Fatal(result)
	}
	review := s.Handle(t.Context(), Request{Operation: ResetPreview})
	if !review.Ready || review.Identifier != result.Identifier || !slices.Equal(review.Additional, result.Additional) {
		t.Fatal(review)
	}
}

func TestRecoverLegacySingleUSBJournal(t *testing.T) {
	s, id := interruptedFixture(t, 2)
	path := filepath.Join(s.Backups, intentFile)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	legacy := strings.Replace(string(data), `"version":2`, `"version":1`, 1)
	if legacy == string(data) {
		t.Fatal("expected a version 2 journal")
	}
	if err = os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	result := s.Handle(t.Context(), Request{Operation: Recover, Identifier: id})
	if !result.Ready || result.Issue != "setup-restored" {
		t.Fatal(result)
	}
}

func TestExactDriverSelection(t *testing.T) {
	s := fixture(t)
	usbFixture(t, s, "1-3", "0665", "5161", "QX")
	usbFixture(t, s, "1-4", "0665", "1234", "Other")
	usbFixture(t, s, "1-5", "03f0", "1f08", "HP")
	usbFixture(t, s, "1-6", "0d9f", "00a2", "PowerCOM")
	scan := s.discover()
	if len(scan.devices) != 4 || !scan.drivers["0665:5161"].QX || scan.drivers["03f0:1f08"].QX {
		t.Fatal(scan.devices)
	}
	result := s.Handle(t.Context(), Request{Device: "0665:5161"})
	if !result.Ready || !strings.Contains(config(t, s, "ups.conf"), "driver = nutdrv_qx") {
		t.Fatal(result)
	}
	if preview := s.Handle(t.Context(), Request{Operation: ResetPreview}); !preview.Ready {
		t.Fatal(preview)
	}
	if (usbDriver{Vendor: "051d", Product: "0002", QX: true}).supported() {
		t.Fatal("invalid Qx selector")
	}
}

func TestEnumeratorStartsOtherDriverBeforeFirstStartFails(t *testing.T) {
	for _, reactivated := range []bool{false, true} {
		s, req := matchingPair(t)
		run := s.Run
		before := config(t, s, "ups.conf")
		var first, other string
		s.Run = func(ctx context.Context, args ...string) (string, error) {
			switch args[0] {
			case "start":
				first = args[1]
				return "", errors.New("driver failed")
			case "stop":
				if len(args) != 3 || args[1] != first || !isDriverUnit(args[2]) || args[2] == first {
					t.Fatal(args)
				}
				other = args[2]
				return "", nil
			case "is-active":
				if reactivated && args[1] == other {
					return "active", nil
				}
			}
			return run(ctx, args...)
		}
		result := s.Handle(t.Context(), req)
		if other == "" || result.Ready || (result.Issue == "rollback") != reactivated || (config(t, s, "ups.conf") == before) == reactivated {
			t.Fatal(result, other)
		}
	}
}
