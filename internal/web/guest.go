package web

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"poweracorn/internal/monitor"
)

const guestEventsPath = "/api/v1/monitor/events"
const guestSnapshotPath = "/api/v1/monitor/snapshot"

func (s *Server) guestMonitor(w http.ResponseWriter, r *http.Request) {
	if s.password == nil {
		http.NotFound(w, r)
		return
	}
	permit := s.monitorAccess.guestPermit()
	if permit == nil {
		problem(w, monitorSignInMessage, http.StatusUnauthorized)
		return
	}
	if r.URL.Path == guestEventsPath {
		s.events(w, r, s.guestStreams, permit)
		return
	}
	snap, err := s.read(r.Context())
	if err != nil {
		problem(w, "UPS readings are temporarily unavailable.", http.StatusServiceUnavailable)
		return
	}
	snapshot := s.guestView(snap)
	if !s.monitorAccess.writeGuest(permit, func() bool {
		writeJSON(w, snapshot)
		return true
	}) {
		problem(w, monitorSignInMessage, http.StatusUnauthorized)
	}
}

func (s *Server) guestView(snapshot monitor.Snapshot) monitor.Snapshot {
	s.monitorAccess.mu.RLock()
	share := s.monitorAccess.status.ShowNames && !s.monitorAccess.status.RequireSignIn
	s.monitorAccess.mu.RUnlock()
	if !share || snapshot.Quality != "fresh" {
		return guestSnapshot(snapshot)
	}
	s.names.mu.Lock()
	names, err := s.names.load()
	s.names.mu.Unlock()
	if err != nil {
		return guestSnapshot(snapshot)
	}
	return projectGuest(snapshot, names)
}
func guestSnapshot(snapshot monitor.Snapshot) monitor.Snapshot { return projectGuest(snapshot, nil) }
func projectGuest(snapshot monitor.Snapshot, names map[string]string) monitor.Snapshot {
	guest := monitor.Snapshot{Source: "nut", Quality: "offline", Devices: []monitor.Device{}}
	if snapshot.Source != "nut" {
		return guest
	}
	guest.Sampled, guest.Quality = snapshot.Sampled, snapshot.Quality
	if snapshot.Quality != "fresh" {
		return guest
	}
	devices := slices.Clone(snapshot.Devices)
	slices.SortFunc(devices, func(left, right monitor.Device) int { return strings.Compare(left.ID, right.ID) })
	for i, device := range devices {
		id := "UPS " + strconv.Itoa(i+1)
		if name := names[device.ID]; name != "" && name != device.ID && validUPSName(name) {
			id += " · " + name
		}
		if !device.HasReadings() {
			guest.Devices = append(guest.Devices, monitor.Device{ID: id, State: "unknown", Quality: device.Quality})
			continue
		}
		// Keep this projection explicit so new private fields cannot reach guest responses.
		guest.Devices = append(guest.Devices, monitor.Device{
			ID: id, State: device.State, Flags: device.Flags,
			Charge: device.Charge, Runtime: device.Runtime, RuntimeReference: device.RuntimeReference, Load: device.Load, Voltage: device.Voltage,
			Readings: monitor.ElectricalReadings(device.Readings),
		})
	}
	return guest
}
