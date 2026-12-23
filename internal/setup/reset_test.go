package setup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"poweracorn/internal/monitor"
)

func managedFixture(t *testing.T, legacy bool) (Service, string, []string) {
	t.Helper()
	s := fixture(t)
	before := []string{config(t, s, "ups.conf"), config(t, s, "nut.conf")}
	if !legacy {
		result := s.Handle(t.Context(), Request{Device: "051d:0002"})
		if !result.Ready {
			t.Fatal(result)
		}
		return s, result.Identifier, before
	}
	dir := filepath.Join(s.Backups, "before-usb-123456789")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ups.conf"), []byte(before[0]), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "nut.conf"), []byte(before[1]), 0600); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, s, "ups.conf", before[0]+"\n[poweracorn]\n    driver = usbhid-ups\n    port = auto\n    vendorid = 051d\n    productid = 0002\n")
	writeConfig(t, s, "nut.conf", "# mode\nMODE=netserver\n")
	return s, legacyIdentifier, before
}

func writeConfig(t *testing.T, s Service, name, data string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(s.Config, name), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestStartOverRestoresLegacyAndGeneratedSetup(t *testing.T) {
	for _, tc := range []struct {
		label  string
		legacy bool
	}{{"legacy", true}, {"generated", false}} {
		t.Run(tc.label, func(t *testing.T) {
			s, id, before := managedFixture(t, tc.legacy)
			priorConfig := config(t, s, "ups.conf")
			run := s.Run
			var stops []string
			s.Run = func(ctx context.Context, args ...string) (string, error) {
				if args[0] == "stop" {
					stops = append(stops, strings.Join(args[1:], " "))
					return "", nil
				}
				return run(ctx, args...)
			}
			if result := s.Handle(t.Context(), Request{Operation: ResetPreview}); !result.Ready || result.Identifier != id || len(stops) > 0 {
				t.Fatal(result, stops)
			}
			result := s.Handle(t.Context(), Request{Operation: ResetApply, Identifier: id})
			if !result.Ready || !slices.Equal(stops, []string{serverUnit + " " + driverUnit(id)}) {
				t.Fatal(result, stops)
			}
			if config(t, s, "ups.conf") != before[0] || config(t, s, "nut.conf") != before[1] {
				t.Fatal("original NUT configuration was not restored")
			}
			if state, _ := s.configurationStatus(); state != "untracked" {
				t.Fatal(state)
			}
			saved, err := filepath.Glob(filepath.Join(s.Backups, "before-reset-*", "ups.conf"))
			if err != nil || len(saved) != 1 {
				t.Fatal(saved, err)
			}
			if data, err := os.ReadFile(saved[0]); err != nil || string(data) != priorConfig {
				t.Fatal("missing pre-reset configuration", err)
			}
			if retry := s.Handle(t.Context(), Request{Operation: ResetApply, Identifier: id}); retry.Ready || len(stops) != 1 {
				t.Fatal("repeated reset", retry, stops)
			}
			if next := s.Handle(t.Context(), Request{Device: "051d:0002"}); !next.Ready || !generatedID.MatchString(next.Identifier) || next.Identifier == id {
				t.Fatal("new setup did not get a new ID", next)
			}
		})
	}
}

func TestStartOverRefusesUnsafeChangesAfterReview(t *testing.T) {
	for _, name := range []string{"changed files", "native monitor configured", "native monitor active", "on battery", "low battery", "no readings", "wrong identifier", "missing backup"} {
		t.Run(name, func(t *testing.T) {
			s, id, _ := managedFixture(t, true)
			if review := s.Handle(t.Context(), Request{Operation: ResetPreview}); !review.Ready {
				t.Fatal(review)
			}
			s.Run = func(_ context.Context, args ...string) (string, error) {
				if !slices.Equal(args, []string{"is-active", monitorUnit}) {
					t.Fatalf("unsafe change requested %v", args)
				}
				if name == "native monitor active" {
					return "active", nil
				}
				return "inactive", nil
			}
			switch name {
			case "changed files":
				writeConfig(t, s, "ups.conf", "# edited by operator\n"+config(t, s, "ups.conf"))
			case "native monitor configured":
				writeConfig(t, s, "upsmon.conf", "MONITOR poweracorn@localhost 1 test test primary\n")
			case "on battery":
				s.ReadUPS = fixtureReadings(func(_ context.Context, id string) (monitor.Device, error) {
					return monitor.Device{ID: id, State: "on battery", Flags: "OB"}, nil
				})
			case "low battery":
				s.ReadUPS = fixtureReadings(func(_ context.Context, id string) (monitor.Device, error) {
					return monitor.Device{ID: id, State: "online", Flags: "OL LB"}, nil
				})
			case "no readings":
				s.ReadUPS = fixtureReadings(func(context.Context, string) (monitor.Device, error) {
					return monitor.Device{}, errors.New("stale NUT data")
				})
			case "wrong identifier":
				id = "cedar-river-00000001"
			case "missing backup":
				if err := os.Rename(s.Backups, s.Backups+"-old"); err != nil {
					t.Fatal(err)
				}
			}
			before := config(t, s, "ups.conf")
			if result := s.Handle(t.Context(), Request{Operation: ResetApply, Identifier: id}); result.Ready || config(t, s, "ups.conf") != before {
				t.Fatal("start over changed an unsafe configuration", result)
			}
		})
	}
}

func TestStartOverRestartsMonitoringWhenStopFails(t *testing.T) {
	s, id, _ := managedFixture(t, false)
	var operations []string
	s.Run = func(_ context.Context, args ...string) (string, error) {
		if args[0] == "is-active" {
			return "inactive", nil
		}
		operations = append(operations, strings.Join(args, " "))
		if args[0] == "stop" {
			return "", errors.New("stop failed")
		}
		return "", nil
	}
	before := config(t, s, "ups.conf")
	result := s.Handle(t.Context(), Request{Operation: ResetApply, Identifier: id})
	want := []string{"stop " + serverUnit + " " + driverUnit(id), "start " + driverUnit(id), "start " + serverUnit}
	if result.Ready || !slices.Equal(operations, want) || config(t, s, "ups.conf") != before {
		t.Fatal(result, operations)
	}
}

func TestResetRefusesPermissionsChangedAfterSetup(t *testing.T) {
	s, id, _ := managedFixture(t, false)
	if err := os.Chmod(filepath.Join(s.Config, "nut.conf"), 0640); err != nil {
		t.Fatal(err)
	}
	if result := s.Handle(t.Context(), Request{Operation: ResetApply, Identifier: id}); result.Ready || !strings.Contains(result.Message, "verified setup") {
		t.Fatal(result)
	}
}

func TestResetRecoveryAtEveryBoundary(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		for _, stage := range []string{"stopped", "nut.conf", "ups.conf", "edited", "tampered", "active"} {
			t.Run(stage, func(t *testing.T) {
				s, id, original := managedFixture(t, legacy)
				run := s.Run
				// Simulate abrupt loss of the helper after its durable pre-stop write.
				interrupted := false
				s.Run = func(ctx context.Context, args ...string) (string, error) {
					if args[0] == "stop" {
						interrupted = true
						panic("stop")
					}
					return run(ctx, args...)
				}
				func() {
					defer func() {
						if recover() != "stop" {
							t.Fatal("missed journal")
						}
					}()
					s.Handle(t.Context(), Request{Operation: ResetApply, Identifier: id})
				}()
				if !interrupted {
					t.Fatal("never reached stop")
				}
				s.Run = func(_ context.Context, args ...string) (string, error) {
					if args[0] != "show" {
						t.Fatalf("unexpected operation %v", args)
					}
					if stage == "active" && args[len(args)-1] == monitorUnit {
						return "active", nil
					}
					return "inactive", nil
				}
				status := s.Handle(t.Context(), Request{Operation: SetupStatus})
				if !status.Health.ResetPending || status.Identifier != id {
					t.Fatal(status)
				}
				if stage != "stopped" {
					writeConfig(t, s, "nut.conf", original[1])
				}
				if stage == "ups.conf" {
					writeConfig(t, s, "ups.conf", original[0])
				}
				if stage == "edited" {
					writeConfig(t, s, "ups.conf", "# external")
				}
				if stage == "tampered" {
					intent, _ := s.pendingIntent()
					if err := os.WriteFile(filepath.Join(s.Backups, intent.ResetDir, "nut.conf"), nil, 0600); err != nil {
						t.Fatal(err)
					}
				}
				result := s.Handle(t.Context(), Request{Operation: Recover, Identifier: id})
				pending, err := s.pendingIntent()
				if err != nil {
					t.Fatal(err)
				}
				if stage == "edited" || stage == "active" || stage == "tampered" {
					if result.Ready || pending == nil {
						t.Fatal("unsafe recovery", result)
					}
					return
				}
				if !result.Ready || pending != nil || result.Identifier != id || config(t, s, "nut.conf") != original[1] || config(t, s, "ups.conf") != original[0] {
					t.Fatal(result, pending)
				}
			})
		}
	}
}
