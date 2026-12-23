package web

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

const maxNames = 128
const namesFile = "ups-names.json"

type nameStore struct {
	dir string
	mu  sync.Mutex
}

func printable(value string) bool {
	return utf8.ValidString(value) && strings.IndexFunc(value, func(r rune) bool { return !unicode.IsPrint(r) }) == -1
}

func validUPSName(name string) bool {
	return utf8.RuneCountInString(name) <= 64 && printable(name)
}

// load is called with n.mu held. A new installation has no names file yet.
func (n *nameStore) load() (map[string]string, error) {
	names := make(map[string]string)
	if err := readState(n.dir, namesFile, &names); err != nil {
		return nil, err
	}
	if names == nil || len(names) > maxNames {
		return nil, errors.New("invalid UPS names file")
	}
	return names, nil
}

func (n *nameStore) save(id, name string) error {
	return n.update(map[string]string{id: name})
}

func (n *nameStore) update(changes map[string]string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	names, err := n.load()
	if err != nil {
		return err
	}
	for id, name := range changes {
		if name == "" {
			delete(names, id)
		} else {
			names[id] = name
		}
	}
	if len(names) > maxNames {
		return errors.New("UPS names limit reached")
	}
	return writeState(n.dir, namesFile, names)
}

func (s *Server) upsNames(w http.ResponseWriter, r *http.Request) {
	if s.password == nil {
		http.NotFound(w, r)
		return
	}
	if !s.valid(r) {
		problem(w, "Sign in again and retry this action.", http.StatusUnauthorized)
		return
	}
	switch r.Method {
	case http.MethodGet:
		s.names.mu.Lock()
		names, err := s.names.load()
		s.names.mu.Unlock()
		if err != nil {
			log.Printf("read UPS names: %v", err)
			problem(w, "Could not load UPS names", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(names)
	case http.MethodPost:
		if r.Header.Get("Origin") != "https://"+r.Host {
			problem(w, "PowerAcorn could not verify this request. Reopen the page and try again.", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if err := r.ParseForm(); err != nil {
			problem(w, "Could not read the display name. Reopen UPS devices and try again.", http.StatusBadRequest)
			return
		}
		id, name := r.PostForm.Get("id"), strings.TrimSpace(r.PostForm.Get("name"))
		if id == "" || len(id) > 128 || !printable(id) || !r.PostForm.Has("name") || !validUPSName(name) {
			problem(w, "Enter a UPS display name of up to 64 printable characters", http.StatusBadRequest)
			return
		}
		snapshot, err := s.read(r.Context())
		if err != nil || snapshot.Source != "nut" || snapshot.Quality != "fresh" {
			problem(w, "Wait for current UPS readings before saving a name", http.StatusServiceUnavailable)
			return
		}
		for _, device := range snapshot.Devices {
			if device.ID == id {
				if !device.HasReadings() {
					problem(w, "Wait for current UPS readings before saving a name", http.StatusServiceUnavailable)
					return
				}
				if err := s.names.save(id, name); err != nil {
					log.Printf("write UPS name: %v", err)
					problem(w, "Could not save the display name. Check disk space on the PowerAcorn host and try again.", http.StatusServiceUnavailable)
					return
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		problem(w, "The UPS did not appear in the latest readings. Check its connection before saving its display name.", http.StatusNotFound)
	default:
		problem(w, "Method denied", http.StatusMethodNotAllowed)
	}
}
