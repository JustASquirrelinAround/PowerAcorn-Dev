package setup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"poweracorn/internal/monitor"
)

func fixture(t *testing.T) Service {
	t.Helper()
	root := t.TempDir()
	service := Service{owner: uint32(os.Geteuid()), Config: filepath.Join(root, "nut"),
		USB: filepath.Join(root, "usb"), Backups: filepath.Join(root, "backups"),
		Run: func(_ context.Context, args ...string) (string, error) {
			if len(args) == 4 && args[0] == "show" && args[1] == "--property=UnitFileState" {
				return "enabled", nil
			}
			if len(args) == 2 && (args[1] == serverUnit || args[1] == monitorUnit || isDriverUnit(args[1])) {
				switch args[0] {
				case "is-active":
					return "inactive", errors.New("not active")
				case "start":
					if args[1] != monitorUnit {
						return "", nil
					}
				}
			}
			t.Fatalf("unexpected unit operation %q", args)
			return "", nil
		}, ReadUPS: fixtureReadings(func(_ context.Context, id string) (monitor.Device, error) {
			return monitor.Device{ID: id, State: "online", Flags: "OL CHRG"}, nil
		}),
	}
	for _, path := range []string{service.Config, service.Backups, filepath.Join(service.USB, "1-2"), filepath.Join(service.USB, "1-2:1.0")} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range map[string]string{
		"nut/nut.conf": "# mode\nMODE=none\n", "nut/ups.conf": "# drivers\nmaxretry = 3\n", "nut/upsd.conf": "# local defaults\n",
		"nut/upsd.users": "# disabled\n", "usb/1-2/idVendor": "051d\n", "usb/1-2/idProduct": "0002\n", "usb/1-2:1.0/bInterfaceClass": "03\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return service
}

func isDriverUnit(unit string) bool {
	id, prefix := strings.CutPrefix(unit, "nut-driver@")
	id, suffix := strings.CutSuffix(id, ".service")
	return prefix && suffix && IsIdentifier(id)
}

func config(t *testing.T, s Service, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(s.Config, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestFreshUSBSetup(t *testing.T) {
	s := fixture(t)
	scan := s.Handle(t.Context(), Request{})
	if !scan.Ready || len(scan.Devices) != 1 || scan.Devices[0].ID != "051d:0002" {
		t.Fatal(scan)
	}
	if result := s.Handle(t.Context(), Request{Device: "051d:0003"}); result.Ready {
		t.Fatal("unknown hardware accepted")
	}
	result := s.Handle(t.Context(), Request{Device: "051d:0002"})
	if !result.Ready || !generatedID.MatchString(result.Identifier) {
		t.Fatal(result)
	}
	if got := config(t, s, "nut.conf"); got != "# mode\nMODE=netserver\n" {
		t.Fatal(got)
	}
	for _, setting := range []string{"maxretry = 3", "[" + result.Identifier + "]", "driver = usbhid-ups", "vendorid = 051d", "productid = 0002"} {
		if !strings.Contains(config(t, s, "ups.conf"), setting) {
			t.Fatal("missing", setting)
		}
	}
	if result := s.Handle(t.Context(), Request{Device: "051d:0002"}); result.Ready {
		t.Fatal("setup reapplied to configured host")
	}
}

func TestUSBSetupRestoresFilesWhenDriverFails(t *testing.T) {
	s := fixture(t)
	run := s.Run
	s.Run = func(ctx context.Context, args ...string) (string, error) {
		switch {
		case args[0] == "start" && isDriverUnit(args[1]):
			return "", errors.New("driver failed")
		case args[0] == "stop" && isDriverUnit(args[1]):
			return "", nil
		default:
			return run(ctx, args...)
		}
	}
	nut, ups := config(t, s, "nut.conf"), config(t, s, "ups.conf")
	result := s.Handle(t.Context(), Request{Device: "051d:0002"})
	if result.Ready || result.Issue != "driver-start" || !strings.Contains(result.Message, "could not start the USB HID driver") || !strings.Contains(result.Message, "settings were restored") {
		t.Fatal(result)
	}
	if config(t, s, "nut.conf") != nut || config(t, s, "ups.conf") != ups {
		t.Fatal("rollback lost original data")
	}
}

func TestUSBSetupRefusesExistingConfiguration(t *testing.T) {
	s := fixture(t)
	path := filepath.Join(s.Config, "upsd.conf")
	if err := os.WriteFile(path, []byte("LISTEN 192.168.1.2 3493\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if result := s.Handle(t.Context(), Request{Device: "051d:0002"}); result.Ready {
		t.Fatal("existing server accepted")
	}
}

func TestUSBSetupReportsServerFailureAfterDriverStarts(t *testing.T) {
	s := fixture(t)
	run := s.Run
	var operations []string
	var selectedDriver string
	s.Run = func(ctx context.Context, args ...string) (string, error) {
		operation := strings.Join(args, " ")
		if args[0] != "is-active" {
			operations = append(operations, operation)
		}
		switch {
		case args[0] == "start" && isDriverUnit(args[1]):
			selectedDriver = args[1]
			return run(ctx, args...)
		case operation == "start "+serverUnit:
			return "", errors.New("port in use")
		case operation == "stop "+serverUnit+" "+selectedDriver:
			return "", nil
		default:
			return run(ctx, args...)
		}
	}
	s.ReadUPS = fixtureReadings(func(context.Context, string) (monitor.Device, error) {
		t.Fatal("probed readings after server startup failed")
		return monitor.Device{}, nil
	})
	nut, ups := config(t, s, "nut.conf"), config(t, s, "ups.conf")
	result := s.Handle(t.Context(), Request{Device: "051d:0002"})
	if result.Ready || !strings.Contains(result.Message, "could not start its local server") {
		t.Fatal(result)
	}
	want := "start " + selectedDriver + ",start " + serverUnit + ",stop " + serverUnit + " " + selectedDriver
	if strings.Join(operations, ",") != want {
		t.Fatalf("operations = %v, want %s", operations, want)
	}
	if config(t, s, "nut.conf") != nut || config(t, s, "ups.conf") != ups {
		t.Fatal("rollback lost original data")
	}
}

func TestSetupStopsOnDrift(t *testing.T) {
	for _, scenario := range []string{"unknown monitor", "edited during verification", "monitor started during failure", "stop failed", "changed file mode"} {
		t.Run(scenario, func(t *testing.T) {
			s := fixture(t)
			run := s.Run
			started, stopped, monitorActive := false, false, false
			s.Run = func(ctx context.Context, args ...string) (string, error) {
				switch args[0] {
				case "is-active":
					if args[1] == monitorUnit {
						if scenario == "unknown monitor" {
							return "unknown", errors.New("unavailable")
						}
						if monitorActive {
							return "active", nil
						}
					}
				case "start":
					started = true
					switch scenario {
					case "monitor started during failure":
						monitorActive = true
					case "changed file mode":
						if err := os.Chmod(filepath.Join(s.Config, "ups.conf"), 0640); err != nil {
							t.Fatal(err)
						}
					case "edited during verification":
						return "", nil
					}
					return "", errors.New("startup failed")
				case "stop":
					stopped = true
					return "", errors.New("unable to stop")
				}
				return run(ctx, args...)
			}
			s.ReadUPS = fixtureReadings(func(_ context.Context, id string) (monitor.Device, error) {
				writeConfig(t, s, "upsd.conf", "# external change\n")
				return monitor.Device{ID: id, State: "online", Flags: "OL"}, nil
			})
			result := s.Handle(t.Context(), Request{Device: "051d:0002"})
			if result.Ready || stopped != (scenario == "stop failed") {
				t.Fatalf("unsafe result %+v, stopped=%t", result, stopped)
			}
			intent, err := s.pendingIntent()
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "unknown monitor" {
				if started || intent != nil || config(t, s, "nut.conf") != "# mode\nMODE=none\n" {
					t.Fatal("setup ran with unknown service state")
				}
				return
			}
			if intent == nil || !strings.Contains(config(t, s, "ups.conf"), intent.ID) || !strings.Contains(config(t, s, "nut.conf"), "MODE=netserver") {
				t.Fatal("lost staged files or recovery journal")
			}
		})
	}
}

func TestSetupWillNotStageUnreadableConfig(t *testing.T) {
	s := fixture(t)
	before := "#" + strings.Repeat("a", maxConfigBytes-2) + "\n"
	writeConfig(t, s, "ups.conf", before)
	if r := s.Handle(t.Context(), Request{Device: "051d:0002"}); r.Ready || !strings.Contains(r.Message, "size limit") || config(t, s, "ups.conf") != before {
		t.Fatal(r)
	}
}

func TestFirstSetupRefusesInDirectorySymlink(t *testing.T) {
	for _, name := range []string{"ups.conf", "nut.conf", "upsd.users", intentFile} {
		t.Run(name, func(t *testing.T) {
			s := fixture(t)
			dir := s.Config
			if name == intentFile {
				dir = s.Backups
			}
			path := filepath.Join(dir, name)
			if name != intentFile {
				if err := os.Rename(path, path+".other"); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(name+".other", path); err != nil {
				t.Fatal(err)
			}
			s.Run = func(context.Context, ...string) (string, error) {
				t.Fatal("service access after unsafe file")
				return "", nil
			}
			if r := s.Handle(t.Context(), Request{Device: "051d:0002"}); r.Ready {
				t.Fatal(r)
			}
			if _, err := os.Readlink(path); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func fixtureReadings(read func(context.Context, string) (monitor.Device, error)) func(context.Context, []string) (monitor.Snapshot, error) {
	return func(ctx context.Context, ids []string) (monitor.Snapshot, error) {
		snap := monitor.Snapshot{Source: "nut", Quality: "fresh"}
		for _, id := range ids {
			d, err := read(ctx, id)
			if err != nil {
				return monitor.Snapshot{}, err
			}
			snap.Devices = append(snap.Devices, d)
		}
		return snap, nil
	}
}
