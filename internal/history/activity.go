package history

import (
	"context"
	"crypto/rand"
	"log"
	"time"
)

// ShutdownTiming records observations, never a claim that equipment powered off.
// Dispatch is the final pre-submit instant, absent for a failed login.
type ShutdownTiming struct {
	Observed time.Time `json:"observed"`
	Dispatch time.Time `json:"dispatch,omitzero"`
	Trigger  string    `json:"trigger"`
	Limit    int       `json:"limit"`
	Charge   *int      `json:"charge,omitempty"`
	Runtime  *int      `json:"runtimeSeconds,omitempty"`
}

// Shutdown records the fixed transport outcome after the live manager has
// released its lock. History and SMTP cannot authorize or retry an SSH action.
func (j *Journal) Shutdown(ctx context.Context, ups, target, command, kind, result string) {
	j.TimedShutdown(ctx, ups, target, command, kind, result, ShutdownTiming{})
}

func (j *Journal) TimedShutdown(ctx context.Context, ups, target, command, kind, result string, timing ShutdownTiming) {
	r := j.recorder.Load()
	now := time.Now().UTC()
	event := Event{key: rand.Text(), At: now, Device: ups, Kind: kind, Target: target, Command: command, Detail: result}
	if !timing.Observed.IsZero() {
		event.Timing = &timing
	}
	write, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	if r == nil || r.Store.save(write, []Event{event}, now) != nil {
		log.Print("Could not save shutdown history")
		j.writeFailed.Store(true)
	}
}

// The web service owns the dates. Keep one marker per current UPS even after
// history expires, so a long-overdue review is not announced every month.
func (s *Store) reviewBatteries(ctx context.Context, dates map[string]string, now time.Time) error {
	s.mail.mu.RLock()
	defer s.mail.mu.RUnlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, "SELECT device,review FROM battery_reviews")
	if err != nil {
		return err
	}
	prior := map[string]string{}
	for rows.Next() {
		var id, date string
		if err := rows.Scan(&id, &date); err != nil {
			_ = rows.Close()
			return err
		}
		prior[id] = date
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for id, date := range prior {
		if dates[id] != date {
			if _, err = tx.ExecContext(ctx, "DELETE FROM battery_reviews WHERE device=?", id); err != nil {
				return err
			}
		}
	}
	var due []Event
	for id, date := range dates {
		if date > now.UTC().Format(time.DateOnly) || prior[id] == date {
			continue
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO battery_reviews VALUES(?,?)", id, date); err != nil {
			return err
		}
		due = append(due, Event{key: rand.Text(), At: now.UTC(), Device: id, Kind: BatteryReview, Detail: date})
	}
	if len(due) > 0 {
		if err = s.appendEvents(ctx, tx, due, now, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}
