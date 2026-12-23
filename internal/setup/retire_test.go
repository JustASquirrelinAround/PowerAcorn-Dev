package setup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"poweracorn/internal/monitor"
)

func TestRetireManagedMonitor(t *testing.T) {
	for _, scenario := range []string{"active", "enabled", "foreign", "client", "battery", "backup", "interrupted", "clean"} {
		t.Run(scenario, func(t *testing.T) {
			s, req := nativeFixture(t)
			users, conf := config(t, s, "upsd.users"), config(t, s, "upsmon.conf")
			if got := s.Handle(t.Context(), req); !got.Ready {
				t.Fatal(got)
			}
			req.Operation = RetireNative
			run := s.Run
			fail := scenario == "interrupted"
			s.Run = func(ctx context.Context, args ...string) (string, error) {
				if args[0] == "is-active" && args[1] == monitorUnit {
					return "inactive", nil
				}
				if args[0] == "show" && args[len(args)-1] == monitorUnit {
					if args[1] == "--property=UnitFileState" {
						if scenario == "enabled" {
							return "enabled", nil
						}
						return "disabled", nil
					}
					if scenario == "active" {
						return "active", nil
					}
					return "inactive", nil
				}
				if args[0] == "reload" && args[1] == serverUnit {
					if fail {
						return "", errors.New("failed reload")
					}
					return "", nil
				}
				if args[0] != "show" {
					t.Fatalf("unexpected service change %q", args)
				}
				return run(ctx, args...)
			}
			s.Logins = func(context.Context, string) (int, error) {
				if scenario == "client" {
					return 1, nil
				}
				return 0, nil
			}
			switch scenario {
			case "battery":
				s.ReadUPS = fixtureReadings(func(_ context.Context, id string) (monitor.Device, error) {
					return monitor.Device{ID: id, State: "on battery", Flags: "OB"}, nil
				})
			case "foreign":
				if err := os.WriteFile(filepath.Join(s.Config, "upsd.conf"), []byte("# external change"), 0640); err != nil {
					t.Fatal(err)
				}
			case "backup":
				paths, err := filepath.Glob(filepath.Join(s.Backups, "before-native-*", "upsmon.conf.sha256"))
				if err != nil || len(paths) != 1 || os.WriteFile(paths[0], []byte("changed"), 0600) != nil {
					t.Fatal(paths, err)
				}
			}
			priorUsers, priorConf := config(t, s, "upsd.users"), config(t, s, "upsmon.conf")
			result := s.Handle(t.Context(), req)
			if fail {
				if result.Ready || config(t, s, "upsmon.conf") != priorConf {
					t.Fatal(result)
				}
				fail = false
				result = s.Handle(t.Context(), req)
			}
			if scenario == "clean" || scenario == "interrupted" {
				if !result.Ready || config(t, s, "upsd.users") != users || config(t, s, "upsmon.conf") != conf {
					t.Fatal(result)
				}
				if result = s.Handle(t.Context(), Request{Operation: NativeReview}); !result.Ready {
					t.Fatal(result)
				}
			} else if result.Ready || config(t, s, "upsd.users") != priorUsers || config(t, s, "upsmon.conf") != priorConf {
				t.Fatal("unsafe change", result)
			}
		})
	}
}
