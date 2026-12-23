// Package sshtest provides an inert, single-connection recorder for SSH tests.
// Requests are strings only. No shell, program or device is ever invoked.
package sshtest

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

const Secret = "fixture-only"

type Reply struct {
	Prompt bool
	Output string
	Status uint32
	Drop   bool
}

type Recorder struct {
	Address, Fingerprint string
	Commands             []string
	Logins               int
	done                 chan struct{}
}

// Wait synchronizes access to the recorded requests after client close.
func (r *Recorder) Wait() { <-r.done }

func Start(t *testing.T, replies ...Reply) *Recorder {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r := &Recorder{Address: l.Addr().String(), Fingerprint: ssh.FingerprintSHA256(signer.PublicKey()), done: make(chan struct{})}
	t.Cleanup(func() { _ = l.Close(); r.Wait() })
	cfg := &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		r.Logins++
		if string(p) != Secret {
			return nil, errors.New("denied")
		}
		return nil, nil
	}}
	cfg.AddHostKey(signer)
	go func() {
		defer close(r.done)
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		s, channels, requests, err := ssh.NewServerConn(conn, cfg)
		if err != nil {
			return
		}
		defer s.Close()
		go ssh.DiscardRequests(requests)
		for c := range channels {
			if c.ChannelType() != "session" {
				t.Error("unexpected channel")
				return
			}
			ch, reqs, err := c.Accept()
			if err != nil {
				return
			}
			req := <-reqs
			if req == nil {
				_ = ch.Close()
				continue
			}
			var data struct{ Command string }
			if req.Type != "exec" || ssh.Unmarshal(req.Payload, &data) != nil {
				t.Error("unexpected request")
				return
			}
			r.Commands = append(r.Commands, data.Command)
			if len(replies) == 0 {
				t.Error("unexpected command")
				return
			}
			reply := replies[0]
			replies = replies[1:]
			if reply.Drop {
				return
			}
			_ = req.Reply(true, nil)
			if reply.Prompt {
				_, _ = ch.Stderr().Write([]byte("PowerAcornPassword"))
				_, _ = ch.Stderr().Write([]byte("Request"))
				input := bufio.NewReader(ch)
				if line, err := input.ReadString('\n'); err != nil || line != Secret+"\n" {
					t.Error("wrong sudo response")
					return
				}
				if _, err := input.ReadByte(); err == nil {
					t.Error("extra input")
					return
				}
			}
			_, _ = ch.Write([]byte(reply.Output))
			_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{reply.Status}))
			_ = ch.Close()
		}
	}()
	return r
}
