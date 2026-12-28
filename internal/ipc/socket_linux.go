// Package ipc exposes versioned, peer-checked automation operations on a Linux Unix-domain socket.
package ipc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"syscall"
	"time"

	"poweracorn/internal/history"
	"poweracorn/internal/monitor"
	"poweracorn/internal/protection"
	"poweracorn/internal/sshcheck"
)

const query = "snapshot.v1"
const updateQuery = "update-power.v1"
const sampleQuery = "samples.v2 "
const historyQuery = "history.v1"
const mailQuery = "mail-status.v1"
const mailTest = "mail-test.v1"
const healthQuery = "health.v1"
const sshQuery = "ssh-check.v1 "
const sshKeyQuery = "ssh-key.v1 "
const maxQuery = 640
const maxSSHKeyQuery = 1024 // Full IPv6 endpoint, base64-encoded 256-byte password and 256-byte draft.
const protectionQuery = "device-shutdown.v1 "

// Allow the full 12-second SSH attempt and a bounded journal write.
const shutdownTestTimeout = 14 * time.Second
const mailAction = "mail-route.v1 "
const maxMailQuery = 16 << 10
const maxDeviceQuery = 32 << 10
const Socket = "/run/poweracorn-automation/monitor.sock"
const maxReply = 32 << 10
const maxSnapshotReply = 192 << 10

// Only this local request on the peer-checked socket carries a device password.
// A normal KeyRequest or reply never serializes the credential.
type sshPacket struct {
	sshcheck.KeyRequest
	Secret []byte `json:"secret,omitempty"`
}

func authorized(conn *net.UnixConn, uid uint32) bool {
	raw, err := conn.SyscallConn()
	if err != nil {
		return false
	}
	var cred *syscall.Ucred
	err = raw.Control(func(fd uintptr) { cred, _ = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED) })
	return err == nil && cred != nil && cred.Uid == uid
}

func Serve(ctx context.Context, path string, webUID uint32, current func() monitor.Snapshot, recent func(context.Context) ([]history.Event, error), samples history.SampleReader, health func() string, mail func(context.Context, history.MailRequest) (history.MailStatus, error), probe func(context.Context, sshcheck.Target) sshcheck.Result, keys func(context.Context, sshcheck.KeyRequest) sshcheck.KeyReply, control protection.Service) error {
	listener, err := net.ListenUnix("unixpacket", &net.UnixAddr{Name: path, Net: "unixpacket"})
	if err != nil {
		return err
	}
	defer listener.Close()
	if err = os.Chmod(path, 0660); err != nil { // #nosec G302 -- The web service group needs socket write access. SO_PEERCRED restricts the peer UID.
		return err
	}
	stop := context.AfterFunc(ctx, func() { _ = listener.Close() })
	defer stop()
	slots := make(chan struct{}, 8)
	connectionCheck := make(chan struct{}, 1)
	keyStatus := make(chan struct{}, 1)
	var lastCheck, lastLogin, lastPermission time.Time
	for {
		c, err := listener.AcceptUnix()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case slots <- struct{}{}:
			go func() {
				defer func() { <-slots }()
				defer c.Close()
				web := authorized(c, webUID)
				if c.SetDeadline(time.Now().Add(time.Second)) != nil || (!web && !authorized(c, 0)) {
					return
				}
				var buf [maxDeviceQuery + 1]byte
				n, err := c.Read(buf[:])
				// The root updater may only read power for its preflight.
				if err != nil || (!web && string(buf[:n]) != updateQuery) {
					return
				}
				limit := maxQuery
				switch {
				case bytes.HasPrefix(buf[:n], []byte(sshKeyQuery)):
					limit = maxSSHKeyQuery
				case bytes.HasPrefix(buf[:n], []byte(mailAction)):
					limit = maxMailQuery
				case bytes.HasPrefix(buf[:n], []byte(protectionQuery)):
					limit = maxDeviceQuery
				}
				if n > limit {
					return
				}
				var reply any
				var sshOperation func(context.Context) any
				networkCheck := false
				previous := &lastCheck
				slot := connectionCheck
				var operation string
				if bytes.HasPrefix(buf[:n], []byte(sshKeyQuery)) {
					operation = sshKeyQuery
					defer clear(buf[:n])
				} else {
					operation = string(buf[:n])
				}
				switch {
				case control != nil && strings.HasPrefix(operation, protectionQuery):
					var q protection.Request
					if !decodeRequest(operation[len(protectionQuery):], &q) || !q.Valid() {
						return
					}
					limit := 750 * time.Millisecond
					if q.Action == protection.TestShutdown {
						limit = shutdownTestTimeout
						if c.SetWriteDeadline(time.Now().Add(limit+time.Second)) != nil {
							return
						}
					}
					request, cancel := context.WithTimeout(ctx, limit)
					defer cancel()
					reply, err = control(request, q)
					if err != nil {
						return
					}
				case operation == query || operation == updateQuery:
					reply = current()
				case operation == healthQuery && health != nil:
					reply = health()
				case mail != nil && (operation == mailQuery || operation == mailTest || strings.HasPrefix(operation, mailAction)):
					mailReq := history.MailRequest{Action: "status"}
					limit := 750 * time.Millisecond
					if operation == mailTest {
						mailReq.Action = "test"
					}
					if strings.HasPrefix(operation, mailAction) {
						mailReq = history.MailRequest{}
						if !decodeRequest(operation[len(mailAction):], &mailReq) || !mailReq.Valid() || mailReq.Action == "status" || mailReq.Action == "test" {
							return
						}
						if mailReq.Action == "check" {
							limit = 8 * time.Second
							if c.SetWriteDeadline(time.Now().Add(9*time.Second)) != nil {
								return
							}
						}
					}
					request, cancel := context.WithTimeout(ctx, limit)
					defer cancel()
					reply, err = mail(request, mailReq)
					if err != nil {
						return
					}
				case samples != nil && strings.HasPrefix(operation, sampleQuery):
					var q history.SampleQuery
					if !decodeRequest(operation[len(sampleQuery):], &q) || !q.Valid() {
						return
					}
					request, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
					defer cancel()
					reply, err = samples(request, q)
					if err != nil {
						return
					}
				case operation == historyQuery:
					if recent == nil {
						return
					}
					request, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
					defer cancel()
					reply, err = recent(request)
					if err != nil {
						return
					}
				case probe != nil && strings.HasPrefix(operation, sshQuery):
					var target sshcheck.Target
					if !decodeRequest(operation[len(sshQuery):], &target) || !target.Valid() {
						return
					}
					reply = sshcheck.Busy
					networkCheck = true
					sshOperation = func(ctx context.Context) any { return probe(ctx, target) }
				case keys != nil && operation == sshKeyQuery:
					var packet sshPacket
					ok := decodeBytes(buf[len(sshKeyQuery):n], &packet)
					defer clear(packet.Secret)
					request := packet.KeyRequest
					request.Secret = packet.Secret
					if !ok || !request.Valid() {
						return
					}
					reply = sshcheck.KeyReply{Result: sshcheck.Busy}
					networkCheck = request.Action == sshcheck.KeyAuthenticate || request.Action == sshcheck.KeyCheckCommand || request.Action == sshcheck.Discover
					// Discovery, login and permission review each get their
					// own cooldown under the same exclusive connection slot.
					if request.Action == sshcheck.TestLogin {
						networkCheck = true
						previous = &lastLogin
					} else if request.Action == sshcheck.TestPermission {
						networkCheck = true
						previous = &lastPermission
					}
					// Key status reads one atomically published vault snapshot. It
					// never writes keys or connects to a target.
					if request.Action == sshcheck.KeyStatus {
						slot = keyStatus
					}
					sshOperation = func(ctx context.Context) any { return keys(ctx, request) }
				default:
					return
				}
				if sshOperation != nil {
					select {
					case slot <- struct{}{}:
						// The caller can issue a login as soon as it receives the
						// discovery reply. Release the slot before writing that reply.
						now := time.Now()
						if !networkCheck || now.Sub(*previous) >= 2*time.Second {
							if networkCheck {
								*previous = now
							}
							if c.SetWriteDeadline(now.Add(sshcheck.Timeout+time.Second)) != nil {
								<-slot
								return
							}
							request, cancel := context.WithTimeout(ctx, sshcheck.Timeout)
							reply = sshOperation(request)
							cancel()
						}
						<-slot
					default:
					}
				}
				msg, err := json.Marshal(reply)
				// A long command on every row can exceed one Unix packet.
				// Keep whole records, newest first, within the transport limit.
				if events, ok := reply.([]history.Event); ok {
					for len(msg) > maxSnapshotReply && len(events) > 1 {
						events = events[:len(events)*3/4]
						msg, err = json.Marshal(events)
					}
				}
				if err == nil && len(msg) <= maxSnapshotReply {
					_, _ = c.Write(msg)
				}
			}()
		default:
			_ = c.Close()
		}
	}
}

func decodeRequest(message string, target any) bool {
	return decodeBytes([]byte(message), target)
}

func decodeBytes(message []byte, target any) bool {
	input := json.NewDecoder(bytes.NewReader(message))
	input.DisallowUnknownFields()
	return bytes.HasPrefix(bytes.TrimSpace(message), []byte("{")) && input.Decode(target) == nil && input.Decode(new(any)) == io.EOF
}

func UpdatePower(ctx context.Context, path string, automationUID uint32) (monitor.Snapshot, error) {
	var s monitor.Snapshot
	err := fetch(ctx, path, automationUID, updateQuery, time.Second, &s)
	return s, err
}

func Fetch(ctx context.Context, path string, automationUID uint32) (monitor.Snapshot, error) {
	var s monitor.Snapshot
	err := fetch(ctx, path, automationUID, query, time.Second, &s)
	return s, err
}

func FetchHistory(ctx context.Context, path string, automationUID uint32) ([]history.Event, error) {
	var events []history.Event
	err := fetch(ctx, path, automationUID, historyQuery, time.Second, &events)
	return events, err
}

func FetchHealth(ctx context.Context, path string, automationUID uint32) (string, error) {
	var status string
	err := fetch(ctx, path, automationUID, healthQuery, time.Second, &status)
	return status, err
}

func CheckSSH(ctx context.Context, path string, automationUID uint32, target sshcheck.Target) (sshcheck.Result, error) {
	if !target.Valid() {
		return "", errors.New("invalid SSH check")
	}
	payload, err := json.Marshal(target)
	if err != nil {
		return "", err
	}
	var result sshcheck.Result
	err = fetch(ctx, path, automationUID, sshQuery+string(payload), sshcheck.Timeout+time.Second, &result)
	return result, err
}

func SSHKey(ctx context.Context, path string, automationUID uint32, request sshcheck.KeyRequest) (sshcheck.KeyReply, error) {
	var reply sshcheck.KeyReply
	if !request.Valid() {
		return reply, errors.New("invalid SSH key request")
	}
	var packet bytes.Buffer
	packet.WriteString(sshKeyQuery)
	// This payload goes only to automation after SO_PEERCRED verification.
	err := json.NewEncoder(&packet).Encode(sshPacket{KeyRequest: request, Secret: request.Secret}) // #nosec G117 -- Enrollment requires the device password over the UID-checked Unix socket.
	defer clear(packet.Bytes())
	if err != nil || packet.Len() > maxSSHKeyQuery {
		return reply, errors.New("invalid SSH credential packet")
	}
	err = fetchBytes(ctx, path, automationUID, packet.Bytes(), sshcheck.Timeout+time.Second, &reply)
	return reply, err
}

func fetch(ctx context.Context, path string, automationUID uint32, operation string, timeout time.Duration, reply any) error {
	return fetchBytes(ctx, path, automationUID, []byte(operation), timeout, reply)
}

func fetchBytes(ctx context.Context, path string, automationUID uint32, operation []byte, timeout time.Duration, reply any) error {
	c, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "unixpacket", path)
	if err != nil {
		return err
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	if !authorized(c.(*net.UnixConn), automationUID) {
		return errors.New("unexpected socket owner")
	}
	if err = c.SetDeadline(time.Now().Add(timeout)); err != nil {
		return err
	}
	if _, err = c.Write(operation); err != nil {
		return err
	}
	buf := make([]byte, maxSnapshotReply+1)
	n, err := c.Read(buf)
	if err != nil {
		return err
	}
	if n > maxSnapshotReply {
		return errors.New("oversized automation reply")
	}
	return json.Unmarshal(buf[:n], reply)
}

func Mail(ctx context.Context, path string, automationUID uint32, request history.MailRequest) (history.MailStatus, error) {
	var result history.MailStatus
	if !request.Valid() {
		return result, errors.New("invalid mail operation")
	}
	operation := mailQuery
	limit := time.Second
	switch request.Action {
	case "test":
		operation = mailTest
	case "status":
	default:
		b, err := json.Marshal(request)
		if err != nil || len(b)+len(mailAction) > maxMailQuery {
			return result, errors.New("invalid mail request")
		}
		operation = mailAction + string(b)
		if request.Action == "check" {
			limit = 9 * time.Second
		}
	}
	err := fetch(ctx, path, automationUID, operation, limit, &result)
	return result, err
}

func FetchSamples(ctx context.Context, path string, automationUID uint32, q history.SampleQuery) (history.Samples, error) {
	var result history.Samples
	raw, err := json.Marshal(q)
	if err != nil || !q.Valid() || len(raw)+len(sampleQuery) > maxQuery {
		return result, errors.New("invalid sample query")
	}
	err = fetch(ctx, path, automationUID, sampleQuery+string(raw), time.Second, &result)
	return result, err
}

func Protection(ctx context.Context, path string, uid uint32, q protection.Request) (protection.Status, error) {
	var status protection.Status
	raw, err := json.Marshal(q)
	if !q.Valid() || err != nil || len(raw)+len(protectionQuery) > maxDeviceQuery {
		return status, errors.New("invalid shutdown request")
	}
	limit := time.Second
	if q.Action == protection.TestShutdown {
		limit = shutdownTestTimeout + 2*time.Second
	}
	err = fetch(ctx, path, uid, protectionQuery+string(raw), limit, &status)
	return status, err
}
