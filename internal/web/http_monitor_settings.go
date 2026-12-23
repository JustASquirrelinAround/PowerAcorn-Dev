package web

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"
)

const httpMonitorPath = "/api/v1/system/http-monitor"
const httpMonitorFile = "http-monitor.json"

type httpMonitorStatus struct {
	Address  string `json:"address"`
	State    string `json:"state"`
	Revision uint64 `json:"revision"`
}

type httpMonitorListener struct {
	socket net.Listener
	server *http.Server
}

func (l *httpMonitorListener) close() {
	_ = l.server.Close()
	_ = l.socket.Close()
}

type httpMonitorControl struct {
	dashboard *Server
	dir       string
	listen    func(string, string) (net.Listener, error)
	mu        sync.Mutex
	status    httpMonitorStatus
	active    *httpMonitorListener
	closed    bool
}

// StartHTTPMonitor is called once before the installed HTTPS server accepts requests.
func (s *Server) StartHTTPMonitor(ctx context.Context, legacy string) func() {
	control := &httpMonitorControl{dashboard: s, dir: s.passwordDir, listen: net.Listen}
	s.httpMonitor = control
	return control.start(ctx, legacy)
}

func (c *httpMonitorControl) start(ctx context.Context, legacy string) func() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.status = httpMonitorStatus{State: "off"}
	address, err := c.loadAddress(legacy)
	if err != nil {
		c.status.State = "invalid"
		log.Print("Could not read the saved HTTP monitor setting")
	} else if address != "" {
		c.status.Address = address
		c.startConfigured()
	}
	ctx, cancel := context.WithCancel(ctx)
	if c.status.State == "waiting" {
		go c.retry(ctx)
	}
	return func() {
		cancel()
		c.mu.Lock()
		defer c.mu.Unlock()
		c.closed = true
		if c.active != nil {
			c.active.close()
			c.active = nil
		}
	}
}

func (c *httpMonitorControl) loadAddress(legacy string) (string, error) {
	info, err := os.Lstat(filepath.Join(c.dir, httpMonitorFile))
	if errors.Is(err, os.ErrNotExist) {
		return legacy, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("invalid HTTP monitor state file")
	}
	var address string
	err = readState(c.dir, httpMonitorFile, &address)
	return address, err
}

func (c *httpMonitorControl) prepare(address string) (*httpMonitorListener, string) {
	handler, err := c.dashboard.HTTPMonitor(address)
	if err != nil {
		return nil, "invalid"
	}
	listener, err := c.listen("tcp4", net.JoinHostPort(address, "80"))
	switch {
	case errors.Is(err, syscall.EADDRNOTAVAIL):
		return nil, "waiting"
	case errors.Is(err, syscall.EADDRINUSE):
		return nil, "port-in-use"
	case err != nil:
		return nil, "unavailable"
	}
	return &httpMonitorListener{socket: listener, server: DashboardServer(handler)}, "listening"
}

func (c *httpMonitorControl) startConfigured() {
	next, state := c.prepare(c.status.Address)
	c.status.State = state
	if state == "invalid" {
		c.status.Address = ""
	}
	if next != nil {
		c.serve(next)
		return
	}
	log.Printf("HTTP monitor startup state %s", state)
}

func (c *httpMonitorControl) retry(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.mu.Lock()
			if c.closed || c.status.State != "waiting" {
				c.mu.Unlock()
				return
			}
			next, state := c.prepare(c.status.Address)
			c.status.State = state
			if next != nil {
				c.serve(next)
			}
			c.mu.Unlock()
		}
	}
}

// serve takes ownership of a bound listener after its setting has been accepted.
func (c *httpMonitorControl) serve(next *httpMonitorListener) {
	c.active = next
	log.Printf("Read-only HTTP monitor available at %s", strconv.Quote("http://"+c.status.Address+"/"))
	go func() {
		err := next.server.Serve(next.socket)
		if errors.Is(err, http.ErrServerClosed) {
			return
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.active == next {
			c.active = nil
			c.status.State = "unavailable"
			log.Print("HTTP monitor stopped unexpectedly")
		}
	}()
}

func (s *Server) httpMonitorSettings(w http.ResponseWriter, r *http.Request) {
	if !s.installedAdmin(w, r) {
		return
	}
	c := s.httpMonitor
	if c == nil {
		problem(w, "HTTP monitor settings are unavailable.", http.StatusServiceUnavailable)
		return
	}
	switch r.Method {
	case http.MethodGet:
		c.mu.Lock()
		current := c.status
		c.mu.Unlock()
		writeJSON(w, current)
	case http.MethodPost:
		if !checkOrigin(w, r) {
			return
		}
		var request struct {
			Address  *string `json:"address"`
			Revision *uint64 `json:"revision"`
		}
		if !requestJSON(w, r, 512, &request) {
			return
		}
		if request.Address == nil || request.Revision == nil {
			problem(w, "Choose an HTTP monitor setting and try again.", http.StatusBadRequest)
			return
		}
		if c.apply(w, *request.Address, *request.Revision) {
			s.audit(r, "http-monitor", true)
		}
	default:
		problem(w, "Method denied", http.StatusMethodNotAllowed)
	}
}

func (c *httpMonitorControl) apply(w http.ResponseWriter, address string, revision uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		problem(w, "HTTP monitor settings are unavailable.", http.StatusServiceUnavailable)
		return false
	}
	if c.status.Revision != revision {
		problem(w, "HTTP monitor settings changed. Refresh the status and try again.", http.StatusConflict)
		return false
	}
	var staged *httpMonitorListener
	state := "off"
	keep := address != "" && address == c.status.Address && c.active != nil
	if keep {
		state = "listening"
	} else if address != "" {
		staged, state = c.prepare(address)
		if staged == nil {
			switch state {
			case "invalid":
				problem(w, "Enter a private or Tailscale IPv4 address.", http.StatusBadRequest)
			case "waiting":
				problem(w, "That IPv4 address is not currently assigned to the PowerAcorn server.", http.StatusUnprocessableEntity)
			case "port-in-use":
				problem(w, "Another service is using TCP port 80 on that address.", http.StatusConflict)
			default:
				problem(w, "PowerAcorn could not open TCP port 80 on that address.", http.StatusServiceUnavailable)
			}
			return false
		}
	}
	if err := writeState(c.dir, httpMonitorFile, address); err != nil {
		if staged != nil {
			staged.close()
		}
		problem(w, "Could not save HTTP monitor settings. Check disk space and permissions on the PowerAcorn server.", http.StatusServiceUnavailable)
		return false
	}
	c.status = httpMonitorStatus{Address: address, State: state, Revision: revision + 1}
	if !keep && c.active != nil {
		c.active.close()
		c.active = nil
	}
	if staged != nil {
		c.serve(staged)
	}
	writeJSON(w, c.status)
	return true
}
