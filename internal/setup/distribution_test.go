package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackageDefaults(t *testing.T) {
	for _, layout := range []struct{ id, path, group string }{
		{"", "/etc/nut", "nut"}, {"nut", "/etc/ups", "nut"}, {"upsd", "/etc/ups", "upsd"}, {"/tmp", "/etc/nut", "nut"},
	} {
		path, group := nutLayout(layout.id)
		if path != layout.path || group != layout.group {
			t.Fatalf("layout %s: %s %s", layout.id, path, group)
		}
	}
	recent := strings.Replace(monitorDefaults, "OFFDURATION 30", "OFFDURATION 30\nOVERDURATION -1", 1) + "ALARMCRITICAL 1\n"
	if !defaultMonitor([]byte(recent)) || defaultMonitor([]byte(recent+"MONITOR example\n")) ||
		defaultMonitor([]byte(strings.Replace(recent, "ALARMCRITICAL 1", "ALARMCRITICAL 0", 1))) {
		t.Fatal("unexpected handling of newer monitor defaults")
	}
	if !supportedVersion.MatchString("Network UPS Tools upsd 2.8.2.1") || supportedVersion.MatchString("Network UPS Tools upsd 2.8.2.foo") {
		t.Fatal("EL server version")
	}
	s := Service{TrustedGroup: func(gid int) bool { return gid == 57 }}
	files := []configFile{{mode: 0644}, {}, {}, {mode: 0640, gid: 57}, {mode: 0640, gid: 57}}
	if !s.privateMonitorFiles(files) {
		t.Fatal("public root-owned driver file")
	}
	files[4].mode = 0644
	if s.privateMonitorFiles(files) {
		t.Fatal("public credentials")
	}
}

// Run only inside the disposable distribution fixture. This test reads the
// actual package files without applying a plan or starting any NUT unit.
func TestInstalledDistribution(t *testing.T) {
	if os.Getenv("POWERACORN_TEST_GUEST") != "1" {
		t.Skip("distribution guest only")
	}
	s := Production()
	root, err := os.OpenRoot(s.Config)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	files, err := s.readConfigs(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 5 || !factoryConfig(files[0], files[1]) || !unconfiguredMonitoring(files) {
		t.Fatal("unexpected package examples")
	}
	if !defaultMonitor(files[4].data) {
		t.Fatal("unsupported monitor defaults")
	}
	if !s.privateMonitorFiles(files) {
		t.Fatal("incorrect credential permissions")
	}

	// Copy the distribution's stock configuration before exercising each
	// interruption boundary. No production writer or unit manager is used.
	for n := range 3 {
		local := fixture(t)
		for _, file := range files {
			if err := os.WriteFile(filepath.Join(local.Config, file.name), file.data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		local, id := stageInterrupted(t, local, n)
		pending := local.Handle(t.Context(), Request{Operation: SetupStatus})
		if pending.Health == nil || pending.Health.Setup != "interrupted" || pending.Identifier != id {
			t.Fatal(n, pending)
		}
		restored := local.Handle(t.Context(), Request{Operation: Recover, Identifier: id})
		if !restored.Ready || restored.Issue != "setup-restored" {
			t.Fatal(n, restored)
		}
		for _, file := range files {
			if config(t, local, file.name) != string(file.data) {
				t.Fatal("changed stock configuration", file.name, n)
			}
		}
		if intent, err := local.pendingIntent(); err != nil || intent != nil {
			t.Fatal(n, intent, err)
		}
	}
}
