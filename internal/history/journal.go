package history

import (
	"context"
	"crypto/cipher"
	"errors"
	"log"
	"sync/atomic"
	"time"

	"poweracorn/internal/monitor"
	"poweracorn/internal/relay"
)

const (
	Opening     = "opening"
	Unavailable = "unavailable"
	Recording   = "recording"
	WriteFailed = "write-failed"
)

// Journal opens SQLite outside the polling loop. Polling is the only caller of Observe.
type Journal struct {
	Relay       relay.Config
	Seal        cipher.AEAD
	Submit      func(context.Context, relay.Submission) string
	InvalidMail bool
	recorder    atomic.Pointer[Recorder]
	openFailed  atomic.Bool
	writeFailed atomic.Bool
}

func (j *Journal) Run(ctx context.Context, path string) {
	j.run(ctx, 30*time.Second, func(ctx context.Context) (*Store, error) { return Open(ctx, path) })
}

func (j *Journal) run(ctx context.Context, retry time.Duration, open func(context.Context) (*Store, error)) {
	for ctx.Err() == nil {
		attempt, cancel := context.WithTimeout(ctx, 8*time.Second)
		store, err := open(attempt)
		if err == nil {
			binding := j.Relay.Binding()
			var remote string
			remote, err = store.loadRoute(attempt, j.Seal, binding != "" || j.InvalidMail)
			if remote != "" {
				binding = remote
			}
			// An unavailable master key cannot prove that the operator
			// disabled or replaced the route. Preserve its queued deliveries.
			if err == nil && !j.InvalidMail && !store.mail.locked {
				err = store.prepareMail(attempt, binding)
			}
			if err != nil {
				_ = store.Close()
			}
		}
		cancel()
		if err == nil {
			j.recorder.Store(&Recorder{Store: store})
			store.worker(ctx, j)
			j.recorder.Store(nil)
			_ = store.Close()
			return
		}
		if ctx.Err() == nil && !j.openFailed.Swap(true) {
			log.Printf("open power-event history: %v", err)
		}
		timer := time.NewTimer(retry)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (j *Journal) Status() string {
	if j.recorder.Load() == nil {
		if j.openFailed.Load() {
			return Unavailable
		}
		return Opening
	}
	if j.writeFailed.Load() {
		return WriteFailed
	}
	return Recording
}

func (j *Journal) Observe(ctx context.Context, snapshot monitor.Snapshot) {
	recorder := j.recorder.Load()
	if recorder == nil {
		return
	}
	started := time.Now()
	write, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	err := recorder.Observe(write, snapshot, time.Now())
	if old := j.writeFailed.Swap(err != nil); err != nil && !old && ctx.Err() == nil {
		log.Printf("write power-event history after %s: %v", time.Since(started).Round(time.Millisecond), err)
	}
}

func (j *Journal) Recent(ctx context.Context) ([]Event, error) {
	recorder := j.recorder.Load()
	if recorder == nil {
		return nil, errors.New("history store not open")
	}
	return recorder.Store.Recent(ctx, time.Now())
}
