package setup

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strings"
)

const (
	ShareReview = "secondary-review"
	ShareApply  = "secondary-apply"
	shareMarker = "\n# PowerAcorn secondary\n"
)

type ShareRequest struct {
	Address string `json:"address"`
	Token   string `json:"token"`
	Remove  bool   `json:"remove"`
}
type ShareStatus struct {
	Address string `json:"address,omitempty"`
	Logins  int    `json:"logins"`
}

var primaryToken = regexp.MustCompile("^[A-Z2-7]{26}$")
var shareToken = regexp.MustCompile("^[0-9a-f]{48}$")

func privateAddress(value string) bool {
	ip, err := netip.ParseAddr(value)
	return err == nil && ip.Is4() && ip.IsPrivate()
}
func (q ShareRequest) Valid() bool {
	if q.Remove {
		return q.Token == "" && (q.Address == "" || privateAddress(q.Address))
	}
	return privateAddress(q.Address) && shareToken.MatchString(q.Token)
}

// A missing LAN interface at boot must never prevent the local listener
// starting. Older upsd releases require every LISTEN to succeed. Check
// for the directive in the packaged binary without executing it as root.
func supportsOptionalListener() bool {
	f, err := os.Open("/usr/sbin/upsd")
	if os.IsNotExist(err) {
		f, err = os.Open("/usr/bin/upsd")
	}
	if err != nil {
		return false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 8<<20))
	if err != nil || !bytes.Contains(data, []byte("ALLOW_NOT_ALL_LISTENERS")) {
		return false
	}
	return true
}
func supportedShareAddress(value string) bool {
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, a := range addresses {
		if ip, ok := a.(*net.IPNet); ok && ip.IP.String() == value {
			return true
		}
	}
	return false
}

func listener(address string) string {
	return shareMarker + "ALLOW_NOT_ALL_LISTENERS true\nLISTEN 127.0.0.1 3493\nLISTEN " + address + " 3493\n"
}
func secondary(token string) string {
	return shareMarker + "[poweracorn_secondary]\n    password = " + token + "\n    upsmon secondary\n"
}

// Recognize only our generated suffixes. An interrupted two-file change
// can leave the account alone, which can only be removed.
func shareBase(files []configFile, id string) ([]configFile, string, bool, bool) {
	base := slices.Clone(files)
	var address string
	users, account, has := strings.Cut(string(files[3].data), shareMarker)
	if has {
		fields := strings.Fields(account)
		if len(fields) != 6 || !shareToken.MatchString(fields[3]) || secondary(fields[3]) != shareMarker+account {
			return nil, "", false, false
		}
		base[3].data = []byte(users)
	}
	conf, block, found := strings.Cut(string(files[2].data), shareMarker)
	if found {
		fields := strings.Fields(block)
		if !has || len(fields) != 8 || !privateAddress(fields[6]) || listener(fields[6]) != shareMarker+block {
			return nil, "", false, false
		}
		address = fields[6]
		base[2].data = []byte(conf)
	}
	primary := active(base[3].data)
	if len(active(base[2].data)) != 0 || len(primary) != 3 || primary[0] != "[poweracorn_local]" || primary[2] != "upsmon primary" {
		return nil, "", false, false
	}
	secret, ok := strings.CutPrefix(primary[1], "password = ")
	if !ok || !primaryToken.MatchString(secret) {
		return nil, "", false, false
	}
	suffix := fmt.Sprintf("\nMONITOR %s@127.0.0.1 1 poweracorn_local %s primary\n", id, secret)
	defaults, ok := strings.CutSuffix(string(base[4].data), suffix)
	return base, address, has, ok && defaultMonitor([]byte(defaults))
}

func (s Service) share(ctx context.Context, root *os.Root, files []configFile, req Request) Result {
	unavailable := Result{Message: "Set up automatic shutdown for one local USB UPS first. Custom NUT settings need manual review."}
	if len(files) != 5 || s.TrustedGroup == nil || files[3].mode != 0640 || files[4].mode != 0640 || files[3].gid != files[4].gid || !s.TrustedGroup(files[3].gid) {
		return unavailable
	}
	plan := s.managed(files)
	if len(plan) != 1 || plan[0].ID != req.Identifier {
		return unavailable
	}
	target, address, exists, ok := shareBase(files, req.Identifier)
	if !ok {
		return unavailable
	}
	var health Health
	s.monitorEvidence(ctx, &health)
	status := &ShareStatus{Address: address}
	if health.Logins != nil {
		status.Logins = *health.Logins
	}
	if req.Operation == ShareReview {
		if exists {
			return Result{Ready: true, Share: status, Issue: "configured", Message: "Check client status on the NAS. A saved listener takes effect at the next NUT server start."}
		}
		if s.shareSupported == nil || !s.shareSupported() {
			return Result{Message: "This NUT server lacks optional LAN listener support. Use NUT 2.8.2 or later with ALLOW_NOT_ALL_LISTENERS. Local monitoring is unchanged."}
		}
		return Result{Ready: true, Share: status, Message: "This NUT server supports a separate LAN listener."}
	}
	q := req.Share
	if q == nil || !q.Valid() || q.Remove != exists || q.Remove && q.Address != address {
		return Result{Message: "Sharing settings changed. Reopen setup."}
	}
	order := []int{2, 3}
	if !q.Remove {
		if s.shareSupported == nil || !s.shareSupported() || s.shareAddress == nil || !s.shareAddress(q.Address) {
			return Result{Message: "Use a private IPv4 address assigned to this host. Sharing requires upsd with ALLOW_NOT_ALL_LISTENERS support (NUT 2.8.2 or later)."}
		}
		target[2].data = append(slices.Clone(target[2].data), listener(q.Address)...)
		target[3].data = append(slices.Clone(target[3].data), secondary(q.Token)...)
		order = []int{3, 2}
	}
	if len(target[2].data) > maxConfigBytes || len(target[3].data) > maxConfigBytes || health.Supply != req.Identifier || status.Logins < 1 || s.unitState(ctx, monitorUnit) != "active" || !s.verified(ctx, plan, true) {
		return Result{Message: "Check the local monitor login and wait for utility power before changing sharing."}
	}
	dir, err := os.MkdirTemp(s.Backups, "before-secondary-")
	if err != nil || s.writeBackup(dir, files) != nil {
		return Result{Message: "Could not back up NUT settings."}
	}
	current := slices.Clone(files)
	written := 0
	for _, index := range order {
		if s.unchanged(root, current) && s.verified(ctx, plan, true) && s.replace(root, current[index], target[index].data) == nil {
			written++
			current[index] = target[index]
			if syncDir(s.Config) == nil && s.unchanged(root, current) {
				continue
			}
		}

		// Compare each file with the exact proposed bytes before restoring.
		for n := written - 1; n >= 0; n-- {
			i := order[n]
			if actual, e := s.readConfig(root, files[i].name); e == nil && sameConfig(actual, target[i]) && !sameConfig(actual, files[i]) {
				_ = s.replace(root, actual, files[i].data)
			}
		}
		_ = syncDir(s.Config)
		return Result{Message: "Could not finish sharing. Check NUT settings and the private setup backup before restarting."}
	}
	return Result{Ready: true, Message: "Saved for the next planned restart of the NUT server. Existing connections and listeners have not changed."}
}
