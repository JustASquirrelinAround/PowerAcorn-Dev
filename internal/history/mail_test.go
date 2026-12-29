package history

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"poweracorn/internal/relay"
)

func TestDurableMailQueue(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "journal.db")
	var journal Journal
	open := func(binding string) *Store {
		s, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		if err = s.prepareMail(ctx, binding); err != nil {
			t.Fatal(err)
		}
		journal.recorder.Store(&Recorder{Store: s})
		return s
	}
	status := func(test bool) MailStatus {
		result, err := journal.Mail(ctx, MailRequest{Action: map[bool]string{true: "test", false: "status"}[test]})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	s := open("")
	if st := status(true); st.State != "disabled" || len(st.Deliveries) > 0 {
		t.Fatal(st)
	}
	now := time.Now().UTC()
	events := []Event{{At: now, Device: "rack", Kind: OnBattery, key: "one"}}
	if err := s.prepareMail(ctx, "first"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.save(ctx, events, now); err != nil {
			t.Fatal(err)
		}
	}
	if len(status(false).Deliveries) != 1 {
		t.Fatal("duplicate")
	}
	s.Close()
	s = open("first")
	calls := 0
	send := func(ctx context.Context, msg relay.Message) string {
		calls++
		if msg.ID != "one" || msg.Device != "rack" {
			t.Fatal(msg)
		}
		if _, err := s.Recent(ctx, now); err != nil {
			t.Fatal(err)
		}
		return relay.Retry
	}
	for _, delay := range []int{0, 0, 1, 5, 6, 7} {
		if err := s.deliver(ctx, now.Add(time.Duration(delay)*time.Minute), send); err != nil {
			t.Fatal(err)
		}
	}
	if st := status(false).Deliveries[0]; st.Status != "failed" || st.Attempts != 3 || calls != 3 {
		t.Fatal(st, calls)
	}
	if status(true).Test != "queued" || status(true).Test != "limited" {
		t.Fatal("test cooldown")
	}
	s.Close()
	s = open("new")
	if status(false).Deliveries[0].Status != "cancelled" {
		t.Fatal("recipient changed")
	}
	if err := s.save(ctx, []Event{{At: now, Kind: LowBattery, key: "two"}}, now); err != nil {
		t.Fatal(err)
	}
	if err := s.deliver(ctx, now, func(context.Context, relay.Message) string { return relay.Accepted }); err != nil || status(false).Deliveries[0].Status != "accepted" {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE outbox SET status='sending' WHERE event_key='two'"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	open("new")
	if status(false).Deliveries[0].Status != "uncertain" {
		t.Fatal("ambiguous delivery retried")
	}
}

func TestReversalDuringSMTPAttempt(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "journal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.binding = "relay"
	s.mail.current.route = savedRequest().Route
	now := time.Now()
	if err = s.save(ctx, []Event{{At: now, Device: "rack", Kind: OnBattery, key: "start"}}, now); err != nil {
		t.Fatal(err)
	}
	if err = s.deliver(ctx, now, func(context.Context, relay.Message) string {
		at := now.Add(time.Second)
		if e := s.save(ctx, []Event{{At: at, Device: "rack", Kind: UtilityRestored, key: "end"}}, at); e != nil {
			t.Fatal(e)
		}
		return relay.Retry
	}); err != nil {
		t.Fatal(err)
	}
	var status string
	if err = s.db.QueryRowContext(ctx, "SELECT status FROM outbox WHERE event_key='start'").Scan(&status); err != nil || status != "cancelled" {
		t.Fatal(status, err)
	}
}

func TestRecoveryMailAfterRestart(t *testing.T) {
	for _, tc := range []struct {
		name   string
		events []string
		want   int
	}{
		{"selected", []string{OnBattery, LowBattery, UtilityRestored}, 1},
		{"disabled", []string{OnBattery, LowBattery}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), "events.db")
			now := time.Now().UTC().Truncate(time.Millisecond)
			var r *Recorder
			restart := func() {
				if r != nil {
					r.Store.Close()
				}
				s, err := Open(ctx, path)
				if err != nil {
					t.Fatal(err)
				}
				if err = s.prepareMail(ctx, "relay"); err != nil {
					t.Fatal(err)
				}
				s.mail.current.route = savedRequest().Route
				s.mail.current.route.Events = tc.events
				r = &Recorder{Store: s}
			}
			read := func(state, flags string) {
				now = now.Add(2 * time.Second)
				if err := r.Observe(ctx, sample(now, state, flags), now); err != nil {
					t.Fatal(err)
				}
			}
			restart()
			defer func() { r.Store.Close() }()
			read("online", "OL")
			read("on battery", "OB")
			read("on battery", "OB LB")
			restart()
			read("on battery", "OL OB")
			read("online", "OL")
			observed := now
			restart()
			read("online", "OL")
			count := 0
			for range 4 {
				err := r.Store.deliver(ctx, now, func(_ context.Context, msg relay.Message) string {
					count++
					if msg.Kind != UtilityRestored || !msg.At.Equal(observed) || !msg.Interrupted || msg.Detail == "" {
						t.Fatalf("unexpected recovery message: %+v", msg)
					}
					return relay.Accepted
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			if count != tc.want {
				t.Fatalf("got %d messages, want %d", count, tc.want)
			}
		})
	}
}

func TestPowerReturnMail(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = s.prepareMail(ctx, "local"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	save := func(key, kind string) {
		now = now.Add(time.Second)
		if err := s.save(ctx, []Event{{key: key, At: now, Device: "rack", Kind: kind, Detail: "Check the UPS."}}, now); err != nil {
			t.Fatal(err)
		}
	}
	save("1", RecoveryScheduled)
	save("2", RecoveryCancelled)
	save("3", RecoveryScheduled)
	var sent []string
	send := func(_ context.Context, m relay.Message) string {
		sent = append(sent, m.Kind)
		if m.Detail != "Check the UPS." {
			t.Fatal(m.Detail)
		}
		if m.Kind == RecoveryScheduled {
			save("4", RecoveryFailed)
			return relay.Retry
		}
		return relay.Accepted
	}
	for range 3 {
		now = now.Add(2 * time.Minute)
		if err := s.deliver(ctx, now, send); err != nil {
			t.Fatal(err)
		}
	}
	if len(sent) != 2 || sent[0] != RecoveryScheduled || sent[1] != RecoveryFailed {
		t.Fatal(sent)
	}
}
