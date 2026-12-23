package main

import (
	"context"
	"log"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"poweracorn/internal/history"
	"poweracorn/internal/monitor"
)

func watchdogSocket() string {
	usec, err := strconv.ParseUint(os.Getenv("WATCHDOG_USEC"), 10, 64)
	if err != nil || usec == 0 {
		return ""
	}
	if pid := os.Getenv("WATCHDOG_PID"); pid != "" && pid != strconv.Itoa(os.Getpid()) {
		return ""
	}
	name := os.Getenv("NOTIFY_SOCKET")
	if !strings.HasPrefix(name, "/") && !strings.HasPrefix(name, "@") {
		return ""
	}
	return name
}

func sendHeartbeat(socket string) error {
	// Never let a full notification queue block the next reading.
	fd, err := unix.Socket(unix.AF_UNIX, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	return unix.Sendto(fd, []byte("WATCHDOG=1"), 0, &unix.SockaddrUnix{Name: socket})
}

func automationObserver(ctx context.Context, journal *history.Journal) func(monitor.Snapshot) {
	socket := watchdogSocket()
	failed := false
	return func(s monitor.Snapshot) {
		journal.Observe(ctx, s)
		// A completed offline poll is progress. Never ping from a separate
		// timer, which would keep a stalled poller alive indefinitely.
		if socket == "" || ctx.Err() != nil {
			return
		}
		err := sendHeartbeat(socket)
		if err != nil && !failed {
			log.Print("Could not notify the systemd watchdog")
		}
		failed = err != nil
	}
}
