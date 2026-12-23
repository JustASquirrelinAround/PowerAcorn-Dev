package setup

import (
	"context"
	"errors"
	"os"
	"regexp"
	"slices"
	"time"
)

type usbChange struct {
	Dir       string     `json:"dir"`
	Operation string     `json:"operation"`
	ID        string     `json:"id"`
	Driver    *usbDriver `json:"driver,omitempty"`
}

var changeDirName = regexp.MustCompile(`^before-change-[0-9]{1,10}$`)

// Reconstruct exactly one allowed edit. Never accept unit names, replacement
// file contents or an arbitrary backup path from the journal.
func (intent setupIntent) changePlan() usbPlan {
	c := intent.Change
	p := intent.plan()
	if c == nil || !changeDirName.MatchString(c.Dir) || !p.valid() {
		return nil
	}
	switch c.Operation {
	case USBAdd:
		if c.Driver == nil || c.Driver.ID != c.ID || slices.ContainsFunc(p, func(d usbDriver) bool { return d.Vendor == c.Driver.Vendor && d.Product == c.Driver.Product }) {
			return nil
		}
		p = append(p, *c.Driver)
	case USBTune:
		index := slices.Index(p.ids(), c.ID)
		if index < 0 || c.Driver == nil || p[index].Poll == c.Driver.Poll {
			return nil
		}
		p[index].Poll = c.Driver.Poll
		if p[index] != *c.Driver {
			return nil
		}
	case USBRemove:
		if c.Driver != nil || !slices.Contains(p.ids(), c.ID) {
			return nil
		}
		p = slices.DeleteFunc(p, func(d usbDriver) bool { return d.ID == c.ID })
	default:
		return nil
	}
	if !p.valid() {
		return nil
	}
	return p
}

func (s Service) changeInputs(original, files []configFile, intent *setupIntent) ([]configFile, [][]byte, error) {
	base, err := s.originalFiles(original, intent.plan())
	if err != nil {
		return nil, nil, err
	}
	next := intent.changePlan()
	updated := configuredFiles(configFile{data: base[0]}, configFile{data: base[1]}, next)
	staged := slices.Clone(original)
	staged[0].data = updated[0]
	if !sameConfig(files[1], original[1]) || (!sameConfig(files[0], original[0]) && !sameConfig(files[0], staged[0])) {
		return nil, nil, errors.New("USB settings changed outside the pending edit")
	}
	if _, err = s.originalFiles(staged, next); err != nil {
		return nil, nil, err
	}
	return original, updated, nil
}

func (s Service) driverStopped(ctx context.Context, unit string) bool {
	state := s.unitState(ctx, unit)
	return state == "inactive" || state == "failed"
}

// Resume the side of the atomic ups.conf rename that actually reached disk.
// The only service permitted to change membership is the journaled driver.
func (s Service) recoverChange(ctx context.Context, root *os.Root, files, original []configFile, intent *setupIntent) Result {
	blocked := Result{Issue: "recovery-blocked", Message: "USB recovery paused. Check the backup, NUT clients, drivers and utility power for every remaining UPS. Leave the data cables connected."}
	plan := intent.plan()
	published := !sameConfig(files[0], original[0])
	if published {
		plan = intent.changePlan()
	}
	change := intent.Change
	unit := driverUnit(change.ID)
	present := slices.Contains(plan.ids(), change.ID)
	safe := func() bool {
		return s.Logins != nil && s.unitState(ctx, monitorUnit) == "inactive" && s.unitState(ctx, serverUnit) == "active" && s.unchanged(root, files)
	}
	if !safe() {
		return blocked
	}
	// Verify unaffected drivers and utility power even when upsd is still
	// serving the pre-change membership or the changed driver is stopped.
	checked := func(rollback bool) bool {
		snap, err := s.ReadUPS(ctx, plan.ids())
		if err != nil || snap.Source != "nut" || snap.Quality != "fresh" {
			return false
		}
		seen := make(map[string]bool)
		for _, dev := range snap.Devices {
			if seen[dev.ID] || dev.Remote || (dev.ID != change.ID && !slices.Contains(plan.ids(), dev.ID)) {
				return false
			}
			seen[dev.ID] = true
			if dev.ID == change.ID && dev.HasReadings() && (rollback || dev.VerifiedPower() != "online") {
				return false
			}
		}
		for _, d := range plan {
			if d.ID == change.ID {
				continue
			}
			if s.unitState(ctx, driverUnit(d.ID)) != "active" {
				return false
			}
			ok := false
			for _, dev := range snap.Devices {
				if dev.ID == d.ID && dev.VerifiedPower() == "online" {
					ok = true
				}
			}
			if n, e := s.Logins(ctx, d.ID); !ok || e != nil || n != 0 {
				return false
			}
		}
		if rollback && seen[change.ID] {
			if n, e := s.Logins(ctx, change.ID); e != nil || n != 0 {
				return false
			}
		}
		return ctx.Err() == nil
	}
	if !checked(false) {
		return blocked
	}
	var err error
	if present {
		if s.unitState(ctx, unit) != "active" {
			if !s.driverStopped(ctx, unit) || !safe() {
				return blocked
			}
			if _, err = s.Run(ctx, "start", unit); err != nil {
				// A missing new UPS must not permanently lock the previous
				// installation. Never stop an active or uncertain driver.
				if !published || (change.Operation != USBAdd && change.Operation != USBTune) || !checked(true) ||
					!s.driverStopped(ctx, unit) || !safe() || ctx.Err() != nil ||
					s.replace(root, files[0], original[0].data) != nil {
					return blocked
				}
				files, plan, present, published = original, intent.plan(), change.Operation == USBTune, false
				if present {
					if !safe() {
						return blocked
					}
					if _, err = s.Run(ctx, "start", unit); err != nil {
						return blocked
					}
				}
			}
		}
	} else if !s.driverStopped(ctx, unit) {
		// Never stop an active instance when its identity or clients are uncertain.
		if n, e := s.Logins(ctx, change.ID); e != nil || n != 0 || s.unitState(ctx, unit) != "active" || !safe() {
			return blocked
		}
		if _, err = s.Run(ctx, "stop", unit); err != nil || !s.driverStopped(ctx, unit) {
			return blocked
		}
	}
	if !safe() || (!present && !s.driverStopped(ctx, unit)) || syncDir(s.Config) != nil {
		return blocked
	}
	if _, err = s.Run(ctx, "reload", serverUnit); err != nil {
		return blocked
	}
	for !s.verified(ctx, plan, true) {
		select {
		case <-ctx.Done():
			return blocked
		case <-time.After(time.Second):
		}
	}
	if !safe() || (present && s.unitState(ctx, unit) != "active") || (!present && !s.driverStopped(ctx, unit)) || s.completeSetup(files) != nil {
		return blocked
	}
	message := "The previous USB configuration is active. PowerAcorn verified every UPS."
	if published {
		message = "The USB change is complete. PowerAcorn verified every UPS. Review display names in UPS devices."
	}
	issue := "setup-completed"
	if !published && change.Operation == USBAdd {
		issue = "addition-reverted"
	}
	return Result{Ready: true, Issue: issue, Identifier: plan[0].ID, Additional: plan[1:].ids(), Message: message}
}
