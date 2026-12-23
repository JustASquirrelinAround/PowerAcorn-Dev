package ipc

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"poweracorn/internal/setup"
)

func TestSetupSocketOnlyDispatchesReviewedRequestsFromWebPeer(t *testing.T) {
	uid := uint32(os.Getuid())
	for _, tc := range []struct {
		name, packet string
		peer         uint32
		ok           bool
	}{
		{"status", `{"operation":"status"}`, uid, true},
		{"wrong peer", `{"operation":"status"}`, uid + 1, false},
		{"unknown field", `{"operation":"status","extra":true}`, uid, false},
		{"trailing data", `{"operation":"status"} {}`, uid, false},
		{"oversize", `{"operation":"status"}` + strings.Repeat(" ", 384), uid, false},
		{"null", "null", uid, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			address := &net.UnixAddr{Name: filepath.Join(shortSocketDir(t), "s"), Net: "unixpacket"}
			listener, err := net.ListenUnix("unixpacket", address)
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			client, err := net.DialUnix("unixpacket", nil, address)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			if err := client.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
				t.Fatal(err)
			}
			conn, err := listener.AcceptUnix()
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if _, err := client.Write([]byte(tc.packet)); err != nil {
				t.Fatal(err)
			}
			called := false
			parent, stop := context.WithCancel(t.Context())
			defer stop()
			serveSetupRequest(parent, conn, tc.peer, func(ctx context.Context, r setup.Request) setup.Result {
				called = true
				stop()
				if ctx.Err() != nil {
					t.Fatal("accepted operation cancelled on service stop")
				}
				if _, ok := ctx.Deadline(); !ok || r.Operation != setup.SetupStatus {
					t.Fatal("missing deadline or invalid request")
				}
				return setup.Result{Ready: true, Health: &setup.Health{Configuration: "changed", ChangedFiles: []string{"ups.conf"}}}
			})
			if called != tc.ok {
				t.Fatalf("dispatched %t", called)
			}
			var reply setup.Result
			buf := make([]byte, 1024)
			n, err := client.Read(buf)
			if !tc.ok {
				if err == nil || n != 0 {
					t.Fatal("unexpected reply")
				}
				return
			}
			if err != nil || json.Unmarshal(buf[:n], &reply) != nil || !reply.Ready || reply.Health == nil || reply.Health.Configuration != "changed" {
				t.Fatal("missing status", err)
			}
		})
	}
}

func TestSetupUpgradeExclusion(t *testing.T) {
	dir := t.TempDir()
	lock, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	handle := func() setup.Result { return setup.Result{Ready: true} }
	if withSetupLock(dir, handle).Ready {
		t.Fatal("ran during upgrade")
	}
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	if !withSetupLock(dir, handle).Ready {
		t.Fatal("still locked")
	}
}
