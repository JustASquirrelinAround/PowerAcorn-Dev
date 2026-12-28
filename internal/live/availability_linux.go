package live

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"poweracorn/internal/history"
	"poweracorn/internal/protection"
)

const availabilityPath = "/var/lib/poweracorn-automation"
const fastInterval = 10 * time.Second

type link struct {
	UPS                               string
	LastSeen, DownSince, BackAt, Sent time.Time `json:",omitzero"`
	checked, polled, nextTCP          time.Time
	backoff                           time.Duration
	misses                            int
}

// Ping is cheap. A connection closed before login can trip SSH log filters.
// Back off even on success. A skipped fallback says nothing about the host.
const maxBackoff = 15 * time.Minute

func (l *link) observe(now time.Time, result probeResult, fast bool) string {
	l.polled = now
	if result.deferred {
		return ""
	}
	if result.tcp {
		l.backoff = min(maxBackoff, max(time.Minute, 2*l.backoff))
		if fast {
			l.backoff = 30 * time.Second
		}
		l.nextTCP = now.Add(l.backoff)
	} else {
		l.backoff = 0
		l.nextTCP = time.Time{}
	}
	return l.sample(now, result.ok)
}

func (l *link) sample(now time.Time, ok bool) string {
	l.checked = now
	if ok {
		l.LastSeen = now
		l.misses = 0
		if !l.DownSince.IsZero() {
			l.DownSince = time.Time{}
			l.BackAt = now
			l.Sent = time.Time{}
			return history.DeviceBack
		}
	} else {
		l.misses++
		if l.misses >= 3 && l.DownSince.IsZero() {
			l.DownSince = now
			return history.DeviceDown
		}
	}
	return ""
}

func (l link) pending(now time.Time) bool {
	return !l.Sent.IsZero() && !now.Before(l.Sent) && now.Sub(l.Sent) < 2*time.Minute
}
func (l link) status(now time.Time) protection.Availability {
	v := protection.Availability{Checked: l.checked, LastSeen: l.LastSeen, State: "unknown"}
	switch {
	case l.checked.IsZero() || now.Sub(l.checked) > 45*time.Second || now.Before(l.checked):
	case !l.DownSince.IsZero():
		v.State = "unreachable"
		if !l.Sent.IsZero() && !l.DownSince.Before(l.Sent) && l.DownSince.Sub(l.Sent) < 5*time.Minute {
			v.State = "offline-after-shutdown"
		}
	case l.pending(now):
		v.State = "sent"
	case l.misses > 0 || l.LastSeen.IsZero():
	case !l.BackAt.IsZero() && now.Sub(l.BackAt) < 5*time.Minute:
		v.State = "back"
	default:
		v.State = "online"
	}
	return v
}

type recovery struct {
	Battery          bool
	Restored         time.Time `json:",omitzero"`
	Warned, Complete bool
	nextSummary      time.Time
}

func (r *recovery) power(now time.Time, power string) {
	if power == "on battery" {
		*r = recovery{Battery: true}
	} else if power == "online" && r.Battery {
		*r = recovery{Restored: now}
	}
}

func (r recovery) fast(now time.Time) bool {
	return r.Battery || (!r.Restored.IsZero() && now.Sub(r.Restored) < 5*time.Minute)
}

type target struct {
	name, ups, endpoint string
	sent                time.Time
}
type observations struct {
	Links  map[string]*link
	Groups map[string]*recovery
}

func (o *observations) summary(ups string, members []target, now time.Time, delay time.Duration) (string, string) {
	r := o.Groups[ups]
	if r.Complete || r.Restored.IsZero() || now.Sub(r.Restored) < 30*time.Second {
		return "", ""
	}
	var missing []string
	for _, t := range members {
		l := o.Links[t.endpoint]
		if l.checked.Before(r.Restored) || now.Sub(l.checked) > 45*time.Second {
			return "", ""
		}
		if !l.DownSince.IsZero() {
			missing = append(missing, t.name)
		} else if l.misses > 0 || l.pending(now) || l.LastSeen.Before(r.Restored) {
			return "", ""
		}
	}
	if len(missing) == 0 {
		r.Complete = true
		return history.AllBack, fmt.Sprintf("%d of %d reachable", len(members), len(members))
	}
	if !r.Warned && now.Sub(r.Restored) >= delay {
		r.Warned = true
		slices.Sort(missing)
		detail := fmt.Sprintf("%d of %d unreachable", len(missing), len(members))
		if names := strings.Join(missing, ", "); len(names)+len(detail) < 248 {
			detail += " · " + names
		}
		return history.StillDown, detail
	}
	return "", ""
}

// The availability cache is disposable. Nothing in it authorizes a connection,
// affects a power reading or changes the stored automatic shutdown attempts.
func readObservations(path string) observations {
	var o observations
	root, err := os.OpenRoot(path)
	if err == nil {
		defer root.Close()
		if raw, err := root.ReadFile("availability.json"); err == nil && len(raw) <= 65536 && json.Unmarshal(raw, &o) == nil && o.Links != nil && o.Groups != nil {
			return o
		}
	}
	return observations{Links: map[string]*link{}, Groups: map[string]*recovery{}}
}

func (o observations) save(path string) error {
	raw, err := json.Marshal(o)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	if err = root.WriteFile("availability.tmp", raw, 0600); err != nil {
		return err
	}
	return root.Rename("availability.tmp", "availability.json")
}

func (a *manager) watchDevices(ctx context.Context, j *history.Journal) {
	o := readObservations(availabilityPath)
	var saved time.Time
	timer := time.NewTicker(2 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			dirty := a.checkLinks(ctx, &o, reachable, j.RecoveryDelay())
			if dirty || len(o.Links) > 0 && time.Since(saved) >= 5*time.Minute {
				if err := o.save(availabilityPath); err != nil {
					log.Print("Could not save device availability")
				}
				saved = time.Now()
			}
		}
	}
}

// One observer owns the cache. Never hold the shutdown lock during a
// network check, history write, disk operation or SMTP preference lookup.
func (a *manager) checkLinks(ctx context.Context, o *observations, check func(context.Context, string, bool) probeResult, delay time.Duration) bool {
	groups := map[string][]target{}
	active := map[string]bool{}
	a.mu.Lock()
	for name, d := range a.devices {
		t := target{name, d.Plan.UPS, d.Plan.Account.Endpoint, d.sentAt}
		groups[t.ups] = append(groups[t.ups], t)
		active[t.endpoint] = true
	}
	a.mu.Unlock()
	dirty := false
	for k := range o.Links {
		if !active[k] {
			delete(o.Links, k)
			dirty = true
		}
	}
	for k := range o.Groups {
		if len(groups[k]) == 0 {
			delete(o.Groups, k)
			dirty = true
		}
	}
	snap, now := a.snapshot(), a.now().UTC()
	type probe struct {
		target
		fast, allowTCP bool
		result         probeResult
		skipped        bool
	}
	var due []*probe
	for ups, members := range groups {
		r := o.Groups[ups]
		if r == nil {
			r = &recovery{}
			o.Groups[ups] = r
		}
		before := *r
		r.power(now, a.reading(snap, ups).ObservationPower())
		if before != *r {
			dirty = true
		}
		// Keep recovery evidence contemporaneous even when individual hosts
		// have backed off differently or the warning is scheduled hours later.
		sweep := !r.Complete && !r.Restored.IsZero() && now.Sub(r.Restored) >= delay && !now.Before(r.nextSummary)
		if sweep {
			r.nextSummary = now.Add(maxBackoff)
		}
		for _, t := range members {
			l := o.Links[t.endpoint]
			if l == nil || l.UPS != ups {
				l = &link{UPS: ups}
				o.Links[t.endpoint] = l
				dirty = true
			}
			sent := t.sent.After(l.Sent) && t.sent.After(l.BackAt)
			if sent {
				l.Sent = t.sent.UTC()
				dirty = true
			}
			interval := 30 * time.Second
			fast := r.fast(now) || l.pending(now)
			if fast {
				interval = fastInterval
			}
			reset := before.Battery != r.Battery || sent || now.Before(l.polled)
			if reset {
				l.nextTCP = time.Time{}
				l.backoff = 0
			}
			if sweep || now.Before(l.polled) || now.Sub(l.polled) >= interval {
				due = append(due, &probe{target: t, fast: fast, allowTCP: sweep || !now.Before(l.nextTCP)})
			}
		}
	}
	var wg sync.WaitGroup
	for _, p := range due {
		wg.Go(func() {
			a.mu.Lock()
			d := a.devices[p.name]
			if d == nil || d.Plan.Account.Endpoint != p.endpoint || d.Plan.UPS != p.ups || d.sending || (d.Failures > 0 && d.Failures < maxFailures && !d.Attempted) {
				p.skipped = true
				a.mu.Unlock()
				return
			}
			probeCtx, cancel := context.WithCancel(ctx)
			d.cancelProbe = cancel
			a.mu.Unlock()
			p.result = check(probeCtx, p.endpoint, p.allowTCP)
			a.mu.Lock()
			d.cancelProbe = nil
			p.skipped = probeCtx.Err() != nil || a.devices[p.name] != d
			a.mu.Unlock()
			cancel()
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return dirty
	}
	now = a.now().UTC()
	var events []history.Event
	a.mu.Lock()
	for _, p := range due {
		d := a.devices[p.name]
		if p.skipped || d == nil || d.sending || d.sentAt != p.sent || d.Plan.Account.Endpoint != p.endpoint || d.Plan.UPS != p.ups {
			delete(groups, p.ups)
			continue
		}
		l := o.Links[p.endpoint]
		if kind := l.observe(now, p.result, p.fast); kind != "" {
			dirty = true
			events = append(events, history.Event{Device: p.ups, Target: p.name, Kind: kind})
		}
		d.availability = l.status(now)
	}
	a.mu.Unlock()
	fresh := a.snapshot()
	for ups, members := range groups {
		if a.reading(fresh, ups).ObservationPower() != "online" {
			continue
		}
		if kind, detail := o.summary(ups, members, now, delay); kind != "" {
			dirty = true
			events = append(events, history.Event{Device: ups, Kind: kind, Detail: detail})
		}
	}
	for _, e := range events {
		a.report(ctx, e.Device, e.Target, "", e.Kind, e.Detail)
	}
	return dirty
}
