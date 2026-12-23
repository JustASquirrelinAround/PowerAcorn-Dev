// Package sshcheck verifies SSH identity, account access, and restricted sudo listings.
package sshcheck

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"
)

const Allowlist = "/etc/poweracorn-ssh-targets"
const Timeout = 4 * time.Second

type Target struct {
	Endpoint    string `json:"endpoint"`
	Fingerprint string `json:"fingerprint"`
}

type Result string

const (
	Verified    Result = "verified"
	Changed     Result = "host-key-mismatch"
	Unavailable Result = "unreachable"
	Denied      Result = "endpoint-not-approved"
	Busy        Result = "busy"
)

func ValidFingerprint(value string) bool {
	value, found := strings.CutPrefix(value, "SHA256:")
	if !found || len(value) != 43 {
		return false
	}
	hash, err := base64.RawStdEncoding.Strict().DecodeString(value)
	return err == nil && len(hash) == 32
}

func endpoint(value string) (netip.AddrPort, bool) {
	address, err := netip.ParseAddrPort(value)
	return address, err == nil && address.Addr().Zone() == "" && !address.Addr().Is4In6() && address.Addr().IsPrivate() &&
		address.Port() != 0 && address.String() == value
}

func (target Target) Valid() bool {
	_, ok := endpoint(target.Endpoint)
	return ok && ValidFingerprint(target.Fingerprint)
}

func allowed(path, destination string, owner uint32) bool {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0) // #nosec G304 -- Production uses a fixed file under /etc.
	if err != nil {
		return false
	}
	defer file.Close()
	const limit = 8 << 10
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 ||
		info.Sys().(*syscall.Stat_t).Uid != owner || info.Size() > limit {
		return false
	}
	scan := bufio.NewScanner(io.LimitReader(file, limit+1))
	found := false
	for scan.Scan() {
		line, _, _ := strings.Cut(scan.Text(), "#")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if _, ok := endpoint(line); !ok {
			return false
		}
		found = found || line == destination
	}
	return scan.Err() == nil && found
}

func Check(ctx context.Context, target Target) Result {
	if !target.Valid() || !HostApprovals().Approved(target) {
		return Denied
	}
	return probe(ctx, target)
}

var verifiedIdentity = errors.New("SSH identity verified; end before user authentication")
var changedIdentity = errors.New("SSH identity mismatch")

func probe(ctx context.Context, target Target) Result {
	return connect(ctx, target, "", nil, "")
}

type signingProof struct {
	ssh.Signer
	used bool
}

func (proof *signingProof) Sign(random io.Reader, data []byte) (*ssh.Signature, error) {
	signature, err := proof.Signer.Sign(random, data)
	proof.used = err == nil
	return signature, err
}

func authenticate(ctx context.Context, target Target, user string, signer ssh.Signer) Result {
	return connect(ctx, target, user, &signingProof{Signer: signer}, "")
}

func connect(ctx context.Context, target Target, user string, proof *signingProof, sudoTarget sudoTarget) Result {
	if proof == nil {
		return handshake(ctx, target, user, loginMethod{}, "")
	}
	return handshake(ctx, target, user, loginMethod{method: ssh.PublicKeys(proof), used: &proof.used}, sudoTarget)
}

// The SSH server can accept "none". Success requires evidence that the
// selected credential was actually used, even on an authenticated connection.
type loginMethod struct {
	method   ssh.AuthMethod
	used     *bool
	callback ssh.ClientAuthCallback
	inspect  func(*ssh.Client)
}

func handshake(ctx context.Context, target Target, user string, login loginMethod, sudoTarget sudoTarget) Result {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", target.Endpoint)
	if err != nil {
		return Unavailable
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	verified := false
	config := &ssh.ClientConfig{
		User:              user,
		HostKeyAlgorithms: HostAlgorithms(),
		HostKeyCallback: func(_ string, _ net.Addr, public ssh.PublicKey) error {
			if ssh.FingerprintSHA256(public) != target.Fingerprint {
				return changedIdentity
			}
			// x/crypto verifies the handshake signature before this callback.
			if login.method == nil && login.callback == nil {
				return verifiedIdentity
			}
			verified = true
			return nil
		},
	}
	config.AuthCallback = login.callback
	if login.method != nil {
		config.Auth = []ssh.AuthMethod{login.method}
	}
	client, channels, requests, err := ssh.NewClientConn(conn, target.Endpoint, config)
	if client != nil {
		defer client.Close()
	}
	switch {
	case errors.Is(err, verifiedIdentity):
		return Verified
	case errors.Is(err, changedIdentity):
		return Changed
	case verified && err == nil && login.used != nil && *login.used:
		if login.inspect != nil {
			login.inspect(ssh.NewClient(client, channels, requests))
		}
		if sudoTarget != "" {
			return inspectSudo(client, channels, requests, sudoTarget)
		}
		return Authenticated
	case verified && ctx.Err() != nil && login.callback != nil:
		return AuthTimeout
	case verified && ctx.Err() == nil:
		return AuthUnconfirmed
	case login.callback != nil:
		return HandshakeFailed
	default:
		return Unavailable
	}
}

func HostAlgorithms() []string {
	return []string{
		ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521,
		ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256,
	}
}

// First contact ends after key exchange, before any authentication.
func discover(ctx context.Context, account Account) KeyReply {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	c, err := (&net.Dialer{}).DialContext(ctx, "tcp", account.Endpoint)
	if err != nil {
		return KeyReply{Result: Unavailable}
	}
	return discoverOn(ctx, c, account)
}

func discoverOn(ctx context.Context, c net.Conn, account Account) KeyReply {
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	var pin string
	conf := &ssh.ClientConfig{User: account.User, HostKeyAlgorithms: HostAlgorithms(), HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
		pin = ssh.FingerprintSHA256(k)
		return verifiedIdentity
	}}
	_, _, _, err := ssh.NewClientConn(c, account.Endpoint, conf)
	if errors.Is(err, verifiedIdentity) && ValidFingerprint(pin) {
		return KeyReply{Result: Discovered, Fingerprint: pin}
	}
	return KeyReply{Result: Unavailable}
}
