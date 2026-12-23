package web

import (
	"errors"
	"log"
	"net/http"
	"net/netip"
	"slices"
	"time"
)

const auditPath = "/api/v1/access/activity"
const auditFile = "security-events.json"
const auditLimit = 200

// Only fixed actions and the direct network peer enter this record. Never
// include form values, session IDs, forwarding headers or upstream errors.
type securityEvent struct {
	At      time.Time  `json:"at"`
	Address netip.Addr `json:"address"`
	Actor   string     `json:"actor"`
	Action  string     `json:"action"`
	Success bool       `json:"success"`
}

func (s *Server) readAudit() ([]securityEvent, error) {
	records := []securityEvent{}
	if err := readState(s.passwordDir, auditFile, &records); err != nil {
		return nil, err
	}
	if records == nil || len(records) > auditLimit {
		return nil, errors.New("invalid activity log")
	}
	return records, nil
}

func (s *Server) audit(r *http.Request, action string, success bool) {
	if s.password == nil || s.passwordDir == "" {
		return
	}
	actor := "administrator"
	if action == "sign-in" && !success {
		actor = "anonymous"
	}
	s.recordActivity(securityEvent{time.Now().UTC(), clientIP(r), actor, action, success})
}

func (s *Server) recordActivity(event securityEvent) {
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	records, err := s.readAudit()
	if err == nil {
		records = retainActivity(records, event)
		err = writeState(s.passwordDir, auditFile, records)
	}
	if err != nil {
		log.Print("could not persist security activity")
	}
}

func (s *Server) activity(w http.ResponseWriter, r *http.Request) {
	if !s.installedAdmin(w, r) {
		return
	}
	if r.Method != http.MethodGet {
		problem(w, "Method denied", http.StatusMethodNotAllowed)
		return
	}
	s.auditMu.Lock()
	records, err := s.readAudit()
	s.auditMu.Unlock()
	if err != nil {
		problem(w, "Could not read security activity. Check the web service state directory.", http.StatusServiceUnavailable)
		return
	}
	slices.Reverse(records)
	writeJSON(w, records)
}

// Keep chronological order, reserving at least three quarters of a full
// journal for authenticated and host activity, even under anonymous load.
func retainActivity(records []securityEvent, event securityEvent) []securityEvent {
	records = append(records, event)
	if len(records) <= auditLimit {
		return records
	}
	first, count := -1, 0
	for i, r := range records {
		if r.Actor == "anonymous" {
			if first < 0 {
				first = i
			}
			count++
		}
	}
	if count > auditLimit/4 {
		return slices.Delete(records, first, first+1)
	}
	return records[1:]
}
