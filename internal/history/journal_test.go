package history

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestJournalRetriesOpeningWithoutBlockingHealth(t *testing.T) {
	var journal Journal
	path := filepath.Join(t.TempDir(), "history.db")
	if journal.Status() != Opening {
		t.Fatal(journal.Status())
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	openRetry := make(chan struct{})
	openingSecond := make(chan struct{})
	attempt := 0
	go func() {
		defer close(done)
		journal.run(ctx, time.Millisecond, func(ctx context.Context) (*Store, error) {
			attempt++
			if attempt == 1 {
				return nil, errors.New("fixture unavailable")
			}
			close(openingSecond)
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-openRetry:
				return Open(ctx, path)
			}
		})
	}()
	defer func() { cancel(); <-done }()
	select {
	case <-openingSecond:
	case <-time.After(time.Second):
		t.Fatal("did not retry")
	}
	if journal.Status() != Unavailable {
		t.Fatal(journal.Status())
	}
	if _, err := journal.Recent(t.Context()); err == nil {
		t.Fatal("missing database returned successful history")
	}
	close(openRetry)
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if journal.Status() == Recording {
			if _, err := journal.Recent(t.Context()); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatal(journal.Status())
}
