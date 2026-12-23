package web

import (
	"net/netip"
	"sync"
)

const publicRequestsPerPeer = 6
const guestStreamsPerPeer = 2

// Only quota keys group IPv6 addresses. Session views and audit records
// retain the actual peer even when a client rotates privacy addresses.
func quotaKey(ip netip.Addr) netip.Addr {
	ip = ip.Unmap().WithZone("")
	if ip.Is6() {
		return netip.PrefixFrom(ip, 64).Masked().Addr()
	}
	return ip
}

// Bound tracking even while sign-in forms are read ahead of the worker pool.
const maxTrackedPeers = 256

type peerSlots struct {
	mu     sync.Mutex
	active map[netip.Addr]int
}

func (s *peerSlots) acquire(ip netip.Addr, limit int) bool {
	ip = quotaKey(ip)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active[ip] >= limit || (s.active[ip] == 0 && len(s.active) >= maxTrackedPeers) {
		return false
	}
	if s.active == nil {
		s.active = make(map[netip.Addr]int)
	}
	s.active[ip]++
	return true
}

func (s *peerSlots) release(ip netip.Addr) {
	ip = quotaKey(ip)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active[ip] == 1 {
		delete(s.active, ip)
	} else {
		s.active[ip]--
	}
}
