package web

import (
	"context"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"poweracorn/internal/buildinfo"
	"poweracorn/internal/updates"
)

const updatesPath = "/api/v1/system/updates"
const updateStatusPath = "/api/v1/system/update-status"
const updateFile = "update-check.json"

var githubToken = regexp.MustCompile(`^[a-zA-Z0-9_]{1,255}$`)

type updateResult struct {
	Tag   string `json:"tag,omitempty"`
	Notes string `json:"notes,omitempty"`
	Newer bool   `json:"newer"`
}

type updateStatus struct {
	Automatic bool      `json:"automatic"`
	Beta      bool      `json:"beta"`
	Checked   time.Time `json:"checkedAt,omitzero"`
	Failed    bool      `json:"failed,omitempty"`
	updateResult
}

// Scope the saved choice to the pre-1.0 period or the stable era. Old files
// predate the switch. The first stable upgrade discards the inherited opt-in,
// even when the CLI runs before the web service or the user skips 1.0.0.
type savedUpdates struct {
	updateStatus
	BeforeV1 bool `json:"beforeV1"`
}

func (s *updateStatus) setBeta(beta bool) {
	s.Beta = beta
	s.Checked = time.Time{}
	s.Failed = false
	s.updateResult = updateResult{}
}

func readUpdates(dir, current string) (updateStatus, error) {
	early := updates.BeforeV1(current)
	saved := savedUpdates{updateStatus: updateStatus{Automatic: true, Beta: early}, BeforeV1: true}
	if err := readState(dir, updateFile, &saved); err != nil {
		return updateStatus{}, err
	}
	if saved.BeforeV1 != early {
		saved.setBeta(early)
	}
	saved.Newer = updates.Newer(current, saved.Tag)
	return saved.updateStatus, nil
}

// BetaUpdates shares the dashboard preference with the installed updater.
// The CLI always obtains release metadata directly from GitHub.
func BetaUpdates(dir, current string) (bool, error) {
	status, err := readUpdates(dir, current)
	return status.Beta, err
}

func (s *Server) saveUpdates(status updateStatus) error {
	return writeState(s.passwordDir, updateFile, savedUpdates{status, updates.BeforeV1(buildinfo.Version())})
}

type updateChecks struct {
	mu     sync.Mutex
	status updateStatus
}

func resultFor(release updates.Release) updateResult {
	// Show the summary, without duplicating the release's installation guide.
	summary, _, _ := strings.Cut(release.Body, "\n### Install")
	if len(summary) > 12000 {
		summary = summary[:12000] + "…"
	}
	return updateResult{Tag: release.Tag, Notes: strings.TrimSpace(summary), Newer: updates.Newer(buildinfo.Version(), release.Tag)}
}

func (s *Server) loadUpdates() {
	status, err := readUpdates(s.passwordDir, buildinfo.Version())
	if err != nil {
		log.Print("Cannot read update preferences. Automatic checks are disabled.")
	}
	s.updates.status = status
}

// Poll the local clock, not GitHub. Persist attempts, including failures,
// so restarts and multiple open tabs do not generate extra daily checks.
func (s *Server) RunUpdateChecks(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		s.checkIfDue(ctx, time.Now().UTC())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Server) checkIfDue(ctx context.Context, now time.Time) {
	u := &s.updates
	u.mu.Lock()
	last, beta := u.status.Checked, u.status.Beta
	due := u.status.Automatic && (last.IsZero() || now.Before(last) || now.Sub(last) >= 24*time.Hour)
	u.mu.Unlock()
	if !due {
		return
	}
	release, err := updates.Check(ctx, s.releaseTransport, buildinfo.Version(), beta, "")
	if ctx.Err() != nil {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.status.Automatic || u.status.Checked != last || u.status.Beta != beta {
		return
	}
	s.recordCheck(now, release, err)
}

// Caller holds updates.mu. Keep the last successful result when offline.
func (s *Server) recordCheck(now time.Time, release updates.Release, err error) {
	status := &s.updates.status
	status.Checked, status.Failed = now, err != nil
	if err == nil {
		status.updateResult = resultFor(release)
	}
	if s.saveUpdates(*status) != nil {
		log.Print("Could not save update check result.")
	}
}

func (s *Server) updateSettings(w http.ResponseWriter, r *http.Request) {
	if !s.installedAdmin(w, r) {
		return
	}
	u := &s.updates
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		if !checkOrigin(w, r) {
			return
		}
		var change struct {
			Automatic *bool `json:"automatic"`
			Beta      *bool `json:"beta"`
		}
		if !requestJSON(w, r, 512, &change) {
			return
		}
		if change.Automatic == nil && change.Beta == nil {
			problem(w, "Choose whether to check for updates.", 400)
			return
		}
		u.mu.Lock()
		next := u.status
		if change.Automatic != nil {
			next.Automatic = *change.Automatic
		}
		if change.Beta != nil && next.Beta != *change.Beta {
			next.setBeta(*change.Beta)
		}
		if s.saveUpdates(next) != nil {
			u.mu.Unlock()
			problem(w, "Could not save the update preference.", 503)
			return
		}
		u.status = next
		u.mu.Unlock()
	default:
		problem(w, "Method denied", 405)
		return
	}
	u.mu.Lock()
	status := u.status
	u.mu.Unlock()
	writeJSON(w, status)
}

// Manual checks are available even when daily checks are disabled.
// A one-time private check never enters the shared cache.
func (s *Server) checkUpdates(w http.ResponseWriter, r *http.Request) {
	if !s.installedAdmin(w, r) {
		return
	}
	if r.Method != http.MethodPost {
		problem(w, "Method denied", 405)
		return
	}
	var input struct {
		Token string `json:"token"`
	}
	if !checkOrigin(w, r) || !requestJSON(w, r, 512, &input) {
		return
	}
	if input.Token != "" && !githubToken.MatchString(input.Token) {
		problem(w, "Check the GitHub token for spaces or extra characters.", 400)
		return
	}
	u := &s.updates
	u.mu.Lock()
	beta := u.status.Beta
	u.mu.Unlock()
	release, err := updates.Check(r.Context(), s.releaseTransport, buildinfo.Version(), beta, input.Token)
	if errors.Is(err, updates.ErrPrivate) {
		writeJSON(w, map[string]bool{"private": true})
		return
	}
	if err != nil {
		problem(w, "Could not check GitHub for updates. Try again later.", 502)
		return
	}
	u.mu.Lock()
	if beta != u.status.Beta {
		u.mu.Unlock()
		problem(w, "Update settings changed. Check again.", http.StatusConflict)
		return
	}
	if input.Token == "" {
		s.recordCheck(time.Now().UTC(), release, nil)
	}
	status := u.status
	u.mu.Unlock()
	if input.Token != "" {
		writeJSON(w, resultFor(release))
		return
	}
	writeJSON(w, status)
}
