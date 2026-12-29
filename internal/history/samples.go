package history

import (
	"context"
	"errors"
	"time"

	"poweracorn/internal/monitor"
)

const samplePeriod = 5 * time.Minute
const sampleWindow = 24 * time.Hour
const sampleSchema = `CREATE TABLE IF NOT EXISTS telemetry_rapid (
 device TEXT NOT NULL, bucket INTEGER NOT NULL, at INTEGER NOT NULL, period INTEGER NOT NULL,
 charge INTEGER,runtime INTEGER,load REAL,voltage REAL,PRIMARY KEY(device,bucket,period));
 CREATE INDEX IF NOT EXISTS rapid_expiry ON telemetry_rapid(bucket);
 CREATE TABLE IF NOT EXISTS telemetry (
 bucket INTEGER NOT NULL, device TEXT NOT NULL, at INTEGER NOT NULL,
 charge INTEGER, runtime INTEGER, load REAL, voltage REAL, PRIMARY KEY(bucket,device));
CREATE TABLE IF NOT EXISTS telemetry_hourly (
 bucket INTEGER NOT NULL, device TEXT NOT NULL, at INTEGER NOT NULL,
 charge INTEGER, runtime INTEGER, load REAL, voltage REAL, PRIMARY KEY(bucket,device));
CREATE TABLE IF NOT EXISTS telemetry_settings (
 id INTEGER PRIMARY KEY CHECK(id=1), days INTEGER NOT NULL CHECK(days IN (1,7,30)),
 prune INTEGER NOT NULL CHECK(prune IN (1,7,30)));
INSERT OR IGNORE INTO telemetry_settings VALUES (1,1,30)`

type Reading struct {
	Period  int       `json:"periodSeconds,omitempty"`
	At      time.Time `json:"at"`
	Charge  *int      `json:"charge,omitempty"`
	Runtime *int      `json:"runtimeSeconds,omitempty"`
	Load    *float64  `json:"loadPercent,omitempty"`
	Voltage *float64  `json:"inputVolts,omitempty"`
}
type Samples struct {
	Retention int       `json:"retentionDays"`
	Days      int       `json:"days"`
	Conflict  bool      `json:"conflict,omitempty"`
	Devices   []string  `json:"devices"`
	Device    string    `json:"device"`
	Readings  []Reading `json:"readings"`
}

type SampleQuery struct {
	Device   string `json:"device,omitempty"`
	Days     int    `json:"days,omitempty"`
	Retain   int    `json:"retain,omitempty"`
	Previous int    `json:"previous,omitempty"`
}

func validDays(n int) bool { return n == 1 || n == 7 || n == 30 }
func (q SampleQuery) Valid() bool {
	if q.Retain != 0 || q.Previous != 0 {
		return validDays(q.Retain) && validDays(q.Previous) && q.Device == "" && q.Days == 0
	}
	return len(q.Device) <= 128 && validDays(q.Days)
}

type SampleReader func(context.Context, SampleQuery) (Samples, error)

// Extra observations never evict the five-minute or hourly baseline. Keep
// at most 720 high-resolution samples per UPS in the last 24 hours.
type cadence struct {
	until, bucket time.Time
	period        int
}

func (r *Recorder) afterReturn(id string, at time.Time) {
	if r.rapid == nil {
		r.rapid = map[string]cadence{}
	}
	r.rapid[id] = cadence{until: at.Add(5 * time.Minute)}
}

// One actual observation per sampling interval. Never manufacture values
// for missing variables, stale devices or time between observations.
func (r *Recorder) recordSamples(ctx context.Context, snap monitor.Snapshot, now, cutoff time.Time) error {
	bucket := now.Truncate(samplePeriod)
	if snap.Quality != "fresh" || snap.Sampled.After(now) || now.Sub(snap.Sampled) > 10*time.Second || !snap.Sampled.Truncate(samplePeriod).Equal(bucket) {
		return nil
	}
	if !r.sampled.Equal(bucket) {
		r.sampled = bucket
		r.sampledIDs = make(map[string]bool)
	}
	if r.rapid == nil {
		r.rapid = map[string]cadence{}
	}
	for id, c := range r.rapid {
		if !c.until.After(now) && c.bucket.Before(now.Add(-samplePeriod)) {
			delete(r.rapid, id)
		}
	}
	var fresh []monitor.Device
	extra := map[string]cadence{}
	for _, d := range snap.Devices {
		if !d.HasReadings() || (d.Charge == nil && d.Runtime == nil && d.Load == nil && d.Voltage == nil) {
			continue
		}
		c := r.rapid[d.ID]
		period := 0
		switch d.ObservationPower() {
		case "on battery":
			period = 5
			c.until = time.Time{}
		case "online":
			if snap.Sampled.Before(c.until) {
				period = 15
			}
		}
		if period != 0 {
			tick := snap.Sampled.Truncate(time.Duration(period) * time.Second)
			if c.period != period || !tick.Equal(c.bucket) {
				c.bucket, c.period = tick, period
				extra[d.ID] = c
			}
		}
		if !r.sampledIDs[d.ID] || extra[d.ID].period != 0 {
			fresh = append(fresh, d)
		}
	}
	if len(fresh) == 0 {
		return nil
	}
	tx, err := r.Store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// A rapid shorten-then-extend cannot resurrect expired history. Only
	// the recorder has the monotonic cutoff needed to apply the pending trim.
	var days, prune int
	if err = tx.QueryRowContext(ctx, "SELECT days, min(days,prune) FROM telemetry_settings WHERE id=1").Scan(&days, &prune); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM telemetry_hourly WHERE ?=1 OR bucket <= ?", prune, cutoff.Truncate(time.Hour).Add(-time.Duration(prune)*sampleWindow).UnixMilli()); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE telemetry_settings SET prune=30 WHERE id=1 AND prune<>30"); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM telemetry WHERE bucket <= ?", cutoff.Truncate(samplePeriod).Add(-sampleWindow).UnixMilli()); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM telemetry_rapid WHERE bucket<=?", cutoff.Add(-sampleWindow).UnixMilli()); err != nil {
		return err
	}
	baseline := false
	for _, d := range fresh {
		if c, ok := extra[d.ID]; ok {
			if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO telemetry_rapid(device,bucket,at,period,charge,runtime,load,voltage) VALUES(?,?,?,?,?,?,?,?)`, d.ID, c.bucket.UnixMilli(), snap.Sampled.UnixMilli(), c.period, d.Charge, d.Runtime, d.Load, d.Voltage); err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, `DELETE FROM telemetry_rapid WHERE device=? AND bucket<=(SELECT bucket FROM telemetry_rapid WHERE device=? ORDER BY bucket DESC LIMIT 1 OFFSET 720)`, d.ID, d.ID); err != nil {
				return err
			}
		}
		if r.sampledIDs[d.ID] {
			continue
		}
		baseline = true
		if days > 1 {
			if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO telemetry_hourly(bucket,device,at,charge,runtime,load,voltage) VALUES (?,?,?,?,?,?,?)`, bucket.Truncate(time.Hour).UnixMilli(), d.ID, snap.Sampled.UnixMilli(), d.Charge, d.Runtime, d.Load, d.Voltage); err != nil {
				return err
			}
		}
		if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO telemetry(bucket,device,at,charge,runtime,load,voltage) VALUES (?,?,?,?,?,?,?)`, bucket.UnixMilli(), d.ID, snap.Sampled.UnixMilli(), d.Charge, d.Runtime, d.Load, d.Voltage); err != nil {
			return err
		}
	}
	if len(extra) > 0 {
		if _, err = tx.ExecContext(ctx, `DELETE FROM telemetry_rapid WHERE rowid IN (SELECT rowid FROM telemetry_rapid ORDER BY bucket DESC LIMIT -1 OFFSET 46800)`); err != nil {
			return err
		}
	}
	if baseline {
		if _, err = tx.ExecContext(ctx, `DELETE FROM telemetry WHERE rowid IN (SELECT rowid FROM telemetry ORDER BY bucket DESC LIMIT -1 OFFSET 18720)`); err != nil {
			return err
		}
		if days > 1 {
			if _, err = tx.ExecContext(ctx, `DELETE FROM telemetry_hourly WHERE rowid IN (SELECT rowid FROM telemetry_hourly ORDER BY bucket DESC LIMIT -1 OFFSET 46800)`); err != nil {
				return err
			}
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	for _, d := range fresh {
		r.sampledIDs[d.ID] = true
		if c, ok := extra[d.ID]; ok {
			r.rapid[d.ID] = c
		}
	}
	return nil
}

func (j *Journal) Samples(ctx context.Context, q SampleQuery) (Samples, error) {
	device := q.Device
	result := Samples{Devices: []string{}, Device: device, Readings: []Reading{}}
	r := j.recorder.Load()
	if r == nil || !q.Valid() {
		return result, errors.New("samples unavailable")
	}
	db := r.Store.db
	if q.Retain != 0 {
		change, err := db.ExecContext(ctx, "UPDATE telemetry_settings SET days=?, prune=min(prune,?) WHERE id=1 AND days=?", q.Retain, q.Retain, q.Previous)
		if err != nil {
			return result, err
		}
		n, err := change.RowsAffected()
		if err != nil {
			return result, err
		}
		result.Conflict = n != 1
		if !result.Conflict {
			result.Retention = q.Retain
		}
		return result, nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	var prune int
	if err = tx.QueryRowContext(ctx, "SELECT days,prune FROM telemetry_settings WHERE id=1").Scan(&result.Retention, &prune); err != nil {
		return result, err
	}
	result.Days = min(q.Days, result.Retention)
	now := time.Now()
	period := samplePeriod
	devicesSQL := "SELECT DISTINCT device FROM telemetry WHERE bucket > ? AND at <= ? ORDER BY device LIMIT 65"
	samplesSQL := `SELECT at,charge,runtime,load,voltage,max(period) FROM (
 SELECT at,charge,runtime,load,voltage,0 AS period FROM telemetry WHERE device=?1 AND bucket > ?2 AND at <= ?3
 UNION ALL SELECT at,charge,runtime,load,voltage,period FROM telemetry_rapid WHERE device=?1 AND bucket > ?2 AND at <= ?3
 ) GROUP BY at ORDER BY at LIMIT 1008`
	if result.Days > 1 {
		period = time.Hour
		devicesSQL = "SELECT DISTINCT device FROM telemetry_hourly WHERE bucket > ? AND at <= ? ORDER BY device LIMIT 65"
		samplesSQL = `SELECT at,charge,runtime,load,voltage,0 FROM telemetry_hourly WHERE device=? AND bucket > ? AND at <= ? ORDER BY bucket LIMIT 720`
	}
	if period == time.Hour && prune == 1 {
		return result, nil
	}
	start, end := now.Truncate(period).Add(-time.Duration(min(result.Days, prune))*sampleWindow).UnixMilli(), now.UnixMilli()
	rows, err := tx.QueryContext(ctx, devicesSQL, start, end)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return result, err
		}
		result.Devices = append(result.Devices, id)
	}
	if err = rows.Err(); err != nil || len(result.Devices) == 0 {
		return result, err
	}
	if result.Device == "" {
		result.Device = result.Devices[0]
	}
	rows, err = tx.QueryContext(ctx, samplesSQL, result.Device, start, end)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var reading Reading
		var at int64
		if err = rows.Scan(&at, &reading.Charge, &reading.Runtime, &reading.Load, &reading.Voltage, &reading.Period); err != nil {
			return result, err
		}
		reading.At = time.UnixMilli(at).UTC()
		result.Readings = append(result.Readings, reading)
	}
	return result, rows.Err()
}
