package ipc

import (
	"context"
	"errors"
	"net"
	"time"
)

// This local channel carries one fixed-size Argon2id verifier from the host
// administrator to the web account. There is no browser or setup-helper route.
const recoverySocket = "/run/poweracorn-web/recovery.sock"
const recoveryHeader = "reset-password.v1 "
const packetSize = len(recoveryHeader) + 16 + 32

type Verifier struct {
	Salt [16]byte
	Hash [32]byte
}

func ServeRecovery(ctx context.Context, apply func(Verifier) error) error {
	listener, err := net.ListenUnix("unixpacket", &net.UnixAddr{Name: recoverySocket, Net: "unixpacket"})
	if err != nil {
		return err
	}
	defer listener.Close()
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
		receiveRecovery(conn, 0, apply)
	}
}

func receiveRecovery(conn *net.UnixConn, rootUID uint32, apply func(Verifier) error) {
	defer conn.Close()
	if !authorized(conn, rootUID) || conn.SetDeadline(time.Now().Add(5*time.Second)) != nil {
		return
	}
	var packet [packetSize + 1]byte
	n, err := conn.Read(packet[:])
	if err != nil || n != packetSize || string(packet[:len(recoveryHeader)]) != recoveryHeader {
		return
	}
	var v Verifier
	copy(v.Salt[:], packet[len(recoveryHeader):])
	copy(v.Hash[:], packet[len(recoveryHeader)+len(v.Salt):])
	if v.Salt == [16]byte{} || v.Hash == [32]byte{} {
		return
	}
	if apply(v) != nil {
		_, _ = conn.Write([]byte("failed"))
		return
	}
	_, _ = conn.Write([]byte("saved"))
}

func ResetPassword(ctx context.Context, webUID uint32, v Verifier) error {
	if webUID == 0 {
		return errors.New("web service must be unprivileged")
	}
	return sendRecovery(ctx, recoverySocket, webUID, v)
}

func sendRecovery(ctx context.Context, path string, webUID uint32, v Verifier) error {
	c, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "unixpacket", path)
	if err != nil {
		return errors.New("cannot connect to the recovery socket. Check that the updated PowerAcorn web service is running")
	}
	defer c.Close()
	if !authorized(c.(*net.UnixConn), webUID) {
		return errors.New("unexpected recovery service account")
	}
	if err = c.SetDeadline(time.Now().Add(6 * time.Second)); err != nil {
		return err
	}
	packet := append([]byte(recoveryHeader), v.Salt[:]...)
	packet = append(packet, v.Hash[:]...)
	if n, err := c.Write(packet); err != nil || n != packetSize {
		return errors.New("could not send the password reset request")
	}
	var reply [8]byte
	n, err := c.Read(reply[:])
	if err == nil {
		switch string(reply[:n]) {
		case "saved":
			return nil
		case "failed":
			return errors.New("could not save the new password. Check disk space and web service permissions")
		}
	}
	return errors.New("could not confirm the reset. Try signing in with the new password before retrying")
}
