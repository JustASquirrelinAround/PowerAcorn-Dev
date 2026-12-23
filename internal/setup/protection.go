package setup

import (
	"context"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// Return only fixed labels. Neither MONITOR credentials nor raw systemd output
// may cross the privileged boundary. A match is evidence, never a safety claim.
func (s Service) bootState(ctx context.Context, unit string) string {
	state, err := s.Run(ctx, "show", "--property=UnitFileState", "--value", unit)
	if err == nil {
		switch state {
		case "enabled", "disabled", "masked", "static", "enabled-runtime", "generated", "indirect":
			return state
		}
	}
	return "unknown"
}

var simpleSection = regexp.MustCompile(`^\[([A-Za-z0-9_.-]+)\]$`)

func (s Service) primaryStatus() string {
	root, err := os.OpenRoot(s.Config)
	if err != nil {
		return "unknown"
	}
	defer root.Close()
	conf, err := s.readConfig(root, "upsmon.conf")
	if os.IsNotExist(err) {
		return "missing"
	}
	if err != nil {
		return "unknown"
	}
	drivers, err := s.readConfig(root, "ups.conf")
	if err != nil {
		return "unknown"
	}
	local := map[string]bool{}
	for _, line := range active(drivers.data) {
		if strings.HasPrefix(line, "[") {
			m := simpleSection.FindStringSubmatch(line)
			if m == nil || local[m[1]] {
				return "unknown"
			}
			local[m[1]] = true
		}
	}
	matched := map[string]bool{}
	for _, line := range active(conf.data) {
		f := strings.Fields(line)
		if f[0] != "MONITOR" {
			continue
		}
		if len(f) != 6 {
			return "unknown"
		}
		id, addr, _ := strings.Cut(f[1], "@")
		if !local[id] || (addr != "localhost" && addr != "127.0.0.1" && addr != "localhost:3493" && addr != "127.0.0.1:3493") {
			continue
		}
		weight, err := strconv.ParseUint(f[2], 10, 32)
		if err != nil || matched[id] {
			return "unknown"
		}
		if weight > 0 && (strings.EqualFold(f[5], "primary") || strings.EqualFold(f[5], "master")) {
			matched[id] = true
		}
	}
	if len(matched) == 0 {
		return "missing"
	}
	if len(matched) < len(local) {
		return "partial"
	}
	return "matched"
}

type DriverHealth struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Boot  string `json:"boot"`
}

// Only ask systemd about strictly matching PowerAcorn driver sections.
func (s Service) driverStatus(ctx context.Context) []DriverHealth {
	root, err := s.configRoot()
	if err != nil {
		return nil
	}
	defer root.Close()
	f, err := s.readConfig(root, "ups.conf")
	if err != nil {
		return nil
	}
	plan := managedPlan(f.data)
	if !plan.valid() {
		return nil
	}
	drivers := make([]DriverHealth, 0, len(plan))
	for _, d := range plan {
		unit := driverUnit(d.ID)
		drivers = append(drivers, DriverHealth{ID: d.ID, State: s.unitState(ctx, unit), Boot: s.bootState(ctx, unit)})
	}
	return drivers
}

// Only expose the generated account's supply and an aggregate login count.
// Neither systemd nor NUMLOGINS alone proves that the primary is functional.
func (s Service) monitorEvidence(ctx context.Context, h *Health) {
	if s.Logins == nil {
		return
	}
	root, err := s.configRoot()
	if err != nil {
		return
	}
	defer root.Close()
	conf, err := s.readConfig(root, "upsmon.conf")
	if err != nil {
		return
	}
	for _, line := range active(conf.data) {
		fields := strings.Fields(line)
		if len(fields) != 6 || fields[0] != "MONITOR" || fields[2] != "1" || fields[3] != "poweracorn_local" || fields[5] != "primary" {
			continue
		}
		id, ok := strings.CutSuffix(fields[1], "@127.0.0.1")
		if !ok || !IsIdentifier(id) {
			continue
		}
		h.Supply = id
		if count, e := s.Logins(ctx, id); e == nil {
			h.Logins = &count
		}
		return
	}
}

func (s Service) startupNote(ctx context.Context, plan usbPlan) string {
	for _, unit := range append([]string{"nut.target", serverUnit}, plan.units()...) {
		if s.bootState(ctx, unit) != "enabled" {
			return " Startup after reboot is unconfirmed. Review Troubleshooting. Automatic shutdown setup also enables the NUT services at boot."
		}
	}
	return " The NUT server and drivers are enabled at boot."
}
