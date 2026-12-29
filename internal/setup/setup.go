package setup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
	"poweracorn/internal/monitor"
	"poweracorn/internal/sshcheck"
	"poweracorn/internal/tempfiles"
)

const (
	maxConfigBytes   = 64 << 10
	legacyIdentifier = "poweracorn"
	serverUnit       = "nut-server.service"
	monitorUnit      = "nut-monitor.service"
)

type Device struct {
	Driver string `json:"driver,omitempty"`
	ID     string `json:"id"`
	Label  string `json:"label"`
}

type Result struct {
	Drivers      map[string]DriverSettings `json:"drivers,omitempty"`
	Share        *ShareStatus              `json:"share,omitempty"`
	Capabilities *Capabilities             `json:"capabilities,omitempty"`
	Additional   []string                  `json:"additional,omitempty"`
	Devices      []Device                  `json:"devices,omitempty"`
	Ready        bool                      `json:"ready"`
	Message      string                    `json:"message"`
	Issue        string                    `json:"issue,omitempty"`
	Identifier   string                    `json:"identifier,omitempty"`
	Health       *Health                   `json:"health,omitempty"`
}

type Request struct {
	Share      *ShareRequest    `json:"share,omitempty"`
	SSH        *sshcheck.Target `json:"ssh,omitempty"`
	Additional []string         `json:"additional,omitempty"`
	Device     string           `json:"device,omitempty"`
	Operation  string           `json:"operation,omitempty"`
	Identifier string           `json:"identifier,omitempty"`
}

type Service struct {
	requestFSD           func(context.Context) error
	shareSupported       func() bool
	shareAddress         func(string) bool
	InspectUPS           func(context.Context, string) (*Capabilities, error)
	Approvals            sshcheck.Approvals
	owner                uint32
	Logins               func(context.Context, string) (int, error)
	TrustedGroup         func(int) bool
	Config, USB, Backups string
	Run                  func(context.Context, ...string) (string, error)
	ReadUPS              func(context.Context, []string) (monitor.Snapshot, error)
}

// The signed installer supplies a fixed layout, never a path from a request.
func nutLayout(layout string) (string, string) {
	switch layout {
	case "nut", "upsd":
		return "/etc/ups", layout
	default:
		return "/etc/nut", "nut"
	}
}

func Production() Service {
	directory, group := nutLayout(os.Getenv("POWERACORN_NUT_LAYOUT"))
	tempfiles.SweepNative("/var/lib/poweracorn-setup")
	tempfiles.Sweep(directory, ".poweracorn-setup-")
	tempfiles.Sweep("/var/lib/poweracorn-setup", ".pending-usb-", ".managed-files-")
	return Service{requestFSD: nativeReturn(), shareSupported: supportsOptionalListener, shareAddress: supportedShareAddress, InspectUPS: localCapabilities, Approvals: sshcheck.HostApprovals(), Logins: localLogins, TrustedGroup: func(gid int) bool {
		g, e := user.LookupGroup(group)
		return e == nil && g.Gid == strconv.Itoa(gid)
	}, Config: directory, USB: "/sys/bus/usb/devices", Backups: "/var/lib/poweracorn-setup",
		Run: func(ctx context.Context, args ...string) (string, error) {
			cmd := exec.CommandContext(ctx, "/usr/bin/systemctl", args...) // #nosec G204 -- Fixed unit names and operations supplied by setup.
			out, err := cmd.Output()
			return strings.TrimSpace(string(out)), err
		},
		ReadUPS: func(ctx context.Context, _ []string) (monitor.Snapshot, error) {
			m := monitor.NewNUT(time.Now)
			if err := m.Poll(ctx); err != nil {
				return monitor.Snapshot{}, err
			}
			return m.Snapshot(), nil
		},
	}
}

var hexID = regexp.MustCompile(`^[a-f0-9]{4}$`)
var vendors = map[string]string{
	"0665": "Belkin / Voltronic", "0d9f": "PowerCOM", "03f0": "HP",
	"051d": "APC", "0764": "CyberPower", "0463": "Eaton", "09ae": "Tripp Lite", "10af": "Vertiv", "06da": "Phoenixtec",
}

func attribute(dir, name string) string {
	data, _ := os.ReadFile(filepath.Join(dir, name)) // #nosec G304 -- Reads fixed attributes under the kernel USB tree.
	return strings.TrimSuffix(string(data), "\n")
}

type configFile struct {
	name     string
	data     []byte
	mode     fs.FileMode
	uid, gid int
}

// os.Root confines symlinks but resolves links within the root, even when
// O_NOFOLLOW is passed. Require the reviewed directory entry itself to be
// a regular file and check that the open descriptor still refers to it.
func openRegular(root *os.Root, name string) (*os.File, error) {
	entry, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !entry.Mode().IsRegular() {
		return nil, errors.New("unexpected setup file type")
	}
	f, err := root.OpenFile(name, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || !os.SameFile(entry, info) {
		_ = f.Close()
		return nil, errors.New("setup file changed while opening")
	}
	return f, nil
}

func (s Service) readConfig(root *os.Root, name string) (configFile, error) {
	f, err := openRegular(root, name)
	if err != nil {
		return configFile{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return configFile{}, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || stat.Nlink != 1 || stat.Uid != s.owner || info.Mode().Perm()&0022 != 0 || info.Size() > maxConfigBytes {
		return configFile{}, fmt.Errorf("unsafe NUT configuration file %s", name)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxConfigBytes+1))
	if err != nil || len(data) > maxConfigBytes {
		return configFile{}, fmt.Errorf("could not read NUT configuration file %s", name)
	}
	return configFile{name, data, info.Mode().Perm(), int(stat.Uid), int(stat.Gid)}, nil
}

func active(data []byte) []string {
	var lines []string
	for _, line := range strings.Split(string(data), "\n") {
		line, _, _ = strings.Cut(line, "#")
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func (s Service) readConfigs(root *os.Root) ([]configFile, error) {
	var files []configFile
	for _, name := range []string{"ups.conf", "nut.conf", "upsd.conf", "upsd.users", "upsmon.conf"} {
		f, err := s.readConfig(root, name)
		if name == "upsmon.conf" && os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, nil
}

func factoryConfig(ups, nut configFile) bool {
	mode := active(nut.data)
	drivers := active(ups.data)
	return len(mode) == 1 && mode[0] == "MODE=none" &&
		(len(drivers) == 0 || (len(drivers) == 1 && strings.Join(strings.Fields(drivers[0]), "") == "maxretry=3"))
}

func unconfiguredMonitoring(files []configFile) bool {
	for _, f := range files[2:] {
		lines := active(f.data)
		if f.name == "upsmon.conf" {
			for _, line := range lines {
				if strings.HasPrefix(strings.ToUpper(line), "MONITOR") {
					return false
				}
			}
		} else if len(lines) > 0 {
			return false
		}
	}
	return true
}

func (s Service) unchanged(root *os.Root, files []configFile) bool {
	now, err := s.readConfigs(root)
	if err != nil || len(now) != len(files) {
		return false
	}
	for i, f := range files {
		if !sameConfig(now[i], f) {
			return false
		}
	}
	return true
}

func sameConfig(a, b configFile) bool {
	return a.name == b.name && bytes.Equal(a.data, b.data) && a.mode == b.mode && a.uid == b.uid && a.gid == b.gid
}

func (s Service) configRoot() (*os.Root, error) {
	info, err := os.Lstat(s.Config)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0022 != 0 || info.Sys().(*syscall.Stat_t).Uid != s.owner {
		return nil, errors.New("unsafe NUT configuration directory")
	}
	return os.OpenRoot(s.Config)
}

func (s Service) Handle(ctx context.Context, request Request) Result {
	if (request.Share != nil) != (request.Operation == ShareApply) || (request.Operation == ShareReview || request.Operation == ShareApply) && (request.SSH != nil || request.Device != "" || len(request.Additional) > 0 || !IsIdentifier(request.Identifier)) {
		return Result{Issue: "invalid"}
	}
	if request.Operation == Inspect {
		if request.Device != "" || len(request.Additional) > 0 || request.SSH != nil || s.InspectUPS == nil || !localID.MatchString(request.Identifier) {
			return Result{Message: "Choose a local UPS."}
		}
		caps, err := s.InspectUPS(ctx, request.Identifier)
		if err != nil {
			return Result{Message: "Could not read both capability lists. Check the driver connection and NUT version."}
		}
		return Result{Ready: true, Capabilities: caps}
	}
	if request.SSH != nil {
		if request.Identifier != "" || request.Device != "" || len(request.Additional) != 0 || !request.SSH.Valid() {
			return Result{Issue: "invalid"}
		}
		switch request.Operation {
		case "ssh-access-status":
			approved, manual := s.Approvals.Access(*request.SSH)
			if manual {
				return Result{Ready: approved, Issue: "host-policy"}
			}
			return Result{Ready: approved}
		case "ssh-pin-status":
			return Result{Ready: s.Approvals.Pinned(*request.SSH)}
		case "approve-ssh", "revoke-ssh":
		default:
			return Result{Issue: "invalid"}
		}
		// Under the setup lock, distinguish a new grant so a failed first
		// password save cannot revoke an older or manually managed approval.
		existing := s.Approvals.Pinned(*request.SSH)
		state := s.Approvals.Change(*request.SSH, request.Operation == "approve-ssh")
		if !existing && state == "approved" {
			return Result{Ready: true, Issue: "created"}
		}
		return Result{Issue: state, Ready: state == "approved" || state == "revoked"}
	}
	if len(request.Additional) >= MaxUSB || len(request.Additional) > 0 && request.Device == "" && request.Identifier == "" {
		return Result{Message: "Review the selected UPS devices again."}
	}
	intent, journalErr := s.pendingIntent()
	if request.Operation == SetupStatus && request.Device == "" && request.Identifier == "" {
		return s.health(ctx, intent, journalErr)
	}
	if journalErr != nil {
		return Result{Issue: "recovery-blocked", Message: "PowerAcorn could not verify its setup journal. Review the setup backup directory on the host."}
	}
	if intent != nil && request.Operation != Recover {
		return Result{Issue: "setup-interrupted", Identifier: intent.ID, Message: "The previous UPS setup was interrupted. Recover the setup before continuing."}
	}
	if request.Operation == Recover && (intent == nil || request.Identifier != intent.ID || !slices.Equal(request.Additional, intent.Additional.ids()) || request.Device != "") {
		return Result{Message: "Reopen UPS setup and review the current recovery status."}
	}
	root, err := s.configRoot()
	if err != nil {
		return Result{Message: "Could not open the NUT settings. Ask the host administrator to check the NUT installation."}
	}
	defer root.Close()
	files, err := s.readConfigs(root)
	if err != nil {
		return Result{Message: "Could not read the NUT settings safely. Ask the host administrator to review the NUT configuration files."}
	}
	if request.Operation == NativeReview || request.Operation == NativeApply {
		return s.native(ctx, root, files, request)
	}
	if _, err := os.Lstat(filepath.Join(s.Backups, nativePending)); !os.IsNotExist(err) {
		return Result{Message: "Reopen Shutdown → This server to finish the interrupted setup first."}
	}
	switch request.Operation {
	case RetireNative:
		return s.retireNative(ctx, root, files, request)
	case ShareReview, ShareApply:
		return s.share(ctx, root, files, request)
	case USBReview, USBAdd, USBRemove, USBTune:
		return s.changeUSB(ctx, root, files, request)
	case Recover:
		return s.recover(ctx, root, files, intent)
	case ResetPreview:
		if request.Device != "" || request.Identifier != "" {
			return Result{Message: "Return to UPS setup and open Start over again."}
		}
		return s.reset(ctx, root, files, nil)
	case ResetApply:
		if request.Device != "" || !IsIdentifier(request.Identifier) {
			return Result{Message: "Review the UPS you want to remove before starting over."}
		}
		return s.reset(ctx, root, files, append([]string{request.Identifier}, request.Additional...))
	case "":
		if request.Identifier != "" {
			return Result{Message: "PowerAcorn assigns the NUT identifier during setup."}
		}
	default:
		return Result{Message: "Reopen UPS setup and choose a setup action."}
	}
	if !factoryConfig(files[0], files[1]) || !unconfiguredMonitoring(files) {
		return Result{Message: "USB setup is for a first NUT configuration. If NUT already monitors your UPS, open Add a UPS and choose Remember these UPS devices."}
	}
	scan := s.discover()
	if request.Device == "" {
		result := Result{Ready: true, Devices: scan.devices}
		if scan.ambiguous {
			result.Issue = "ambiguous-usb"
			result.Message = "Some identical USB devices have missing, unsupported or repeated serial numbers. PowerAcorn can’t safely select them. To monitor one, leave only its USB data cable connected and scan again. Keep the equipment powered. Keep the other matching data cables disconnected while monitoring."
		}
		return result
	}
	keys := append([]string{request.Device}, request.Additional...)
	plan := scan.selectPlan(keys)
	if plan == nil {
		return Result{Message: "The USB selection changed or is ambiguous. Scan again and review each device."}
	}
	result := s.apply(ctx, root, files, plan, keys)
	log.Printf("first USB setup for %d device(s) completed (verified=%t)", len(plan), result.Ready)
	return result
}

func driverUnit(id string) string { return "nut-driver@" + id + ".service" }

func configuredFiles(ups, nut configFile, plan usbPlan) [][]byte {
	var sections strings.Builder
	sections.Write(ups.data)
	for _, driver := range plan {
		fmt.Fprintf(&sections, "\n[%s]\n    driver = %s\n    port = auto\n    vendorid = %s\n    productid = %s\n", driver.ID, driver.driverName(), driver.Vendor, driver.Product)
		if driver.Serial != "" {
			fmt.Fprintf(&sections, "    serial = \"^%s$\"\n", driver.Serial)
		}
		if driver.Poll != "" {
			fmt.Fprintf(&sections, "    pollinterval = %s\n", driver.Poll)
		}
	}
	updated := [][]byte{[]byte(sections.String()), nil}
	// Match the validated active setting even if it is the first line or has indentation.
	modeUpdated := strings.Split(string(nut.data), "\n")
	for i, line := range modeUpdated {
		if lines := active([]byte(line)); len(lines) == 1 && lines[0] == "MODE=none" {
			modeUpdated[i] = strings.Replace(line, "MODE=none", "MODE=netserver", 1)
		}
	}
	updated[1] = []byte(strings.Join(modeUpdated, "\n"))
	return updated
}

func (s Service) apply(ctx context.Context, root *os.Root, files []configFile, plan usbPlan, keys []string) Result {
	for _, unit := range []string{serverUnit, monitorUnit} {
		state, _ := s.Run(ctx, "is-active", unit)
		if state != "inactive" && state != "failed" {
			return Result{Message: "Setup paused because PowerAcorn could not confirm that NUT services are stopped. Ask the host administrator to check their status before retrying."}
		}
	}
	for i := range plan {
		var originals []configFile
		if i == 0 {
			originals = files[:2]
		}
		id, err := s.reserveBackup(originals)
		if err != nil {
			log.Printf("first UPS backup failed: %v", err)
			return Result{Message: "Could not save a backup of the NUT settings. Ask the host administrator to check disk space and permissions before retrying."}
		}
		plan[i].ID = id
		driver := driverUnit(id)
		state, _ := s.Run(ctx, "is-active", driver)
		if state != "inactive" && state != "failed" {
			return Result{Message: "Setup paused because PowerAcorn could not confirm that NUT services are stopped. Ask the host administrator to check their status before retrying."}
		}
	}
	if !plan.valid() {
		return Result{Message: "Review the selected USB devices again."}
	}
	id := plan[0].ID
	others := plan[1:].ids()
	updated := configuredFiles(files[0], files[1], plan)
	for _, data := range updated {
		if len(data) > maxConfigBytes {
			return Result{Message: "The proposed NUT settings exceed the file size limit. Ask the host administrator to review the configuration."}
		}
	}
	if !s.unchanged(root, files) {
		return Result{Message: "NUT configuration changed. Reopen setup to review it."}
	}

	if err := s.beginIntent(plan, files); err != nil {
		log.Printf("record first UPS setup intent: %v", err)
		return Result{Message: "Could not reliably save the setup journal. Check disk space and permissions on the host."}
	}

	// The expected set includes untouched files and permissions as well as staged edits.
	staged := append([]configFile(nil), files...)
	safe := func(check context.Context) bool {
		return s.monitorInactive(check) && s.unchanged(root, staged)
	}
	manual := Result{Message: "Setup paused. PowerAcorn could not safely confirm or restore the NUT settings. Review the services and backup in /var/lib/poweracorn-setup before retrying.", Issue: "rollback"}
	written := 0
	serverAttempted := false
	rollback := func(message string, cause error) Result {
		log.Printf("first UPS setup failed: %s (%v)", message, cause)
		cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if !safe(cleanup) {
			return manual
		}
		// The distro path watcher can start every generated driver as soon as
		// ups.conf is published, before our first explicit start succeeds.
		units := plan.units()
		if serverAttempted {
			units = append([]string{serverUnit}, units...)
		}
		stopped := func() bool {
			for _, unit := range units {
				state, _ := s.Run(cleanup, "is-active", unit)
				if state != "inactive" && state != "failed" {
					return false
				}
			}
			return true
		}
		if written > 0 {
			if _, err := s.Run(cleanup, append([]string{"stop"}, units...)...); err != nil {
				log.Printf("first UPS setup could not stop staged NUT units: %v", err)
				return manual
			}
		}
		for i := written - 1; i >= 0; i-- {
			if !safe(cleanup) || !stopped() || s.replace(root, staged[i], files[i].data) != nil {
				return manual
			}
			staged[i] = files[i]
		}
		if !safe(cleanup) || !stopped() || syncDir(s.Config) != nil || s.finishIntent() != nil {
			return manual
		}
		return Result{Message: message + " The previous settings were restored."}
	}
	for i, data := range updated {
		if !safe(ctx) {
			return manual
		}
		if err := s.replace(root, files[i], data); err != nil {
			return rollback("Could not save the NUT settings. Ask the host administrator to check file permissions and disk space.", err)
		}
		staged[i].data = data
		written++
	}
	if err := syncDir(s.Config); err != nil {
		return rollback("Could not reliably save the NUT settings. Check the host filesystem.", err)
	}
	if !safe(ctx) {
		return manual
	}
	if s.discover().selectPlan(keys) == nil {
		return rollback("The USB devices changed. Scan again.", errors.New("USB selection changed"))
	}
	for _, driver := range plan.units() {
		if !safe(ctx) {
			return manual
		}
		if _, err := s.Run(ctx, "start", driver); err != nil {
			description := "USB HID"
			for _, unit := range plan {
				if unit.QX && driverUnit(unit.ID) == driver {
					description = "nutdrv_qx"
				}
			}
			result := rollback("NUT could not start the "+description+" driver. Open Fix USB permissions, then try applying setup again.", err)
			if result.Issue == "" {
				result.Issue = "driver-start"
			}
			return result
		}
		if !safe(ctx) {
			return manual
		}
	}
	serverAttempted = true
	if _, err := s.Run(ctx, "start", serverUnit); err != nil {
		return rollback("NUT could not start its local server. Ask the host administrator to check the NUT server log.", err)
	}
	for {
		if s.verified(ctx, plan, false) {
			if s.discover().selectPlan(keys) == nil {
				return rollback("The USB devices changed. Scan again.", errors.New("USB selection changed"))
			}
			if !safe(ctx) {
				return manual
			}
			if err := s.completeSetup(staged); err != nil {
				log.Printf("finalize first UPS setup journal: %v", err)
				return Result{Ready: true, Message: "UPS readings were verified. Reopen UPS setup if prompted to finish recovery.", Identifier: id, Additional: others}
			}
			message := "UPS connected. PowerAcorn is receiving readings."
			if len(plan) > 1 {
				message = fmt.Sprintf("PowerAcorn verified readings from all %d UPS devices.", len(plan))
			}
			return Result{Ready: true, Message: message + s.startupNote(ctx, plan), Identifier: id, Additional: others}
		}

		select {
		case <-ctx.Done():
			return rollback("NUT started, but PowerAcorn could not verify UPS readings. Check the data cable, then ask the host administrator to check the driver log if the problem continues.", ctx.Err())
		case <-time.After(time.Second):
		}
	}
}

func (s Service) replace(root *os.Root, old configFile, data []byte) error {
	f, err := os.CreateTemp(s.Config, ".poweracorn-setup-")
	if err != nil {
		return err
	}
	name := filepath.Base(f.Name())
	defer func() { _ = root.Remove(name) }()
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Chown(old.uid, old.gid); err != nil {
		return err
	}
	if err := f.Chmod(old.mode); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	current, err := s.readConfig(root, old.name)
	if err != nil {
		return err
	}
	if !sameConfig(current, old) {
		return fmt.Errorf("NUT configuration changed during setup")
	}
	return root.Rename(name, old.name)
}
