package live

import (
	"bytes"
	"context"
	"crypto/rand"
	"math"
	"net"
	"net/netip"
	"time"

	"golang.org/x/sys/unix"
)

type probeResult struct {
	ok       bool
	tcp      bool
	deferred bool
}

// Only enabled plans can supply a destination. Never authenticate or issue
// commands here. Some hosts block echo requests or restrict ping_group_range.
func reachable(ctx context.Context, endpoint string, allowTCP bool) probeResult {
	ap, err := netip.ParseAddrPort(endpoint)
	if err != nil || !ap.Addr().IsPrivate() || ap.Addr().Is4In6() || ap.Addr().Zone() != "" || ap.Port() == 0 || ctx.Err() != nil {
		return probeResult{deferred: true}
	}
	if echo(ap.Addr()) {
		return probeResult{ok: true}
	}
	if !allowTCP || ctx.Err() != nil {
		return probeResult{deferred: true}
	}
	conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", ap.String())
	if err == nil {
		_ = conn.Close()
	}
	return probeResult{ok: err == nil, tcp: true}
}

// Linux datagram ping sockets compute the checksum, assign the identifier
// and filter replies by peer. They do not need CAP_NET_RAW or a ping binary.
func echo(addr netip.Addr) bool {
	family, protocol, request, reply := unix.AF_INET, unix.IPPROTO_ICMP, byte(8), byte(0)
	var peer unix.Sockaddr
	if addr.Is4() {
		peer = &unix.SockaddrInet4{Addr: addr.As4()}
	} else {
		family, protocol, request, reply = unix.AF_INET6, unix.IPPROTO_ICMPV6, 128, 129
		peer = &unix.SockaddrInet6{Addr: addr.As16()}
	}
	fd, err := unix.Socket(family, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, protocol)
	if err != nil {
		return false
	}
	defer unix.Close(fd)
	if fd < 0 || fd > math.MaxInt32 || unix.Connect(fd, peer) != nil {
		return false
	}
	var packet [24]byte
	packet[0], packet[7] = request, 1
	_, _ = rand.Read(packet[8:])
	if _, err = unix.Write(fd, packet[:]); err != nil {
		return false
	}
	if n, err := unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 750); err != nil || n != 1 {
		return false
	}
	var response [64]byte
	n, err := unix.Read(fd, response[:])
	return err == nil && n == len(packet) && response[0] == reply && response[1] == 0 && bytes.Equal(packet[6:], response[6:n])
}
