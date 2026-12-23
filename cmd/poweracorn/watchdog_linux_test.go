package main

import (
	"context"
	"errors"
	"net"
	"os"
	"strconv"
	"testing"
	"time"

	"poweracorn/internal/history"
	"poweracorn/internal/monitor"
)

func TestWatchdogEnvironment(t *testing.T) {
	t.Setenv("NOTIFY_SOCKET", "@poweracorn-test")
	t.Setenv("WATCHDOG_PID", "")
	for _, interval := range []string{"", "-1", "0", "bad"} {
		t.Setenv("WATCHDOG_USEC", interval)
		if watchdogSocket() != "" {
			t.Fatalf("enabled for interval %q", interval)
		}
	}
	t.Setenv("WATCHDOG_USEC", "60000000")
	t.Setenv("WATCHDOG_PID", strconv.Itoa(os.Getpid()+1))
	if watchdogSocket() != "" {
		t.Fatal("accepted another process's watchdog")
	}
	t.Setenv("WATCHDOG_PID", strconv.Itoa(os.Getpid()))
	if watchdogSocket() != "@poweracorn-test" {
		t.Fatal("missing abstract notification socket")
	}
	t.Setenv("NOTIFY_SOCKET", "relative.sock")
	if watchdogSocket() != "" {
		t.Fatal("accepted a relative socket")
	}
}

type stalledReader struct {
	started chan struct{}
	release chan struct{}
}

func (r stalledReader) Read(ctx context.Context) ([]monitor.Device, error) {
	select {
	case r.started <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case <-r.release:
		return nil, errors.New("NUT offline")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestWatchdogWaitsForPollAndAcceptsOffline(t *testing.T) {
	// Linux assigns a unique abstract name independent of TMPDIR length.
	listener, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: "@", Net: "unixgram"})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	t.Setenv("NOTIFY_SOCKET", listener.LocalAddr().String())
	t.Setenv("WATCHDOG_PID", "")
	t.Setenv("WATCHDOG_USEC", "60000000")

	reader := stalledReader{make(chan struct{}), make(chan struct{})}
	m := monitor.New(reader, time.Now)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		poll(ctx, m, automationObserver(ctx, &history.Journal{}))
	}()
	defer func() { cancel(); <-done }()
	select {
	case <-reader.started:
	case <-time.After(2 * time.Second):
		t.Fatal("poll did not start")
	}
	buf := make([]byte, 64)
	if err := listener.SetReadDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if _, err := listener.Read(buf); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("watchdog during blocked poll: %v", err)
	}
	close(reader.release)
	if err := listener.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	n, err := listener.Read(buf)
	if err != nil || string(buf[:n]) != "WATCHDOG=1" || m.Snapshot().Quality != "offline" {
		t.Fatalf("expected heartbeat after offline poll: %q, %v", buf[:n], err)
	}
}
