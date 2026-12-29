package history

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"
)

const Limit = 512
const retention = 30 * 24 * time.Hour

type Store struct {
	db      *sql.DB
	binding string
	mail    mailControl
}

func Open(ctx context.Context, path string) (*Store, error) {
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "_pragma=busy_timeout(200)"}
	db, err := sql.Open("sqlite3", uri.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.initialize(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) initialize(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	switch version {
	case 0:
		if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS events (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            event_key TEXT NOT NULL UNIQUE,
            observed_at INTEGER NOT NULL,
            device TEXT NOT NULL,
            kind TEXT NOT NULL,
            charge INTEGER,
            runtime INTEGER
        );`); err != nil {
			return err
		}
		fallthrough
	case 1:
		if _, err := tx.ExecContext(ctx, `ALTER TABLE events ADD COLUMN before_gap INTEGER;
            ALTER TABLE events ADD COLUMN outage_id TEXT NOT NULL DEFAULT '';
            ALTER TABLE events ADD COLUMN outage_interrupted INTEGER NOT NULL DEFAULT 0;
            ALTER TABLE events ADD COLUMN outage_min_charge INTEGER;
            ALTER TABLE events ADD COLUMN outage_min_runtime INTEGER;
            PRAGMA user_version = 2;`); err != nil {
			return err
		}
	case 2:
	default:
		return fmt.Errorf("unsupported history schema version %d", version)
	}
	if _, err := tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS smtp_route(id INTEGER PRIMARY KEY CHECK(id=1),revision TEXT NOT NULL,sealed BLOB NOT NULL)"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS shutdown_timing(event_key TEXT PRIMARY KEY, timing BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS event_details(event_key TEXT PRIMARY KEY,target TEXT NOT NULL,command TEXT NOT NULL,detail TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS battery_reviews(device TEXT PRIMARY KEY,review TEXT NOT NULL);`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, sampleSchema); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, mailSchema); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) save(ctx context.Context, events []Event, now time.Time) error {
	return s.saveAt(ctx, events, now, now)
}
func (s *Store) saveAt(ctx context.Context, events []Event, now, cutoff time.Time) error {
	s.mail.mu.RLock()
	defer s.mail.mu.RUnlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = s.appendEvents(ctx, tx, events, now, cutoff); err != nil {
		return err
	}
	return tx.Commit()
}

// appendEvents shares the caller's transaction with any accompanying state changes.
func (s *Store) appendEvents(ctx context.Context, tx *sql.Tx, events []Event, now, cutoff time.Time) error {
	for _, event := range events {
		if event.Kind == SelfTest {
			var last string
			err := tx.QueryRowContext(ctx, `SELECT detail FROM events JOIN event_details USING(event_key) WHERE device=? AND kind=? ORDER BY id DESC LIMIT 1`, event.Device, SelfTest).Scan(&last)
			if err != nil && err != sql.ErrNoRows {
				return err
			}
			if event.Detail == last {
				continue
			}
		}
		var beforeGap *int64
		if !event.BeforeGap.IsZero() {
			millis := event.BeforeGap.UnixMilli()
			beforeGap = &millis
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO events (event_key, observed_at, device, kind, charge, runtime,
            before_gap, outage_id, outage_interrupted, outage_min_charge, outage_min_runtime)
            VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(event_key) DO NOTHING`,
			event.key, event.At.UnixMilli(), event.Device, event.Kind, event.Charge, event.Runtime, beforeGap,
			event.Outage.ID, event.Outage.Interrupted, event.Outage.MinCharge, event.Outage.MinRuntime)
		if err != nil {
			return err
		}
		inserted, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if inserted > 0 {
			if event.Timing != nil {
				raw, err := json.Marshal(event.Timing)
				if err != nil {
					return err
				}
				if _, err = tx.ExecContext(ctx, "INSERT INTO shutdown_timing VALUES(?,?)", event.key, raw); err != nil {
					return err
				}
			}
			if event.Target != "" || event.Detail != "" {
				if _, err := tx.ExecContext(ctx, "INSERT INTO event_details VALUES(?,?,?,?)", event.key, event.Target, event.Command, event.Detail); err != nil {
					return err
				}
			}
			if err = s.enqueue(ctx, tx, event, now); err != nil {
				return err
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM outbox WHERE observed_at<?`, cutoff.Add(-retention).UnixMilli()); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM events WHERE observed_at < ? OR (kind NOT LIKE 'rehearsal_%' AND id <= COALESCE((
            SELECT id FROM events WHERE kind NOT LIKE 'rehearsal_%' ORDER BY id DESC LIMIT 1 OFFSET ?
        ), 0))`, cutoff.Add(-retention).UnixMilli(), Limit); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM shutdown_timing WHERE event_key NOT IN (SELECT event_key FROM events)`); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM event_details WHERE event_key NOT IN (SELECT event_key FROM events UNION SELECT event_key FROM outbox)`)
	return err
}

func (s *Store) Recent(ctx context.Context, now time.Time) ([]Event, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, observed_at, device, kind, charge, runtime,
        before_gap, outage_id, outage_interrupted, outage_min_charge, outage_min_runtime
         ,COALESCE(target,''), COALESCE(command,''), COALESCE(detail,''),timing
        FROM events LEFT JOIN event_details USING(event_key) LEFT JOIN shutdown_timing USING(event_key) WHERE kind NOT LIKE 'rehearsal_%' AND observed_at >= ? ORDER BY id DESC LIMIT ?`, now.Add(-retention).UnixMilli(), Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []Event{}
	for rows.Next() {
		var timing []byte
		var event Event
		var at int64
		var beforeGap *int64
		if err := rows.Scan(&event.ID, &at, &event.Device, &event.Kind, &event.Charge, &event.Runtime,
			&beforeGap, &event.Outage.ID, &event.Outage.Interrupted, &event.Outage.MinCharge, &event.Outage.MinRuntime, &event.Target, &event.Command, &event.Detail, &timing); err != nil {
			return nil, err
		}
		if len(timing) > 0 {
			if err := json.Unmarshal(timing, &event.Timing); err != nil {
				return nil, err
			}
		}
		event.At = time.UnixMilli(at).UTC()
		if beforeGap != nil {
			event.BeforeGap = time.UnixMilli(*beforeGap).UTC()
		}
		events = append(events, event)
	}
	return events, rows.Err()
}
