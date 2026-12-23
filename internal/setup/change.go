package setup

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const (
	USBTune   = "usb-tune"
	USBReview = "usb-review"
	USBAdd    = "usb-add"
	USBRemove = "usb-remove"
)

type DriverSettings struct {
	Name string `json:"name"`
	Poll string `json:"poll"`
}

// Never broaden a live wildcard selector to cover two attached devices.
// Keep all existing identifiers and only append a disjoint selector.
func availableUSB(scan discovery, current usbPlan) []Device {
	var candidates []Device
	if len(current) >= MaxUSB {
		return nil
	}
	for _, dev := range scan.devices {
		d := scan.drivers[dev.ID]
		if !slices.ContainsFunc(current, func(old usbDriver) bool { return old.Vendor == d.Vendor && old.Product == d.Product }) {
			candidates = append(candidates, dev)
		}
	}
	return candidates
}

func (s Service) changeUSB(ctx context.Context, root *os.Root, files []configFile, req Request) Result {
	current := s.managed(files)
	blocked := Result{Message: "USB changes require an unchanged PowerAcorn USB setup, no custom NUT clients or running shutdown monitor, and utility power on every UPS. Review Troubleshooting."}
	if current == nil || !unconfiguredMonitoring(files) || s.Logins == nil || !s.monitorInactive(ctx) || s.unitState(ctx, serverUnit) != "active" || !s.verified(ctx, current, true) {
		return blocked
	}
	for _, d := range current {
		if count, e := s.Logins(ctx, d.ID); e != nil || count != 0 || s.unitState(ctx, driverUnit(d.ID)) != "active" {
			return blocked
		}
	}
	scan := s.discover()
	candidates := availableUSB(scan, current)
	if req.Operation == USBReview && req.Device == "" && req.Identifier == "" && len(req.Additional) == 0 {
		drivers := map[string]DriverSettings{}
		for _, d := range current {
			drivers[d.ID] = DriverSettings{Name: d.driverName(), Poll: d.Poll}
		}
		return Result{Ready: true, Drivers: drivers, Identifier: current[0].ID, Additional: current[1:].ids(), Devices: candidates}
	}
	stale := Result{Message: "The device list changed or this UPS cannot be selected. Close this window and select Scan for UPS again."}
	backupFailure := Result{Message: "Could not verify a private copy of the previous settings. Check the setup service and backup directory."}
	original, err := s.originalFiles(files, current)
	if err != nil {
		return backupFailure
	}
	base := slices.Clone(files[:2])
	base[0].data = original[0]
	base[1].data = original[1]
	next := slices.Clone(current)
	id := req.Identifier
	adding := req.Operation == USBAdd
	tuning := req.Operation == USBTune
	index := slices.Index(current.ids(), id)
	switch {
	case tuning && index >= 0 && len(req.Additional) == 1 && req.Additional[0] == current[index].Poll && ValidPoll(req.Device) && req.Device != current[index].Poll:
		next[index].Poll = req.Device
	case adding && slices.Equal(current.ids(), append([]string{req.Identifier}, req.Additional...)) && slices.ContainsFunc(candidates, func(d Device) bool { return d.ID == req.Device }):
		id, err = s.reserveBackup(base)
		if err != nil {
			return backupFailure
		}
		d := scan.drivers[req.Device]
		d.ID = id
		next = append(next, d)
		if state := s.unitState(ctx, driverUnit(id)); state != "inactive" && state != "failed" {
			return blocked
		}
	case req.Operation == USBRemove && req.Device == "" && len(current) > 1 && slices.Contains(current.ids(), id):
		next = slices.DeleteFunc(next, func(d usbDriver) bool { return d.ID == id })
		if !slices.Equal(req.Additional, next.ids()) {
			return stale
		}
		// Original group setup reserved empty directories for extra members.
		if id == current[0].ID {
			dir := filepath.Join(s.Backups, "before-usb-"+next[0].ID)
			info, e := os.Lstat(dir)
			if e != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
				return backupFailure
			}
			entries, e := os.ReadDir(dir)
			if e != nil || len(entries) == 0 && s.writeBackup(dir, base) != nil {
				return backupFailure
			}
		}
	default:
		return stale
	}
	if !next.valid() {
		return stale
	}
	staged := slices.Clone(files)
	staged[0].data = configuredFiles(base[0], base[1], next)[0]
	if len(staged[0].data) > maxConfigBytes {
		return blocked
	}
	if _, err := s.originalFiles(staged, next); err != nil {
		return backupFailure
	}
	dir, err := os.MkdirTemp(s.Backups, "before-change-")
	if err != nil || s.writeBackup(dir, files[:2]) != nil {
		return backupFailure
	}
	expected := files
	safe := func(c context.Context) bool { return s.monitorInactive(c) && s.unchanged(root, expected) }
	manual := Result{Issue: "rollback", Message: "Reopen UPS setup and select Review recovery. PowerAcorn could not confirm the USB change."}
	unit := driverUnit(id)
	published := false
	rollback := func() Result {
		cleanup, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		if !safe(cleanup) {
			return manual
		}
		if (adding || tuning) && published {
			if _, e := s.Run(cleanup, "stop", unit); e != nil || !s.driverStopped(cleanup, unit) {
				return manual
			}
		}
		if !sameConfig(expected[0], files[0]) {
			if !safe(cleanup) || s.replace(root, expected[0], files[0].data) != nil {
				return manual
			}
			expected = files
		}
		if !safe(cleanup) || syncDir(s.Config) != nil {
			return manual
		}
		if !adding {
			if _, e := s.Run(cleanup, "start", unit); e != nil {
				return manual
			}
		}
		if !safe(cleanup) {
			return manual
		}
		if _, e := s.Run(cleanup, "reload", serverUnit); e != nil {
			return manual
		}
		for !s.verified(cleanup, current, true) {
			select {
			case <-cleanup.Done():
				return manual
			case <-time.After(time.Second):
			}
		}
		if !safe(cleanup) || (adding && !s.driverStopped(cleanup, unit)) || s.completeSetup(files) != nil {
			return manual
		}
		return Result{Message: "The USB change failed. PowerAcorn restored the original settings and verified the previous readings."}
	}
	if !s.verified(ctx, current, true) || !safe(ctx) {
		return blocked
	}
	if adding {
		if d, ok := s.discover().drivers[req.Device]; !ok || d != scan.drivers[req.Device] {
			return stale
		}
	} else {
		if n, e := s.Logins(ctx, id); e != nil || n != 0 {
			return blocked
		}
	}
	change := &usbChange{Dir: filepath.Base(dir), Operation: req.Operation, ID: id}
	if tuning {
		change.Driver = &next[index]
	} else if adding {
		change.Driver = &next[len(next)-1]
	}
	intent := setupIntent{Version: 4, usbDriver: current[0], Additional: current[1:], Change: change}
	if intent.changePlan() == nil || s.persistIntent(intent, files) != nil {
		return backupFailure
	}
	if !safe(ctx) || !s.verified(ctx, current, true) {
		return manual
	}
	if !adding {
		if n, e := s.Logins(ctx, id); e != nil || n != 0 {
			return manual
		}
		if _, err := s.Run(ctx, "stop", unit); err != nil || !s.driverStopped(ctx, unit) {
			return rollback()
		}
	}
	if !safe(ctx) || s.replace(root, files[0], staged[0].data) != nil {
		return rollback()
	}
	published = true
	expected = staged
	if syncDir(s.Config) != nil || !safe(ctx) {
		return rollback()
	}
	if adding || tuning {
		if _, err := s.Run(ctx, "start", unit); err != nil {
			return rollback()
		}
	}
	if !safe(ctx) {
		return manual
	}
	if _, err := s.Run(ctx, "reload", serverUnit); err != nil {
		return rollback()
	}
	for !s.verified(ctx, next, true) {
		select {
		case <-ctx.Done():
			return rollback()
		case <-time.After(time.Second):
		}
	}
	if !safe(ctx) {
		return manual
	}
	if (!adding && !tuning && !s.driverStopped(ctx, unit)) || (tuning && s.unitState(ctx, unit) != "active") || s.completeSetup(staged) != nil {
		return manual
	}
	return Result{Ready: true, Identifier: id, Message: "USB settings updated. PowerAcorn verified readings from every configured UPS." + s.startupNote(ctx, next)}
}
