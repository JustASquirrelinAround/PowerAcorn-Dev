package live

import (
	"context"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"poweracorn/internal/history"
	"poweracorn/internal/protection"
	"poweracorn/internal/sshtest"
)

// Only the recorder receives SSH requests. It has no shell or executable path.
func TestManualShutdownSSH(t *testing.T) {
	for _, tc := range []struct {
		name, kind string
		reply      sshtest.Reply
		want       int
	}{
		{"completed", history.ShutdownOK, sshtest.Reply{}, 1},
		{"Windows forced closure", history.ShutdownOK, sshtest.Reply{}, 1},
		{"sudo", history.ShutdownOK, sshtest.Reply{Prompt: true}, 1},
		{"disconnect", history.ShutdownUnknown, sshtest.Reply{Drop: true}, 1},
		{"rejected", history.ShutdownFailed, sshtest.Reply{Status: 1}, 1},
		{"login", history.ShutdownFailed, sshtest.Reply{}, 0},
		{"changed key", history.ShutdownFailed, sshtest.Reply{}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fixture(t, "charge", 35)
			f.step("OL", 100, 3600)
			if err := f.a.off(t.Context(), []string{f.plan.Name}); err != nil {
				t.Fatal(err)
			}
			server := sshtest.Start(t, tc.reply)
			if tc.name != "changed key" {
				f.plan.Account.Fingerprint = server.Fingerprint
			}
			if tc.name == "Windows forced closure" {
				f.plan.Command = "shutdown.exe /s /f /t 0"
			}
			if tc.name == "sudo" {
				f.plan.Command = "sudo -S /sbin/poweroff"
			}
			attempts, reports := 0, 0
			f.a.send = func(ctx context.Context, r record, claim func() bool) string {
				attempts++
				if r.Plan != f.plan || attempts != 1 {
					t.Fatal("unexpected plan or repeated test")
				}
				conn, err := net.Dial("tcp", server.Address)
				if err != nil {
					t.Fatal(err)
				}
				pass := sshtest.Secret
				if tc.name == "login" {
					pass = "invalid"
				}
				return sendSSH(ctx, conn, r, []byte(pass), claim)
			}
			f.a.report = func(_ context.Context, ups, device, cmd, kind, detail string) {
				reports++
				if ups != "rack" || device != "NAS" || cmd != f.plan.Command || kind != tc.kind || !strings.HasPrefix(detail, "Manual test · ") || strings.Contains(detail, sshtest.Secret) {
					t.Fatal("incorrect test report")
				}
			}
			res, err := f.a.control(t.Context(), protection.Request{Action: protection.TestShutdown, Device: &f.plan})
			if err != nil || res.Test == nil || res.Test.Kind != tc.kind || reports != 1 || attempts != 1 {
				t.Fatal(res, err, reports, attempts)
			}
			server.Wait()
			if len(server.Commands) != tc.want || tc.name == "changed key" && server.Logins != 0 {
				t.Fatal("unexpected command or password attempt")
			}
			if tc.want == 1 {
				want := f.plan.Command
				if tc.name == "sudo" {
					want = "sudo -S -p PowerAcornPasswordRequest /sbin/poweroff"
				}
				if !slices.Equal(server.Commands, []string{want}) {
					t.Fatal("incorrect SSH command")
				}
			}
			f.restart()
			if len(f.a.devices) != 0 || len(f.a.held) != 0 {
				t.Fatal("test changed automatic protection")
			}
		})
	}
}

func TestManualShutdownPowerAndConcurrency(t *testing.T) {
	f := fixture(t, "charge", 35)
	q := protection.Request{Action: protection.TestShutdown, Device: &f.plan}
	blocked := func() {
		t.Helper()
		res, err := f.a.control(t.Context(), q)
		if err != nil || res.Test == nil || res.Test.Kind != history.ShutdownFailed {
			t.Fatal(res, err)
		}
	}
	blocked() // No initial reading.
	f.step("OB", 95, 3600)
	blocked()
	f.step("gap", 0, 0)
	blocked()
	f.step("OL", 100, 3600)
	f.now = f.now.Add(6 * time.Second)
	blocked()
	f.expect(0, 0)
	f.step("OL", 100, 3600)
	send := f.a.send
	f.a.send = func(ctx context.Context, r record, claim func() bool) string {
		blocked() // A second request must not wait for the first and then run.
		f.step("OB", 75, 3600)
		return send(ctx, r, claim)
	}
	blocked() // Lost utility after login, before dispatch.
	f.expect(1, 0)
	f.a.send = send
	f.step("OL", 100, 3600)
	before := f.a.devices["NAS"].record
	res, err := f.a.control(t.Context(), q)
	if err != nil || res.Test == nil || res.Test.Kind != history.ShutdownUnknown || f.a.devices["NAS"].record != before {
		t.Fatal("test altered the enabled plan")
	}
	f.expect(2, 1)
	f.restart()
	f.battery(4)
	f.expect(3, 2) // A new outage still causes exactly one automatic request.
}
