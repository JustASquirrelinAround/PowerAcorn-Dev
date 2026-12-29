package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"sync"
	"syscall"
	"time"

	"poweracorn/internal/setup"
)

const SetupSocket = "/run/poweracorn-setup/setup.sock"

const returnSocket = "/run/poweracorn-setup/return.sock"

func ServeSetup(parent context.Context, webUID, automationUID uint32, svc setup.Service) error {
	if automationUID == 0 || automationUID == webUID || webUID == 0 {
		return errors.New("separate service accounts required")
	}
	ctx, stop := context.WithCancel(parent)
	defer stop()
	var lock sync.RWMutex
	done := make(chan error, 1)
	go func() {
		done <- serveLocal(ctx, returnSocket, automationUID, func(conn *net.UnixConn) {
			serveReturnRequest(ctx, conn, automationUID, func(op context.Context, id string) bool {
				// Read-only dashboard polls can overlap this check. Never
				// queue a shutdown behind a setup or configuration change.
				if !lock.TryRLock() {
					return false
				}
				defer lock.RUnlock()
				result := withSetupLock(svc.Backups, func() setup.Result {
					return setup.Result{Ready: svc.RequestReturn(op, id)}
				})
				return result.Ready
			})
		})
		stop()
	}()
	err := serveLocal(ctx, SetupSocket, webUID, func(conn *net.UnixConn) {
		serveSetupRequest(ctx, conn, webUID, func(operation context.Context, request setup.Request) setup.Result {
			if request.Operation == setup.SetupStatus {
				lock.RLock()
				defer lock.RUnlock()
			} else {
				lock.Lock()
				defer lock.Unlock()
			}
			return withSetupLock(svc.Backups, func() setup.Result { return svc.Handle(operation, request) })
		})
	})
	stop()
	return errors.Join(err, <-done)
}

func serveReturnRequest(ctx context.Context, conn *net.UnixConn, automationUID uint32, request func(context.Context, string) bool) {
	defer conn.Close()
	if !authorized(conn, automationUID) || conn.SetDeadline(time.Now().Add(6*time.Second)) != nil {
		return
	}
	var buf [192]byte
	var req returnRequest
	n, err := conn.Read(buf[:])
	if err != nil || n == len(buf) || !decodeRequest(string(buf[:n]), &req) || !setup.IsIdentifier(req.UPS) {
		return
	}

	if left := time.Until(req.Expires); left <= 0 || left > 5*time.Second {
		return
	}
	op, cancel := context.WithDeadline(ctx, req.Expires)
	defer cancel()
	if request(op, req.UPS) {
		_, _ = conn.Write([]byte("accepted"))
	}
}

type returnRequest struct {
	UPS     string
	Expires time.Time
}

// RequestReturn is not a web operation. The setup helper accepts only the
// automation service's UID, with a short deadline and no queued retries.
func RequestReturn(ctx context.Context, id string) bool {
	c, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "unixpacket", returnSocket)
	if err != nil {
		return false
	}
	defer c.Close()
	if !authorized(c.(*net.UnixConn), 0) || c.SetDeadline(time.Now().Add(6*time.Second)) != nil {
		return false
	}
	raw, err := json.Marshal(returnRequest{id, time.Now().Add(5 * time.Second)})
	if err != nil || ctx.Err() != nil {
		return false
	}
	if _, err = c.Write(raw); err != nil {
		return false
	}
	var reply [32]byte
	n, err := c.Read(reply[:])
	return err == nil && string(reply[:n]) == "accepted"
}

func serveLocal(ctx context.Context, path string, uid uint32, handle func(*net.UnixConn)) error {
	listener, err := net.ListenUnix("unixpacket", &net.UnixAddr{Name: path, Net: "unixpacket"})
	if err != nil {
		return err
	}
	defer listener.Close()
	if err := os.Chown(path, int(uid), -1); err != nil {
		return err
	}
	if err := os.Chmod(path, 0600); err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { _ = listener.Close() })
	defer stop()
	for {
		conn, err := listener.AcceptUnix()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		handle(conn)
	}
}

func serveSetupRequest(ctx context.Context, conn *net.UnixConn, webUID uint32, handle func(context.Context, setup.Request) setup.Result) {
	defer conn.Close()
	if !authorized(conn, webUID) || conn.SetReadDeadline(time.Now().Add(time.Second)) != nil {
		return
	}
	var buf [384]byte
	n, err := conn.Read(buf[:])
	var request setup.Request
	if err != nil || n == len(buf) || !decodeRequest(string(buf[:n]), &request) {
		return
	}
	if conn.SetWriteDeadline(time.Now().Add(66*time.Second)) != nil {
		return
	}
	// Closing the listener stops new requests. Let an accepted filesystem
	// transaction finish within its own deadline, even during an upgrade.
	if ctx.Err() != nil {
		return
	}
	operation, cancel := context.WithTimeout(context.WithoutCancel(ctx), 48*time.Second)
	defer cancel()
	data, err := json.Marshal(handle(operation, request))
	if err == nil && len(data) <= maxReply {
		_, _ = conn.Write(data)
	}
}

func Setup(ctx context.Context, request setup.Request) (setup.Result, error) {
	var result setup.Result
	c, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "unixpacket", SetupSocket)
	if err != nil {
		return result, err
	}
	defer c.Close()
	if !authorized(c.(*net.UnixConn), 0) {
		return result, errors.New("unexpected setup peer")
	}
	if err := c.SetDeadline(time.Now().Add(70 * time.Second)); err != nil {
		return result, err
	}
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	data, err := json.Marshal(request)
	if err != nil {
		return result, err
	}
	if _, err = c.Write(data); err != nil {
		return result, err
	}
	buf := make([]byte, maxReply+1)
	n, err := c.Read(buf)
	if err != nil {
		return result, err
	}
	if n > maxReply {
		return result, errors.New("oversized setup reply")
	}
	err = json.Unmarshal(buf[:n], &result)
	return result, err
}

func withSetupLock(dir string, handle func() setup.Result) setup.Result {
	lock, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0) // #nosec G304 -- fixed root-owned setup directory
	if err == nil {
		defer lock.Close()
		err = syscall.Flock(int(lock.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
	}
	if err != nil {
		return setup.Result{Message: "Cannot lock UPS setup. Wait for installation to finish and retry."}
	}
	return handle()
}
