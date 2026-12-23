package web

import (
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"poweracorn/internal/ipc"
	"poweracorn/internal/monitor"
)

func TestLocalResetRevokesAllSessionsAndRotatesVerifier(t *testing.T) {
	s, c := installedFixture(t, &monitor.Snapshot{})
	s.sessions[[32]byte{1}] = fixtureSession()
	s.signInAttempts[netip.MustParseAddr("192.0.2.1")] = attemptWindow{count: 10}
	const previous = "before recovery"
	const next = "after recovery"
	configureTestPassword(s, previous)
	dir := s.passwordDir
	if err := writeState(dir, rotatedVerifierFile, *s.password); err != nil {
		t.Fatal(err)
	}
	s.passwordDir = filepath.Join(dir, "missing")
	replacement := ipc.Verifier(newPasswordRecord(next))
	if s.ResetAdministrator(replacement) == nil || len(s.sessions) != 2 || !s.password.verify(previous) {
		t.Fatal("failed write changed account")
	}
	s.passwordDir = dir
	if err := s.ResetAdministrator(replacement); err != nil {
		t.Fatal(err)
	}
	if len(s.sessions) != 0 || s.valid(installedRequest(http.MethodGet, "/", "", c, nil)) || len(s.signInAttempts) != 0 {
		t.Fatal("old access survived reset")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	saved, err := loadPassword(root, dir)
	if err != nil || !saved.verify(next) || saved.verify(previous) || saved != *s.password {
		t.Fatal("reset did not persist", err)
	}
	if info, err := root.Stat(rotatedVerifierFile); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("unsafe verifier")
	}
	events, err := s.readAudit()
	if err != nil || len(events) != 1 || events[0].Actor != "root" || events[0].Action != "password-reset" || !events[0].Success {
		t.Fatal("missing activity", err)
	}
	for _, pw := range []string{"short", strings.Repeat("a", 257), strings.Repeat(" ", 16), "some\nnew password"} {
		if err := RequestPasswordReset(t.Context(), 0, pw); err == nil || !strings.Contains(err.Error(), "12 to 256") {
			t.Fatal("invalid passphrase")
		}
	}
}
