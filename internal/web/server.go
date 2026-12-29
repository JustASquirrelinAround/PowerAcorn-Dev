package web

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"poweracorn/internal/buildinfo"
	"poweracorn/internal/history"
	"poweracorn/internal/monitor"
	"poweracorn/internal/protection"
	"poweracorn/internal/setup"
	"poweracorn/internal/sshcheck"
)

//go:embed dist
var assets embed.FS

const Host = "localhost:8443"
const cookie = "__Host-poweracorn"

func token() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

type Server struct {
	updates                      updateChecks
	releaseTransport             http.RoundTripper
	DeviceControl                protection.Service
	Samples                      history.SampleReader
	Mail                         MailService
	auditMu                      sync.Mutex
	identityMu                   sync.RWMutex
	allowedHosts                 map[string]bool
	password                     *passwordRecord
	passwordDir                  string
	names                        nameStore
	inventory                    inventoryStore
	settings                     settingsStore
	read                         func(context.Context) (monitor.Snapshot, error)
	recent                       func(context.Context) ([]history.Event, error)
	automationHealth             func(context.Context) (string, error)
	certificateExpires           time.Time
	checkSSH                     func(context.Context, sshcheck.Target) (sshcheck.Result, error)
	sshKey                       func(context.Context, sshcheck.KeyRequest) (sshcheck.KeyReply, error)
	setupUPS                     func(context.Context, setup.Request) (setup.Result, error)
	mu                           sync.Mutex
	bootstrap                    [32]byte
	bootstrapUntil               time.Time
	sessions                     map[[32]byte]*adminSession
	signInAttempts               map[netip.Addr]attemptWindow
	signInHash                   chan struct{}
	signInPeers                  peerSlots
	reauthHash                   chan struct{}
	requests                     chan struct{}
	publicRequests               chan struct{}
	loginRequests, tokenRequests chan struct{}
	loginPeers, tokenPeers       peerSlots
	publicPeers                  peerSlots
	streams                      chan struct{}
	guestStreams                 chan struct{}
	guestPeers                   peerSlots
	httpMonitor                  *httpMonitorControl
	monitorAccess                monitorAccess
}

func DashboardServer(handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       15 * time.Second,
		MaxHeaderBytes:    8192,
	}
}

func New(read func(context.Context) (monitor.Snapshot, error)) (*Server, string) {
	t := token()
	s := newServer(read)
	s.bootstrap = sha256.Sum256([]byte(t))
	s.bootstrapUntil = time.Now().Add(10 * time.Minute)
	return s, t
}

func newServer(read func(context.Context) (monitor.Snapshot, error)) *Server {
	return &Server{
		read: read, sessions: make(map[[32]byte]*adminSession), signInAttempts: make(map[netip.Addr]attemptWindow),
		signInHash: make(chan struct{}, 2), reauthHash: make(chan struct{}, 1),
		requests: make(chan struct{}, 32), publicRequests: make(chan struct{}, 16), loginRequests: make(chan struct{}, 12), tokenRequests: make(chan struct{}, 12),
		streams: make(chan struct{}, 8), guestStreams: make(chan struct{}, 4),
	}
}

const form = `<!doctype html><html lang="en">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Sign in · PowerAcorn</title><link rel="icon" type="image/png" sizes="48x48" href="/favicon.png"><script src="/theme.js"></script><link rel="stylesheet" href="/signin.css"></head>
<body><header class="mast"><div><strong>PowerAcorn</strong><span>Simulation</span></div></header><main class="signin"><section>
<h1>Sign in to PowerAcorn</h1><p>Open the access code file listed in the terminal where you started the simulator. Copy the code here.</p>
<form method="post" action="/session">
<label for="token">Access code</label>
<input id="token" type="password" name="token" required autocomplete="off" autocapitalize="none" spellcheck="false">
<button>Sign in</button></form>
<details class="context-help"><summary>Need a new access code?</summary><div>
<p>The simulator code works once and expires after 10 minutes. Restart the simulator to get a new file and code.</p>
</div></details></section></main></body></html>`

// problem marks messages written by PowerAcorn for display in its browser interface.
func problem(w http.ResponseWriter, message string, status int) {
	w.Header().Set("X-PowerAcorn-Error", "1")
	http.Error(w, message, status)
}

func (s *Server) signIn(w http.ResponseWriter, status int, message string) {
	page := form
	if s.password != nil {
		page = passwordForm
		if s.monitorAccess.required() {
			page = strings.Replace(page, monitorReturnLink, "", 1)
		}
	}
	if message != "" {
		alert := `<p class="login-error" role="alert">` + html.EscapeString(message) + `</p>`
		page = strings.Replace(page, "<form ", alert+"<form ", 1)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = fmt.Fprint(w, page)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != "https://"+r.Host {
		s.signIn(w, http.StatusForbidden, "PowerAcorn could not verify the sign-in address. Reopen the HTTPS address printed in your terminal and try again.")
		return
	}
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(2 * time.Second))
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		s.signIn(w, http.StatusBadRequest, "Could not read the sign-in form. Reload this page and try again.")
		return
	}
	// Slow request bodies must not occupy password verification capacity.
	select {
	case s.loginRequests <- struct{}{}:
		defer func() { <-s.loginRequests }()
	default:
		problem(w, "PowerAcorn is handling too many requests. Wait a moment and try again.", http.StatusServiceUnavailable)
		return
	}
	value, status, message := s.startSession(r)
	if status == http.StatusOK || status == http.StatusUnauthorized {
		s.audit(r, "sign-in", status == http.StatusOK)
	}
	if status != http.StatusOK {
		s.signIn(w, status, message)
		return
	}
	lifetime := sessionLifetime
	if s.password == nil {
		lifetime = demoLifetime
	}
	http.SetCookie(w, &http.Cookie{Name: cookie, Value: value, Path: "/", Secure: true, HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: int(lifetime / time.Second)})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func dashboardHeaders(w http.ResponseWriter, formAction string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; img-src 'self'; connect-src 'self'; form-action "+formAction+"; frame-ancestors 'none'; base-uri 'none'")
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	dashboardHeaders(w, "'self'")
	s.identityMu.RLock()
	hostAllowed := s.allowedHosts[r.Host]
	if s.allowedHosts == nil {
		hostAllowed = r.Host == Host
	}
	s.identityMu.RUnlock()
	if r.TLS == nil || !hostAllowed {
		problem(w, "Open PowerAcorn using the HTTPS address shown in the installer or simulator output.", 403)
		return
	}
	if r.Method == http.MethodPost && r.URL.Path == "/session" {
		ip := clientIP(r)
		if !s.loginPeers.acquire(ip, 2) {
			problem(w, "Too many requests from this device. Wait a moment and try again.", http.StatusTooManyRequests)
			return
		}
		defer s.loginPeers.release(ip)
		s.login(w, r)
		return
	}
	pool := s.requests
	isPublic := !s.valid(r)
	if isPublic {
		pool = s.publicRequests
		peers, limit := &s.publicPeers, publicRequestsPerPeer
		switch r.URL.Path {
		case "/session", "/sign-in":
			pool, peers, limit = s.loginRequests, &s.loginPeers, 2
		case integrationSnapshotPath, integrationMetricsPath:
			pool, peers, limit = s.tokenRequests, &s.tokenPeers, 3
		}
		ip := clientIP(r)
		if !peers.acquire(ip, limit) {
			problem(w, "Too many requests from this device. Wait a moment and try again.", http.StatusTooManyRequests)
			return
		}
		defer peers.release(ip)
	}
	select {
	case pool <- struct{}{}:
		defer func() { <-pool }()
	default:
		problem(w, "PowerAcorn is handling too many requests. Wait a moment and try again.", 503)
		return
	}
	s.touchSession(r)
	if r.URL.Path == diagnosticsPath {
		s.diagnostics(w, r)
		return
	}
	if r.URL.Path == httpMonitorPath {
		s.httpMonitorSettings(w, r)
		return
	}
	if r.URL.Path == "/api/v1/ups-setup" || r.URL.Path == capabilitiesPath || r.URL.Path == usbChangePath || r.URL.Path == shareSetupPath || r.URL.Path == nativeSetupPath || r.URL.Path == retirePath || r.URL.Path == resetSetupPath || r.URL.Path == recoverSetupPath {
		s.setup(w, r)
		return
	}
	if r.URL.Path == "/api/v1/ups-names" {
		s.upsNames(w, r)
		return
	}
	if r.URL.Path == "/api/v1/nut-import" || r.URL.Path == "/api/v1/ups-inventory" {
		s.upsInventory(w, r)
		return
	}
	switch r.URL.Path {
	case sshLoginPath:
		s.testSSHLogin(w, r)
		return
	case sshIdentityPath:
		s.suggestSSHIdentity(w, r)
		return
	case sshApprovalPath:
		s.changeSSHApproval(w, r)
		return
	case sshKeyPath:
		s.manageSSHKey(w, r)
		return
	case sshCheckPath:
		s.testSSH(w, r)
		return
	case credentialChangePath:
		s.changePassword(w, r)
		return
	case retentionPath:
		s.changeRetention(w, r)
		return
	case returnPath:
		s.powerReturn(w, r)
		return
	case devicePath + "-test":
		s.testDeviceShutdown(w, r)
		return
	case devicePath:
		s.deviceShutdown(w, r)
		return
	case mailPath:
		s.mailStatus(w, r)
		return
	case auditPath:
		s.activity(w, r)
		return
	case sessionsPath:
		s.manageSessions(w, r)
		return
	case monitorAccessPath:
		s.monitorAccessSettings(w, r)
		return
	case updateStatusPath:
		s.updateSettings(w, r)
		return
	case updatesPath:
		s.checkUpdates(w, r)
		return
	case buildInfoPath:
		s.buildInfo(w, r)
		return
	case settingsPath, backupPath, restorePath:
		s.operationSettings(w, r)
		return
	case integrationAdminPath:
		s.integrationToken(w, r)
		return
	case integrationSnapshotPath, integrationMetricsPath:
		s.integrationSnapshot(w, r)
		return
	}
	if r.Method == "POST" && r.URL.Path == "/session/sign-out" {
		s.signOut(w, r)
		return
	}
	if r.Method != "GET" {
		problem(w, "Method denied", 405)
		return
	}
	files, _ := fs.Sub(assets, "dist")
	switch r.URL.Path {
	case "/theme.js":
		serveStatic(w, r, files, "theme.js")
		return
	case "/signin.css":
		serveStatic(w, r, files, "signin.css")
		return
	case "/nunito-sans-latin.woff2":
		w.Header().Set("Content-Type", "font/woff2")
		http.ServeFileFS(w, r, files, "nunito-sans-latin.woff2")
		return
	case "/favicon.png":
		http.ServeFileFS(w, r, files, "favicon.png")
		return
	case "/sign-in":
		if s.password == nil {
			http.NotFound(w, r)
			return
		}
		s.signIn(w, http.StatusOK, "")
		return
	case guestSnapshotPath, guestEventsPath:
		s.guestMonitor(w, r)
		return
	}
	signedIn := s.valid(r)
	publicPage := s.password != nil && !s.monitorAccess.required() && (r.URL.Path == "/" || strings.HasPrefix(r.URL.Path, "/assets/"))
	if !signedIn && !publicPage {
		if r.URL.Path == "/" {
			s.signIn(w, http.StatusOK, "")
			return
		}
		problem(w, "Sign in again and retry this action.", 401)
		return
	}
	switch r.URL.Path {
	case "/api/v1/snapshot":
		snap, err := s.read(r.Context())
		if err != nil {
			problem(w, "PowerAcorn could not read the UPS monitor. Try again when current readings are available.", 503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(snap); err != nil {
			return
		}
	case "/api/v1/events":
		s.events(w, r, s.streams, nil)
	case "/api/v1/history/samples":
		if s.password == nil || s.Samples == nil {
			http.NotFound(w, r)
			return
		}
		q := history.SampleQuery{Device: r.URL.Query().Get("device"), Days: 1}
		if raw := r.URL.Query().Get("days"); raw != "" {
			q.Days, _ = strconv.Atoi(raw)
		}
		if !q.Valid() {
			problem(w, "Choose a UPS from the list.", http.StatusBadRequest)
			return
		}
		samples, err := s.Samples(r.Context(), q)
		if err != nil {
			problem(w, "Could not read UPS history. Refresh to try again.", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, samples)
	case "/api/v1/history":
		if s.password == nil || s.recent == nil {
			http.NotFound(w, r)
			return
		}
		events, err := s.recent(r.Context())
		if err != nil {
			problem(w, "Could not load recorded power events. Try refreshing History.", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(events)
	case "/":
		mode := "guest"
		if s.password == nil {
			mode = "simulation"
		} else if signedIn {
			mode = "installed"
		}
		serveDashboard(w, files, mode)
	default:
		serveDashboardAsset(w, r, files)
	}
}

func serveDashboard(w http.ResponseWriter, files fs.FS, mode string) {
	page, err := fs.ReadFile(files, "index.html")
	if err != nil {
		problem(w, "PowerAcorn could not open the dashboard. Ask the host administrator to check the web service.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprint(w, strings.Replace(string(page), "<body>", `<body data-mode="`+mode+`" data-version="`+html.EscapeString(buildinfo.Version())+`">`, 1))
}

func serveDashboardAsset(w http.ResponseWriter, r *http.Request, files fs.FS) {
	if strings.HasPrefix(r.URL.Path, "/assets/") {
		entries, _ := fs.ReadDir(files, "assets")
		for _, entry := range entries {
			name := "assets/" + entry.Name()
			if !entry.IsDir() && r.URL.Path == "/"+name {
				serveStatic(w, r, files, name)
				return
			}
		}
	}
	http.NotFound(w, r)
}

func (s *Server) signOut(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != "https://"+r.Host {
		problem(w, "PowerAcorn could not verify this request. Reopen the page and try again.", http.StatusForbidden)
		return
	}
	s.mu.Lock()
	signedIn := s.activeSession(s.sessions[sessionDigest(r)], time.Now())
	delete(s.sessions, sessionDigest(r))
	s.mu.Unlock()
	if signedIn {
		s.audit(r, "sign-out", true)
	}
	clearSessionCookie(w)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: cookie, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
}

func (s *Server) events(w http.ResponseWriter, r *http.Request, streams chan struct{}, permit <-chan struct{}) {
	select {
	case streams <- struct{}{}:
		defer func() { <-streams }()
	default:
		problem(w, "Too many browser tabs are streaming UPS readings. Close an unused PowerAcorn tab and wait for the monitor to reconnect.", 429)
		return
	}
	if permit != nil {
		ip := clientIP(r)
		if !s.guestPeers.acquire(ip, guestStreamsPerPeer) {
			problem(w, "Too many guest monitor tabs on this device. Close a tab and try again.", http.StatusTooManyRequests)
			return
		}
		defer s.guestPeers.release(ip)
	}
	w.Header().Set("Content-Type", "text/event-stream")
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for permit != nil || s.valid(r) {
		snap, err := s.read(r.Context())
		if err != nil {
			source := "simulation"
			if s.password != nil {
				source = "nut"
			}
			snap = monitor.Snapshot{Source: source, Quality: "offline", Devices: []monitor.Device{}}
		}
		if permit != nil {
			snap = s.guestView(snap)
		} else if !s.valid(r) {
			return
		}
		b, err := json.Marshal(snap)
		if err != nil {
			return
		}
		rc := http.NewResponseController(w)
		if err := rc.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
			return
		}
		send := func() bool {
			_, err := fmt.Fprintf(w, "data: %s\n\n", b)
			return err == nil && rc.Flush() == nil
		}
		if permit != nil {
			if !s.monitorAccess.writeGuest(permit, send) {
				return
			}
		} else if !send() {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-permit:
			return
		case <-tick.C:
		}
	}
}
