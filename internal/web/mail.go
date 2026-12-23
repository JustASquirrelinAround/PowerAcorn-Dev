package web

import (
	"context"
	"net/http"

	"poweracorn/internal/history"
	"poweracorn/internal/relay"
)

const mailPath = "/api/v1/notifications/mail"

type MailService func(context.Context, history.MailRequest) (history.MailStatus, error)

func (s *Server) mailStatus(w http.ResponseWriter, r *http.Request) {
	if !s.installedAdmin(w, r) {
		return
	}
	req := history.MailRequest{Action: "status"}
	if r.Method == http.MethodPost {
		if !checkOrigin(w, r) || !requestJSON(w, r, 12<<10, &req) {
			return
		}
		if !req.Valid() || req.Action == "status" || req.Action == history.ReviewBatteries {
			problem(w, "Check the SMTP hostname, port, sender, recipient, credentials and event selection.", http.StatusBadRequest)
			return
		}
	} else if r.Method != http.MethodGet {
		problem(w, "Method denied", http.StatusMethodNotAllowed)
		return
	}
	if s.Mail == nil {
		problem(w, "Email status is unavailable.", http.StatusServiceUnavailable)
		return
	}
	status, err := s.Mail(r.Context(), req)
	if req.Action != "status" {
		success := status.Test == "queued" || status.Result == "saved" || status.Result == relay.Connected
		s.audit(r, req.Action+"-mail", err == nil && success)
	}
	if err != nil {
		problem(w, "Could not confirm email status. Select Refresh before retrying.", http.StatusServiceUnavailable)
		return
	}
	switch status.Result {
	case "busy":
		problem(w, "A delivery or check is in progress. Try again in a few seconds.", http.StatusConflict)
		return
	case "locked":
		problem(w, "The host controls SMTP settings or its key is unavailable.", http.StatusConflict)
		return
	case "stale":
		problem(w, "Email settings changed. Select Refresh and review the saved relay.", http.StatusConflict)
		return
	case "limited":
		problem(w, "Wait ten seconds between connection checks.", http.StatusTooManyRequests)
		return
	}
	if req.Action == "test" {
		if status.Test == "limited" {
			problem(w, "Wait one minute between test messages.", http.StatusTooManyRequests)
			return
		}
		if status.Test != "queued" {
			problem(w, "Configure an SMTP relay first.", http.StatusConflict)
			return
		}
	}
	writeJSON(w, status)
}
