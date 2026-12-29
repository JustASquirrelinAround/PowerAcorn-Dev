// Package protection describes the device settings shared across the local
// service boundary. Only automation reads NUT and connects to SSH devices.
package protection

import "context"

const SyncRouter = "device-network-role"
const Update = "device-update"
const TestShutdown = "device-shutdown-test"

type Request struct {
	Action string      `json:"action"`
	Device *DevicePlan `json:"device,omitempty"`
	Names  []string    `json:"names,omitempty"`
}

func (q Request) Valid() bool {
	switch q.Action {
	case SyncRouter, TurnOn, TestShutdown:
		return q.Device != nil && q.Device.Valid() && q.Names == nil
	case Update:
		return q.Device != nil && q.Device.Valid() && len(q.Names) == 1 && validNames(q.Names)
	case TurnOff:
		return q.Device == nil && validNames(q.Names)
	case Devices, "reset":
		return q.Device == nil && q.Names == nil
	}
	return false
}

type TestResult struct {
	Kind   string `json:"kind"`
	Detail string `json:"detail"`
}

type Status struct {
	Test     *TestResult            `json:"test,omitempty"`
	Devices  map[string]DeviceState `json:"devices"`
	Conflict bool                   `json:"conflict,omitempty"`
}
type Service func(context.Context, Request) (Status, error)
