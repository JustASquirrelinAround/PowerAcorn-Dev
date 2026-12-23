package history

import (
	"context"
	"testing"
	"time"

	"poweracorn/internal/relay"
)

func TestActivityAndMail(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, t.TempDir()+"/events.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.binding = "fixture"
	route := savedRequest().Route
	route.Events = []string{ShutdownOK, ShutdownFailed, ShutdownUnknown, BatteryReview, SelfTest}
	s.mail.current.route = route
	j := &Journal{}
	j.recorder.Store(&Recorder{Store: s})
	for _, name := range []string{"NAS", "Switch"} {
		j.Shutdown(ctx, "rack", name, "/sbin/poweroff", ShutdownOK, "Shutdown command completed.")
	}
	j.Shutdown(ctx, "other", "Office", "/sbin/poweroff", ShutdownFailed, "Login failed")
	now := time.Now().UTC()
	for range 2 {
		if err := s.reviewBatteries(ctx, map[string]string{"rack": now.Format(time.DateOnly), "other": "2099-01-01"}, now); err != nil {
			t.Fatal(err)
		}
	}
	for _, status := range []string{"Passed", "Passed", "Replace battery"} {
		snap := sample(now, "online", "OL")
		snap.Devices[0].ID = "rack"
		snap.Devices[0].Details = map[string]string{"ups.test.result": status}
		rec := Recorder{Store: s}
		if err := rec.Observe(ctx, snap, now); err != nil {
			t.Fatal(err)
		}
	}
	events, err := s.Recent(ctx, now)
	if err != nil || len(events) != 6 || events[0].Detail != "Replace battery" || events[3].Command != "/sbin/poweroff" {
		t.Fatal(events, err)
	}
	var sent []relay.Message
	for range 7 {
		if err := s.deliver(ctx, now.Add(time.Minute), func(_ context.Context, m relay.Message) string { sent = append(sent, m); return relay.Accepted }); err != nil {
			t.Fatal(err)
		}
	}
	if len(sent) != 5 || sent[0].Target != "NAS" || sent[1].Target != "Switch" || sent[2].Kind != BatteryReview || sent[4].Detail != "Replace battery" {
		t.Fatal(sent)
	}
}
