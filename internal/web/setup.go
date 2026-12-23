package web

import (
	"encoding/json"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"poweracorn/internal/setup"
)

const capabilitiesPath = "/api/v1/ups-setup/capabilities"
const shareSetupPath = "/api/v1/ups-setup/secondary"
const retirePath = "/api/v1/ups-setup/retire"
const nativeSetupPath = "/api/v1/ups-setup/shutdown"
const resetSetupPath = "/api/v1/ups-setup/reset"
const recoverSetupPath = "/api/v1/ups-setup/recover"

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	if s.password == nil {
		http.NotFound(w, r)
		return
	}
	if !s.valid(r) {
		problem(w, "Sign in again and retry this action.", http.StatusUnauthorized)
		return
	}
	var request setup.Request
	var names []string
	change := r.URL.Path == usbChangePath
	sharing := r.URL.Path == shareSetupPath
	retire := r.URL.Path == retirePath
	if retire && r.Method != http.MethodPost {
		problem(w, "Method denied", 405)
		return
	}
	native := r.URL.Path == nativeSetupPath
	reset := r.URL.Path == resetSetupPath
	recoverSetup := r.URL.Path == recoverSetupPath
	if r.URL.Path == capabilitiesPath {
		if r.Method != http.MethodGet {
			problem(w, "Method denied", 405)
			return
		}
		id := r.URL.Query().Get("id")
		if !upsIdentifier.MatchString(id) {
			problem(w, "Choose a local UPS.", 400)
			return
		}
		request = setup.Request{Operation: setup.Inspect, Identifier: id}
	}
	switch r.Method {
	case http.MethodGet:
		if sharing {
			id := r.URL.Query().Get("id")
			if !setup.IsIdentifier(id) {
				problem(w, "Choose a managed UPS.", 400)
				return
			}
			request = setup.Request{Operation: setup.ShareReview, Identifier: id}
		} else if change {
			request.Operation = setup.USBReview
		} else if native {
			request.Operation = setup.NativeReview
		} else if reset {
			request.Operation = setup.ResetPreview
		} else if recoverSetup {
			request.Operation = setup.SetupStatus
		}
	case http.MethodPost:
		if r.Header.Get("Origin") != "https://"+r.Host {
			problem(w, "PowerAcorn could not verify this request. Reopen the page and try again.", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if err := r.ParseForm(); err != nil {
			problem(w, "Could not read the setup request. Reopen UPS setup and try again.", http.StatusBadRequest)
			return
		}
		if sharing {
			f := r.PostForm
			id := f.Get("identifier")
			share := setup.ShareRequest{Address: f.Get("address"), Token: f.Get("token"), Remove: f.Get("confirm") == "remove"}
			if !setup.IsIdentifier(id) || !share.Valid() || (!share.Remove && f.Get("confirm") != "restricted-network") || len(f) != 5 {
				problem(w, "Review the private server address and network restrictions.", 400)
				return
			}
			for _, key := range []string{"identifier", "address", "token", "confirm", "password"} {
				if len(f[key]) != 1 {
					problem(w, "Check the setup fields.", 400)
					return
				}
			}
			if !s.reauthenticate(w, r, f.Get("password")) {
				return
			}
			request = setup.Request{Operation: setup.ShareApply, Identifier: id, Share: &share}
		} else if change {
			req, unlock, ok := s.usbChange(w, r)
			defer unlock()
			if !ok {
				return
			}
			request = req
		} else if retire {
			form := r.PostForm
			id := form.Get("identifier")
			if len(form) != 3 || len(form["identifier"]) != 1 || len(form["password"]) != 1 || len(form["confirm"]) != 1 || form.Get("confirm") != "retired-primary" || !setup.IsIdentifier(id) {
				problem(w, "Confirm the retired monitor and its UPS.", 400)
				return
			}
			if !s.reauthenticate(w, r, form.Get("password")) {
				return
			}
			request = setup.Request{Operation: setup.RetireNative, Identifier: id}
		} else if native {
			id := r.PostForm.Get("identifier")
			if len(r.PostForm["identifier"]) != 1 || !setup.IsIdentifier(id) || r.PostForm.Get("confirm") != "local-primary" || len(r.PostForm) != 3 {
				problem(w, "Confirm the UPS that powers this host.", http.StatusBadRequest)
				return
			}
			if !s.reauthenticate(w, r, r.PostForm.Get("password")) {
				return
			}
			request = setup.Request{Operation: setup.NativeApply, Identifier: id}
		} else if reset || recoverSetup {
			request = setup.Request{Operation: setup.ResetApply, Identifier: r.PostForm.Get("identifier")}
			if recoverSetup {
				request.Operation = setup.Recover
			}
			ids := r.PostForm["identifier"]
			if !validList(ids, setup.IsIdentifier) {
				problem(w, "Review the UPS before restoring its settings.", http.StatusBadRequest)
				return
			}
			if len(ids) > 1 {
				request.Additional = ids[1:]
			}
			if !s.reauthenticate(w, r, r.PostForm.Get("password")) {
				return
			}
		} else {
			devices := r.PostForm["device"]
			names = r.PostForm["name"]
			if !validList(devices, setup.ValidSelection) || (len(names) != 0 && len(names) != len(devices)) {
				problem(w, "Choose each detected UPS once and review its name.", http.StatusBadRequest)
				return
			}
			request.Device = devices[0]
			if len(devices) > 1 {
				request.Additional = devices[1:]
			}
			for i, name := range names {
				names[i] = strings.TrimSpace(name)
				if !validUPSName(names[i]) {
					problem(w, "Enter a UPS display name of up to 64 printable characters", http.StatusBadRequest)
					return
				}
			}
		}
	default:
		problem(w, "Method denied", http.StatusMethodNotAllowed)
		return
	}
	rc := http.NewResponseController(w)
	if err := rc.SetWriteDeadline(time.Now().Add(75 * time.Second)); err != nil {
		problem(w, "Could not connect to the setup service. Reopen UPS setup and try again.", http.StatusServiceUnavailable)
		return
	}
	result, err := s.setupUPS(r.Context(), request)
	if err != nil {
		problem(w, "Could not confirm the setup result. Check the PowerAcorn setup service on the host and reopen UPS setup before retrying.", http.StatusServiceUnavailable)
		return
	}
	if r.Method == http.MethodPost {
		action := "usb-setup"
		if sharing {
			action = "native-secondary"
		} else if change {
			action = request.Operation
		} else if native {
			action = "native-setup"
		} else if retire {
			action = setup.RetireNative
		} else if reset {
			action = "usb-reset"
		} else if recoverSetup {
			action = "usb-recover"
		}
		s.audit(r, action, result.Ready)
	}
	if request.Operation == setup.Recover && result.Issue == "setup-restored" && result.Identifier != "" {
		reset = true
	}
	if request.Operation == setup.USBTune {
		if result.Ready && result.Identifier != request.Identifier {
			problem(w, "Could not confirm the driver change.", 503)
			return
		}
	} else if change && r.Method == http.MethodPost && result.Ready {
		if !setup.IsIdentifier(result.Identifier) || request.Operation == setup.USBRemove && result.Identifier != request.Identifier {
			problem(w, "Could not verify the changed identifier.", 503)
			return
		}
		if err := s.names.save(result.Identifier, strings.TrimSpace(r.PostForm.Get("name"))); err != nil {
			result.Message = "USB settings updated. Review display names in UPS devices."
		}
	} else if result.Ready && (request.Device != "" || reset && r.Method == http.MethodPost) {
		ids := append([]string{result.Identifier}, result.Additional...)
		if !validList(ids, setup.IsIdentifier) || len(request.Additional) != len(result.Additional) ||
			(reset && (result.Identifier != request.Identifier || !slices.Equal(request.Additional, result.Additional))) {
			problem(w, "Could not confirm the UPS identifiers. Reopen UPS setup to check the result.", http.StatusServiceUnavailable)
			return
		}
		changes := map[string]string{}
		for i, id := range ids {
			if reset {
				changes[id] = ""
			} else if len(names) > 0 && names[i] != "" {
				changes[id] = names[i]
			}
		}
		if len(changes) > 0 {
			if err := s.names.update(changes); err != nil {
				log.Printf("update display names for USB setup: %v", err)
				result.Message = "NUT settings updated. PowerAcorn could not update the display names. Review UPS devices."
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}

func validList(items []string, valid func(string) bool) bool {
	if len(items) == 0 || len(items) > setup.MaxUSB {
		return false
	}
	for i, item := range items {
		if !valid(item) || slices.Contains(items[:i], item) {
			return false
		}
	}
	return true
}
