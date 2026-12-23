package web

import (
	"context"
	"log"
	"time"

	"poweracorn/internal/history"
)

// This runs even with all browsers closed. Keep device credentials and the
// rest of the settings document out of the automation request.
func (s *Server) RunReminders(ctx context.Context) {
	if s.Mail == nil {
		return
	}
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	failed := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			err := s.syncReviews(ctx)
			if err != nil && !failed {
				log.Print("Could not check battery review dates")
			}
			failed = err != nil
			if failed {
				timer.Reset(time.Minute)
			} else {
				timer.Reset(15 * time.Minute)
			}
		}
	}
}

func (s *Server) syncReviews(ctx context.Context) error {
	s.settings.mu.Lock()
	current, err := s.settings.load()
	s.settings.mu.Unlock()
	if err != nil {
		return err
	}
	dates := map[string]string{}
	for id, b := range current.Settings.Batteries {
		if b.Review != "" {
			dates[id] = b.Review
		}
	}
	_, err = s.Mail(ctx, history.MailRequest{Action: history.ReviewBatteries, Reviews: dates})
	return err
}
