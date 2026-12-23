package main

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// Deployment contract for the installer. Exercise actual service failure separately in VMs.
func TestUnitsAreIndependent(t *testing.T) {
	for _, role := range []string{"web", "automation"} {
		content, err := os.ReadFile("../../packaging/systemd/poweracorn-" + role + ".service")
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(string(content), "\n")
		capability := ""
		if role == "web" {
			capability = "CAP_NET_BIND_SERVICE"
		}
		requiredSettings := []string{"User=poweracorn-" + role, "NoNewPrivileges=yes", "PrivateDevices=yes", "CapabilityBoundingSet=" + capability, "ProtectSystem=strict", "Restart=on-failure", "RestartSec=15s", "StartLimitIntervalSec=0"}
		if role == "automation" {
			requiredSettings = append(requiredSettings, "WatchdogSec=60s", "WatchdogSignal=SIGKILL", "NotifyAccess=main")
		}
		for _, required := range requiredSettings {
			if !slices.Contains(lines, required) {
				t.Errorf("%s missing %s", role, required)
			}
		}
		if role == "web" && !slices.Contains(lines, "AmbientCapabilities="+capability) {
			t.Error("web missing its HTTPS bind capability")
		}
		for _, line := range lines {
			key, _, _ := strings.Cut(line, "=")
			if key == "AmbientCapabilities" && line != "AmbientCapabilities="+capability {
				t.Errorf("%s has unexpected capability override %s", role, line)
			}
			expected := "ExecStart=/usr/bin/poweracorn " + role
			if role == "automation" {
				expected += " -nut"
			}
			if strings.HasPrefix(key, "Exec") && line != expected {
				t.Errorf("unexpected lifecycle operation %s", line)
			}
			switch key {
			case "Requires", "Wants", "BindsTo", "PartOf", "PropagatesStopTo", "Conflicts", "OnFailure", "FailureAction", "SuccessAction":
				t.Errorf("unexpected lifecycle coupling %s", line)
			}
		}
	}
}

func TestNoHelperOrInvalidScenario(t *testing.T) {
	for _, args := range [][]string{{"helper"}, {"automation", "-scenario", "live"}, {"demo", "-scenario", "live"}} {
		if err := run(t.Context(), args); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}

func TestInstallerPasswordBoundary(t *testing.T) {
	valid := strings.Repeat("a", 256)
	if password, err := installerPassword(strings.NewReader(valid + "\n")); err != nil || password != valid {
		t.Fatal("did not read the full valid password")
	}
	for _, text := range []string{valid + "b", valid + "abcdef", strings.Repeat("é", 129)} {
		if password, err := installerPassword(strings.NewReader(text + "\n")); password != "" || err == nil || !strings.Contains(err.Error(), "12 to 256 bytes") {
			t.Fatal("missing length guidance")
		}
	}
	if _, err := installerPassword(strings.NewReader(valid)); err == nil {
		t.Fatal("accepted partial input")
	}
}

func TestResetRequiresLocalConfirmation(t *testing.T) {
	if run(t.Context(), []string{"reset-password", "unexpected"}) == nil {
		t.Fatal("accepted argument")
	}
	if os.Geteuid() != 0 && run(t.Context(), []string{"reset-password"}) == nil {
		t.Fatal("accepted unprivileged reset")
	}
	for _, match := range []bool{false, true} {
		answers := [][]byte{[]byte("local prompt example"), []byte("other prompt example")}
		if match {
			copy(answers[1], answers[0])
		}
		index := 0
		called := false
		err := confirmReset(func(string) ([]byte, error) { index++; return answers[index-1], nil }, func(pw string) error {
			called = true
			if pw != "local prompt example" {
				t.Fatal("incorrect input")
			}
			return nil
		})
		if (err == nil) != match || called != match {
			t.Fatal("incorrect confirmation")
		}
	}
}
