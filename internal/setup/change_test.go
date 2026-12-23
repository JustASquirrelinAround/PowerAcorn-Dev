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

func TestChangeManagedGroup(t *testing.T) {
	for _, fail := range []bool{false, true} {
		s, req := nativeFixture(t)
		usbFixture(t, s, "1-3", "0764", "0601", "New")
		old := config(t, s, "ups.conf")
		run := s.Run
		removed := false
		started := false
		s.Run = func(ctx context.Context, args ...string) (string, error) {
			u := args[len(args)-1]
			if isDriverUnit(u) {
				switch args[0] {
				case "show":
					if (u != driverUnit(req.Identifier) && !started) || removed && u == driverUnit(req.Identifier) {
						return "inactive", nil
					}
				case "start":
					if fail {
						return "", errors.New("driver failed")
					}
					started = true
					return "", nil
				case "stop":
					if u == driverUnit(req.Identifier) {
						removed = true
					} else {
						started = false
					}
					return "", nil
				}
			}
			return run(ctx, args...)
		}
		review := s.Handle(t.Context(), Request{Operation: USBReview})
		if !review.Ready || len(review.Devices) != 1 || review.Devices[0].ID != "0764:0601" {
			t.Fatal(review)
		}
		add := Request{Operation: USBAdd, Identifier: req.Identifier, Device: "0764:0601"}
		added := s.Handle(t.Context(), add)
		if fail {
			if added.Ready || config(t, s, "ups.conf") != old || !strings.Contains(added.Message, "restored") {
				t.Fatal(added)
			}
			continue
		}
		if !added.Ready || added.Identifier == req.Identifier || !strings.HasPrefix(config(t, s, "ups.conf"), old) {
			t.Fatal(added)
		}
		if s.Handle(t.Context(), add).Ready {
			t.Fatal("stale add")
		}
		remove := Request{Operation: USBRemove, Identifier: req.Identifier, Additional: []string{added.Identifier}}
		if got := s.Handle(t.Context(), remove); !got.Ready || strings.Contains(config(t, s, "ups.conf"), req.Identifier) {
			t.Fatal(got)
		}
		if result := s.Handle(t.Context(), Request{Operation: ResetPreview}); !result.Ready || result.Identifier != added.Identifier {
			t.Fatal(result)
		}
		if s.Handle(t.Context(), Request{Operation: USBRemove, Identifier: added.Identifier}).Ready {
			t.Fatal("removed last device")
		}
		if x := s.Handle(t.Context(), Request{Operation: NativeApply, Identifier: added.Identifier}); !x.Ready {
			t.Fatal(x)
		}
		if s.Handle(t.Context(), Request{Operation: USBReview}).Ready {
			t.Fatal("changed a protected setup")
		}
	}
}

func missingScenarios(operation string) []string {
	if operation == USBAdd {
		return []string{"missing", "unsafe"}
	}
	return nil
}

// Simulate a process exit by unwinding at each service boundary without
// invoking the helper's normal rollback. Reopen only the durable journal.
func TestUSBChangeInterruption(t *testing.T) {
	for _, operation := range []string{USBAdd, USBRemove} {
		for _, point := range append([]string{"intent", "driver", "reload", "baseline", "drift"}, missingScenarios(operation)...) {
			t.Run(operation+"/"+point, func(t *testing.T) {
				s, req := nativeFixture(t)
				usbFixture(t, s, "1-3", "0764", "0601", "New")
				run := s.Run
				active := map[string]bool{driverUnit(req.Identifier): true}
				cut := ""
				var captured []byte
				journal := filepath.Join(s.Backups, intentFile)
				s.Run = func(ctx context.Context, args ...string) (string, error) {
					unit := args[len(args)-1]
					if cut != "" {
						if data, e := os.ReadFile(journal); e == nil {
							captured = data
							if cut == "intent" || (cut == "driver" && args[0] == "start") || ((cut == "reload" || cut == "drift") && args[0] == "reload") {
								panic("interrupted")
							}
						}
					}
					if isDriverUnit(unit) {
						switch args[0] {
						case "show":
							if args[1] == "--property=ActiveState" && !active[unit] {
								return "inactive", nil
							}
						case "start":
							active[unit] = true
							return "", nil
						case "stop":
							active[unit] = false
							if cut == "driver" {
								panic("interrupted")
							}
							return "", nil
						}
					}
					return run(ctx, args...)
				}
				request := Request{Operation: USBAdd, Identifier: req.Identifier, Device: "0764:0601"}
				if operation == USBRemove {
					added := s.Handle(t.Context(), request)
					if !added.Ready {
						t.Fatal(added)
					}
					request = Request{Operation: USBRemove, Identifier: req.Identifier, Additional: []string{added.Identifier}}
				}
				before := config(t, s, "ups.conf")
				cut = point
				missing := point == "missing" || point == "unsafe"
				if missing {
					cut = "driver"
				}
				func() {
					defer func() {
						if r := recover(); r != "interrupted" {
							t.Fatalf("unexpected interruption %v", r)
						}
					}()
					result := s.Handle(t.Context(), request)
					if point != "baseline" || !result.Ready {
						t.Fatal(result)
					}
					if err := os.WriteFile(journal, captured, 0600); err != nil {
						t.Fatal(err)
					}
					panic("interrupted")
				}()
				cut = ""
				status := s.Handle(t.Context(), Request{Operation: SetupStatus})
				if status.Health == nil || status.Health.ChangePending != operation || status.Health.Setup != "interrupted" {
					t.Fatal(status)
				}
				if s.Handle(t.Context(), Request{Operation: USBReview}).Ready {
					t.Fatal("accepted overlapping setup")
				}
				if point == "drift" {
					if err := os.WriteFile(filepath.Join(s.Config, "ups.conf"), []byte("# operator edit"), 0600); err != nil {
						t.Fatal(err)
					}
				}
				if missing {
					previous := s.Run
					s.Run = func(ctx context.Context, args ...string) (string, error) {
						if args[0] == "start" {
							return "", errors.New("not attached")
						}
						return previous(ctx, args...)
					}
					if point == "missing" {
						read := s.ReadUPS
						s.ReadUPS = func(ctx context.Context, _ []string) (monitor.Snapshot, error) {
							return read(ctx, []string{req.Identifier})
						}
					}
				}
				result := s.Handle(t.Context(), Request{Operation: Recover, Identifier: status.Identifier, Additional: status.Additional})
				if point == "drift" {
					if result.Ready || config(t, s, "ups.conf") != "# operator edit" {
						t.Fatal(result)
					}
					return
				}
				if point == "unsafe" {
					if result.Ready || config(t, s, "ups.conf") == before {
						t.Fatal("rolled back with readings for added UPS", result)
					}
					return
				}
				issue := "setup-completed"
				if operation == USBAdd && (point == "intent" || missing) {
					issue = "addition-reverted"
				}
				if !result.Ready || result.Issue != issue {
					t.Fatal(result)
				}
				if (before == config(t, s, "ups.conf")) != (missing || point == "intent" || operation == USBRemove && point == "driver") {
					t.Fatal("unexpected USB membership")
				}
				if intent, err := s.pendingIntent(); intent != nil || err != nil {
					t.Fatal(intent, err)
				}
				if state, _ := s.configurationStatus(); state != "matching" {
					t.Fatal(state)
				}
				if !s.Handle(t.Context(), Request{Operation: USBReview}).Ready {
					t.Fatal("setup stayed blocked")
				}
			})
		}
	}
}

func TestUSBAddRollbackConfirmsWatcherDriverStopped(t *testing.T) {
	s, req := nativeFixture(t)
	usbFixture(t, s, "1-3", "0764", "0601", "New")
	run := s.Run
	watcherRunning, stopRequested := false, false
	s.Run = func(ctx context.Context, args ...string) (string, error) {
		unit := args[len(args)-1]
		if isDriverUnit(unit) && unit != driverUnit(req.Identifier) {
			switch args[0] {
			case "show":
				if watcherRunning {
					return "active", nil
				}
				return "inactive", nil
			case "start":
				watcherRunning = true
				return "", errors.New("concurrent enumeration")
			case "stop":
				stopRequested = true
				return "", nil // A successful command alone does not prove inactivity.
			}
		}
		return run(ctx, args...)
	}
	result := s.Handle(t.Context(), Request{Operation: USBAdd, Identifier: req.Identifier, Device: "0764:0601"})
	intent, err := s.pendingIntent()
	if err != nil || intent == nil || !stopRequested || result.Ready || result.Issue != "rollback" || !strings.Contains(config(t, s, "ups.conf"), "0764") {
		t.Fatal(result, intent, err)
	}
}

func TestTuneDriver(t *testing.T) {
	for _, fail := range []bool{false, true} {
		s, req := nativeFixture(t)
		run := s.Run
		stopped := false
		old := config(t, s, "ups.conf")
		s.Run = func(ctx context.Context, args ...string) (string, error) {
			if args[len(args)-1] == driverUnit(req.Identifier) {
				switch args[0] {
				case "show":
					if stopped {
						return "inactive", nil
					}
				case "stop":
					stopped = true
					return "", nil
				case "start":
					if fail && strings.Contains(config(t, s, "ups.conf"), "pollinterval") {
						return "", errors.New("failed")
					}
					stopped = false
					return "", nil
				}
			}
			return run(ctx, args...)
		}
		req.Operation = USBTune
		req.Additional = []string{""}
		req.Device = "5\n driver = bad"
		if s.Handle(t.Context(), req).Ready || config(t, s, "ups.conf") != old {
			t.Fatal("unsafe option")
		}
		req.Device = "5"
		result := s.Handle(t.Context(), req)
		if result.Ready == fail || stopped {
			t.Fatal(result)
		}
		if fail {
			if config(t, s, "ups.conf") != old {
				t.Fatal("rollback failed")
			}
			continue
		}
		review := s.Handle(t.Context(), Request{Operation: USBReview})
		if review.Drivers[req.Identifier].Poll != "5" || !strings.Contains(config(t, s, "ups.conf"), "pollinterval = 5") {
			t.Fatal(review)
		}
		if s.Handle(t.Context(), req).Ready {
			t.Fatal("accepted stale review")
		}
		req.Device = ""
		req.Additional = []string{"5"}
		if res := s.Handle(t.Context(), req); !res.Ready || config(t, s, "ups.conf") != old {
			t.Fatal(res)
		}
	}
}
