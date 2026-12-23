package main

import (
	"bufio"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// Linux marks rotating privacy addresses on IPv6 interfaces. InterfaceAddrs
// alone cannot distinguish them from permanent global addresses.
func stableIPv6(r io.Reader) (map[string]bool, error) {
	addresses := map[string]bool{}
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 6 {
			return nil, errors.New("invalid Linux IPv6 interface record")
		}
		raw, err := hex.DecodeString(fields[0])
		if err != nil || len(raw) != net.IPv6len {
			return nil, errors.New("invalid Linux IPv6 address")
		}
		flags, err := strconv.ParseUint(fields[4], 16, 32)
		if err != nil {
			return nil, err
		}
		ip := net.IP(raw)
		if ip.IsGlobalUnicast() && ip.To4() == nil && flags&(unix.IFA_F_TEMPORARY|unix.IFA_F_TENTATIVE|unix.IFA_F_DEPRECATED|unix.IFA_F_DADFAILED) == 0 {
			addresses[ip.String()] = true
		}
	}
	return addresses, scanner.Err()
}

func certificateIPv6() (map[string]bool, error) {
	f, err := os.Open("/proc/net/if_inet6")
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return stableIPv6(f)
}
