package live

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"poweracorn/internal/history"
	"poweracorn/internal/monitor"
	"poweracorn/internal/protection"
)

// The only eligible supply is the single native primary. Never import recovery
// from a web backup or infer it from old shutdown history or reachability.
type powerReturn struct {
	protection.RecoveryState
	Boot         string
	Accepted     map[string]string // device name -> SSH endpoint for this outage
	LastAccepted time.Time
	Requested    time.Time
}

func (p powerReturn) pending() bool { return p.Phase == "waiting" || p.Phase == "scheduled" }

func (a *manager) loadReturn(ctx context.Context) error {
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return err
	}
	a.boot = strings.TrimSpace(string(boot))
	if a.boot == "" {
		return unavailable
	}
	if _, err = a.db.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS power_return(id INTEGER PRIMARY KEY CHECK(id=1), data BLOB NOT NULL)"); err != nil {
		return err
	}
	var raw []byte
	err = a.db.QueryRowContext(ctx, "SELECT data FROM power_return WHERE id=1").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	var p powerReturn
	if err != nil || len(raw) > 32768 || json.Unmarshal(raw, &p) != nil || !p.Valid() {
		return unavailable
	}
	// Rebooting the host never initiates a cycle. A service restart in this
	// same boot must collect an entirely new stretch of stable utility readings.
	if p.Boot != a.boot {
		p = powerReturn{RecoveryState: protection.RecoveryState{RecoverySettings: p.RecoverySettings, Phase: "idle"}, Boot: a.boot}
	} else if p.pending() {
		if p.LastAccepted.IsZero() || len(p.Accepted) == 0 {
			return unavailable
		}
		p.Phase = "waiting"
		p.Due = time.Time{}
	}
	a.recovery = p
	return nil
}

func (a *manager) storeReturn(ctx context.Context, p powerReturn) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if _, err = a.db.ExecContext(ctx, "INSERT OR REPLACE INTO power_return(id,data) VALUES(1,?)", raw); err != nil {
		return err
	}
	a.recovery = p
	return nil
}

func (a *manager) returnEvent(ctx context.Context, id, kind, detail string) {
	if a.report == nil {
		return
	}
	// Keep journal I/O outside the SSH control lock.
	a.jobs.Add(1)
	go func() { defer a.jobs.Done(); a.report(ctx, id, "", "", kind, detail) }()
}

func (a *manager) setReturn(ctx context.Context, c protection.RecoverySettings) error {
	if a.returnBusy || a.boot == "" || a.recovery.Phase == "requested" {
		return unavailable
	}
	old := a.recovery
	if c.Enabled {
		if a.requestReturn == nil || old.pending() ||
			a.reading(a.snapshot(), c.UPS).VerifiedPower() != "online" {
			return unavailable
		}
	} else if old.UPS != c.UPS {
		return unavailable
	}
	p := powerReturn{RecoveryState: protection.RecoveryState{RecoverySettings: c, Phase: "idle"}, Boot: a.boot}
	if err := a.storeReturn(ctx, p); err != nil {
		return err
	}
	if old.pending() {
		a.returnEvent(ctx, old.UPS, history.RecoveryCancelled, "Automatic power recovery was switched off.")
	}
	return nil
}

// If a second outage gets far enough for another SSH attempt, a previous
// acceptance must not stand in for a failed or uncertain login this time.
func (a *manager) newAttempt(ctx context.Context, plan protection.DevicePlan) {
	old := a.recovery
	if !old.pending() || old.UPS != plan.UPS || old.Accepted[plan.Name] == "" {
		return
	}
	p := powerReturn{RecoveryState: protection.RecoveryState{RecoverySettings: old.RecoverySettings, Phase: "idle"}, Boot: a.boot}
	if err := a.storeReturn(ctx, p); err != nil {
		a.failReturn(ctx, "Could not clear the previous recovery request.")
		return
	}
	a.returnEvent(ctx, p.UPS, history.RecoveryCancelled, "A new shutdown started. The previous recovery request was canceled.")
}

// Called only for a confirmed automatic submission, including a successful
// reply that arrived just after the first online sample replaced the record.
func (a *manager) accepted(ctx context.Context, plan protection.DevicePlan) {
	p := a.recovery
	if !p.Enabled || p.UPS != plan.UPS || p.Phase == "requested" || a.returnBusy {
		return
	}
	if !p.pending() {
		p.Accepted = make(map[string]string)
		p.Phase = "waiting"
		p.Reason = ""
	} else {
		p.Accepted = maps.Clone(p.Accepted)
	}
	p.Accepted[plan.Name] = plan.Account.Endpoint
	p.LastAccepted = a.now()
	if err := a.storeReturn(ctx, p); err != nil {
		a.failReturn(ctx, "Could not record the automatic shutdown. Check the devices.")
	}
}

func (a *manager) failReturn(ctx context.Context, reason string) {
	p := a.recovery
	p.Phase, p.Reason, p.Due, p.Accepted = "failed", reason, time.Time{}, nil
	if err := a.storeReturn(ctx, p); err != nil {
		a.recovery = p
		log.Print("Could not save power recovery failure")
	}
	a.returnEvent(ctx, p.UPS, history.RecoveryFailed, reason)
}

func nativePriority(v monitor.Device) bool {
	flags := strings.Fields(v.Flags)
	return slices.Contains(flags, "FSD") || slices.Contains(flags, "LB")
}

func (a *manager) observeReturn(ctx context.Context, s monitor.Snapshot) {
	p := a.recovery
	if !p.Enabled || a.returnBusy {
		return
	}
	now := a.now()
	if p.Phase == "requested" {
		if now.Sub(p.Requested) > 2*time.Minute {
			a.failReturn(ctx, "This server is still running after the NUT request. Check the UPS before restarting devices.")
		}
		return
	}
	if !p.pending() {
		return
	}
	v := a.reading(s, p.UPS)
	if nativePriority(v) {
		a.failReturn(ctx, "NUT reported low battery or forced shutdown. Native protection takes priority.")
		return
	}
	if now.Before(p.LastAccepted) || now.Sub(p.LastAccepted) > 2*time.Hour {
		a.failReturn(ctx, "The shutdown record is no longer current. Check the devices.")
		return
	}
	if v.VerifiedPower() != "online" || v.StableUtility == nil {
		if p.Phase == "scheduled" {
			p.Phase, p.Due = "waiting", time.Time{}
			if a.storeReturn(ctx, p) != nil {
				a.failReturn(ctx, "Could not restart the wait for stable utility power.")
				return
			}
			a.returnEvent(ctx, p.UPS, history.RecoveryCancelled, "Utility power could not be confirmed. The full wait starts again after it returns.")
		}
		return
	}
	// Use the later of the two deadlines. Only the monitor's continuous,
	// verified online interval counts, including across missed observer ticks.
	stable := time.Duration(*v.StableUtility) * time.Second
	// A restored supply can strand a router, but a whole-UPS cycle must
	// never cut power to another protected machine that missed its trigger.
	count := 0
	for name, d := range a.devices {
		if d.Plan.UPS != p.UPS {
			continue
		}
		count++
		if endpoint, ok := p.Accepted[name]; !ok || endpoint != d.Plan.Account.Endpoint {
			// A command may still be returning its result when utility
			// power first comes back. Do not announce a partial plan.
			if stable >= 30*time.Second {
				a.failReturn(ctx, "An enabled device did not confirm its shutdown command. Check the devices before cycling power.")
			}
			return
		}
	}
	if count == 0 || len(p.Accepted) != count || a.requestReturn == nil {
		a.failReturn(ctx, "The device list changed or the recovery service is unavailable.")
		return
	}
	wait := time.Duration(p.Wait) * time.Minute
	grace := time.Duration(p.Grace) * time.Minute
	due := s.Sampled.Add(wait - stable)
	if later := p.LastAccepted.Add(grace); later.After(due) {
		due = later
	}
	if p.Phase != "scheduled" || due.Sub(p.Due).Abs() > 2*time.Second {
		p.Phase, p.Due = "scheduled", due.UTC()
		if err := a.storeReturn(ctx, p); err != nil {
			a.failReturn(ctx, "Could not save the recovery time.")
			return
		}
		a.returnEvent(ctx, p.UPS, history.RecoveryScheduled, fmt.Sprintf("Earliest restart request at %s UTC. Turn off automatic power recovery to cancel.", due.UTC().Format("2006-01-02 15:04:05")))
	}
	if stable < wait || now.Sub(p.LastAccepted) < grace || now.Before(due) {
		return
	}
	// Record consumption BEFORE crossing the process boundary. A lost
	// acknowledgement or service crash must never cause a second request.
	p.Phase, p.Requested, p.Accepted, p.Due = "requested", now, nil, time.Time{}
	if err := a.storeReturn(ctx, p); err != nil {
		a.failReturn(ctx, "Could not record the request. No power cycle was requested.")
		return
	}
	a.returnBusy = true
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		ok := a.requestReturn(ctx, p.UPS)
		a.mu.Lock()
		defer a.mu.Unlock()
		a.returnBusy = false
		if !ok {
			a.failReturn(ctx, "Could not confirm the NUT handoff. Check the UPS and server protection. PowerAcorn won’t retry.")
			return
		}
		a.returnEvent(ctx, p.UPS, history.RecoveryRequested, "PowerAcorn asked NUT to shut down this server and restore UPS output.")
	}()
}
