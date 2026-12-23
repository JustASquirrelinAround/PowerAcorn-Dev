package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"syscall"
	"time"

	"poweracorn/internal/setup"
)

const SetupSocket = "/run/poweracorn-setup/setup.sock"

func ServeSetup(ctx context.Context, webUID uint32, handle func(context.Context, setup.Request) setup.Result) error {
	listener, err := net.ListenUnix("unixpacket", &net.UnixAddr{Name: SetupSocket, Net: "unixpacket"})
	if err != nil {
		return err
	}
	defer listener.Close()
	if err := os.Chown(SetupSocket, int(webUID), -1); err != nil {
		return err
	}
	if err := os.Chmod(SetupSocket, 0600); err != nil {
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
		// Serialize setup so two browser sessions cannot start conflicting transactions.
		serveSetupRequest(ctx, conn, webUID, func(operation context.Context, request setup.Request) setup.Result {
			return withSetupLock("/var/lib/poweracorn-setup", func() setup.Result { return handle(operation, request) })
		})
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
