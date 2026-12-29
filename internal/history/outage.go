package history

import (
	"crypto/rand"
	"time"
)

// Only the event journal coalesces repeated transfers. Live status,
// low battery evidence and native NUT protection continue independently.
type powerBurst struct {
	utilitySince time.Time
	transfers    [5]time.Time
	unstable     bool
}

// OutageObservation groups observations of one UPS for reporting, including gaps across restarts.
type OutageObservation struct {
	ID          string `json:"id"`
	Interrupted bool   `json:"interrupted,omitempty"`
	MinCharge   *int   `json:"minCharge,omitempty"`
	MinRuntime  *int   `json:"minRuntimeSeconds,omitempty"`
}

func (state *deviceState) powerEvents(events []Event, event Event, before deviceState, consecutive bool) []Event {
	state.outage = before.outage
	state.burst = before.burst
	if state.power == "" {
		state.reported, state.reportedAt = before.reported, before.reportedAt
		state.verified, state.verifiedAt = before.verified, before.verifiedAt
		state.low = before.low
		state.burst.utilitySince = time.Time{}
		return events
	}
	if !consecutive || before.power == "" {
		// A fresh but ambiguous status interrupts timing. Power for history
		// can still be compared across it. A communications gap remains stricter.
		prior, at, current := before.reported, before.reportedAt, state.reported
		if !consecutive {
			state.burst.transfers = [5]time.Time{}
			prior, at, current = before.verified, before.verifiedAt, state.verified
		}
		consecutive = false
		state.burst.utilitySince = time.Time{}
		if prior == "" || current == "" || !at.Before(event.At) {
			state.outage = OutageObservation{}
			return events
		}
		event.BeforeGap = at
		before.power = prior
		state.outage.Interrupted = state.outage.ID != ""
	}

	burst := &state.burst
	if !burst.unstable && before.power != state.power {
		copy(burst.transfers[:], burst.transfers[1:])
		burst.transfers[len(burst.transfers)-1] = event.At
		if event.At.Sub(burst.transfers[0]) <= time.Minute && state.power == "on battery" {
			burst.unstable = true
			warning := event
			warning.Kind = PowerUnstable
			events = append(events, warning)
		}
	}
	if burst.unstable {
		if state.power == "online" {
			if state.reported != "online" {
				burst.utilitySince = time.Time{}
			} else if burst.utilitySince.IsZero() {
				burst.utilitySince = event.At
			}
			if burst.utilitySince.IsZero() || event.At.Sub(burst.utilitySince) < 30*time.Second {
				state.power, state.low = "on battery", before.low
				state.reported, state.reportedAt = before.reported, before.reportedAt
				state.verified, state.verifiedAt = before.verified, before.verifiedAt
				state.outage.Interrupted = true
				return events
			}
			*burst = powerBurst{}
		} else {
			burst.utilitySince = time.Time{}
			if state.outage.ID != "" {
				before.power = "on battery"
			}
		}
	}
	started := before.power == "online" && state.power == "on battery"
	if started {
		state.outage = OutageObservation{ID: rand.Text(), Interrupted: !consecutive || burst.unstable}
	}
	if state.power == "on battery" && state.outage.ID != "" {
		state.outage.MinCharge = minimum(state.outage.MinCharge, event.Charge)
		state.outage.MinRuntime = minimum(state.outage.MinRuntime, event.Runtime)
	}
	event.Outage = state.outage
	if started {
		event.Kind = OnBattery
		events = append(events, event)
	} else if before.power == "on battery" && state.power == "online" {
		event.Kind = UtilityRestored
		if event.recovered {
			event.Detail = "PowerAcorn first saw utility power after restarting. Power may have returned earlier."
		}
		events = append(events, event)
	}
	if state.low && !before.low {
		event.Kind = LowBattery
		events = append(events, event)
	}
	if state.power != "on battery" {
		state.outage = OutageObservation{}
	}
	return events
}

func minimum(saved, current *int) *int {
	if current != nil && (saved == nil || *current < *saved) {
		value := *current
		return &value
	}
	return saved
}

// Only the latest retained outage for an identifier can be resumed.
func unfinished(recent []Event) map[string]Event {
	open := map[string]Event{}
	latest := map[string]Event{}
	closed := map[string]bool{}
	for _, e := range recent {
		if closed[e.Device] {
			continue
		}
		switch e.Kind {
		case DeviceRemoved, DeviceAdded, UtilityRestored:
			closed[e.Device] = true
		case LowBattery, OnBattery:
			if _, ok := latest[e.Device]; !ok {
				latest[e.Device] = e
			}
			if e.Kind == OnBattery {
				closed[e.Device] = true
				if e.Outage.ID != "" && latest[e.Device].Outage.ID == e.Outage.ID {
					open[e.Device] = latest[e.Device]
				}
			}
		}
	}
	return open
}
