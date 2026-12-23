package web

import (
	"net/http"

	"poweracorn/internal/history"
)

const retentionPath = "/api/v1/history/retention"

func (s *Server) changeRetention(w http.ResponseWriter, r *http.Request) {
	if !s.installedAdmin(w, r) {
		return
	}
	if r.Method != http.MethodPost {
		problem(w, "Method denied", 405)
		return
	}
	var input struct {
		Days     int    `json:"days"`
		Previous int    `json:"previous"`
		Password string `json:"password"`
	}
	if !checkOrigin(w, r) || !requestJSON(w, r, 1024, &input) {
		return
	}
	q := history.SampleQuery{Retain: input.Days, Previous: input.Previous}
	if q.Retain == 0 || !q.Valid() {
		problem(w, "Choose 1, 7 or 30 days.", 400)
		return
	}
	if q.Retain < q.Previous && !s.reauthenticate(w, r, input.Password) {
		return
	}
	if s.Samples == nil {
		problem(w, "The history service is unavailable.", 503)
		return
	}
	result, err := s.Samples(r.Context(), q)
	s.audit(r, "sample-retention", err == nil && !result.Conflict && result.Retention == input.Days)
	switch {
	case err != nil:
		problem(w, "Could not confirm the change. Refresh readings to check the saved setting.", 503)
	case result.Conflict:
		problem(w, "Retention changed. Refresh readings before trying again.", 409)
	case result.Retention != input.Days:
		problem(w, "The server did not confirm the setting.", 503)
	default:
		writeJSON(w, result)
	}
}
