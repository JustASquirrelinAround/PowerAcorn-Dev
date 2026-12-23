package setup

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"poweracorn/internal/monitor"
)

const monitorDefaults = `# package defaults
MINSUPPLIES 1
SHUTDOWNCMD "/sbin/shutdown -h +0"
POLLFREQ 5
POLLFREQALERT 5
HOSTSYNC 15
DEADTIME 15
POWERDOWNFLAG "/etc/killpower"
OFFDURATION 30
RBWARNTIME 43200
NOCOMMWARNTIME 300
FINALDELAY 5
`

func nativeFixture(t *testing.T) (Service, Request) {
	t.Helper()
	s := fixture(t)
	if err := os.WriteFile(filepath.Join(s.Config, "upsmon.conf"), []byte(monitorDefaults), 0600); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"upsmon.conf", "upsd.users"} {
		if err := os.Chmod(filepath.Join(s.Config, f), 0640); err != nil {
			t.Fatal(err)
		}
	}
	r := s.Handle(t.Context(), Request{Device: "051d:0002"})
	if !r.Ready {
		t.Fatal(r)
	}
	running := false
	enabled := map[string]bool{}
	s.TrustedGroup = func(int) bool { return true }
	s.Logins = func(_ context.Context, id string) (int, error) {
		if running {
			return 1, nil
		}
		return 0, nil
	}
	s.Run = func(_ context.Context, args ...string) (string, error) {
		u := args[len(args)-1]
		switch args[0] {
		case "show":
			if args[1] == "--property=UnitFileState" {
				if enabled[u] {
					return "enabled", nil
				}
				return "disabled", nil
			}
			if u == monitorUnit && !running {
				return "inactive", nil
			}
			return "active", nil
		case "is-active":
			if u == monitorUnit && !running {
				return "failed", errors.New("failed")
			}
			return "active", nil
		case "reload":
			if u == serverUnit {
				return "", nil
			}
		case "start":
			if u == monitorUnit {
				running = true
				return "", nil
			}
		case "enable":
			if u == monitorUnit || u == serverUnit || u == "nut.target" || isDriverUnit(u) {
				enabled[u] = true
				return "", nil
			}
		}
		t.Fatalf("unexpected service change %q", args)
		return "", nil
	}
	return s, Request{Operation: NativeApply, Identifier: r.Identifier}
}

func TestNativeAfterSetup(t *testing.T) {
	s, req := nativeFixture(t)
	before := config(t, s, "ups.conf")
	review := s.Handle(t.Context(), Request{Operation: NativeReview})
	if !review.Ready || len(review.Devices) != 1 || review.Devices[0].ID != req.Identifier || config(t, s, "upsmon.conf") != monitorDefaults {
		t.Fatal(review)
	}
	if x := s.Handle(t.Context(), Request{Operation: NativeApply, Identifier: "poweracorn"}); x.Ready {
		t.Fatal(x)
	}
	result := s.Handle(t.Context(), req)
	if !result.Ready || before != config(t, s, "ups.conf") || s.primaryStatus() != "matched" {
		t.Fatal(result)
	}
	status := s.Handle(t.Context(), Request{Operation: SetupStatus}).Health
	if status.Supply != req.Identifier || status.Logins == nil || *status.Logins != 1 || status.NativePending {
		t.Fatal("missing login evidence")
	}
	archives, err := filepath.Glob(filepath.Join(s.Backups, "before-native-*"))
	if err != nil || len(archives) != 1 {
		t.Fatal(archives, err)
	}
	if _, err = os.Lstat(filepath.Join(archives[0], "token")); !os.IsNotExist(err) {
		t.Fatal("archived recovery token")
	}
	fields := strings.Fields(config(t, s, "upsmon.conf"))
	secret := fields[len(fields)-2]
	encoded, _ := json.Marshal(result)
	if len(secret) < 26 || !strings.Contains(config(t, s, "upsd.users"), secret) || strings.Contains(string(encoded), secret) {
		t.Fatal("credential isolation")
	}
	if result := s.Handle(t.Context(), req); result.Ready || result.Issue != "native-existing" {
		t.Fatal(result)
	}
	if s.Handle(t.Context(), Request{Operation: ResetPreview}).Ready {
		t.Fatal("reset allowed")
	}
}

func TestNativeRejectsUnsafeSetup(t *testing.T) {
	for _, kind := range []string{"custom", "drift", "battery", "mode", "group", "login", "unsupported", "masked", "reload", "start"} {
		t.Run(kind, func(t *testing.T) {
			s, req := nativeFixture(t)
			run := s.Run
			switch kind {
			case "custom", "drift":
				f := "upsmon.conf"
				if kind == "drift" {
					f = "ups.conf"
				}
				if err := os.WriteFile(filepath.Join(s.Config, f), []byte(config(t, s, f)+"NOTIFYCMD custom\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "battery":
				s.ReadUPS = fixtureReadings(func(_ context.Context, id string) (monitor.Device, error) {
					return monitor.Device{ID: id, Flags: "OB", State: "on battery"}, nil
				})
			case "mode":
				if err := os.Chmod(filepath.Join(s.Config, "upsmon.conf"), 0644); err != nil {
					t.Fatal(err)
				}
			case "group":
				s.TrustedGroup = func(int) bool { return false }
			case "login":
				s.Logins = func(context.Context, string) (int, error) { return 1, nil }
			case "unsupported":
				s.Logins = func(context.Context, string) (int, error) { return 0, errors.New("unknown") }
			default:
				s.Run = func(ctx context.Context, args ...string) (string, error) {
					if kind == "masked" && args[0] == "show" && args[1] == "--property=UnitFileState" {
						return "masked", nil
					}
					if args[0] == kind {
						return "", errors.New("failed")
					}
					return run(ctx, args...)
				}
			}
			orig := config(t, s, "upsmon.conf")
			if x := s.Handle(t.Context(), req); x.Ready || config(t, s, "upsmon.conf") != orig || config(t, s, "upsd.users") != "# disabled\n" {
				t.Fatal(x)
			}
		})
	}
}

func TestNativeInterruptedResume(t *testing.T) {
	for _, drift := range []bool{false, true} {
		s, req := nativeFixture(t)
		run := s.Run
		s.Run = func(ctx context.Context, a ...string) (string, error) {
			if a[0] == "enable" {
				return "", errors.New("interrupted")
			}
			return run(ctx, a...)
		}
		if x := s.Handle(t.Context(), req); x.Ready || x.Issue != "native-review" {
			t.Fatal(x)
		}
		s.Run = run
		if !s.Handle(t.Context(), Request{Operation: SetupStatus}).Health.NativePending {
			t.Fatal("unreported native setup interruption")
		}
		path := filepath.Join(s.Config, "upsmon.conf")
		if drift {
			if err := os.WriteFile(path, []byte(config(t, s, "upsmon.conf")+"# edit\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		original := config(t, s, "upsmon.conf")
		if x := s.Handle(t.Context(), Request{Operation: NativeReview}); x.Ready == drift {
			t.Fatal(x)
		}
		if x := s.Handle(t.Context(), req); x.Ready == drift || config(t, s, "upsmon.conf") != original {
			t.Fatal(x)
		}
	}
}

func TestNativeLoginProtocol(t *testing.T) {
	for _, test := range []struct {
		version, reply string
		ok             bool
	}{{"2.8.1", "NUMLOGINS poweracorn 1", true}, {"2.7.4", "", false}, {"2.8.0", "NUMLOGINS other 1", false}, {"2.8.0", "ERR UNKNOWN-UPS", false}} {
		a, b := net.Pipe()
		go func() {
			defer b.Close()
			sc := bufio.NewScanner(b)
			if sc.Scan() && sc.Text() == "VER" {
				fmt.Fprintln(b, "Network UPS Tools upsd "+test.version+" - fixture")
			}
			if sc.Scan() && sc.Text() == "GET NUMLOGINS poweracorn" {
				fmt.Fprintln(b, test.reply)
			}
		}()
		count, err := readLoginCount(a, "poweracorn")
		_ = a.Close()
		if (err == nil) != test.ok || test.ok && count != 1 {
			t.Fatal(err, count)
		}
	}
}

func TestNativeMalformedPending(t *testing.T) {
	for _, link := range []bool{false, true} {
		s, req := nativeFixture(t)
		path := filepath.Join(s.Backups, nativePending)
		var err error
		if link {
			err = os.Symlink(t.TempDir(), path)
		} else {
			err = os.WriteFile(path, []byte("invalid"), 0600)
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, request := range []Request{{Operation: NativeReview}, req} {
			if got := s.Handle(t.Context(), request); got.Ready || got.Issue != "native-review" {
				t.Fatal(got)
			}
		}
	}
}

func TestSecondarySharing(t *testing.T) {
	s, req := nativeFixture(t)
	if r := s.Handle(t.Context(), req); !r.Ready {
		t.Fatal(r)
	}
	review := Request{Operation: ShareReview, Identifier: req.Identifier}
	s.shareSupported = func() bool { return false }
	if s.Handle(t.Context(), review).Ready {
		t.Fatal("unsupported listener offered")
	}
	s.shareSupported = func() bool { return true }
	if r := s.Handle(t.Context(), review); !r.Ready || r.Share == nil || r.Share.Logins != 1 {
		t.Fatal(r)
	}
	before := config(t, s, "upsmon.conf")
	users := config(t, s, "upsd.users")
	conf := config(t, s, "upsd.conf")
	s.shareAddress = func(ip string) bool { return ip == "192.168.1.4" }
	q := ShareRequest{Token: strings.Repeat("d", 48)}
	apply := Request{Operation: ShareApply, Identifier: req.Identifier, Share: &q}
	for _, ip := range []string{"0.0.0.0", "127.0.0.1", "8.8.8.8", "192.168.1.5", "192.168.1.4\nLISTEN 0.0.0.0"} {
		q.Address = ip
		if s.Handle(t.Context(), apply).Ready {
			t.Fatal("invalid address accepted")
		}
	}
	q.Address = "192.168.1.4"
	if r := s.Handle(t.Context(), apply); !r.Ready {
		t.Fatal(r)
	}
	if !strings.HasSuffix(config(t, s, "upsd.conf"), listener(q.Address)) || !strings.HasSuffix(config(t, s, "upsd.users"), secondary(q.Token)) || config(t, s, "upsmon.conf") != before {
		t.Fatal("unsafe changes")
	}
	r := s.Handle(t.Context(), review)
	data, err := json.Marshal(r)
	if !r.Ready || r.Share.Address != q.Address || err != nil || strings.Contains(string(data), q.Token) {
		t.Fatal("bad sharing status")
	}
	if s.Handle(t.Context(), apply).Ready {
		t.Fatal("replayed request")
	}
	q.Token, q.Remove = "", true
	if r = s.Handle(t.Context(), apply); !r.Ready || config(t, s, "upsd.users") != users || config(t, s, "upsd.conf") != conf || config(t, s, "upsmon.conf") != before {
		t.Fatal(r)
	}
	if err = os.WriteFile(filepath.Join(s.Config, "upsd.conf"), []byte("LISTEN 127.0.0.1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if s.Handle(t.Context(), review).Ready {
		t.Fatal("custom listener accepted")
	}
}

func TestSecondaryRollbackOnLostUtility(t *testing.T) {
	s, req := nativeFixture(t)
	if r := s.Handle(t.Context(), req); !r.Ready {
		t.Fatal(r)
	}
	beforeUsers, beforeConf := config(t, s, "upsd.users"), config(t, s, "upsd.conf")
	read := s.ReadUPS
	reads := 0
	s.shareSupported = func() bool { return true }
	s.shareAddress = func(string) bool { return true }
	s.ReadUPS = func(ctx context.Context, ids []string) (monitor.Snapshot, error) {
		reads++
		if reads == 3 {
			return monitor.Snapshot{}, errors.New("lost readings")
		}
		return read(ctx, ids)
	}
	result := s.Handle(t.Context(), Request{Operation: ShareApply, Identifier: req.Identifier, Share: &ShareRequest{Address: "192.168.0.4", Token: strings.Repeat("c", 48)}})
	if result.Ready || reads != 3 || beforeUsers != config(t, s, "upsd.users") || beforeConf != config(t, s, "upsd.conf") {
		t.Fatal(result, reads)
	}
}
