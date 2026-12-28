package setup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"poweracorn/internal/monitor"
)

func interruptedFixture(t *testing.T, stagedCount int) (Service, string) {
	t.Helper()
	return stageInterrupted(t, fixture(t), stagedCount)
}

func stageInterrupted(t *testing.T, s Service, stagedCount int) (Service, string) {
	t.Helper()
	root, err := os.OpenRoot(s.Config)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	files, err := s.readConfigs(root)
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.reserveBackup(files[:2])
	if err != nil {
		t.Fatal(err)
	}
	if err := s.beginIntent(usbPlan{{ID: id, Vendor: "051d", Product: "0002"}}, files); err != nil {
		t.Fatal(err)
	}
	for i, data := range configuredFiles(files[0], files[1], usbPlan{{ID: id, Vendor: "051d", Product: "0002"}})[:stagedCount] {
		if err := s.replace(root, files[i], data); err != nil {
			t.Fatal(err)
		}
	}
	s.Run = func(_ context.Context, args ...string) (string, error) {
		if len(args) != 4 || args[0] != "show" {
			t.Fatalf("recovery tried to change a service: %q", args)
		}
		return "inactive", nil
	}
	return s, id
}

func TestInterruptedSetupRecoversEachFileBoundary(t *testing.T) {
	for stagedCount := range 3 {
		s, id := interruptedFixture(t, stagedCount)
		r := s.Handle(t.Context(), Request{Operation: SetupStatus})
		if !r.Ready || r.Health == nil || r.Health.Setup != "interrupted" || r.Identifier != id {
			t.Fatal(r)
		}
		if result := s.Handle(t.Context(), Request{Device: "051d:0002"}); result.Ready || result.Issue != "setup-interrupted" {
			t.Fatal(result)
		}
		if result := s.Handle(t.Context(), Request{Operation: Recover, Identifier: "cedar-river-12345678"}); result.Ready {
			t.Fatal("accepted a stale recovery request", result)
		}
		s.ReadUPS = fixtureReadings(func(context.Context, string) (monitor.Device, error) {
			t.Fatal("probed readings with all services inactive")
			return monitor.Device{}, errors.New("unused")
		})
		result := s.Handle(t.Context(), Request{Operation: Recover, Identifier: id})
		if !result.Ready || result.Issue != "setup-restored" ||
			config(t, s, "nut.conf") != "# mode\nMODE=none\n" || config(t, s, "ups.conf") != "# drivers\nmaxretry = 3\n" {
			t.Fatal(stagedCount, result)
		}
		if intent, err := s.pendingIntent(); err != nil || intent != nil {
			t.Fatal(intent, err)
		}
		if !s.Handle(t.Context(), Request{}).Ready {
			t.Fatal("restored configuration did not allow a new scan")
		}
	}
}

func TestInterruptedSetupLeavesRunningOrChangedServicesAlone(t *testing.T) {
	for _, tc := range []struct {
		name, monitorState, serverState, driverState string
		drift, readings, wantCompletion              bool
	}{
		{"new native monitor", "active", "active", "active", false, true, false},
		{"unknown native monitor", "unknown", "inactive", "inactive", false, false, false},
		{"changed settings", "inactive", "inactive", "inactive", true, false, false},
		{"server active only", "inactive", "active", "inactive", false, false, false},
		{"running without readings", "inactive", "active", "active", false, false, false},
		{"verified running setup", "inactive", "active", "active", false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, id := interruptedFixture(t, 2)
			if tc.drift {
				if err := os.WriteFile(filepath.Join(s.Config, "upsd.users"), []byte("# locally edited\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			ups, nut := config(t, s, "ups.conf"), config(t, s, "nut.conf")
			s.Run = func(_ context.Context, args ...string) (string, error) {
				if len(args) != 4 || args[0] != "show" {
					t.Fatalf("recovery tried to change a service: %q", args)
				}
				switch args[3] {
				case serverUnit:
					return tc.serverState, nil
				case monitorUnit:
					return tc.monitorState, nil
				case driverUnit(id):
					return tc.driverState, nil
				default:
					t.Fatal(args)
					return "", nil
				}
			}
			if !tc.readings {
				s.ReadUPS = fixtureReadings(func(context.Context, string) (monitor.Device, error) {
					return monitor.Device{}, errors.New("fixture offline")
				})
			}
			result := s.Handle(t.Context(), Request{Operation: Recover, Identifier: id})
			intent, err := s.pendingIntent()
			if result.Ready != tc.wantCompletion || (result.Issue == "setup-completed") != tc.wantCompletion ||
				err != nil || (intent == nil) != tc.wantCompletion || config(t, s, "ups.conf") != ups || config(t, s, "nut.conf") != nut {
				t.Fatal(result, intent, err)
			}
		})
	}
}

func TestManagedFileComparison(t *testing.T) {
	s := fixture(t)
	if state, _ := s.configurationStatus(); state != "untracked" {
		t.Fatal(state)
	}
	r := s.Handle(t.Context(), Request{Device: "051d:0002"})
	if !r.Ready {
		t.Fatal(r)
	}
	s.Run = func(_ context.Context, args ...string) (string, error) {
		if args[0] != "show" {
			t.Fatalf("unexpected service change %v", args)
		}
		return "inactive", nil
	}
	check := func(state string, changed ...string) {
		t.Helper()
		health := s.Handle(t.Context(), Request{Operation: SetupStatus}).Health
		if health == nil || health.Configuration != state || !slices.Equal(health.ChangedFiles, changed) {
			t.Fatalf("got %+v, want %s %v", health, state, changed)
		}
	}
	check("matching")
	writeConfig(t, s, "upsmon.conf", "# administrator edit\n")
	check("matching")
	original := config(t, s, "ups.conf")
	writeConfig(t, s, "ups.conf", original+"# extra\n")
	check("changed", "ups.conf")
	if err := os.Chmod(filepath.Join(s.Config, "nut.conf"), 0640); err != nil {
		t.Fatal(err)
	}
	check("changed", "ups.conf", "nut.conf")
	writeConfig(t, s, "ups.conf", original)
	check("changed", "nut.conf")
	if err := os.Remove(filepath.Join(s.Config, "ups.conf")); err != nil {
		t.Fatal(err)
	}
	check("changed", "ups.conf", "nut.conf")
	if err := os.Symlink("nut.conf", filepath.Join(s.Config, "ups.conf")); err != nil {
		t.Fatal(err)
	}
	check("unknown")
	if err := os.WriteFile(filepath.Join(s.Backups, baselineFile), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	check("unknown")
}

func TestRecoveredSetupTracksVerifiedFiles(t *testing.T) {
	s, id := interruptedFixture(t, 2)
	s.Run = func(_ context.Context, args ...string) (string, error) {
		if args[0] != "show" {
			t.Fatalf("unexpected service change %v", args)
		}
		if args[3] == monitorUnit {
			return "inactive", nil
		}
		return "active", nil
	}
	if r := s.Handle(t.Context(), Request{Operation: Recover, Identifier: id}); !r.Ready {
		t.Fatal(r)
	}
	if state, _ := s.configurationStatus(); state != "matching" {
		t.Fatal(state)
	}
}
