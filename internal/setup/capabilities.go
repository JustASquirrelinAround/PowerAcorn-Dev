package setup

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"slices"
	"strings"
	"time"
)

const Inspect = "capabilities"

var localID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

type Capabilities struct {
	Commands []string `json:"commands"`
	Settings []string `json:"settings"`
}

var listedCommands = []string{"test.battery.start.quick", "test.battery.start.deep", "test.battery.stop", "test.battery.start", "test.panel.start", "test.panel.stop", "beeper.enable", "beeper.disable", "beeper.mute", "beeper.toggle", "load.on", "load.off", "load.on.delay", "load.off.delay", "shutdown.return", "shutdown.stayoff", "shutdown.stop"}
var listedSettings = []string{"battery.charge.low", "battery.runtime.low", "input.transfer.low", "input.transfer.high", "input.sensitivity", "ups.delay.start", "ups.delay.shutdown", "ups.delay.reboot", "ups.start.auto", "ups.beeper.status", "ups.test.interval"}

func localCapabilities(ctx context.Context, id string) (*Capabilities, error) {
	c, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp4", "127.0.0.1:3493")
	if err != nil {
		return nil, err
	}
	defer c.Close()
	return inspectCapabilities(c, id)
}

func inspectCapabilities(conn net.Conn, id string) (*Capabilities, error) {
	invalid := errors.New("capability list unavailable")
	if !localID.MatchString(id) || conn.SetDeadline(time.Now().Add(2*time.Second)) != nil {
		return nil, invalid
	}
	scan := bufio.NewScanner(io.LimitReader(conn, 64<<10))
	scan.Buffer(make([]byte, 1024), 2048)
	list := func(kind string, allow []string) ([]string, error) {
		command := "LIST " + kind + " " + id
		if _, err := fmt.Fprintln(conn, command); err != nil || !scan.Scan() || scan.Text() != "BEGIN "+command {
			return nil, invalid
		}
		out := []string{}
		for range 257 {
			if !scan.Scan() {
				return nil, invalid
			}
			if scan.Text() == "END "+command {
				slices.Sort(out)
				return out, nil
			}
			row, ok := strings.CutPrefix(scan.Text(), kind+" "+id+" ")
			key, _, value := strings.Cut(row, " ")
			if !ok || key == "" || value != (kind == "RW") {
				return nil, invalid
			}
			if slices.Contains(allow, key) && !slices.Contains(out, key) {
				out = append(out, key)
			}
		}
		return nil, invalid
	}
	commands, err := list("CMD", listedCommands)
	if err != nil {
		return nil, err
	}
	settings, err := list("RW", listedSettings)
	if err != nil {
		return nil, err
	}
	return &Capabilities{commands, settings}, nil
}
