// Package live delivers automatic and administrator-requested shutdowns in installed automation.
package live

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"
	"poweracorn/internal/history"
	"poweracorn/internal/monitor"
	"poweracorn/internal/protection"
	"poweracorn/internal/sshcheck"
)

const unknown = "Shutdown sent, couldn't confirm"

var unavailable = errors.New("device shutdown unavailable")

const maxFailures = 3
const retryDelay = 25 * time.Second

// Allow a few missed two-second NUT polls without crediting unobserved time.
// This changes only elapsed progress. It never extends reading freshness.
const timerGrace = 8 * time.Second

// Observed progress, pre-send failures and the sent marker survive a restart.
// A new process must collect its own readings before it can send anything.
type record struct {
	Failures  int
	RetryAt   time.Time
	Plan      protection.DevicePlan
	Elapsed   int
	LastGood  time.Time `json:",omitzero"`
	GapSince  time.Time `json:",omitzero"`
	Attempted bool
	Result    string
	ResultID  string `json:",omitempty"`
}

type device struct {
	availability link
	sentAt       time.Time
	record
	previous    monitor.Device
	sampled     time.Time
	sending     bool
	cancelProbe context.CancelFunc
	interrupted bool
	due         history.ShutdownTiming
}

type manager struct {
	recovery      powerReturn
	boot          string
	returnBusy    bool
	requestReturn func(context.Context, string) bool
	testMu        sync.Mutex // Never queue a second manual test behind a slow login.
	mu            sync.Mutex
	db            *sql.DB
	devices       map[string]*device
	held          map[string]string // switched off after delivery, until utility returns
	snapshot      func() monitor.Snapshot
	now           func() time.Time
	vault         credentialStore
	send          sender
	report        func(context.Context, string, string, string, string, string)
	reportTimed   func(context.Context, string, string, string, string, string, history.ShutdownTiming)
	jobs          sync.WaitGroup
}

type credentialStore interface {
	Handle(context.Context, sshcheck.KeyRequest) sshcheck.KeyReply
	WithDispatchPassword(sshcheck.Account, [32]byte, func([]byte)) bool
}

type sender func(context.Context, record, func() bool) string

func Attach(ctx context.Context, m *monitor.Monitor, v *sshcheck.Vault, journal *history.Journal, requestReturn func(context.Context, string) bool) (protection.Service, func(context.Context, sshcheck.KeyRequest) sshcheck.KeyReply, func()) {
	db, err := sql.Open("sqlite3", "file:/var/lib/poweracorn-automation/devices.db?_pragma=synchronous(FULL)")
	a := &manager{db: db, snapshot: m.Snapshot, now: time.Now, vault: v}
	if err == nil {
		db.SetMaxOpenConns(1)
		err = a.load(ctx)
	}
	if err != nil {
		log.Print("Could not read device shutdown settings")
		if db != nil {
			_ = db.Close()
		}
		return func(context.Context, protection.Request) (protection.Status, error) {
			return protection.Status{}, unavailable
		}, v.Handle, func() {}
	}
	a.requestReturn = requestReturn
	a.send = a.deliver
	a.report = journal.Shutdown
	a.reportTimed = journal.TimedShutdown
	a.jobs.Add(1)
	go func() { defer a.jobs.Done(); a.watchDevices(ctx, journal) }()
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				a.observe(ctx)
			}
		}
	}()
	return a.control, a.keys, func() { <-done; a.jobs.Wait(); _ = db.Close() }
}

func (a *manager) load(ctx context.Context) error {
	a.devices = map[string]*device{}
	if err := a.loadReturn(ctx); err != nil {
		// An optional feature must not prevent normal device protection.
		a.boot = ""
		log.Print("Automatic power recovery unavailable")
	}
	if _, err := a.db.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS devices(name TEXT PRIMARY KEY, data BLOB NOT NULL)"); err != nil {
		return err
	}
	a.held = make(map[string]string)
	if _, err := a.db.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS attempted(endpoint TEXT PRIMARY KEY, ups TEXT NOT NULL)"); err != nil {
		return err
	}
	attempts, err := a.db.QueryContext(ctx, "SELECT endpoint,ups FROM attempted")
	if err != nil {
		return err
	}
	defer attempts.Close()
	for attempts.Next() {
		var endpoint, ups string
		if err := attempts.Scan(&endpoint, &ups); err != nil {
			return err
		}
		a.held[endpoint] = ups
	}
	if err := attempts.Err(); err != nil {
		return err
	}
	rows, err := a.db.QueryContext(ctx, "SELECT name,data FROM devices")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var data []byte
		var r record
		if rows.Scan(&name, &data) != nil || len(data) > 4096 || json.Unmarshal(data, &r) != nil || name != r.Plan.Name || !r.Plan.Valid() || r.Failures < 0 || r.Failures > maxFailures || r.Elapsed < 0 || r.Elapsed > 7200 || len(a.devices) >= 64 {
			return unavailable
		}
		// A restart is itself a possible gap. Older builds did not persist
		// the last confirmed reading, so their timer cannot prove continuity.
		if r.Elapsed > 0 && r.GapSince.IsZero() {
			r.GapSince = r.LastGood
			if r.LastGood.IsZero() {
				r.Elapsed = 0
			}
		}
		a.devices[name] = &device{record: r}
	}
	return rows.Err()
}

func (a *manager) save(ctx context.Context, r record) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = a.db.ExecContext(ctx, "INSERT OR REPLACE INTO devices(name,data) VALUES(?,?)", r.Plan.Name, raw)
	return err
}

func (a *manager) off(ctx context.Context, names []string) error {
	for _, name := range names {
		if a.devices[name] == nil {
			continue
		}
		// A switch cycle or edited name cannot repeat a command during the
		// same outage. Retain no command or credential in this marker.
		d := a.devices[name]
		if d.Attempted {
			if _, err := a.db.ExecContext(ctx, "INSERT OR REPLACE INTO attempted(endpoint,ups) VALUES(?,?)", d.Plan.Account.Endpoint, d.Plan.UPS); err != nil {
				return err
			}
			a.held[d.Plan.Account.Endpoint] = d.Plan.UPS
		}
		if _, err := a.db.ExecContext(ctx, "DELETE FROM devices WHERE name=?", name); err != nil {
			return err
		}
		delete(a.devices, name)
	}
	return nil
}

func (a *manager) ready(ctx context.Context, p protection.DevicePlan) bool {
	key := a.vault.Handle(ctx, sshcheck.KeyRequest{Action: sshcheck.KeyStatus, Purpose: sshcheck.PasswordPurpose, Account: p.Account})
	return key.Result == sshcheck.PasswordReady && a.vault.WithDispatchPassword(p.Account, sha256.Sum256([]byte(key.Revision)), nil)
}

func (a *manager) control(ctx context.Context, q protection.Request) (protection.Status, error) {
	var r protection.Status
	if !q.Valid() {
		return r, unavailable
	}
	if q.Action == protection.TestShutdown {
		return a.testShutdown(ctx, *q.Device), nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	switch q.Action {
	case protection.SetRecovery:
		if err := a.setReturn(ctx, *q.Recovery); err != nil {
			return r, err
		}
		fallthrough
	case protection.RecoveryStatus:
		state := a.recovery.RecoveryState
		r.Recovery = &state
		return r, nil
	case protection.Devices:
	case protection.SyncRouter:
		p := *q.Device
		if d := a.devices[p.Name]; d != nil && p.Router && !d.Plan.Router {
			next := d.record
			next.Plan.Router = true
			if next.Plan == p {
				if err := a.save(ctx, next); err != nil {
					return r, err
				}
				d.record = next
			}
		}
	case protection.TurnOn:
		if len(a.devices) >= 64 {
			return r, unavailable
		}
		p := *q.Device
		for _, other := range a.devices {
			if other.Plan.Name == p.Name || other.Plan.Account.Endpoint == p.Account.Endpoint {
				return protection.Status{Conflict: true}, nil
			}
		}
		if !a.ready(ctx, p) {
			return r, unavailable
		}
		d := &device{record: record{Plan: p}}
		if err := a.save(ctx, d.record); err != nil {
			return r, err
		}
		a.devices[p.Name] = d
	case protection.Update:
		oldName, p := q.Names[0], *q.Device
		old := a.devices[oldName]
		// Off always wins over an edit in another browser. Replacing the
		// pointer invalidates outstanding login callbacks for the old plan.
		if old == nil {
			break
		}
		if p.Account.Fingerprint != old.Plan.Account.Fingerprint || (p.Name != oldName && a.devices[p.Name] != nil) {
			return protection.Status{Conflict: true}, nil
		}
		if p.Account != old.Plan.Account {
			for _, other := range a.devices {
				if other != old && other.Plan.Account.Endpoint == p.Account.Endpoint {
					return protection.Status{Conflict: true}, nil
				}
			}
			if a.vault == nil || !a.ready(ctx, p) {
				return protection.Status{Conflict: true}, nil
			}
		}
		next := &device{record: old.record, previous: old.previous, sampled: old.sampled}
		if p.UPS == old.Plan.UPS && p.Account.Endpoint == old.Plan.Account.Endpoint {
			next.availability = old.availability
			next.sentAt = old.sentAt
		}
		if old.Plan.UPS != p.UPS || p.Threshold.UsesTimer() != old.Plan.Threshold.UsesTimer() {
			next.Elapsed = 0
			next.LastGood = time.Time{}
			next.GapSince = time.Time{}
			next.previous = monitor.Device{}
			next.sampled = time.Time{}
		}
		next.Plan = p
		raw, err := json.Marshal(next.record)
		if err != nil {
			return r, err
		}
		res, err := a.db.ExecContext(ctx, "UPDATE devices SET name=?,data=? WHERE name=?", p.Name, raw, oldName)
		if err != nil {
			return r, err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return r, unavailable
		}
		delete(a.devices, oldName)
		a.devices[p.Name] = next
	case protection.TurnOff:
		if err := a.off(ctx, q.Names); err != nil {
			return r, err
		}
	case "reset":
		if a.recovery.Enabled {
			disabled := a.recovery.RecoverySettings
			disabled.Enabled = false
			if err := a.setReturn(ctx, disabled); err != nil {
				return r, err
			}
		}
		names := make([]string, 0, len(a.devices))
		for name := range a.devices {
			names = append(names, name)
		}
		if err := a.off(ctx, names); err != nil {
			return r, err
		}
	default:
		return r, unavailable
	}
	r.Devices = map[string]protection.DeviceState{}
	for name, d := range a.devices {
		now := a.now()
		v := d.availability.status(now)
		if d.sentAt.After(v.Checked) && !now.Before(d.sentAt) && now.Sub(d.sentAt) < 30*time.Second {
			v.State = "sent"
		}
		r.Devices[name] = protection.DeviceState{
			Availability: v, Enabled: true, Result: d.Result, ResultID: d.ResultID, UPS: d.Plan.UPS, Threshold: d.Plan.Threshold,
		}
	}
	return r, nil
}

func (a *manager) keys(ctx context.Context, q sshcheck.KeyRequest) sshcheck.KeyReply {
	if q.Purpose != sshcheck.PasswordPurpose || (q.Action != sshcheck.KeyRemove && q.Action != sshcheck.KeyCreate) {
		return a.vault.Handle(ctx, q)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	reply := a.vault.Handle(ctx, q)
	if reply.Result != sshcheck.KeyRemoved {
		return reply
	}
	for name, d := range a.devices {
		if d.Plan.Account == q.Account && a.off(ctx, []string{name}) != nil {
			return sshcheck.KeyReply{Result: sshcheck.Busy}
		}
	}
	return reply
}

func (a *manager) reading(s monitor.Snapshot, id string) monitor.Device {
	age := a.now().Sub(s.Sampled)
	if s.Source != "nut" || s.Quality != "fresh" || age < 0 || age > 5*time.Second {
		return monitor.Device{}
	}
	var found monitor.Device
	for _, d := range s.Devices {
		if d.ID == id {
			if found.ID != "" || d.Remote {
				return monitor.Device{}
			}
			found = d
		}
	}
	return found
}

func (a *manager) observe(ctx context.Context) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.snapshot()
	a.observeReturn(ctx, s)
	type candidate struct {
		d       *device
		reading monitor.Device
	}
	var ready []candidate
	busyUPS := make(map[string]bool)
	for endpoint, ups := range a.held {
		if a.reading(s, ups).ObservationPower() == "online" {
			if _, err := a.db.ExecContext(ctx, "DELETE FROM attempted WHERE endpoint=?", endpoint); err == nil {
				delete(a.held, endpoint)
			}
		}
	}
	for name, d := range a.devices {
		if ctx.Err() != nil {
			return
		}
		v := a.reading(s, d.Plan.UPS)
		if v.ObservationPower() == "online" {
			// Replace the device to invalidate an in-flight login even if
			// battery power returns before that login completes.
			if d.Attempted || d.Elapsed != 0 || d.Failures != 0 || d.sending || !d.due.Observed.IsZero() {
				next := record{Plan: d.Plan}
				if d.Failures == 0 {
					next.Result, next.ResultID = d.Result, d.ResultID
				}
				if a.save(ctx, next) == nil {
					a.devices[name] = &device{record: next, availability: d.availability, sentAt: d.sentAt}
				}
			}
			d.previous = monitor.Device{}
			continue
		}
		if d.sending && !d.Plan.Router {
			busyUPS[d.Plan.UPS] = true
		}
		if d.Attempted || d.Failures >= maxFailures || a.held[d.Plan.Account.Endpoint] != "" {
			continue
		}
		if v.VerifiedPower() != "on battery" || v.OnBatteryTime == nil {
			d.previous = monitor.Device{}
			d.due = history.ShutdownTiming{}
			d.interrupted = true
			if s.Quality != "waiting" {
				a.pauseTimer(ctx, d, a.now(), false)
			}
			continue
		}
		if d.sampled.Equal(s.Sampled) {
			continue
		}
		prev := d.previous
		consecutive := v.NextBatteryPoll(prev) && prev.OnBatteryTime != nil
		// A recovered poll establishes a new baseline, never an increment.
		// If a whole change of battery run went unseen, don't join runs.
		if !consecutive {
			d.due = history.ShutdownTiming{}
			d.interrupted = true
			if prev.ID != "" {
				// The observer can miss a poll while NUT itself remains
				// continuous. Preserve the timer but skip the interval.
				if !v.SameBatteryRun(prev) || s.Sampled.Sub(d.sampled) > timerGrace || s.Sampled.Before(d.sampled) {
					a.resetTimer(ctx, d)
				}
			} else if !d.GapSince.IsZero() {
				a.pauseTimer(ctx, d, s.Sampled, true)
			}
			d.previous, d.sampled = v, s.Sampled
			continue
		}
		last := d.sampled
		d.previous, d.sampled = v, s.Sampled
		if d.Plan.Threshold.UsesTimer() {
			delta := *v.OnBatteryTime - *prev.OnBatteryTime
			interval := s.Sampled.Sub(last)
			if interval <= 0 || interval > timerGrace || delta < 0 {
				d.interrupted = true
				a.resetTimer(ctx, d)
				continue
			}
			if interval > 5*time.Second || delta > 5 {
				d.interrupted = true
				continue
			}
			next := d.record
			next.Elapsed = min(7200, d.Elapsed+delta)
			if next.Elapsed != d.Elapsed {
				next.LastGood = s.Sampled
				if a.save(ctx, next) != nil {
					continue
				}
				d.record = next
			}
		}
		if d.sending {
			continue
		}
		match, met := d.Plan.Threshold.Match(v, d.Elapsed)
		if !met {
			d.due = history.ShutdownTiming{}
			continue
		}
		// A second limit crossed during a retry or a network handoff must
		// not replace the observation that started this attempt.
		if d.due.Observed.IsZero() {
			d.due = history.ShutdownTiming{Observed: s.Sampled, Trigger: match.Trigger, Limit: match.Limit, Charge: v.Charge, Runtime: v.Runtime}
		}
		if s.Sampled.Before(d.RetryAt) {
			continue
		}
		if !d.Plan.Router {
			busyUPS[d.Plan.UPS] = true
		}
		ready = append(ready, candidate{d, v})
	}
	// Give peers on the same supply a head start of one normal poll.
	// A failed or slow login cannot hold the network device indefinitely.
	for _, c := range ready {
		d, v := c.d, c.reading
		if d.Plan.Router && busyUPS[d.Plan.UPS] && s.Sampled.Sub(d.due.Observed) < 2*time.Second {
			continue
		}
		d.interrupted = false
		if d.cancelProbe != nil {
			d.cancelProbe()
		}
		a.newAttempt(ctx, d.Plan)
		d.sending = true
		a.jobs.Add(1)
		go a.attempt(ctx, d, d.record, v, s.Sampled, d.due)
	}
}

// Record the start once, so repeated failures and service restarts cannot
// extend a gap. Restarted timers use the same eight-second limit.
func (a *manager) pauseTimer(ctx context.Context, d *device, at time.Time, resumed bool) {
	if d.Elapsed == 0 {
		return
	}
	start := d.GapSince
	if start.IsZero() {
		start = d.sampled
		if start.IsZero() {
			start = at
		}
	}
	if at.Before(start) || at.Sub(start) > timerGrace {
		a.resetTimer(ctx, d)
		return
	}
	if resumed {
		start = time.Time{}
	}
	if start != d.GapSince {
		d.GapSince = start
		if err := a.save(ctx, d.record); err != nil {
			log.Print("Could not record the battery timer pause")
			a.resetTimer(ctx, d)
		}
	}
}

func (a *manager) resetTimer(ctx context.Context, d *device) {
	if d.Elapsed != 0 {
		d.Elapsed = 0
		d.LastGood = time.Time{}
		d.GapSince = time.Time{}
		if err := a.save(ctx, d.record); err != nil {
			log.Print("Could not reset the battery timer")
		}
	}
}

func shutdownKind(result string) string {
	switch result {
	case unknown:
		return history.ShutdownUnknown
	case completed:
		return history.ShutdownOK
	default:
		return history.ShutdownFailed
	}
}

// A manual test is one foreground request, never a plan or a synthetic outage.
// Leave the automatic switch, timers, retries and outage records untouched.
func (a *manager) testShutdown(ctx context.Context, plan protection.DevicePlan) protection.Status {
	const noPower = "Nothing sent. The UPS must have fresh readings and be on utility power for a shutdown test."
	result := protection.TestResult{Kind: history.ShutdownFailed, Detail: noPower}
	status := protection.Status{Test: &result}
	if !a.testMu.TryLock() {
		result.Detail = "Another shutdown test is running. No second command was sent."
		return status
	}
	defer a.testMu.Unlock()
	online := func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		for _, d := range a.devices {
			if d.Plan.Account.Endpoint != plan.Account.Endpoint {
				continue
			}
			if d.sending {
				result.Detail = "Automatic shutdown is in progress. No test command was sent."
				return false
			}
			if d.Plan.UPS != plan.UPS {
				result.Detail = "This address uses a different UPS for automatic shutdown. Check the device settings."
				return false
			}
		}
		return ctx.Err() == nil && a.reading(a.snapshot(), plan.UPS).VerifiedPower() == "online"
	}
	if !online() {
		return status
	}
	detail := a.send(ctx, record{Plan: plan}, online)
	if detail == "" {
		return status
	}
	result.Kind, result.Detail = shutdownKind(detail), detail
	if result.Kind != history.ShutdownFailed {
		a.mu.Lock()
		if d := a.devices[plan.Name]; d != nil && d.Plan.Account == plan.Account {
			d.sentAt = a.now()
		}
		a.mu.Unlock()
	}
	if a.report != nil {
		a.report(ctx, plan.UPS, plan.Name, plan.Command, result.Kind, "Manual test · "+detail)
	}
	return status
}

// Off, edits and the last check before SSH submission share the same lock.
// Persist an uncertain result before the request so a crash cannot replay it.
func (a *manager) attempt(ctx context.Context, d *device, r record, before monitor.Device, sampled time.Time, timing history.ShutdownTiming) {
	defer a.jobs.Done()
	var eligible bool
	claim := func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		if ctx.Err() != nil || a.devices[r.Plan.Name] != d || d.Attempted || d.interrupted {
			return false
		}
		fresh := func() bool {
			s := a.snapshot()
			v := a.reading(s, r.Plan.UPS)
			eligible = a.recovery.Enabled && a.recovery.UPS == r.Plan.UPS && !nativePriority(v) && !nativePriority(before)
			return ctx.Err() == nil && (s.Sampled.Equal(sampled) || v.SameBatteryRun(before)) && r.Plan.Threshold.Met(v, d.Elapsed)
		}
		if !fresh() {
			return false
		}
		previous := d.record
		r = previous
		r.Attempted = true
		r.Failures = 0
		r.RetryAt = time.Time{}
		r.Result, r.ResultID = unknown, ""
		if a.save(ctx, r) != nil {
			return false
		}
		d.record = r
		if fresh() {
			timing.Dispatch = a.now().UTC()
			return true
		}
		// Still inside the pre-submit callback. SSH has not started a
		// command, so only here is it safe to undo this durable reservation.
		undo, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		if err := a.save(undo, previous); err != nil {
			log.Print("Could not cancel unsent shutdown reservation")
		} else {
			d.record = previous
			d.previous = monitor.Device{}
			d.due = history.ShutdownTiming{}
			d.interrupted = true
		}
		return false
	}
	result := a.send(ctx, r, claim)
	kind := shutdownKind(result)
	// Register before Unlock so a slow journal never holds the control lock.
	report := result != ""
	defer func() {
		if report && a.reportTimed != nil {
			a.reportTimed(ctx, r.Plan.UPS, r.Plan.Name, r.Plan.Command, kind, result, timing)
		}
	}()
	a.mu.Lock()
	defer a.mu.Unlock()
	d.sending = false
	if eligible && result == completed && d.Attempted && !timing.Dispatch.IsZero() && ctx.Err() == nil && !nativePriority(a.reading(a.snapshot(), r.Plan.UPS)) {
		a.accepted(ctx, r.Plan)
	}
	if result == "" || a.devices[r.Plan.Name] != d || ctx.Err() != nil {
		// An edit or a return to utility power can cancel a login in flight.
		// Report only if the command might already have been dispatched.
		report = report && d.Attempted
		return
	}
	// Only a transport or login failure before the durable claim is retryable.
	// Start failures are ambiguous and must never enter the retry path.
	if !d.Attempted {
		if result == failed {
			d.Failures++
			if d.Failures < maxFailures {
				d.RetryAt = a.now().Add(retryDelay)
				report = false
				result = "Connection failed. Retrying in 25 seconds if still on battery."
			}
		} else {
			d.Failures = maxFailures
		}
	}
	if d.Attempted && kind != history.ShutdownFailed {
		d.sentAt = a.now()
	}
	// Identify a new outcome even if two consecutive outages gave the same
	// message between dashboard polls. This ID is never used for dispatch.
	d.Result, d.ResultID = result, rand.Text()
	log.Printf("%q: %s", r.Plan.Name, result)
	if a.save(ctx, d.record) != nil {
		log.Print("Could not record the device shutdown result")
	}
}
