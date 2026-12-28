package sshcheck

import (
	"bytes"
	"slices"
	"testing"

	"poweracorn/internal/sshtest"
)

func TestLoginPolicyQueriesNeverStartShutdown(t *testing.T) {
	const target = "/bin/systemctl poweroff"
	const query = "sudo -n -k -l -- " + target
	const rules = "sudo -n -k -l"
	listed := sshtest.Reply{Output: target + "\n"}
	for _, tc := range []struct {
		name, command string
		want          Permission
		commands      []string
		replies       []sshtest.Reply
	}{
		{"login only", "", "", nil, nil},
		{"Windows", "shutdown.exe /s /t 0", Allowed, []string{"where.exe shutdown.exe", "whoami.exe /priv /fo csv /nh | findstr.exe /i SeShutdownPrivilege"}, []sshtest.Reply{{Output: "C:\\Windows\\System32\\shutdown.exe\r\n"}, {Output: `"SeShutdownPrivilege","Shut down the system","Disabled"`}}},
		{"Windows force close", "shutdown.exe /s /f /t 0", Allowed, []string{"where.exe shutdown.exe", "whoami.exe /priv /fo csv /nh | findstr.exe /i SeShutdownPrivilege"}, []sshtest.Reply{{Output: "C:\\Windows\\System32\\shutdown.exe\r\n"}, {Output: `"SeShutdownPrivilege","Shut down the system","Disabled"`}}},
		{"Windows custom flags", "shutdown.exe /s /f /d /t 0", Unconfirmed, []string{"where.exe shutdown.exe", "whoami.exe /priv /fo csv /nh | findstr.exe /i SeShutdownPrivilege"}, []sshtest.Reply{{Output: "C:\\Windows\\System32\\shutdown.exe\r\n"}, {Output: `"SeShutdownPrivilege","Shut down the system","Disabled"`}}},
		{"Windows restricted", "shutdown.exe /s /t 0", Unconfirmed, []string{windowsPath, windowsPrivilege}, []sshtest.Reply{{Output: `C:\Windows\System32\shutdown.exe`}, {Status: 1}}},
		{"Windows missing", "shutdown.exe /s /t 0", Unconfirmed, []string{windowsPath}, []sshtest.Reply{{Status: 1}}},
		{"Mac", "sudo -S /sbin/shutdown -h now", Allowed, []string{"sudo -S -p PowerAcornPasswordRequest -k -l -- /sbin/shutdown -h now"}, []sshtest.Reply{{Prompt: true, Output: "/sbin/shutdown -h now"}}},
		{"root", "/sbin/poweroff", Allowed, []string{"test -f /sbin/poweroff && test -x /sbin/poweroff && id -u"}, []sshtest.Reply{{Output: "0\n"}}},
		{"unprivileged", "poweroff", Executable, []string{"command -v poweroff >/dev/null && id -u"}, []sshtest.Reply{{Output: "1000"}}},
		{"missing", "poweroff", Unconfirmed, []string{"command -v poweroff >/dev/null && id -u"}, []sshtest.Reply{{Status: 1}}},
		{"explicit password", "sudo -S " + target, Allowed, []string{"sudo -S -p PowerAcornPasswordRequest -k -l -- " + target}, []sshtest.Reply{{Prompt: true, Output: target}}},
		{"passwordless", "sudo -n " + target, Allowed, []string{query, rules}, []sshtest.Reply{listed, {Output: "(ALL : ALL) NOPASSWD: " + target}}},
		{"requires password", "sudo -n " + target, NeedsPassword, []string{query, rules}, []sshtest.Reply{listed, {Output: "(root) ALL"}}},
		{"denied", "sudo -n " + target, SudoUnverified, []string{query}, []sshtest.Reply{{Status: 1}}},
		{"unrelated listing", "sudo -n " + target, SudoUnverified, []string{query}, []sshtest.Reply{{Output: "/bin/other"}}},
		{"shell input", "sudo -S /bin/a && /bin/b", Unconfirmed, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := sshtest.Start(t, tc.replies...)
			account := Account{User: "ups", Target: Target{Endpoint: r.Address, Fingerprint: r.Fingerprint}}
			got := checkLoginCommand(t.Context(), account, []byte(sshtest.Secret), tc.command)
			r.Wait()
			if !got.Valid() || got.Result != Authenticated || got.Permission != tc.want || !slices.Equal(tc.commands, r.Commands) {
				t.Fatalf("reply %+v, unexpected query sequence or result (%d requests)", got, len(r.Commands))
			}
		})
	}
}

type capture struct{ bytes.Buffer }

func (*capture) Close() error { return nil }
func TestOnlyAnswerOneSudoPrompt(t *testing.T) {
	var input capture
	r := responder{input: &input, password: []byte(sshtest.Secret)}
	_, _ = r.Write([]byte("ordinary output"))
	if input.Len() != 0 {
		t.Fatal("sent password without prompt")
	}
	_, _ = r.Write([]byte(sudoPrompt[:3]))
	_, _ = r.Write([]byte(sudoPrompt[3:]))
	_, _ = r.Write([]byte(sudoPrompt))
	if input.String() != sshtest.Secret+"\n" {
		t.Fatal("expected a single password response")
	}
}

func TestConservativeRuleMatching(t *testing.T) {
	for _, rules := range []string{"(root) NOPASSWD: /bin/ctl power", "(root) NOPASSWD: /bin/*", "(ups) NOPASSWD: ALL", "(root) NOPASSWD: /bin/b, /bin/ctl", "(root) NOPASSWD: ALL\n(root) PASSWD: /bin/ctl"} {
		if passwordless(rules, "/bin/ctl power off") == Allowed {
			t.Fatal(rules)
		}
	}
}
func TestPrivateEndpoints(t *testing.T) {
	for _, a := range []string{"[fd12::1]:22", "[fc00::11]:2222", "192.168.1.1:22"} {
		if _, ok := endpoint(a); !ok {
			t.Fatal(a)
		}
	}
	for _, a := range []string{"[::1]:22", "[fd12::1%eth0]:22", "[::ffff:192.168.1.1]:22", "[2606:4700::1]:22", "[fd12::1]:0", "1.1.1.1:22"} {
		if _, ok := endpoint(a); ok {
			t.Fatal(a)
		}
	}
}
