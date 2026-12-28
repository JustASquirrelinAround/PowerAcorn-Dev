// Package updates selects published PowerAcorn versions for the web service and CLI.
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const ReleasesURL = "https://api.github.com/repos/JustASquirrelinAround/PowerAcorn/releases?per_page=50"

var version = regexp.MustCompile(`^v([0-9]{1,5})\.([0-9]{1,5})\.([0-9]{1,5})(?:-preview\.([1-9][0-9]{0,8}))?$`)
var ErrPrivate = errors.New("release list requires authorization")

type Release struct {
	Tag     string `json:"tag_name"`
	Draft   bool   `json:"draft"`
	Preview bool   `json:"prerelease"`
	Body    string `json:"body"`
}

func parts(tag string) []int {
	m := version.FindStringSubmatch(tag)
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

func Newer(current, tag string) bool {
	base, _, _ := strings.Cut(current, "+")
	return slices.Compare(parts(tag), parts("v"+base)) > 0
}

// BeforeV1 identifies installs that have not yet switched to stable defaults.
func BeforeV1(current string) bool {
	return strings.HasPrefix(current, "0.") || strings.HasPrefix(current, "1.0.0-preview.")
}

// Latest applies the server's preference before comparing version numbers.
// Treat either a preview tag or GitHub's prerelease flag as a beta.
func Latest(current string, beta bool, releases []Release) Release {
	var best, stable Release
	var rank, stableRank []int
	for _, r := range releases {
		if r.Draft {
			continue
		}
		v := parts(r.Tag)
		if slices.Compare(v, rank) > 0 {
			rank, best = v, r
		}
		if !r.Preview && !strings.Contains(r.Tag, "-") && slices.Compare(v, stableRank) > 0 {
			stableRank, stable = v, r
		}
	}
	// An inherited beta preference must not skip the transition to stable
	// when an administrator updates after the next beta has shipped.
	if !beta || (BeforeV1(current) && len(stableRank) > 0 && stableRank[0] >= 1) {
		return stable
	}
	return best
}

// Check returns an empty release without an error when only betas are published
// and the administrator wants stable releases.
func Check(ctx context.Context, transport http.RoundTripper, current string, beta bool, token string) (Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ReleasesURL, nil)
	if err != nil {
		return Release{}, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	client := http.Client{Timeout: 10 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return Release{}, errors.New("could not reach GitHub")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 404 {
		return Release{}, ErrPrivate
	}
	var list []Release
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil || resp.StatusCode != 200 || json.Unmarshal(data, &list) != nil {
		return Release{}, errors.New("could not read the GitHub release list")
	}
	best := Latest(current, beta, list)
	if best.Tag == "" && (beta || Latest(current, true, list).Tag == "") {
		return Release{}, errors.New("no compatible PowerAcorn releases found")
	}
	return best, nil
}
