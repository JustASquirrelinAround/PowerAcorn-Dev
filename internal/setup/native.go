package setup

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	NativeReview  = "native-review"
	NativeApply   = "native-apply"
	nativePending = "pending-native"
)

var supportedVersion = regexp.MustCompile(`^Network UPS Tools upsd 2\.8\.[0-9]+(\.[0-9]+)?( |$)`)

// No credentials or arbitrary commands enter this connection. A new login
// corroborates the process state on a previously unconfigured, local server.
func localLogins(ctx context.Context, id string) (int, error) {
	if !IsIdentifier(id) {
		return 0, errors.New("unknown local identifier")
	}
	c, err := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "tcp4", "127.0.0.1:3493")
	if err != nil {
		return 0, err
	}
	defer c.Close()
	return readLoginCount(c, id)
}

func readLoginCount(c net.Conn, id string) (int, error) {
	if err := c.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return 0, err
	}
	scan := bufio.NewScanner(io.LimitReader(c, 1024))
	if _, err := fmt.Fprintln(c, "VER"); err != nil || !scan.Scan() || !supportedVersion.MatchString(scan.Text()) {
		return 0, errors.New("unsupported server")
	}
	if _, err := fmt.Fprintln(c, "GET NUMLOGINS "+id); err != nil || !scan.Scan() {
		return 0, errors.New("login count unavailable")
	}
	count, ok := strings.CutPrefix(scan.Text(), "NUMLOGINS "+id+" ")
	n, err := strconv.ParseUint(count, 10, 16)
	if !ok || err != nil {
		return 0, errors.New("unexpected login count")
	}
	return int(n), nil
}

func managedPlan(data []byte) usbPlan {
	var p usbPlan
	for _, m := range managedSection.FindAllStringSubmatch(string(data), MaxUSB+1) {
		p = append(p, usbDriver{ID: m[1], QX: m[2] == "nutdrv_qx", Vendor: m[3], Product: m[4], Serial: m[5], Poll: m[6]})
	}
	if !p.valid() {
		return nil
	}
	return p
}

// Only the reviewed NUT package defaults. Preserve the distribution's
// shutdown command and power-down flag byte for byte. Never run either.
func defaultMonitor(data []byte) bool {
	lines := active(data)
	for i, line := range lines {
		if line == `POWERDOWNFLAG "/etc/killpower"` {
			lines[i] = "POWERDOWNFLAG /etc/killpower"
		} else if strings.HasPrefix(line, "NOTIFYFLAG ") {
			lines[i] = strings.Join(strings.Fields(line), " ")
		}
	}
	defaults := []string{"MINSUPPLIES 1", `SHUTDOWNCMD "/sbin/shutdown -h +0"`, "POLLFREQ 5", "POLLFREQALERT 5", "HOSTSYNC 15", "DEADTIME 15", "POWERDOWNFLAG /etc/killpower", "RBWARNTIME 43200", "NOCOMMWARNTIME 300", "FINALDELAY 5"}
	if slices.Equal(lines, defaults) {
		return true
	}
	defaults = slices.Insert(defaults, 7, "OFFDURATION 30")
	recent := append(slices.Insert(slices.Clone(defaults), 8, "OVERDURATION -1"), "ALARMCRITICAL 1")
	for _, candidate := range [][]string{defaults, recent} {
		if slices.Equal(lines, candidate) || slices.Equal(lines, slices.Insert(candidate, 7,
			"NOTIFYFLAG ONLINE SYSLOG", "NOTIFYFLAG COMMOK SYSLOG", "NOTIFYFLAG SHUTDOWN SYSLOG",
			"NOTIFYFLAG ONBATT SYSLOG+WALL", "NOTIFYFLAG LOWBATT SYSLOG+WALL", "NOTIFYFLAG FSD SYSLOG+WALL",
			"NOTIFYFLAG NOCOMM SYSLOG+WALL", "NOTIFYFLAG COMMBAD SYSLOG+WALL")) {
			return true
		}
	}
	return false
}

// Arch and openSUSE ship public driver settings as root:root. Credentials
// still require the distribution's private NUT group and mode 0640.
func (s Service) privateMonitorFiles(files []configFile) bool {
	driver, users, monitor := files[0], files[3], files[4]
	return s.TrustedGroup != nil && users.mode == 0640 && monitor.mode == 0640 &&
		users.gid == monitor.gid && s.TrustedGroup(users.gid) &&
		(driver.gid == users.gid || (driver.gid == 0 && driver.mode == 0644))
}

func (s Service) managed(files []configFile) usbPlan {
	p := managedPlan(files[0].data)
	if p == nil {
		return nil
	}
	if status, _ := s.configurationStatus(); status != "matching" && status != "untracked" {
		return nil
	}
	if _, err := s.originalFiles(files, p); err != nil {
		return nil
	}
	return p
}

func (s Service) native(ctx context.Context, root *os.Root, files []configFile, req Request) Result {
	apply := req.Operation == NativeApply
	if req.Device != "" || len(req.Additional) != 0 || (!apply && req.Identifier != "") || len(files) != 5 || s.Logins == nil || s.TrustedGroup == nil {
		return Result{Message: "Automatic shutdown needs a local NUT server and the distribution’s upsmon.conf."}
	}
	p := s.managed(files)
	if p == nil {
		return Result{Message: "Could not match these UPS settings to a PowerAcorn USB backup. Review the existing NUT configuration on the host."}
	}
	id := req.Identifier
	if apply && !slices.Contains(p.ids(), id) {
		return Result{Message: "Choose the UPS that powers this host."}
	}
	pending := filepath.Join(s.Backups, nativePending)
	info, err := os.Lstat(pending)
	resume := !os.IsNotExist(err)
	manual := Result{Issue: "native-review", Message: "Setup could not verify automatic shutdown. Review Troubleshooting and the private backup in /var/lib/poweracorn-setup. Reopen Shutdown → This server to retry. PowerAcorn won’t stop a running monitor."}
	staged := slices.Clone(files)
	before := slices.Clone(files)
	var secret string
	if resume {
		if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 || info.Sys().(*syscall.Stat_t).Uid != s.owner {
			return manual
		}
		saved, e := os.OpenRoot(pending)
		if e != nil {
			return manual
		}
		defer saved.Close()
		marker, e := s.readConfig(saved, "source")
		if e != nil || !slices.Contains(p.ids(), string(marker.data)) || apply && id != string(marker.data) {
			return manual
		}
		id = string(marker.data)
		token, e := s.readConfig(saved, "token")
		if e != nil || !regexp.MustCompile(`^[A-Z2-7]{26}$`).Match(token.data) {
			return manual
		}
		secret = string(token.data)
		for i := range before {
			original, e := s.readConfig(saved, files[i].name)
			if e != nil {
				return manual
			}
			before[i].data = original.data
			stamp, e := s.readConfig(saved, files[i].name+".sha256")
			if e != nil || string(stamp.data) != configDigest(before[i]) {
				return manual
			}
		}
	} else {
		if !s.monitorInactive(ctx) || !unconfiguredMonitoring(files) {
			return Result{Issue: "native-existing", Message: "NUT already has a monitor or custom server settings. Review the login and startup state in Troubleshooting. PowerAcorn will leave these settings in place."}
		}
		secret = rand.Text()
	}
	if !unconfiguredMonitoring(before) || !defaultMonitor(before[4].data) || !s.privateMonitorFiles(before) {
		return Result{Message: "Check the NUT package defaults and root ownership and NUT group permissions (0640) on upsd.users and upsmon.conf. Custom monitoring needs manual review."}
	}
	if !apply && !resume {
		id = p[0].ID
	}
	account, rule := nativeEntries(id, secret)
	staged[3].data = append(slices.Clone(before[3].data), account...)
	staged[4].data = append(slices.Clone(before[4].data), rule...)
	for i := range files {
		if len(staged[i].data) > maxConfigBytes || (!sameConfig(files[i], before[i]) && !sameConfig(files[i], staged[i])) {
			return manual
		}
	}
	if s.unitState(ctx, serverUnit) != "active" || !s.verified(ctx, p, true) {
		return Result{Message: "Wait for fresh utility power readings from every UPS before setting up automatic shutdown."}
	}
	units := append([]string{"nut.target", serverUnit, monitorUnit}, p.units()...)
	for _, unit := range units {
		if b := s.bootState(ctx, unit); b != "enabled" && b != "disabled" {
			return Result{Message: "This NUT service layout needs manual startup review. Check Troubleshooting for masked or missing units."}
		}
	}
	for _, driver := range p.units() {
		if s.unitState(ctx, driver) != "active" {
			return Result{Message: "Check the local UPS drivers in Troubleshooting. Each driver must be running."}
		}
	}
	n, e := s.Logins(ctx, id)
	if e != nil {
		return Result{Message: "Could not check monitor logins on the local NUT 2.8 server."}
	}
	if !resume && n != 0 {
		return Result{Message: "A NUT client is already logged in. Review its role on the host before adding a primary."}
	}
	if !apply {
		review := Result{Ready: true, Message: "Choose the UPS connected to this host’s battery-backed power outlet."}
		scan := s.discover()
		for _, d := range p {
			if !resume || d.ID == id {
				label := vendors[d.Vendor] + " (" + d.Vendor + ":" + d.Product + ")"
				identifier := d.ID
				d.ID = ""
				for _, dev := range scan.devices {
					if scan.drivers[dev.ID] == d {
						label = dev.Label
						break
					}
				}
				review.Devices = append(review.Devices, Device{ID: identifier, Label: label})
			}
		}
		if resume {
			review.Message = "An earlier setup did not finish. Confirm the same UPS to resume and verify the monitor."
		}
		return review
	}
	if !s.unchanged(root, files) {
		return manual
	}
	if !resume {
		dir, e := os.MkdirTemp(s.Backups, ".native-")
		if e != nil {
			return manual
		}
		backup := append(slices.Clone(files), configFile{name: "source", data: []byte(id)}, configFile{name: "token", data: []byte(secret)})
		for _, f := range files {
			backup = append(backup, configFile{name: f.name + ".sha256", data: []byte(configDigest(f))})
		}
		if s.writeBackup(dir, backup) != nil || os.Rename(dir, pending) != nil || syncDir(s.Backups) != nil {
			return manual
		}
	}
	finish := func() bool {
		archive := filepath.Join(s.Backups, "before-native-"+rand.Text())
		if os.Rename(pending, archive) != nil || syncDir(s.Backups) != nil {
			return false
		}
		// The generated login belongs only to the live NUT configuration.
		// Keep the recovery token until the journal has durably retired.
		return os.Remove(filepath.Join(archive, "token")) == nil && syncDir(archive) == nil
	}
	safe := func(c context.Context) bool {
		return s.monitorInactive(c) && s.unchanged(root, files) && s.verified(c, p, true)
	}
	rollback := func() Result {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, i := range []int{4, 3} {
			if !safe(cleanup) {
				return manual
			}
			if !sameConfig(files[i], before[i]) && s.replace(root, files[i], before[i].data) != nil {
				return manual
			}
			files[i] = before[i]
		}
		if !safe(cleanup) || syncDir(s.Config) != nil {
			return manual
		}
		if _, e := s.Run(cleanup, "reload", serverUnit); e != nil || !finish() {
			return manual
		}
		return Result{Message: "Could not activate NUT monitoring. The original settings were restored. Check the NUT service logs."}
	}
	if s.monitorInactive(ctx) {
		if n != 0 {
			return manual
		}
		for _, i := range []int{3, 4} {
			if !safe(ctx) {
				return manual
			}
			if !sameConfig(files[i], staged[i]) && s.replace(root, files[i], staged[i].data) != nil {
				return rollback()
			}
			files[i] = staged[i]
			if syncDir(s.Config) != nil {
				return rollback()
			}
			if i == 3 {
				if !safe(ctx) {
					return manual
				}
				if _, err := s.Run(ctx, "reload", serverUnit); err != nil {
					return rollback()
				}
			}
		}
		if !safe(ctx) {
			return manual
		}
		if _, err := s.Run(ctx, "start", monitorUnit); err != nil {
			if ctx.Err() != nil {
				return manual
			}
			return rollback()
		}
	} else if !resume || !s.unchanged(root, staged) {
		return manual
	}

	for {
		if !s.unchanged(root, staged) || !s.verified(ctx, p, true) {
			return manual
		}
		count, err := s.Logins(ctx, id)
		if err == nil && count == 1 && s.unitState(ctx, monitorUnit) == "active" {
			break
		}
		select {
		case <-ctx.Done():
			return manual
		case <-time.After(time.Second):
		}
	}
	for _, unit := range units {
		if s.bootState(ctx, unit) == "disabled" {
			if !s.unchanged(root, staged) || !s.verified(ctx, p, true) {
				return manual
			}
			if _, err := s.Run(ctx, "enable", unit); err != nil {
				return manual
			}
		}
		if s.bootState(ctx, unit) != "enabled" {
			return manual
		}
	}
	n, e = s.Logins(ctx, id)
	if e != nil || n != 1 || s.unitState(ctx, monitorUnit) != "active" || !s.unchanged(root, staged) || !s.verified(ctx, p, true) || !finish() {
		return manual
	}
	return Result{Ready: true, Identifier: id, Message: "NUT’s monitor is running. PowerAcorn confirmed a local login and enabled startup. Check Troubleshooting after your next planned reboot."}
}
