package ipc

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRecoveryPeerAndPacket(t *testing.T) {
	uid := uint32(os.Getuid())
	path := filepath.Join(shortSocketDir(t), "sock")
	l, err := net.ListenUnix("unixpacket", &net.UnixAddr{Name: path, Net: "unixpacket"})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	v := Verifier{Salt: [16]byte{2}, Hash: [32]byte{3}}
	packet := append([]byte(recoveryHeader), v.Salt[:]...)
	packet = append(packet, v.Hash[:]...)
	for _, tc := range []struct {
		label          string
		client, server uint32
		malformed      []byte
		fail           bool
	}{
		{"success", uid, uid, nil, false},
		{"write failure", uid, uid, nil, true},
		{"wrong caller", uid + 1, uid, nil, false},
		{"wrong service", uid, uid + 1, nil, false},
		{"short", uid, uid, packet[:packetSize-1], false},
		{"trailing", uid, uid, append(packet, 0), false},
		{"missing verifier", uid, uid, append([]byte(recoveryHeader), make([]byte, 48)...), false},
	} {
		t.Run(tc.label, func(t *testing.T) {
			done := make(chan error, 1)
			go func() {
				if tc.malformed == nil {
					done <- sendRecovery(t.Context(), path, tc.server, v)
					return
				}
				c, err := net.Dial("unixpacket", path)
				if err != nil {
					done <- err
					return
				}
				defer c.Close()
				c.SetDeadline(time.Now().Add(time.Second))
				_, _ = c.Write(tc.malformed)
				var buf [10]byte
				_, err = c.Read(buf[:])
				done <- err
			}()
			c, err := l.AcceptUnix()
			if err != nil {
				t.Fatal(err)
			}
			called := false
			receiveRecovery(c, tc.client, func(got Verifier) error {
				called = true
				if got != v {
					t.Fatal("changed verifier")
				}
				if tc.fail {
					return context.Canceled
				}
				return nil
			})
			err = <-done
			if called != (tc.label == "success" || tc.fail) || (err == nil) != (tc.label == "success") {
				t.Fatal(called, err)
			}
		})
	}
}
