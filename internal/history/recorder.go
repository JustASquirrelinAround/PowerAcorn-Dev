// Package history records observed power and communication events. It has no control interface.
package history

import (
	"context"
	"crypto/rand"
	"maps"
	"slices"
	"strings"
	"time"

	"poweracorn/internal/monitor"
)

const (
	PowerUnstable         = "power_unstable"
	OnBattery             = "on_battery"
	UtilityRestored       = "utility_restored"
	LowBattery            = "low_battery"
	CommunicationLost     = "communication_lost"
	CommunicationRestored = "communication_restored"
	DeviceAdded           = "device_added"
	DeviceRemoved         = "device_removed"
)

const (
	RecoveryScheduled = "recovery_scheduled"
	RecoveryFailed    = "recovery_failed"
	RecoveryRequested = "recovery_requested"
	RecoveryCancelled = "recovery_cancelled"
	DeviceDown        = "device_unreachable"
	DeviceBack        = "device_back_online"
	AllBack           = "devices_recovered"
	StillDown         = "devices_still_unreachable"
	ShutdownOK        = "shutdown_completed"
	ShutdownFailed    = "shutdown_failed"
	ShutdownUnknown   = "shutdown_uncertain"
	BatteryReview     = "battery_review"
	SelfTest          = "battery_test"
)

type Event struct {
	Timing    *ShutdownTiming `json:"timing,omitempty"`
	recovered bool
	Target    string            `json:"target,omitempty"`
	Command   string            `json:"command,omitempty"`
	Detail    string            `json:"detail,omitempty"`
	ID        int64             `json:"id"`
	At        time.Time         `json:"at"`
	Device    string            `json:"device,omitempty"`
	Kind      string            `json:"kind"`
	Charge    *int              `json:"charge,omitempty"`
	Runtime   *int              `json:"runtimeSeconds,omitempty"`
	BeforeGap time.Time         `json:"beforeGap,omitzero"`
	Outage    OutageObservation `json:"outage,omitzero"`
	key       string
}

type deviceState struct {
	test       string
	burst      powerBurst
	power      string
	reported   string
	reportedAt time.Time
	verified   string
	verifiedAt time.Time
	low        bool
	fresh      bool
	hasStatus  bool
	powerGap   bool
	conditions uint8
	outage     OutageObservation
}

var conditionEvents = [...]struct{ flag, raised, cleared string }{
	{"RB", "replace_battery_reported", "replace_battery_cleared"},
	{"OVER", "overload_reported", "overload_cleared"},
	{"BYPASS", "bypass_entered", "bypass_left"},
	{"ALARM", "alarm_reported", "alarm_cleared"},
	{"FSD", "forced_shutdown_reported", "forced_shutdown_cleared"},
}

// ValidKind reports which events may be selected as inbox filters.
func ValidKind(kind string) bool {
	switch kind {
	// Old settings and mail routes may still include these filter names.
	case "rehearsal_power_on_complete", "rehearsal_power_on_stopped", "rehearsal_complete", "rehearsal_stopped":
		return true
	case RecoveryScheduled, RecoveryFailed, RecoveryRequested, RecoveryCancelled, DeviceDown, DeviceBack, AllBack, StillDown, ShutdownOK, ShutdownFailed, ShutdownUnknown, BatteryReview, SelfTest, PowerUnstable, OnBattery, UtilityRestored, LowBattery, CommunicationLost, CommunicationRestored, DeviceAdded, DeviceRemoved:
		return true
	}
	for _, event := range conditionEvents {
		if kind == event.raised || kind == event.cleared {
			return true
		}
	}
	return false
}

type observations struct {
	resume   map[string]Event
	previous map[string]deviceState
	last     time.Time
	lost     bool
}

func (o *observations) observe(snap monitor.Snapshot, now time.Time) []Event {
	if snap.Quality != "fresh" || snap.Sampled.IsZero() {
		if o.last.IsZero() || o.lost || (snap.Quality != "offline" && snap.Quality != "stale") {
			return nil
		}
		o.lost = true
		return []Event{{At: now.UTC(), Kind: CommunicationLost}}
	}
	if snap.Sampled.Equal(o.last) {
		return nil
	}

	at := snap.Sampled.UTC()
	gap := snap.Sampled.Sub(o.last)
	if gap < 0 {
		// The new clock reading cannot bound a transition from the old one.
		o.previous = nil
	}
	var events []Event
	if o.lost {
		events = append(events, Event{At: at, Kind: CommunicationRestored})
	}
	consecutive := !o.lost && !o.last.IsZero() && gap > 0 && gap <= 10*time.Second
	current := make(map[string]deviceState, len(snap.Devices))
	for _, device := range snap.Devices {
		before, observed := o.previous[device.ID]
		event := Event{At: at, Device: device.ID}
		if consecutive && !observed {
			event.Kind = DeviceAdded
			events = append(events, event)
		}
		if !device.HasReadings() {
			if consecutive && before.fresh {
				event.Kind = CommunicationLost
				events = append(events, event)
			}
			before.fresh = false
			if device.Quality == monitor.DeviceNotListed {
				delete(o.resume, device.ID)
				before = deviceState{}
			}
			current[device.ID] = before
			continue
		}
		state := stateOf(device, at)
		state.test = before.test
		if value := strings.TrimSpace(device.Details["ups.test.result"]); value != "" && value != before.test && len(value) <= 128 {
			state.test = value
			events = append(events, Event{Device: device.ID, At: at, Kind: SelfTest, Detail: value})
		}
		event.Charge, event.Runtime = device.Charge, device.Runtime
		if consecutive && observed && !before.fresh {
			event.Kind = CommunicationRestored
			events = append(events, event)
		}
		// The first verified reading can close a recorded outage, but it cannot
		// establish exactly when utility power returned.
		if last, ok := o.resume[device.ID]; ok && state.verified != "" && state.power != "" {
			delete(o.resume, device.ID)
			if last.At.Before(at) && at.Sub(last.At) <= retention {
				before = deviceState{verified: "on battery", verifiedAt: last.At, outage: last.Outage, low: last.Kind == LowBattery}
				event.recovered = true
			}
		}
		events = state.powerEvents(events, event, before, consecutive && before.fresh && !before.powerGap)
		state.powerGap = before.powerGap && state.power == ""
		if slices.Contains(strings.Fields(device.Flags), "NOCOMM") {
			// A communication failure cannot establish that a fault has cleared.
			state.powerGap = true
		} else if !state.hasStatus && consecutive && before.fresh {
			// Missing status is not evidence of a condition clearing.
			state.conditions, state.hasStatus = before.conditions, before.hasStatus
		}
		current[device.ID] = state
		if consecutive && before.fresh && state.hasStatus && before.hasStatus {
			for i, change := range conditionEvents {
				mask := uint8(1 << i)
				if (state.conditions^before.conditions)&mask == 0 {
					continue
				}
				event.Kind = change.cleared
				if state.conditions&mask != 0 {
					event.Kind = change.raised
				}
				events = append(events, event)
			}
		}
	}
	if consecutive {
		for _, id := range slices.Sorted(maps.Keys(o.previous)) {
			if _, listed := current[id]; !listed {
				delete(o.resume, id)
				events = append(events, Event{At: at, Device: id, Kind: DeviceRemoved})
			}
		}
	}
	o.last, o.previous, o.lost = snap.Sampled, current, false
	return events
}

func stateOf(device monitor.Device, at time.Time) deviceState {
	flags := strings.Fields(device.Flags)
	onLine, onBattery := slices.Contains(flags, "OL"), slices.Contains(flags, "OB")
	state := deviceState{fresh: true, verified: device.ObservationPower()}
	// FSD is useful history but must never authorize a remote action.
	if state.verified == "" && slices.Contains(flags, "FSD") {
		d := device
		d.Flags = strings.Join(slices.DeleteFunc(slices.Clone(flags), func(f string) bool { return f == "FSD" }), " ")
		state.verified = d.ObservationPower()
	}
	if state.verified != "" {
		state.verifiedAt = at
	}
	state.hasStatus = len(flags) > 0 && !slices.Contains(flags, "NOCOMM") && !slices.Contains(flags, "WAIT")
	if state.hasStatus && !slices.Contains(flags, "OFF") &&
		((device.State == "online" && onLine && !onBattery) || (device.State == "on battery" && onBattery && !onLine)) {
		state.power = device.State
		state.reported, state.reportedAt = state.power, at
	}
	state.low = state.power == "on battery" && slices.Contains(flags, "LB")
	for i, event := range conditionEvents {
		if slices.Contains(flags, event.flag) {
			state.conditions |= 1 << i
		}
	}
	return state
}

// Recorder is called by the polling goroutine. It bounds pending writes while SQLite is unavailable.
type Recorder struct {
	Store       *Store
	observed    observations
	pending     []Event
	nextPrune   time.Time
	clock       time.Time
	elapsedFrom time.Time
	sampled     time.Time
	sampledIDs  map[string]bool
	rapid       map[string]cadence
}

func (r *Recorder) Observe(ctx context.Context, snap monitor.Snapshot, now time.Time) error {
	if snap.Source != "nut" {
		return nil
	}
	// Anchor destructive retention to elapsed process time. A wall clock
	// correction must never make old rows age by weeks in one poll.
	if r.clock.IsZero() {
		r.clock = now
		r.elapsedFrom = time.Now()
	}
	cutoff := r.clock.Add(time.Since(r.elapsedFrom))
	if cutoff.After(now) {
		cutoff = now
	}
	if r.observed.resume == nil {
		// Recent is bounded and newest first. Do not join across a removed UPS,
		// a completed outage, or an event whose original start has expired.
		recent, err := r.Store.Recent(ctx, now)
		if err != nil {
			return err
		}
		r.observed.resume = unfinished(recent)
	}
	for _, event := range r.observed.observe(snap, now) {
		if event.Kind == UtilityRestored {
			r.afterReturn(event.Device, event.At)
		}
		event.key = rand.Text()
		r.pending = append(r.pending, event)
	}
	if excess := len(r.pending) - Limit; excess > 0 {
		r.pending = slices.Delete(r.pending, 0, excess)
	}
	if len(r.pending) == 0 && now.Before(r.nextPrune) {
		return r.recordSamples(ctx, snap, now, cutoff)
	}
	if err := r.Store.saveAt(ctx, r.pending, now, cutoff); err != nil {
		return err
	}
	r.pending = r.pending[:0]
	r.nextPrune = now.Add(time.Hour)
	return r.recordSamples(ctx, snap, now, cutoff)
}
