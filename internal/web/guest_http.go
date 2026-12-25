package web

import (
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
)

var tailnetIPv4 = netip.MustParsePrefix("100.64.0.0/10")

func monitorNetwork(ip netip.Addr) bool {
	return ip.Is4() && (ip.IsPrivate() || tailnetIPv4.Contains(ip))
}

// HTTPMonitor never dispatches through the authenticated HTTPS router.
func (s *Server) HTTPMonitor(address string) (http.Handler, error) {
	if s.password == nil {
		return nil, errors.New("HTTP monitor requires an installed dashboard")
	}
	ip, err := netip.ParseAddr(address)
	if err != nil || !monitorNetwork(ip) {
		return nil, errors.New("HTTP monitor requires a private or Tailscale IPv4 address on this host")
	}
	hostWithPort := net.JoinHostPort(address, "80")
	files, err := fs.Sub(assets, "dist")
	if err != nil {
		return nil, err
	}
	requests := make(chan struct{}, 16)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dashboardHeaders(w, "'none'")
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil || !monitorNetwork(peer.Addr()) || (r.Host != address && r.Host != hostWithPort) {
			problem(w, "Open the HTTP monitor using its configured address from a private network.", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			problem(w, "The HTTP monitor only serves read-only UPS readings.", http.StatusMethodNotAllowed)
			return
		}
		if s.monitorAccess.required() {
			problem(w, monitorSignInMessage, http.StatusForbidden)
			return
		}
		select {
		case requests <- struct{}{}:
			defer func() { <-requests }()
		default:
			problem(w, "PowerAcorn is handling too many requests. Wait a moment and try again.", http.StatusServiceUnavailable)
			return
		}
		if !s.publicPeers.acquire(peer.Addr(), publicRequestsPerPeer) {
			problem(w, "Too many requests from this device. Wait a moment and try again.", http.StatusTooManyRequests)
			return
		}
		defer s.publicPeers.release(peer.Addr())
		switch r.URL.Path {
		case "/":
			serveDashboard(w, files, "http-monitor")
		case "/theme.js":
			http.ServeFileFS(w, r, files, "theme.js")
		case "/signin.css":
			http.ServeFileFS(w, r, files, "signin.css")
		case "/nunito-sans-latin.woff2":
			w.Header().Set("Content-Type", "font/woff2")
			http.ServeFileFS(w, r, files, "nunito-sans-latin.woff2")
		case "/favicon.png":
			http.ServeFileFS(w, r, files, "favicon.png")
		case guestSnapshotPath, guestEventsPath:
			s.guestMonitor(w, r)
		default:
			serveDashboardAsset(w, r, files)
		}
	}), nil
}
