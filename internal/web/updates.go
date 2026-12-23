package web

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"poweracorn/internal/buildinfo"
)

const updatesPath = "/api/v1/system/updates"
const releasesURL = "https://api.github.com/repos/JustASquirrelinAround/PowerAcorn/releases?per_page=50"

var releaseVersion = regexp.MustCompile(`^v([0-9]{1,5})\.([0-9]{1,5})\.([0-9]{1,5})(?:-preview\.([1-9][0-9]{0,8}))?$`)
var githubToken = regexp.MustCompile(`^[a-zA-Z0-9_]{1,255}$`)

type releaseEntry struct {
	Tag     string `json:"tag_name"`
	Draft   bool   `json:"draft"`
	Preview bool   `json:"prerelease"`
}

func versionParts(tag string) []int {
	m := releaseVersion.FindStringSubmatch(tag)
	if m == nil {
		return nil
	}
	nums := make([]int, 4)
	for i, part := range m[1:] {
		if part == "" {
			nums[i] = 1000000000
			continue
		}
		nums[i], _ = strconv.Atoi(part)
	}
	return nums
}

func latestRelease(current string, releases []releaseEntry) (string, bool) {
	current, _, _ = strings.Cut(current, "+")
	stable := releaseVersion.MatchString("v"+current) && !strings.Contains(current, "-")
	var best string
	var rank []int
	for _, r := range releases {
		if r.Draft || (stable && (r.Preview || strings.Contains(r.Tag, "-"))) {
			continue
		}
		if v := versionParts(r.Tag); slices.Compare(v, rank) > 0 {
			rank = v
			best = r.Tag
		}
	}
	return best, slices.Compare(rank, versionParts("v"+current)) > 0
}

// Manual, metadata-only check. Never send browser cookies or a private
// repository token to a redirect, and never execute release content.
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
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, releasesURL, nil)
	if err != nil {
		problem(w, "Could not start the update check.", 500)
		return
	}
	if input.Token != "" {
		req.Header.Set("Authorization", "Bearer "+input.Token)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	client := http.Client{Timeout: 7 * time.Second, Transport: s.releaseTransport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		problem(w, "Could not reach GitHub. Check your connection or try later.", 502)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 404 {
		writeJSON(w, map[string]bool{"private": true})
		return
	}
	var releases []releaseEntry
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&releases) != nil {
		problem(w, "GitHub could not provide the release list. Check access or try later.", 502)
		return
	}
	tag, newer := latestRelease(buildinfo.Version(), releases)
	if tag == "" {
		problem(w, "No compatible PowerAcorn releases were found.", 502)
		return
	}
	writeJSON(w, struct {
		Tag   string `json:"tag"`
		Newer bool   `json:"newer"`
	}{tag, newer})
}
