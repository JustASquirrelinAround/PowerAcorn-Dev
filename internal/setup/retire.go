package setup

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"syscall"
)

const RetireNative = "retire-native"

// Only the exact defaults from the completed native setup can be restored.
// Match all five files, their owner and permissions, and the selected supply.
// A directory name or a plausible-looking generated account is insufficient.
func (s Service) backedUpDefaults(id string, files []configFile) bool {
	if s.checkBackups() != nil {
		return false
	}
	root, err := os.OpenRoot(s.Backups)
	if err != nil {
		return false
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return false
	}
	defer dir.Close()
	for {
		entries, err := dir.ReadDir(32)
		if err != nil || len(entries) == 0 {
			return false
		}
		for _, entry := range entries {
			suffix, ok := strings.CutPrefix(entry.Name(), "before-native-")
			if !ok || !primaryToken.MatchString(suffix) {
				continue
			}
			info, e := entry.Info()
			if e != nil || !info.IsDir() || info.Mode().Perm() != 0700 || info.Sys().(*syscall.Stat_t).Uid != s.owner {
				continue
			}
			prefix := entry.Name() + "/"
			marker, e := s.readConfig(root, prefix+"source")
			if e != nil || string(marker.data) != id {
				continue
			}
			match := true
			for _, f := range files {
				saved, e := s.readConfig(root, prefix+f.name)
				stamp, se := s.readConfig(root, prefix+f.name+".sha256")
				if e != nil || se != nil || string(saved.data) != string(f.data) || string(stamp.data) != configDigest(f) {
					match = false
					break
				}
			}
			if match {
				return true
			}
		}
	}
}

// This operation never stops or disables a service. The operator must have
// already retired upsmon on the host. Keep the MONITOR line until the server
// has accepted the account removal, so an interrupted edit can be resumed.
func (s Service) retireNative(ctx context.Context, root *os.Root, files []configFile, req Request) Result {
	blocked := Result{Message: "Remove NUT sharing first. Check that the monitor is inactive and disabled at boot, every UPS is on utility power, no clients are logged in and the original backup still matches."}
	id := req.Identifier
	if len(files) != 5 || req.Device != "" || len(req.Additional) != 0 || !IsIdentifier(id) || s.Logins == nil ||
		s.TrustedGroup == nil || files[3].mode != 0640 || files[4].mode != 0640 || files[3].gid != files[4].gid || files[3].gid != files[0].gid || !s.TrustedGroup(files[3].gid) {
		return blocked
	}
	plan := s.managed(files)
	if !slices.Contains(plan.ids(), id) {
		return blocked
	}
	lines := active(files[4].data)
	if len(lines) == 0 {
		return blocked
	}
	fields := strings.Fields(lines[len(lines)-1])
	if len(fields) != 6 || !primaryToken.MatchString(fields[4]) {
		return blocked
	}
	account, rule := nativeEntries(id, fields[4])
	defaults := slices.Clone(files)
	monitor, ok := strings.CutSuffix(string(files[4].data), rule)
	if !ok || !defaultMonitor([]byte(monitor)) {
		return blocked
	}
	defaults[4].data = []byte(monitor)
	// Absence of the generated account is allowed only for an exact
	// match to the pre-setup file after a partial retirement.
	users, hasAccount := strings.CutSuffix(string(files[3].data), account)
	defaults[3].data = []byte(users)
	if !unconfiguredMonitoring(defaults) || !s.backedUpDefaults(id, defaults) {
		return blocked
	}
	safe := func() bool {
		if ctx.Err() != nil || s.unitState(ctx, serverUnit) != "active" || !s.verified(ctx, plan, true) {
			return false
		}
		for _, d := range plan {
			n, e := s.Logins(ctx, d.ID)
			if e != nil || n != 0 || s.unitState(ctx, driverUnit(d.ID)) != "active" {
				return false
			}
		}
		return s.bootState(ctx, monitorUnit) == "disabled" && s.unitState(ctx, monitorUnit) == "inactive" && s.unchanged(root, files) && ctx.Err() == nil
	}
	if !safe() {
		return blocked
	}
	pending := Result{Message: "Could not verify removal. Keep the monitor off and review Troubleshooting and the native backup before retrying."}
	if hasAccount {
		if s.replace(root, files[3], defaults[3].data) != nil {
			return pending
		}
		files[3] = defaults[3]
	}
	if syncDir(s.Config) != nil || !safe() {
		return pending
	}
	if _, err := s.Run(ctx, "reload", serverUnit); err != nil || !safe() {
		return pending
	}
	if s.replace(root, files[4], defaults[4].data) != nil {
		return pending
	}
	files[4] = defaults[4]
	if syncDir(s.Config) != nil || !safe() {
		return pending
	}
	return Result{Ready: true, Identifier: id, Message: "Removed the local shutdown rule and account. UPS monitoring continues. This server has no automatic shutdown protection."}
}

func nativeEntries(id, secret string) (string, string) {
	return fmt.Sprintf("\n[poweracorn_local]\n    password = %s\n    upsmon primary\n", secret),
		fmt.Sprintf("\nMONITOR %s@127.0.0.1 1 poweracorn_local %s primary\n", id, secret)
}
