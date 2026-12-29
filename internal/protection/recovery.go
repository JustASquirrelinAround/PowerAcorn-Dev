package protection

import "time"

const (
	RecoveryStatus = "power-recovery-status"
	SetRecovery    = "power-recovery"
)

type RecoverySettings struct {
	UPS     string `json:"ups"`
	Enabled bool   `json:"enabled"`
	Wait    int    `json:"waitMinutes"`
	Grace   int    `json:"graceMinutes"`
}

func (p RecoverySettings) Valid() bool {
	return identifier.MatchString(p.UPS) && p.Wait >= 1 && p.Wait <= 60 && p.Grace >= 1 && p.Grace <= 60
}

type RecoveryState struct {
	RecoverySettings
	Phase  string    `json:"phase"`
	Due    time.Time `json:"due,omitzero"`
	Reason string    `json:"reason,omitempty"`
}
