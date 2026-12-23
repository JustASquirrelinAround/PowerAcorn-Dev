// Package monitor reads one NUT exchange per poll. It has no control interface.
package monitor

import (
	"context"
	"net"
	"slices"
	"strings"
	"sync"
	"time"
)

type Device struct {
	Remote             bool               `json:"remote,omitempty"`
	Load               *float64           `json:"loadPercent,omitempty"`
	Voltage            *float64           `json:"inputVolts,omitempty"`
	ID                 string             `json:"id"`
	Quality            DeviceQuality      `json:"quality,omitempty"`
	State              string             `json:"state"`
	Flags              string             `json:"flags,omitempty"`
	Charge             *int               `json:"charge,omitempty"`
	Runtime            *int               `json:"runtimeSeconds,omitempty"`
	RuntimeReference   *int               `json:"runtimeReferenceSeconds,omitempty"`
	Readings           map[string]float64 `json:"readings,omitempty"`
	Details            map[string]string  `json:"details,omitempty"`
	StableUtility      *int               `json:"stableUtilitySeconds,omitempty"`
	OnBatteryTime      *int               `json:"onBatterySeconds,omitempty"`
	observationStarted time.Time
	ObservedUtility    int `json:"-"`
	powerStarted       time.Time
	pollNumber         uint64

	previousOnlineRuntime *int
}

type DeviceQuality string

const (
	DeviceUnavailable  DeviceQuality = "unavailable"
	DriverDisconnected DeviceQuality = "driver-disconnected"
	DeviceStale        DeviceQuality = "stale"
	DeviceNotListed    DeviceQuality = "not-listed"
)

// HasReadings preserves the current-device default for v1 snapshots without a quality field.
func (d Device) HasReadings() bool { return d.Quality == "" }

// ObservationPower allows utility regulation and battery replacement warnings
// for outage detection. Setup still requires the stricter VerifiedPower.
func (d Device) ObservationPower() string {
	if d.State != "online" || !d.HasReadings() {
		return d.VerifiedPower()
	}
	flags := strings.Fields(d.Flags)
	if !slices.Contains(flags, "OL") || (slices.Contains(flags, "BOOST") && slices.Contains(flags, "TRIM")) {
		return ""
	}
	for _, f := range flags {
		switch f {
		case "OL", "CHRG", "BOOST", "TRIM", "RB":
		default:
			return ""
		}
	}
	return d.State
}

// VerifiedPower gates power timers and setup checks independently of the reported state.
func (d Device) VerifiedPower() string {
	if !d.HasReadings() {
		return ""
	}
	flags := strings.Fields(d.Flags)
	switch d.State {
	case "online":
		if slices.Contains(flags, "OL") && !slices.ContainsFunc(flags, func(flag string) bool {
			return flag != "OL" && flag != "CHRG"
		}) {
			return d.State
		}
	case "on battery":
		if slices.Contains(flags, "OB") && !slices.ContainsFunc(flags, func(flag string) bool {
			return flag != "OB" && flag != "LB" && flag != "DISCHRG" && flag != "RB" && flag != "ALARM"
		}) {
			return d.State
		}
	}
	return ""
}

// NextBatteryPoll checks in-process monitor identity, including continuity
// through authentication. Neither marker can be supplied by an IPC client.
func (d Device) NextBatteryPoll(old Device) bool {
	return d.SameBatteryRun(old) && d.pollNumber == old.pollNumber+1
}

const freshWindow = 10 * time.Second

type Snapshot struct {
	Source  string    `json:"source"`
	Sampled time.Time `json:"sampledAt,omitzero"`
	Quality string    `json:"quality"`
	Devices []Device  `json:"devices"`
}

type Reader interface {
	Read(context.Context) ([]Device, error)
}

type Monitor struct {
	mu       sync.RWMutex
	latest   Snapshot
	observed time.Time
	reader   Reader
	now      func() time.Time
}

func New(r Reader, now func() time.Time) *Monitor {
	return newMonitor(r, now, "simulation")
}

func NewNUT(now func() time.Time) *Monitor {
	return newNUT("127.0.0.1:3493", now)
}

func newNUT(address string, now func() time.Time) *Monitor {
	dialer := net.Dialer{Timeout: time.Second}
	return NewLocalNUT(Protocol{Connect: func(ctx context.Context) (net.Conn, error) {
		return dialer.DialContext(ctx, "tcp4", address)
	}}, now)
}

// NewLocalNUT attaches a local NUT reader with the normal poll continuity checks.
func NewLocalNUT(reader Reader, now func() time.Time) *Monitor {
	return newMonitor(reader, now, "nut")
}

// SameBatteryRun allows a slow SSH login to span multiple uninterrupted polls.
func (d Device) SameBatteryRun(old Device) bool {
	return d.ID == old.ID && !d.powerStarted.IsZero() && d.powerStarted == old.powerStarted &&
		old.pollNumber > 0 && d.pollNumber >= old.pollNumber && d.VerifiedPower() == "on battery" && old.VerifiedPower() == "on battery"
}

func newMonitor(r Reader, now func() time.Time, source string) *Monitor {
	return &Monitor{reader: r, now: now, latest: Snapshot{Source: source, Quality: "waiting", Devices: []Device{}}}
}

// RuntimeReference is a display marker only. Keep the raw runtime for all
// shutdown decisions. A single spike should not set the bar for an outage.
func (d *Device) updateRuntimeReference(old Device) {
	d.RuntimeReference, d.previousOnlineRuntime = nil, nil
	if d.Remote != old.Remote {
		old = Device{}
	}
	switch d.ObservationPower() {
	case "on battery":
		d.RuntimeReference = old.RuntimeReference
	case "online":
		if d.Runtime == nil || *d.Runtime <= 0 {
			return
		}
		d.RuntimeReference = d.Runtime
		if old.ObservationPower() != "online" || old.Runtime == nil || *old.Runtime <= 0 {
			return
		}
		d.previousOnlineRuntime = old.Runtime
		if old.previousOnlineRuntime != nil {
			samples := [3]int{*old.previousOnlineRuntime, *old.Runtime, *d.Runtime}
			slices.Sort(samples[:])
			d.RuntimeReference = &samples[1]
		}
	}
}

func (m *Monitor) Poll(ctx context.Context) error {
	devices, err := m.reader.Read(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		m.latest.Quality = "offline"
		m.latest.Devices = []Device{}
		return err
	}
	now := m.now()
	gap := now.Sub(m.observed)
	devices = slices.Clone(devices)
	previous := map[string]Device{}
	if m.latest.Quality == "fresh" && gap > 0 && gap <= freshWindow {
		for _, device := range m.latest.Devices {
			previous[device.ID] = device
		}
	}
	for i := range devices {
		device := &devices[i]
		old := previous[device.ID]
		device.updateRuntimeReference(old)
		if m.latest.Source != "nut" {
			continue
		}
		if !device.HasReadings() {
			*device = Device{ID: device.ID, Remote: device.Remote, Quality: device.Quality, State: "unknown"}
			continue
		}
		device.powerStarted, device.StableUtility, device.OnBatteryTime = time.Time{}, nil, nil
		device.pollNumber = old.pollNumber + 1
		device.observationStarted, device.ObservedUtility = time.Time{}, 0
		if device.ObservationPower() == "online" {
			device.observationStarted = old.observationStarted
			if device.observationStarted.IsZero() {
				device.observationStarted = now
			}
			device.ObservedUtility = int(now.Sub(device.observationStarted) / time.Second)
		}
		duration := &device.StableUtility
		switch device.VerifiedPower() {
		case "online":
		case "on battery":
			duration = &device.OnBatteryTime
		default:
			continue
		}
		start := now
		if old.State == device.State && !old.powerStarted.IsZero() {
			start = old.powerStarted
		}
		seconds := int(now.Sub(start) / time.Second)
		device.powerStarted, *duration = start, &seconds
	}
	m.observed = now
	m.latest = Snapshot{Source: m.latest.Source, Sampled: m.observed, Quality: "fresh", Devices: devices}
	return nil
}

func (m *Monitor) Snapshot() Snapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s := m.latest
	age := m.now().Sub(m.observed)
	if s.Quality == "fresh" && (age > freshWindow || age < 0) {
		s.Quality = "stale"
		s.Devices = []Device{}
	}
	return s
}

func state(flags string) string {
	tokens := strings.Fields(flags)
	ol, ob := slices.Contains(tokens, "OL"), slices.Contains(tokens, "OB")
	switch {
	case ol && !ob:
		return "online"
	case ob && !ol:
		return "on battery"
	default:
		return "unknown"
	}
}
