package setup

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
)

const (
	SetupStatus = "status"
	Recover     = "recover"
	intentFile  = "pending-usb-setup.json"
)

type Health struct {
	PowerRecovery bool           `json:"powerRecovery,omitempty"`
	ChangePending string         `json:"changePending,omitempty"`
	ResetPending  bool           `json:"resetPending,omitempty"`
	NativePending bool           `json:"nativePending,omitempty"`
	Supply        string         `json:"supply,omitempty"`
	Logins        *int           `json:"logins,omitempty"`
	ServerBoot    string         `json:"serverBoot,omitempty"`
	Drivers       []DriverHealth `json:"drivers,omitempty"`
	Primary       string         `json:"primary,omitempty"`
	MonitorBoot   string         `json:"monitorBoot,omitempty"`
	Configuration string         `json:"configuration,omitempty"`
	ChangedFiles  []string       `json:"changedFiles,omitempty"`
	Setup         string         `json:"setup"`
	Server        string         `json:"server"`
	Monitor       string         `json:"monitor"`
}

type setupIntent struct {
	Version  int        `json:"version"`
	Change   *usbChange `json:"change,omitempty"`
	ResetDir string     `json:"resetDir,omitempty"`
	usbDriver
	Additional usbPlan  `json:"additional,omitempty"`
	Before     []string `json:"before"`
}

func (intent setupIntent) plan() usbPlan {
	return append(usbPlan{intent.usbDriver}, intent.Additional...)
}

func fileDigest(file configFile) [32]byte {
	digest := sha256.New()
	fmt.Fprintf(digest, "%s\x00%d\x00%d\x00%d\x00", file.name, file.mode, file.uid, file.gid)
	_, _ = digest.Write(file.data)
	return [32]byte(digest.Sum(nil))
}

func configDigest(file configFile) string {
	return fmt.Sprintf("%x", fileDigest(file))
}

func syncDir(path string) error {
	dir, err := os.Open(path) // #nosec G304 -- Root-owned setup state or NUT configuration directory.
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

func (s Service) beginIntent(plan usbPlan, files []configFile) error {
	if !plan.valid() || plan[0].ID == legacyIdentifier {
		return errors.New("invalid USB setup")
	}
	return s.recordIntent(plan, files, "")
}

var resetDirName = regexp.MustCompile(`^before-reset-[0-9]{1,10}$`)

func (s Service) recordIntent(plan usbPlan, files []configFile, resetDir string) error {
	intent := setupIntent{Version: 2, usbDriver: plan[0], Additional: plan[1:]}
	if resetDir != "" {
		if !resetDirName.MatchString(resetDir) || !plan.valid() {
			return errors.New("invalid reset")
		}
		intent.ResetDir, intent.Version = resetDir, 3
	}
	return s.persistIntent(intent, files)
}

func (s Service) persistIntent(intent setupIntent, files []configFile) error {
	for _, file := range files {
		intent.Before = append(intent.Before, configDigest(file))
	}
	f, err := os.CreateTemp(s.Backups, ".pending-usb-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err = json.NewEncoder(f).Encode(intent); err != nil {
		return err
	}
	if err = errors.Join(f.Sync(), f.Close()); err != nil {
		return err
	}
	if err = os.Link(f.Name(), filepath.Join(s.Backups, intentFile)); err != nil {
		return err
	}
	return syncDir(s.Backups)
}

func (s Service) pendingIntent() (*setupIntent, error) {
	if err := s.checkBackups(); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(s.Backups)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := openRegular(root, intentFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 ||
		info.Sys().(*syscall.Stat_t).Uid != s.owner || info.Size() > 2048 {
		return nil, errors.New("unsafe setup intent")
	}
	data, err := io.ReadAll(io.LimitReader(f, 2049))
	if err != nil || len(data) > 2048 {
		return nil, errors.New("could not read setup intent")
	}
	var intent setupIntent
	if err := json.Unmarshal(data, &intent); err != nil || intent.Version < 1 || intent.Version > 4 ||
		(intent.Version == 4) != (intent.Change != nil) || intent.Change != nil && intent.changePlan() == nil ||
		(intent.Version == 3 && !resetDirName.MatchString(intent.ResetDir)) ||
		(intent.Version != 3 && (intent.ResetDir != "" || intent.Version < 3 && intent.ID == legacyIdentifier)) ||
		(intent.Version == 1 && (intent.Serial != "" || len(intent.Additional) > 0)) ||
		!intent.plan().valid() || len(intent.Before) < 4 || len(intent.Before) > 5 {
		return nil, errors.New("invalid setup intent")
	}
	return &intent, nil
}

func (s Service) finishIntent() error {
	if err := os.Remove(filepath.Join(s.Backups, intentFile)); err != nil {
		return err
	}
	return syncDir(s.Backups)
}

func (s Service) unitState(ctx context.Context, unit string) string {
	state, err := s.Run(ctx, "show", "--property=ActiveState", "--value", unit)
	if err != nil {
		return "unknown"
	}
	switch state {
	case "active", "inactive", "failed", "activating", "deactivating", "reloading":
		return state
	default:
		return "unknown"
	}
}

func (s Service) health(ctx context.Context, intent *setupIntent, journalErr error) Result {
	result := Result{Ready: true, Health: &Health{
		Setup: "clear", Server: s.unitState(ctx, serverUnit), Monitor: s.unitState(ctx, monitorUnit),
		Primary: s.primaryStatus(), MonitorBoot: s.bootState(ctx, monitorUnit), ServerBoot: s.bootState(ctx, serverUnit), Drivers: s.driverStatus(ctx),
	}}
	if _, err := os.Lstat(filepath.Join(s.Backups, nativePending)); !os.IsNotExist(err) {
		result.Health.NativePending = true
	}
	s.monitorEvidence(ctx, result.Health)
	if journalErr != nil {
		result.Health.Setup = "unknown"
	} else if intent != nil {
		result.Health.Setup = "interrupted"
		result.Health.ResetPending = intent.ResetDir != ""
		if intent.Change != nil {
			result.Health.ChangePending = intent.Change.Operation
		}
		result.Identifier = intent.ID
		result.Additional = intent.Additional.ids()
	} else {
		result.Health.Configuration, result.Health.ChangedFiles = s.configurationStatus()
		result.Health.PowerRecovery = s.supportsReturn(ctx, result.Health)
	}
	return result
}

func (s Service) restoreInputs(files []configFile, intent *setupIntent) ([]configFile, [][]byte, error) {
	if !unconfiguredMonitoring(files) || len(files) != len(intent.Before) {
		return nil, nil, errors.New("native monitoring or NUT configuration changed")
	}
	root, err := os.OpenRoot(s.Backups)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	dir := "before-usb-" + intent.ID
	if intent.ResetDir != "" {
		dir = intent.ResetDir
	} else if intent.Change != nil {
		dir = intent.Change.Dir
	}
	info, err := root.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Uid != s.owner {
		return nil, nil, errors.New("unsafe interrupted setup backup")
	}
	original := append([]configFile(nil), files...)
	for i := range original[:2] {
		backup, err := s.readConfig(root, dir+"/"+files[i].name)
		if err != nil {
			return nil, nil, err
		}
		original[i].data = backup.data
	}
	for i, file := range original {
		if configDigest(file) != intent.Before[i] {
			return nil, nil, errors.New("NUT settings or backup changed since setup started")
		}
	}
	if intent.Change != nil {
		return s.changeInputs(original, files, intent)
	}
	if intent.ResetDir != "" {
		// The digest covers the managed pair in the pre-reset backup. Derive
		// the factory pair only from an exact round trip through that plan.
		factory, err := s.originalFiles(original, intent.plan())
		if err != nil {
			return nil, nil, err
		}
		for i, data := range factory {
			original[i].data = data
		}
	}
	if !factoryConfig(original[0], original[1]) {
		return nil, nil, errors.New("backup is not a first-time NUT configuration")
	}
	staged := configuredFiles(original[0], original[1], intent.plan())
	for i, data := range staged {
		expected := original[i]
		expected.data = data
		if !sameConfig(files[i], original[i]) && !sameConfig(files[i], expected) {
			return nil, nil, errors.New("NUT configuration changed outside of setup")
		}
	}
	return original, staged, nil
}

func (s Service) recover(ctx context.Context, root *os.Root, files []configFile, intent *setupIntent) Result {
	const manual = "PowerAcorn could not safely recover the interrupted setup. Review the NUT services and the original backup on the host."
	fail := func(err error) Result {
		log.Printf("interrupted UPS setup recovery: %v", err)
		return Result{Issue: "recovery-blocked", Message: manual}
	}
	original, staged, err := s.restoreInputs(files, intent)
	if err != nil {
		return fail(err)
	}
	if intent.Change != nil {
		return s.recoverChange(ctx, root, files, original, intent)
	}
	plan := intent.plan()
	allInState := func(state string) bool {
		for _, unit := range append([]string{serverUnit}, plan.units()...) {
			if s.unitState(ctx, unit) != state {
				return false
			}
		}
		return true
	}
	if s.unitState(ctx, monitorUnit) != "inactive" || !s.unchanged(root, files) {
		return fail(errors.New("native monitoring is not confirmed inactive or settings changed"))
	}
	if intent.ResetDir != "" && !allInState("inactive") {
		// A stop may have been interrupted before any file was changed.
		// Restart missing services only for the intact, reviewed managed pair.
		for i, data := range staged {
			expected := original[i]
			expected.data = data
			if !sameConfig(files[i], expected) {
				return fail(errors.New("services active during partial reset"))
			}
		}
		for _, unit := range append(plan.units(), serverUnit) {
			switch s.unitState(ctx, unit) {
			case "active":
				continue
			case "inactive", "failed":
				if s.unitState(ctx, monitorUnit) != "inactive" || !s.unchanged(root, files) {
					return fail(errors.New("reset recovery state changed"))
				}
				if _, err := s.Run(ctx, "start", unit); err != nil {
					return fail(err)
				}
			default:
				return fail(errors.New("cannot verify reset service state"))
			}
		}
	}
	if allInState("active") {
		for i, data := range staged {
			expected := original[i]
			expected.data = data
			if !sameConfig(files[i], expected) {
				return fail(errors.New("running NUT configuration does not match interrupted setup"))
			}
		}
		if !s.verified(ctx, plan, false) || !allInState("active") ||
			s.unitState(ctx, monitorUnit) != "inactive" || !s.unchanged(root, files) {
			return fail(errors.New("could not verify the running UPS setup"))
		}
		if err := s.completeSetup(files); err != nil {
			return fail(err)
		}
		return Result{Ready: true, Issue: "setup-completed", Identifier: intent.ID, Additional: intent.Additional.ids(), Message: "PowerAcorn verified the running UPS setup. Monitoring is available."}
	}
	if !allInState("inactive") {
		return fail(errors.New("NUT server or driver is not confirmed inactive"))
	}
	for i := 1; i >= 0; i-- {
		if sameConfig(files[i], original[i]) {
			continue
		}
		if s.unitState(ctx, monitorUnit) != "inactive" || !allInState("inactive") || !s.unchanged(root, files) {
			return fail(errors.New("NUT services or settings changed during recovery"))
		}
		if err := s.replace(root, files[i], original[i].data); err != nil {
			return fail(err)
		}
		files[i] = original[i]
	}
	if s.unitState(ctx, monitorUnit) != "inactive" || !allInState("inactive") || !s.unchanged(root, original) {
		return fail(errors.New("NUT settings changed during recovery"))
	}
	if err := syncDir(s.Config); err != nil {
		return fail(err)
	}
	if err := s.clearBaseline(); err != nil {
		return fail(err)
	}
	if err := s.finishIntent(); err != nil {
		return fail(err)
	}
	if intent.ResetDir != "" {
		return Result{Ready: true, Issue: "setup-restored", Identifier: intent.ID, Additional: intent.Additional.ids(), Message: "Start over finished. The original NUT settings are restored. Scan for your USB UPS."}
	}
	return Result{Ready: true, Issue: "setup-restored", Message: "The pre-setup NUT settings were restored. Scan for your UPS to try setup again."}
}
