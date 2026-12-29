// Package protection describes the device settings shared across the local
// service boundary. Only automation reads NUT and connects to SSH devices.
package protection

import "context"

const SyncRouter = "device-network-role"
const Update = "device-update"
const TestShutdown = "device-shutdown-test"

type Request struct {
	Recovery *RecoverySettings `json:"recovery,omitempty"`
	Action   string            `json:"action"`
	Device   *DevicePlan       `json:"device,omitempty"`
	Names    []string          `json:"names,omitempty"`
}

func (q Request) Valid() bool {
	if q.Action == SetRecovery {
		return q.Device == nil && q.Names == nil && q.Recovery != nil && q.Recovery.Valid()
	}
	if q.Recovery != nil {
		return false
	}
	switch q.Action {
	case SyncRouter, TurnOn, TestShutdown:
		return q.Device != nil && q.Device.Valid() && q.Names == nil
	case Update:
		return q.Device != nil && q.Device.Valid() && len(q.Names) == 1 && validNames(q.Names)
	case TurnOff:
		return q.Device == nil && validNames(q.Names)
	case Devices, RecoveryStatus, "reset":
		return q.Device == nil && q.Names == nil
	}
	return false
}

type TestResult struct {
	Kind   string `json:"kind"`
	Detail string `json:"detail"`
}

type Status struct {
	Recovery *RecoveryState         `json:"recovery,omitempty"`
	Test     *TestResult            `json:"test,omitempty"`
	Devices  map[string]DeviceState `json:"devices"`
	Conflict bool                   `json:"conflict,omitempty"`
}
type Service func(context.Context, Request) (Status, error)
