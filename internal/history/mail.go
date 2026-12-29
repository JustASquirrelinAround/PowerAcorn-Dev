package history

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"log"
	"time"

	"poweracorn/internal/relay"
)

type Delivery struct {
	Target   string    `json:"target,omitempty"`
	ID       int64     `json:"id"`
	At       time.Time `json:"at"`
	Device   string    `json:"device,omitempty"`
	Kind     string    `json:"kind"`
	Status   string    `json:"status"`
	Attempts int       `json:"attempts"`
}

type MailStatus struct {
	Route      *Route     `json:"route,omitempty"`
	Revision   string     `json:"revision,omitempty"`
	Result     string     `json:"result,omitempty"`
	State      string     `json:"state"`
	Test       string     `json:"test,omitempty"`
	Deliveries []Delivery `json:"deliveries,omitempty"`
}

const mailSchema = `CREATE TABLE IF NOT EXISTS outbox (
 id INTEGER PRIMARY KEY AUTOINCREMENT, event_key TEXT NOT NULL UNIQUE,
 observed_at INTEGER NOT NULL, device TEXT NOT NULL, kind TEXT NOT NULL,
 binding TEXT NOT NULL, status TEXT NOT NULL, attempts INTEGER NOT NULL, due INTEGER NOT NULL)`

func (s *Store) prepareMail(ctx context.Context, binding string) error {
	s.binding = binding
	// A process exit between SMTP acceptance and recording the reply is ambiguous.
	_, err := s.db.ExecContext(ctx, `UPDATE outbox SET status='uncertain' WHERE status='sending'`)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE outbox SET status='cancelled' WHERE status IN ('queued','retry') AND binding<>?`, binding)
	return err
}

func (s *Store) enqueue(ctx context.Context, tx *sql.Tx, event Event, now time.Time) error {
	if s.binding == "" {
		return nil
	}
	switch event.Kind {
	case RecoveryScheduled, RecoveryFailed, RecoveryRequested, RecoveryCancelled, OnBattery:
		if _, err := tx.ExecContext(ctx, `UPDATE outbox SET status='cancelled' WHERE binding=? AND device=? AND kind=? AND status IN ('retry','queued') AND observed_at<=?`, s.binding, event.Device, RecoveryScheduled, event.At.UnixMilli()); err != nil {
			return err
		}
	}
	if event.Kind == AllBack || event.Kind == OnBattery || event.Kind == StillDown {
		if _, err := tx.ExecContext(ctx, `UPDATE outbox SET status='cancelled' WHERE binding=? AND device=? AND kind IN ('devices_recovered','devices_still_unreachable') AND status IN ('retry','queued') AND observed_at<=?`, s.binding, event.Device, event.At.UnixMilli()); err != nil {
			return err
		}
	}
	// Retire stale outage notices before applying the usual delivery filters
	// to the first verified return after a restart.
	if event.recovered && event.Kind == UtilityRestored {
		if _, err := tx.ExecContext(ctx, `UPDATE outbox SET status='cancelled' WHERE binding=? AND device=?
		 AND kind IN ('on_battery','low_battery','power_unstable') AND status IN ('queued','retry') AND observed_at<=?`, s.binding, event.Device, event.At.UnixMilli()); err != nil {
			return err
		}
	} else if reverse := opposite(event.Kind); reverse != "" {
		// A late retry must not announce a state that has since reversed.
		if event.Kind == UtilityRestored {
			if _, err := tx.ExecContext(ctx, `UPDATE outbox SET status='cancelled' WHERE binding=? AND device=? AND kind IN ('low_battery','power_unstable') AND status='retry' AND observed_at<=?`, s.binding, event.Device, event.At.UnixMilli()); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE outbox SET status='cancelled' WHERE binding=? AND device=? AND kind=? AND status='retry' AND observed_at<=?`, s.binding, event.Device, reverse, event.At.UnixMilli()); err != nil {
			return err
		}
	}
	if ok, err := s.selected(ctx, tx, event); err != nil || !ok {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO outbox(event_key,observed_at,device,kind,binding,status,attempts,due)
 VALUES(?,?,?,?,?,'queued',0,?) ON CONFLICT(event_key) DO NOTHING`, event.key, event.At.UnixMilli(), event.Device, event.Kind, s.binding, now.UnixMilli())
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM outbox WHERE id <= COALESCE((
 SELECT id FROM outbox ORDER BY id DESC LIMIT 1 OFFSET 256),0)`)
	return err
}

func (s *Store) testMail(ctx context.Context, now time.Time) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var recent int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox WHERE kind='test' AND observed_at>?`, now.Add(-time.Minute).UnixMilli()).Scan(&recent); err != nil {
		return "", err
	}
	if recent > 0 {
		return "limited", nil
	}
	if err = s.enqueue(ctx, tx, Event{key: rand.Text(), At: now, Kind: "test"}, now); err != nil {
		return "", err
	}
	return "queued", tx.Commit()
}

func (j *Journal) Mail(ctx context.Context, req MailRequest) (MailStatus, error) {
	status := MailStatus{State: "disabled"}
	r := j.recorder.Load()
	if r == nil {
		return status, errors.New("history store not open")
	}
	s := r.Store
	if !req.Valid() {
		return status, errors.New("invalid mail operation")
	}
	if req.Action == ReviewBatteries {
		return status, s.reviewBatteries(ctx, req.Reviews, time.Now())
	}
	switch req.Action {
	case "save", "disable":
		var err error
		status.Result, err = s.changeRoute(ctx, j, req)
		if err != nil {
			return status, err
		}
	case "check":
		status.Result = s.checkRoute(ctx, j, req.Revision)
	}
	s.mail.mu.RLock()
	defer s.mail.mu.RUnlock()
	if j.Seal != nil && !j.InvalidMail && j.Relay.Binding() == "" && !s.mail.locked {
		status.Revision = s.mail.current.revision
		status.Route = s.mail.current.route
	}
	if j.InvalidMail || s.mail.locked {
		status.State = "invalid"
	}
	if s.binding != "" {
		status.State = "configured"
		if req.Action == "test" {
			var err error
			status.Test, err = s.testMail(ctx, time.Now())
			if err != nil {
				return status, err
			}
		}
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,observed_at,device,kind,status,attempts,COALESCE(target,'') FROM outbox LEFT JOIN event_details USING(event_key) WHERE kind NOT LIKE 'rehearsal_%' ORDER BY id DESC LIMIT 20`)
	if err != nil {
		return status, err
	}
	defer rows.Close()
	for rows.Next() {
		var d Delivery
		var ms int64
		if err = rows.Scan(&d.ID, &ms, &d.Device, &d.Kind, &d.Status, &d.Attempts, &d.Target); err != nil {
			return status, err
		}
		d.At = time.UnixMilli(ms).UTC()
		status.Deliveries = append(status.Deliveries, d)
	}
	return status, rows.Err()
}

func (s *Store) deliver(ctx context.Context, now time.Time, send func(context.Context, relay.Message) string) error {
	var msg relay.Message
	var ms int64
	var attempts int
	err := s.db.QueryRowContext(ctx, `UPDATE outbox SET status='sending',attempts=attempts+1 WHERE id=(
 SELECT id FROM outbox WHERE kind NOT LIKE 'rehearsal_%' AND binding=? AND due<=? AND status IN ('queued','retry') ORDER BY due,id LIMIT 1)
 RETURNING event_key,observed_at,device,kind,attempts`, s.binding, now.UnixMilli()).Scan(&msg.ID, &ms, &msg.Device, &msg.Kind, &attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	msg.At = time.UnixMilli(ms).UTC()
	if msg.Kind != "test" {
		_ = s.db.QueryRowContext(ctx, "SELECT target,detail FROM event_details WHERE event_key=?", msg.ID).Scan(&msg.Target, &msg.Detail)
		// Older queue rows can outlive event retention. The original fixed
		// message is still useful if the optional measurements have expired.
		_ = s.db.QueryRowContext(ctx, `SELECT charge,runtime,outage_min_charge,outage_min_runtime,outage_interrupted FROM events WHERE event_key=?`, msg.ID).Scan(&msg.Charge, &msg.Runtime, &msg.MinCharge, &msg.MinRuntime, &msg.Interrupted)
	}
	// The claim is durable before contacting the relay. Never hold SQLite during network I/O.
	result := "expired"
	due := now
	if now.Sub(msg.At) <= time.Hour {
		result = send(ctx, msg)
		if result == relay.Retry {
			switch attempts {
			case 1:
				due = now.Add(time.Minute)
			case 2:
				due = now.Add(5 * time.Minute)
			default:
				result = relay.Failed
			}
		}
	}
	// A reversal can arrive while the SMTP attempt holds no database lock.
	// Check again atomically with rescheduling, even for a filtered reversal.
	_, err = s.db.ExecContext(ctx, `UPDATE outbox SET status=CASE WHEN ?='retry' AND EXISTS (
 SELECT 1 FROM events WHERE device=? AND (kind=? OR (outbox.kind='recovery_scheduled'
  AND kind IN ('recovery_scheduled','recovery_failed','recovery_requested','recovery_cancelled','on_battery')))
  AND observed_at>?) THEN 'cancelled' ELSE ? END,
 due=? WHERE event_key=? AND status='sending'`, result, msg.Device, opposite(msg.Kind), ms, result, due.UnixMilli(), msg.ID)
	return err
}

func (s *Store) worker(ctx context.Context, j *Journal) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	failed := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			err := s.send(ctx, j, time.Now())
			if err != nil && !failed && ctx.Err() == nil {
				log.Print("could not update the email queue")
			}
			failed = err != nil
		}
	}
}
