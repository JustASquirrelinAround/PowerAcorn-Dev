package ipc

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"time"

	"poweracorn/internal/relay"
)

const smtpSocket = "/run/poweracorn-mail/smtp.sock"
const submitHeader = "smtp-submit.v1 "

// A stateless, unprivileged transport. Only the automation account can
// submit a typed message or check. No service can request a raw connection.
func ServeSMTP(ctx context.Context, automationUID uint32) error {
	return serveSMTP(ctx, smtpSocket, automationUID)
}

func serveSMTP(ctx context.Context, path string, automationUID uint32) error {
	l, err := net.ListenUnix("unixpacket", &net.UnixAddr{Name: path, Net: "unixpacket"})
	if err != nil {
		return err
	}
	defer l.Close()
	if err = os.Chmod(path, 0660); err != nil { // #nosec G302 -- Private transport group and UID check.
		return err
	}
	stop := context.AfterFunc(ctx, func() { _ = l.Close() })
	defer stop()
	for {
		c, err := l.AcceptUnix()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		smtpRequest(ctx, c, automationUID)
	}
}

func smtpRequest(ctx context.Context, c *net.UnixConn, uid uint32) {
	defer c.Close()
	if !authorized(c, uid) || c.SetDeadline(time.Now().Add(8*time.Second)) != nil {
		return
	}
	var data [16385]byte
	n, err := c.Read(data[:])
	var sub relay.Submission
	if err != nil || n == len(data) || n <= len(submitHeader) || string(data[:len(submitHeader)]) != submitHeader ||
		!decodeRequest(string(data[len(submitHeader):n]), &sub) {
		return
	}
	clear(data[:])
	_, _ = c.Write([]byte(sub.Run(ctx)))
}

func SubmitSMTP(ctx context.Context, uid uint32, sub relay.Submission) string {
	return submitSMTP(ctx, smtpSocket, uid, sub)
}

func submitSMTP(ctx context.Context, path string, uid uint32, sub relay.Submission) string {
	raw, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "unixpacket", path)
	if err != nil {
		return relay.Retry
	}
	defer raw.Close()
	if !authorized(raw.(*net.UnixConn), uid) || raw.SetDeadline(time.Now().Add(8*time.Second)) != nil {
		return relay.Failed
	}
	data, err := json.Marshal(sub)
	if err != nil {
		return relay.Failed
	}
	defer clear(data)
	if _, err = raw.Write(append([]byte(submitHeader), data...)); err != nil {
		return relay.Retry
	}
	// A lost reply might follow successful submission. Do not replay it.
	var buf [32]byte
	n, err := raw.Read(buf[:])
	if err == nil {
		switch value := string(buf[:n]); value {
		case relay.Retry, relay.Accepted, relay.Failed, relay.Uncertain, relay.AuthFailure, relay.TLSFailure, relay.Blocked, relay.Connected:
			return value
		}
	}
	return relay.Uncertain
}
