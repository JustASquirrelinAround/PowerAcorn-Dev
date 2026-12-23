package web

import (
	"net/http"
	"slices"
	"strings"

	"poweracorn/internal/setup"
)

const usbChangePath = "/api/v1/ups-setup/devices"

// Keep the removal check and helper operation serialized with mapping
// changes. Historical measurements and imported records stay intact.
func (s *Server) usbChange(w http.ResponseWriter, r *http.Request) (setup.Request, func(), bool) {
	unlock := func() {}
	values := r.PostForm
	ids := values["identifier"]
	bad := func() (setup.Request, func(), bool) {
		problem(w, "Review the USB devices again.", http.StatusBadRequest)
		return setup.Request{}, unlock, false
	}
	if !validList(ids, setup.IsIdentifier) {
		return bad()
	}
	switch values.Get("action") {
	case "tune":
		if len(ids) != 1 || len(values) != 4 || len(values["poll"]) != 1 || len(values["previous"]) != 1 || !setup.ValidPoll(values.Get("poll")) || !setup.ValidPoll(values.Get("previous")) {
			return bad()
		}
		return setup.Request{Operation: setup.USBTune, Identifier: ids[0], Device: values.Get("poll"), Additional: []string{values.Get("previous")}}, unlock, true
	case "add":
		if len(ids) >= setup.MaxUSB || !setup.ValidSelection(values.Get("device")) || !validUPSName(strings.TrimSpace(values.Get("name"))) || len(values["device"]) != 1 || len(values["name"]) != 1 || len(values) != 4 {
			return bad()
		}
		return setup.Request{Operation: setup.USBAdd, Device: values.Get("device"), Identifier: ids[0], Additional: ids[1:]}, unlock, true
	case "remove":
		id := values.Get("remove")
		if len(ids) < 2 || !slices.Contains(ids, id) || len(values) != 4 {
			return bad()
		}
		if !s.reauthenticate(w, r, values.Get("password")) {
			return setup.Request{}, unlock, false
		}
		s.settings.mu.Lock()
		unlock = s.settings.mu.Unlock
		saved, err := s.settings.load()
		if err != nil {
			problem(w, "Could not verify device mappings.", 503)
			return setup.Request{}, unlock, false
		}
		for _, plan := range saved.Settings.Shutdown {
			if plan.SecondSupply == id {
				problem(w, "Remove the second UPS from its shutdown plan first.", http.StatusConflict)
				return setup.Request{}, unlock, false
			}
		}
		for _, plan := range saved.Settings.Recovery {
			if plan.SecondSupply == id {
				problem(w, "Remove the second UPS from its power-on plan first.", http.StatusConflict)
				return setup.Request{}, unlock, false
			}
		}
		for _, dev := range saved.Settings.Devices {
			if dev.UPS == id {
				problem(w, "Move or remove protected devices mapped to this UPS first.", 409)
				return setup.Request{}, unlock, false
			}
		}
		return setup.Request{Operation: setup.USBRemove, Identifier: id, Additional: slices.DeleteFunc(ids, func(item string) bool { return item == id })}, unlock, true
	default:
		return bad()
	}
}
