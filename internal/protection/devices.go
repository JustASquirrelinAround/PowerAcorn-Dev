package protection

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"poweracorn/internal/monitor"
	"poweracorn/internal/sshcheck"
)

const (
	Devices = "device-status"
	TurnOn  = "device-on"
	TurnOff = "device-off"
)

type Threshold struct {
	Trigger          string `json:"trigger"`
	Limit            int    `json:"limit"`
	SecondaryTrigger string `json:"secondaryTrigger,omitempty"`
	SecondaryLimit   int    `json:"secondaryLimit,omitempty"`
}

func (t Threshold) Valid() bool {
	if !t.validCondition() {
		return false
	}
	if t.SecondaryTrigger == "" {
		return t.SecondaryLimit == 0
	}
	return t.SecondaryTrigger != t.Trigger && t.secondary().validCondition()
}

func (t Threshold) secondary() Threshold {
	return Threshold{Trigger: t.SecondaryTrigger, Limit: t.SecondaryLimit}
}

func (t Threshold) UsesTimer() bool {
	return t.Trigger == "time-on-battery" || t.SecondaryTrigger == "time-on-battery"
}

func (t Threshold) validCondition() bool {
	switch t.Trigger {
	case "runtime", "time-on-battery":
		return t.Limit >= 1 && t.Limit <= 120
	case "charge":
		return t.Limit >= 1 && t.Limit <= 100
	case "low-battery":
		return t.Limit == 0
	}
	return false
}

func (t Threshold) Met(d monitor.Device, elapsed int) bool {
	_, ok := t.Match(d, elapsed)
	return ok
}

// Match uses one snapshot for both conditions. A missing measurement never
// satisfies its condition. When both match, report the primary condition.
func (t Threshold) Match(d monitor.Device, elapsed int) (Threshold, bool) {
	if t.Valid() && d.VerifiedPower() == "on battery" {
		if t.matches(d, elapsed) {
			return Threshold{Trigger: t.Trigger, Limit: t.Limit}, true
		}
		if other := t.secondary(); other.matches(d, elapsed) {
			return other, true
		}
	}
	return Threshold{}, false
}

func (t Threshold) matches(d monitor.Device, elapsed int) bool {
	switch t.Trigger {
	case "charge":
		return d.Charge != nil && *d.Charge >= 0 && *d.Charge <= t.Limit
	case "runtime":
		return d.Runtime != nil && *d.Runtime >= 0 && *d.Runtime <= t.Limit*60
	case "time-on-battery":
		return elapsed >= t.Limit*60
	case "low-battery":
		return slices.Contains(strings.Fields(d.Flags), "LB")
	}
	return false
}

var identifier = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")

type DevicePlan struct {
	Router    bool             `json:"router,omitempty"`
	Name      string           `json:"name"`
	UPS       string           `json:"ups"`
	Account   sshcheck.Account `json:"account"`
	Command   string           `json:"command"`
	Threshold Threshold        `json:"threshold"`
}

type Availability struct {
	State       string    `json:"state"`
	Checked     time.Time `json:"checked,omitzero"`
	LastSeen    time.Time `json:"lastSeen,omitzero"`
	SeenSeconds int64     `json:"seenSeconds,omitempty"`
}

type DeviceState struct {
	Availability Availability `json:"availability"`
	Enabled      bool         `json:"enabled"`
	Result       string       `json:"result,omitempty"`
	ResultID     string       `json:"resultId,omitempty"`
	UPS          string       `json:"ups"`
	Threshold    Threshold    `json:"threshold"`
}

func ValidCommand(s string) bool { return sshcheck.ValidCommand(s) }

func validNames(names []string) bool {
	if len(names) == 0 || len(names) > 64 {
		return false
	}
	for _, name := range names {
		if name == "" || strings.TrimSpace(name) != name || utf8.RuneCountInString(name) > 64 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			return false
		}
	}
	return true
}

func (p DevicePlan) Valid() bool {
	return validNames([]string{p.Name}) && identifier.MatchString(p.UPS) && p.Account.Valid() && p.Threshold.Valid() && ValidCommand(p.Command)
}
