package history

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"poweracorn/internal/relay"
)

type Route struct {
	RecoveryMinutes int            `json:"recoveryMinutes,omitempty"`
	Endpoint        relay.Endpoint `json:"endpoint"`
	Events          []string       `json:"events"`
	Devices         []string       `json:"devices"`
	Cooldown        int            `json:"cooldown"`
}

const ReviewBatteries = "review-batteries"

type MailRequest struct {
	Reviews     map[string]string  `json:"reviews"`
	Action      string             `json:"action"`
	Revision    string             `json:"revision,omitempty"`
	Route       *Route             `json:"route,omitempty"`
	Credentials *relay.Credentials `json:"credentials,omitempty"`
}

func (m MailRequest) Valid() bool {
	if m.Action == ReviewBatteries {
		if m.Reviews == nil || len(m.Reviews) > 64 || m.Route != nil || m.Credentials != nil || m.Revision != "" {
			return false
		}
		for id, date := range m.Reviews {
			if _, err := time.Parse(time.DateOnly, date); err != nil || len(id) == 0 || len(id) > 64 || strings.IndexFunc(id, unicode.IsControl) >= 0 {
				return false
			}
		}
		return true
	}
	if m.Reviews != nil {
		return false
	}
	if m.Action != "save" {
		if m.Route != nil || m.Credentials != nil {
			return false
		}
		switch m.Action {
		case "status", "test":
			return m.Revision == ""
		case "check", "disable":
			return m.Revision != "" && len(m.Revision) <= 32
		}
		return false
	}
	r := m.Route
	if m.Revision == "" || len(m.Revision) > 32 || r == nil || !r.Endpoint.Valid() || m.Credentials == nil || !r.Endpoint.Accepts(*m.Credentials) || len(r.Events) < 1 || len(r.Events) > 32 || r.Devices == nil || len(r.Devices) > 32 || r.RecoveryMinutes < 0 || r.RecoveryMinutes > 120 || r.Cooldown < 0 || r.Cooldown > 3600 {
		return false
	}
	for i, k := range r.Events {
		if !ValidKind(k) || slices.Contains(r.Events[:i], k) {
			return false
		}
	}
	for i, id := range r.Devices {
		if id == "" || len(id) > 128 || strings.TrimSpace(id) != id || strings.IndexFunc(id, unicode.IsControl) >= 0 || slices.Contains(r.Devices[:i], id) {
			return false
		}
	}
	return true
}

type routeState struct {
	revision    string
	route       *Route
	credentials relay.Credentials
}

type mailControl struct {
	mu        sync.RWMutex // acquire before opening a database transaction
	transport sync.Mutex   // never block polling on SMTP
	lastCheck time.Time
	current   routeState
	locked    bool
}

func routeAAD(revision string) []byte { return []byte("poweracorn:smtp-master-v1:route:1:" + revision) }

func (s *Store) loadRoute(ctx context.Context, seal cipher.AEAD, local bool) (string, error) {
	s.mail.current.revision = "new"
	if local {
		return "", nil
	}
	var rev string
	var data []byte
	err := s.db.QueryRowContext(ctx, "SELECT revision, sealed FROM smtp_route WHERE id=1").Scan(&rev, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	s.mail.locked = true
	if seal == nil || len(data) > 32768 {
		return "", nil
	}
	plain, err := seal.Open(nil, nil, data, routeAAD(rev))
	if err != nil {
		return "", nil
	}
	defer clear(plain)
	var req MailRequest
	if json.Unmarshal(plain, &req) != nil || req.Revision != rev || !req.Valid() || (req.Action != "save" && req.Action != "disable") {
		return "", nil
	}
	s.mail.locked = false
	s.mail.current.revision = rev
	if req.Action == "disable" {
		return "", nil
	}
	s.mail.current = routeState{rev, req.Route, *req.Credentials}
	return rev, nil
}

func (s *Store) changeRoute(ctx context.Context, j *Journal, req MailRequest) (string, error) {
	if !s.mail.transport.TryLock() {
		return "busy", nil
	}
	defer s.mail.transport.Unlock()
	s.mail.mu.Lock()
	defer s.mail.mu.Unlock()
	if j.Seal == nil || j.InvalidMail || j.Relay.Binding() != "" || s.mail.locked {
		return "locked", nil
	}
	if req.Revision != s.mail.current.revision {
		return "stale", nil
	}
	req.Revision = rand.Text()
	next := routeState{revision: req.Revision}
	binding := ""
	if req.Action == "save" {
		next.route = req.Route
		next.credentials = *req.Credentials
		binding = req.Revision
	}
	plain, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	defer clear(plain)
	sealed := j.Seal.Seal(nil, nil, plain, routeAAD(req.Revision)) // #nosec G407 -- NewGCMWithRandomNonce generates and prepends a new nonce for each seal.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO smtp_route(id,revision,sealed) VALUES(1,?,?)", req.Revision, sealed); err != nil {
		return "", err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE outbox SET status='cancelled' WHERE status IN ('queued','retry')"); err != nil {
		return "", err
	}
	if err = tx.Commit(); err != nil {
		return "", err
	}
	s.mail.current = next
	s.binding = binding
	return "saved", nil
}

func (s *Store) checkRoute(ctx context.Context, j *Journal, rev string) string {
	if !s.mail.transport.TryLock() {
		return "busy"
	}
	defer s.mail.transport.Unlock()
	current := s.mail.current
	if current.revision != rev || current.route == nil || j.Submit == nil {
		return "stale"
	}
	if time.Since(s.mail.lastCheck) < 10*time.Second {
		return "limited"
	}
	s.mail.lastCheck = time.Now()
	return j.Submit(ctx, relay.Submission{Endpoint: current.route.Endpoint, Credentials: current.credentials})
}

func (s *Store) send(ctx context.Context, j *Journal, now time.Time) error {
	if !s.mail.transport.TryLock() {
		return nil
	}
	defer s.mail.transport.Unlock()
	if s.binding == "" {
		return nil
	}
	current := s.mail.current
	send := j.Relay.Send
	if current.route != nil {
		send = func(ctx context.Context, msg relay.Message) string {
			if j.Submit == nil {
				return relay.Retry
			}
			return j.Submit(ctx, relay.Submission{Endpoint: current.route.Endpoint, Credentials: current.credentials, Message: &msg})
		}
	}
	return s.deliver(ctx, now, send)
}

func (s *Store) selected(ctx context.Context, tx *sql.Tx, event Event) (bool, error) {
	r := s.mail.current.route
	switch event.Kind {
	case RecoveryCancelled, RecoveryRequested:
		if r == nil {
			return false, nil
		}
	}
	// Existing local relays must not start sending new availability mail.
	if r == nil && (event.Kind == DeviceDown || event.Kind == DeviceBack || event.Kind == AllBack || event.Kind == StillDown) {
		return false, nil
	}
	if r == nil || event.Kind == "test" {
		return true, nil
	}
	if !slices.Contains(r.Events, event.Kind) || (event.Device != "" && len(r.Devices) > 0 && !slices.Contains(r.Devices, event.Device)) {
		return false, nil
	}
	// Distinct devices may finish on the same UPS within seconds.
	if event.Kind == RecoveryScheduled || event.Kind == RecoveryFailed || event.Kind == AllBack || event.Kind == StillDown || event.Target != "" || event.Kind == BatteryReview || event.Kind == SelfTest || r.Cooldown == 0 {
		return true, nil
	}
	// Check the last matching pair, including reversals excluded by route filters.
	var repeated bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM outbox o WHERE binding=? AND kind=? AND device=? AND observed_at>? AND observed_at<=?
 AND status NOT IN ('cancelled','failed','expired') AND NOT EXISTS (
 SELECT 1 FROM events e WHERE e.device=o.device AND e.kind=? AND e.observed_at>o.observed_at AND e.observed_at<=?))`,
		s.binding, event.Kind, event.Device, event.At.Add(-time.Duration(r.Cooldown)*time.Second).UnixMilli(), event.At.UnixMilli(), opposite(event.Kind), event.At.UnixMilli()).Scan(&repeated)
	return !repeated, err
}

func opposite(kind string) string {
	switch kind {
	case AllBack:
		return StillDown
	case StillDown:
		return AllBack
	case OnBattery, LowBattery, PowerUnstable:
		return UtilityRestored
	case UtilityRestored:
		return OnBattery
	case CommunicationLost:
		return CommunicationRestored
	case CommunicationRestored:
		return CommunicationLost
	case DeviceRemoved:
		return DeviceAdded
	case DeviceAdded:
		return DeviceRemoved
	}
	for _, c := range conditionEvents {
		if kind == c.raised {
			return c.cleared
		}
		if kind == c.cleared {
			return c.raised
		}
	}
	return ""
}

// RecoveryDelay reads only the saved alert preference, never credentials.
func (j *Journal) RecoveryDelay() time.Duration {
	if r := j.recorder.Load(); r != nil {
		s := r.Store
		s.mail.mu.RLock()
		defer s.mail.mu.RUnlock()
		if route := s.mail.current.route; route != nil && route.RecoveryMinutes > 0 {
			return time.Duration(route.RecoveryMinutes) * time.Minute
		}
	}
	return 5 * time.Minute
}
