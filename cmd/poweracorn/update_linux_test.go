package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"poweracorn/internal/monitor"
	"poweracorn/internal/updates"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestUtilityPower(t *testing.T) {
	now := time.Now()
	ol := monitor.Device{State: "online", Flags: "OL CHRG"}
	sample := monitor.Snapshot{Source: "nut", Quality: "fresh", Sampled: now, Devices: []monitor.Device{ol}}
	if err := utilityPower(sample, now); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*monitor.Snapshot){
		func(s *monitor.Snapshot) { s.Source = "simulation" },
		func(s *monitor.Snapshot) { s.Quality = "waiting" },
		func(s *monitor.Snapshot) { s.Sampled = now.Add(-11 * time.Second) },
		func(s *monitor.Snapshot) { s.Sampled = now.Add(time.Second) },
		func(s *monitor.Snapshot) { s.Devices = nil },
		func(s *monitor.Snapshot) {
			s.Devices = append(s.Devices, monitor.Device{State: "on battery", Flags: "OB"})
		},
		func(s *monitor.Snapshot) {
			s.Devices = append(s.Devices, monitor.Device{State: "online", Flags: "OL OB"})
		},
		func(s *monitor.Snapshot) { s.Devices = append(s.Devices, monitor.Device{Quality: "stale"}) },
	} {
		s := sample
		change(&s)
		if utilityPower(s, now) == nil {
			t.Errorf("unsafe power accepted %+v", s)
		}
	}
}

func TestNoStableUpdate(t *testing.T) {
	u := updater{check: func(context.Context) (updates.Release, error) { return updates.Release{}, nil }}
	var log bytes.Buffer
	if err := u.run(t.Context(), "0.1.0-preview.41", &log); err != nil || !strings.Contains(log.String(), "No stable release") {
		t.Fatal(err, log.String())
	}
}

func TestUpdateSequence(t *testing.T) {
	for _, tc := range []struct {
		name, steps string
		fail        bool
	}{
		{"current", "C", false}, {"offline", "C", true}, {"outage", "CP", true}, {"bad download", "CPD", true},
		{"mid-download outage", "CPDP", true}, {"installer failure", "CPDPI", true}, {"success", "CPDPI", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var dir, steps string
			failure := errors.New("fixture")
			const tag = "v0.1.0-preview.28"
			u := updater{
				check: func(context.Context) (updates.Release, error) {
					steps += "C"
					if tc.name == "offline" {
						return updates.Release{}, failure
					}
					return updates.Release{Tag: tag}, nil
				},
				power: func(context.Context) error {
					steps += "P"
					if tc.name == "outage" || tc.name == "mid-download outage" && dir != "" {
						return failure
					}
					return nil
				},
				stage: func(_ context.Context, d, v, arch string) error {
					dir = d
					steps += "D"
					if arch != runtime.GOARCH || v != tag {
						t.Fatal(arch, v)
					}
					if tc.name == "bad download" {
						return failure
					}
					return nil
				},
				install: func(d, v string, _ io.Writer) error {
					steps += "I"
					if d != dir || v != tag {
						t.Fatal(d, v)
					}
					if tc.name == "installer failure" {
						return failure
					}
					return nil
				},
			}
			current := "0.1.0-preview.27"
			if tc.name == "current" {
				current = "0.1.0-preview.28+abc"
			}
			var log bytes.Buffer
			err := u.run(t.Context(), current, &log)
			if (err != nil) != tc.fail || steps != tc.steps || strings.Contains(log.String(), "updated to") != (tc.name == "success") {
				t.Fatal(err, steps, log.String())
			}
			if dir != "" {
				if _, err := os.Stat(dir); !os.IsNotExist(err) {
					t.Fatal("staging directory left behind")
				}
			}
		})
	}
}

func TestSignedBuildHandoff(t *testing.T) {
	dir := t.TempDir()
	script := `set -eu
[[ $POWERACORN_UPDATE == 1 ]]
if [[ ${1:-} == --verify-only ]]; then
 echo 'PowerAcorn build 28 (0123456789012345678901234567890123456789)'
else
 touch handed-off
fi`
	if err := os.WriteFile(filepath.Join(dir, "install-bundle.sh"), []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, "handed-off")
	if installUpdate(dir, "v0.1.0-preview.29", io.Discard) == nil {
		t.Fatal("accepted mismatched build")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("ran before verification")
	}
	if err := installUpdate(dir, "v0.1.0-preview.28", io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal(err)
	}
}
