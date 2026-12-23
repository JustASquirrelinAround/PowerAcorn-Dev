package setup

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestNativeEvidence(t *testing.T) {
	s := fixture(t)
	s.Run = func(_ context.Context, args ...string) (string, error) {
		if len(args) != 4 || args[0] != "show" {
			t.Fatal(args)
		}
		if args[1] == "--property=UnitFileState" && args[3] == monitorUnit {
			return "enabled", nil
		}
		return "active", nil
	}
	writeConfig(t, s, "ups.conf", "[rack]\n[office]\n")
	if got := s.primaryStatus(); got != "missing" {
		t.Fatal(got)
	}
	const first = "MONITOR rack@localhost 1 admin sensitive-value primary\n"
	for _, tc := range []struct{ lines, want string }{
		{strings.ToLower(first), "missing"}, {"# " + first, "missing"}, {first, "partial"}, {first + first, "unknown"},
		{first + "MONITOR office@127.0.0.1:3493 1 admin sensitive-value master", "matched"},
		{"MONITOR office@remote 1 a b primary", "missing"},
		{"MONITOR rack@localhost 0 a b primary", "missing"},
		{"MONITOR rack@localhost 1 a b secondary", "missing"},
		{"MONITOR rack@localhost 1 a", "unknown"},
	} {
		writeConfig(t, s, "upsmon.conf", tc.lines)
		h := s.Handle(t.Context(), Request{Operation: SetupStatus}).Health
		data, _ := json.Marshal(h)
		if h == nil || h.Primary != tc.want || h.MonitorBoot != "enabled" || strings.Contains(string(data), "sensitive-value") {
			t.Fatal(string(data))
		}
	}
}

func TestManagedDriverHealth(t *testing.T) {
	s, req := matchingPair(t)
	result := s.Handle(t.Context(), req)
	if !result.Ready {
		t.Fatal(result)
	}
	s.Run = func(ctx context.Context, args ...string) (string, error) {
		if len(args) != 4 || args[0] != "show" {
			t.Fatalf("unexpected command %q", args)
		}
		if args[1] == "--property=UnitFileState" {
			return "disabled", nil
		}
		if args[3] == driverUnit(result.Identifier) {
			return "failed", nil
		}
		return "active", nil
	}
	h := s.Handle(t.Context(), Request{Operation: SetupStatus}).Health
	if h.ServerBoot != "disabled" || len(h.Drivers) != 2 || h.Drivers[0].State != "failed" || h.Drivers[1].State != "active" || h.Drivers[1].Boot != "disabled" {
		t.Fatal(h)
	}
}
