package protection

import (
	"poweracorn/internal/sshcheck"
	"strings"
	"testing"
)

func TestControlBoundary(t *testing.T) {
	p := DevicePlan{Name: "Storage", UPS: "rack", Command: "sudo -S /sbin/poweroff", Threshold: Threshold{Trigger: "charge", Limit: 35}, Account: sshcheck.Account{User: "ups", Target: sshcheck.Target{Endpoint: "[fd12::1]:22", Fingerprint: "SHA256:" + strings.Repeat("A", 43)}}}
	for _, q := range []Request{{Action: Devices}, {Action: "reset"}, {Action: TurnOn, Device: &p}, {Action: TestShutdown, Device: &p}, {Action: Update, Device: &p, Names: []string{"NAS"}}, {Action: TurnOff, Names: []string{"NAS", "Storage"}}} {
		if !q.Valid() {
			t.Fatalf("rejected %s", q.Action)
		}
	}
	for _, q := range []Request{{}, {Action: Devices, Device: &p}, {Action: "reset", Names: []string{"NAS"}}, {Action: TurnOn}, {Action: TestShutdown}, {Action: TestShutdown, Device: &p, Names: []string{"NAS"}}, {Action: TurnOn, Device: &p, Names: []string{"NAS"}}, {Action: Update, Device: &p}, {Action: Update, Device: &p, Names: []string{"NAS", "Storage"}}, {Action: TurnOff, Device: &p}, {Action: TurnOff}, {Action: TurnOff, Names: make([]string, 65)}} {
		if q.Valid() {
			t.Fatalf("accepted malformed %s", q.Action)
		}
	}
	for _, name := range []string{"", " Storage", "Storage ", "a\nb", strings.Repeat("x", 65)} {
		if (Request{Action: Update, Device: &p, Names: []string{name}}).Valid() {
			t.Fatal(name)
		}
	}
	for _, bad := range []func(*DevicePlan){
		func(p *DevicePlan) { p.UPS = "../ups" }, func(p *DevicePlan) { p.Name = "\x00" }, func(p *DevicePlan) { p.Account.Fingerprint = "" }, func(p *DevicePlan) { p.Command = "sudo -S /bin/a; b" }, func(p *DevicePlan) { p.Threshold.Limit = 101 },
	} {
		q := p
		bad(&q)
		if q.Valid() {
			t.Fatal("invalid plan")
		}
	}
}
