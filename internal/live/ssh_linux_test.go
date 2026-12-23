package live

import (
	"net"
	"poweracorn/internal/sshtest"
	"slices"
	"strings"
	"testing"
)

func TestSSHDispatchBoundary(t *testing.T) {
	const direct = "/sbin/poweroff"
	const completed = "Shutdown command completed."
	for _, tc := range []struct {
		name, want     string
		logins, claims int
		commands       []string
		reply          sshtest.Reply
	}{
		{"success", completed, 1, 1, []string{direct}, sshtest.Reply{}},
		{"sudo", completed, 1, 1, []string{"sudo -S -p PowerAcornPasswordRequest " + direct}, sshtest.Reply{Prompt: true}},
		{"denied", "The device rejected the shutdown command.", 1, 1, []string{direct}, sshtest.Reply{Status: 1}},
		{"disconnected", unknown, 1, 1, []string{direct}, sshtest.Reply{Drop: true}},
		{"cancelled", "", 1, 1, nil, sshtest.Reply{}},
		{"login failure", failed, 1, 0, nil, sshtest.Reply{}},
		{"key changed", mismatch, 0, 0, nil, sshtest.Reply{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := fixture(t, "charge", 35).plan
			server := sshtest.Start(t, tc.reply)
			if tc.name != "key changed" {
				p.Account.Fingerprint = server.Fingerprint
			}
			if tc.name == "sudo" {
				p.Command = "sudo -S " + direct
			}
			pass := sshtest.Secret
			if tc.name == "login failure" {
				pass = "invalid"
			}
			conn, err := net.Dial("tcp", server.Address)
			if err != nil {
				t.Fatal(err)
			}
			claims := 0
			result := sendSSH(t.Context(), conn, record{Plan: p}, []byte(pass), func() bool { claims++; return tc.name != "cancelled" })
			server.Wait()
			if result != tc.want || claims != tc.claims || server.Logins != tc.logins || !slices.Equal(server.Commands, tc.commands) || strings.Contains(strings.Join(server.Commands, " "), pass) {
				t.Fatalf("result %q claims %d logins %d unexpected command count or content (%d)", result, claims, server.Logins, len(server.Commands))
			}
		})
	}
}
