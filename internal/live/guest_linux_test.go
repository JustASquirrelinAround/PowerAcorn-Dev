//go:build guesttest

package live

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"poweracorn/internal/ipc"
	"poweracorn/internal/protection"
	"poweracorn/internal/sshcheck"
)

// Only run inside the disconnected guest against the inert packet recorder.
func TestInstalledSocket(t *testing.T) {
	boot, err := os.ReadFile("/proc/cmdline")
	links, e := os.ReadDir("/sys/class/net")
	if err != nil || !bytes.Contains(boot, []byte(" poweracorn.fixture=1 ")) || e != nil || len(links) != 1 || links[0].Name() != "lo" {
		t.Fatal("requires disconnected VM")
	}
	if os.Getuid() == 4102 {
		var req protection.Request
		if json.NewDecoder(os.Stdin).Decode(&req) != nil {
			t.Fatal("request")
		}
		// systemd reports the process started before its IPC socket is ready.
		for i := 0; i < 60; i++ {
			if _, err := ipc.Protection(t.Context(), ipc.Socket, 4101, protection.Request{Action: protection.Devices}); err == nil {
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
		res, err := ipc.Protection(t.Context(), ipc.Socket, 4101, req)
		if err != nil || res.Conflict {
			t.Fatal(err, res.Conflict)
		}
		if json.NewEncoder(os.Stdout).Encode(res.Devices) != nil {
			t.Fatal("response")
		}
		return
	}
	if os.Getuid() != 0 {
		t.Fatal("requires guest root")
	}
	call := func(q protection.Request) map[string]protection.DeviceState {
		input, err := json.Marshal(q)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), "/devices-test", "-test.run", "^TestInstalledSocket$")
		cmd.Stdin = bytes.NewReader(input)
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: 4102, Gid: 4200, Groups: []uint32{4200}}}
		out, err := cmd.CombinedOutput()
		var states map[string]protection.DeviceState
		if err != nil || json.NewDecoder(bytes.NewReader(out)).Decode(&states) != nil {
			t.Fatal(string(out), err)
		}
		return states
	}
	status := protection.Request{Action: protection.Devices}
	off := protection.Request{Action: protection.TurnOff, Names: []string{"Gateway", "Storage"}}
	checkDelivery := func() {
		battery(t, "45")
		time.Sleep(10 * time.Second)
		if s := call(status); s["Storage"].Result != unknown || s["Gateway"].Result != "" {
			t.Fatal("missing unknown or early second", s)
		}
		battery(t, "35")
		time.Sleep(10 * time.Second)
		if s := call(status); s["Gateway"].Result != "Shutdown command completed." {
			t.Fatal("second device", s)
		}
	}
	switch os.Getenv("STAGE") {
	case "restart":
		time.Sleep(7 * time.Second)
		if s := call(status); !s["Gateway"].Enabled || !s["Storage"].Enabled || s["Gateway"].Result != "" || s["Storage"].Result != "" {
			t.Fatal("restart", s)
		}
		checkDelivery()
		return
	case "inspect":
		time.Sleep(7 * time.Second)
		if s := call(status); s["Storage"].Result != unknown || !s["Gateway"].Enabled {
			t.Fatal("lost result", s)
		}
		if os.WriteFile("/run/dummy/fixture.dev", []byte("ups.status: OL\nbattery.charge: 90\nbattery.runtime: 600\n"), 0600) != nil {
			t.Fatal("power")
		}
		time.Sleep(10 * time.Second)
		battery(t, "45")
		time.Sleep(10 * time.Second)
		battery(t, "35")
		time.Sleep(10 * time.Second)
		if len(call(off)) != 0 {
			t.Fatal("not off")
		}
		return
	case "off":
		if len(call(status)) != 0 {
			t.Fatal("lost Off")
		}
		return
	}
	data, err := os.ReadFile("/run/accounts.json")
	var accounts []sshcheck.Account
	if err != nil || json.Unmarshal(data, &accounts) != nil || len(accounts) != 2 || accounts[0].Endpoint != "192.168.97.1:2222" || accounts[1].Endpoint != "192.168.97.2:2222" {
		t.Fatal("fixture")
	}
	if len(call(status)) != 0 {
		t.Fatal("default on")
	}
	for n, name := range []string{"Storage", "Gateway"} {
		on := protection.Request{Action: protection.TurnOn, Device: &protection.DevicePlan{Name: name, UPS: "cedar-river-12345678", Account: accounts[n], Command: []string{"sudo -n /usr/syno/sbin/synopoweroff", "/sbin/poweroff"}[n], Threshold: protection.Threshold{Trigger: "charge", Limit: 50 - 10*n}}}
		if !call(on)[name].Enabled || call(protection.Request{Action: protection.TurnOff, Names: []string{name}})[name].Enabled || !call(on)[name].Enabled {
			t.Fatal("switch")
		}
	}
	battery(t, "75")
	time.Sleep(8 * time.Second)
}
func battery(t *testing.T, percent string) {
	if os.WriteFile("/run/dummy/fixture.dev", []byte("ups.status: OB DISCHRG\nbattery.runtime: 600\nbattery.charge: "+percent+"\n"), 0600) != nil {
		t.Fatal("battery")
	}
}
