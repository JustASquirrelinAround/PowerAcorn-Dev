package live

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"poweracorn/internal/monitor"
	"poweracorn/internal/protection"
	"poweracorn/internal/sshcheck"
)

func TestDeliveryRechecksPowerAndOff(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "devices.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	charge := 30
	v := monitor.Device{ID: "rack", State: "on battery", Flags: "OB DISCHRG", Charge: &charge}
	s := monitor.Snapshot{Source: "nut", Quality: "fresh", Sampled: time.Now(), Devices: []monitor.Device{v}}
	current := s
	restart := func() *manager {
		a := &manager{db: db, now: time.Now, snapshot: func() monitor.Snapshot { return current }}
		if err := a.load(ctx); err != nil {
			t.Fatal(err)
		}
		return a
	}
	a := restart()
	r := record{Plan: protection.DevicePlan{Name: "NAS", UPS: v.ID, Account: sshcheck.Account{User: "ups", Target: sshcheck.Target{Endpoint: "192.168.1.20:22", Fingerprint: "SHA256:" + strings.Repeat("A", 43)}}, Command: "sudo -n /usr/syno/sbin/synopoweroff", Threshold: protection.Threshold{Trigger: "charge", Limit: 35}}, Elapsed: 90, LastGood: s.Sampled}
	save := func() {
		if err := a.save(ctx, r); err != nil {
			t.Fatal(err)
		}
		a = restart()
		d := a.devices["NAS"]
		if d == nil || d.Elapsed != 90 || !d.sampled.IsZero() || d.previous.ID != "" {
			t.Fatal("progress should persist without power evidence")
		}
	}
	off := func() {
		if _, err := a.control(ctx, protection.Request{Action: protection.TurnOff, Names: []string{"NAS"}}); err != nil {
			t.Fatal(err)
		}
	}
	attempt := func(allowed bool, before func()) {
		d := a.devices["NAS"]
		a.send = func(_ context.Context, _ record, claim func() bool) string {
			if before != nil {
				before()
			}
			if claim() != allowed || claim() {
				t.Fatal("unexpected claim")
			}
			if allowed {
				return unknown
			}
			return ""
		}
		a.jobs.Add(1)
		a.attempt(ctx, d, d.record, v, s.Sampled, d.due)
	}
	save()
	online := monitor.Device{ID: v.ID, State: "online", Flags: "OL"}
	high := 80
	for name, change := range map[string]func(){
		"stale":        func() { current.Sampled = time.Now().Add(-time.Minute) },
		"missing":      func() { current.Devices = nil },
		"duplicate":    func() { current.Devices = []monitor.Device{v, v} },
		"lost":         func() { current.Quality = "lost" },
		"simulation":   func() { current.Source = "simulation" },
		"online":       func() { current.Devices = []monitor.Device{online} },
		"remote":       func() { current.Devices[0].Remote = true },
		"charge":       func() { current.Devices[0].Charge = &high },
		"disconnected": func() { current.Devices[0].Quality = monitor.DriverDisconnected },
	} {
		t.Log(name)
		current = s
		current.Devices = []monitor.Device{v}
		attempt(false, change)
	}
	current = s
	attempt(false, off)
	save()
	attempt(true, nil)
	a = restart()
	if d := a.devices["NAS"]; !d.Attempted || d.Result != unknown {
		t.Fatal("lost uncertain result")
	}
	attempt(false, nil)
	off()
	a = restart()
	a.observe(ctx)
	if len(a.held) != 1 {
		t.Fatal("off and restart lost delivery marker")
	}
	current.Devices = []monitor.Device{online}
	a.observe(ctx)
	if len(restart().held) != 0 {
		t.Fatal("next outage blocked")
	}
}
