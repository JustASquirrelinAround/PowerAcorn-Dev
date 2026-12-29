package setup

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// Only an installed, package-provided upsmon can receive the native handoff.
// No user input selects an executable, a signal, a UPS command or its arguments.
func nativeReturn() func(context.Context) error {
	for _, path := range []string{"/usr/sbin/upsmon", "/usr/bin/upsmon", "/sbin/upsmon"} {
		info, err := os.Stat(path)
		if err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
			return func(ctx context.Context) error {
				return exec.CommandContext(ctx, path, "-c", "fsd").Run() // #nosec G204 -- fixed package paths and literal arguments
			}
		}
	}
	return nil
}

// upsmon's FSD affects every primary. Never present it as an individual outlet
// switch. The driver list alone cannot establish recovery on restored mains.
func (s Service) supportsReturn(ctx context.Context, h *Health) bool {
	if s.requestFSD == nil || s.InspectUPS == nil || h.Setup != "clear" || h.NativePending || h.Configuration != "matching" ||
		!IsIdentifier(h.Supply) || h.Primary != "matched" || h.Server != "active" || h.Monitor != "active" || h.MonitorBoot != "enabled" ||
		h.Logins == nil || *h.Logins < 1 || len(h.Drivers) != 1 || h.Drivers[0].ID != h.Supply || h.Drivers[0].State != "active" {
		return false
	}
	// The usual health check only looks at local drivers. A second
	// MONITOR entry (including a remote one) would broaden the FSD.
	root, err := s.configRoot()
	if err != nil {
		return false
	}
	defer root.Close()
	conf, err := s.readConfig(root, "upsmon.conf")
	if err != nil {
		return false
	}
	monitors := 0
	for _, line := range active(conf.data) {
		key := strings.ToUpper(strings.Fields(line)[0])
		if key == "INCLUDE" {
			return false
		}
		if key == "MONITOR" {
			monitors++
		}
	}
	if monitors != 1 {
		return false
	}
	caps, err := s.InspectUPS(ctx, h.Supply)
	return err == nil && caps != nil && slices.Contains(caps.Commands, "shutdown.return")
}

// Only the private automation peer can reach this method. Handle (the web
// setup socket) never dispatches it. Repeat the checks immediately before FSD.
func (s Service) RequestReturn(ctx context.Context, id string) bool {
	if !IsIdentifier(id) || s.ReadUPS == nil {
		return false
	}
	h := s.Handle(ctx, Request{Operation: SetupStatus}).Health
	if h == nil || !h.PowerRecovery || h.Supply != id {
		return false
	}
	snap, err := s.ReadUPS(ctx, []string{id})
	if err != nil || snap.Source != "nut" || snap.Quality != "fresh" || len(snap.Devices) != 1 {
		return false
	}
	d := snap.Devices[0]
	age := time.Since(snap.Sampled)
	if d.ID != id || d.Remote || d.VerifiedPower() != "online" || age < 0 || age > 5*time.Second || ctx.Err() != nil {
		return false
	}
	return s.requestFSD(ctx) == nil
}
