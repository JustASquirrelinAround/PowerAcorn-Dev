package monitor

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"sync/atomic"
)

// Simulator serves only fixed read-only NUT replies over an in-memory pipe.
// Each connection represents one poll, so scripted scenarios need no wall clock.
type Simulator struct {
	Scenario string
	poll     atomic.Uint64
}

func (s *Simulator) Connect(context.Context) (net.Conn, error) {
	client, server := net.Pipe()
	phase := (s.poll.Add(1) - 1) % 5
	go func() {
		defer server.Close()
		if s.Scenario == "cycle" && phase == 3 {
			return
		}
		flags, charge, runtime := "OL", 100, 2400
		if s.Scenario == "cycle" {
			switch phase {
			case 1:
				flags, charge, runtime = "OB DISCHRG", 75, 1500
			case 2:
				flags, charge, runtime = "OB LB", 12, 180
			case 4:
				flags, charge, runtime = "OL CHRG", 15, 300
			}
		}
		scanner := bufio.NewScanner(server)
		for scanner.Scan() {
			switch scanner.Text() {
			case "LIST UPS":
				fmt.Fprint(server, "BEGIN LIST UPS\nUPS rack \"Rack UPS\"\nUPS network \"Network UPS\"\nEND LIST UPS\n")
			case "LIST VAR rack":
				volts := 230
				if s.Scenario == "cycle" && (phase == 1 || phase == 2) {
					volts = 0
				}
				reply(server, "rack", flags, charge, runtime, 32, volts)
			case "LIST VAR network":
				reply(server, "network", "OL", 100, 3600, 18, 230)
			default:
				fmt.Fprintln(server, "ERR UNKNOWN-COMMAND")
			}
		}
	}()
	return client, nil
}

func reply(c net.Conn, id, flags string, charge, runtime, load, volts int) {
	fmt.Fprintf(c, "BEGIN LIST VAR %[1]s\nVAR %[1]s ups.status %[2]q\nVAR %[1]s battery.charge \"%[3]d\"\nVAR %[1]s battery.runtime \"%[4]d\"\nVAR %[1]s ups.load \"%[5]d\"\nVAR %[1]s input.voltage \"%[6]d\"\n", id, flags, charge, runtime, load, volts)
	if id == "rack" {
		frequency := 50
		if volts == 0 {
			frequency = 0
		}
		fmt.Fprintf(c, "VAR rack input.frequency \"%d\"\n", frequency)
		fmt.Fprint(c, `VAR rack device.mfr "PowerAcorn Labs"
VAR rack ups.model "Rack UPS 1500"
VAR rack ups.firmware "2.4.1"
VAR rack driver.name "dummy-ups"
VAR rack input.voltage.nominal "230"
VAR rack input.transfer.low "195"
VAR rack input.transfer.high "258"
VAR rack output.voltage "231.6"
VAR rack output.current "1.4"
VAR rack output.frequency "50"
VAR rack ups.realpower "286"
VAR rack ups.power "320"
VAR rack ups.realpower.nominal "900"
VAR rack ups.power.nominal "1500"
VAR rack battery.voltage "26.8"
VAR rack battery.current "-2.1"
VAR rack battery.voltage.nominal "24"
VAR rack battery.charge.low "10"
VAR rack battery.runtime.low "120"
VAR rack battery.type "PbAc"
VAR rack ups.temperature "29.4"
VAR rack ups.beeper.status "enabled"
VAR rack ups.test.result "Done and passed"
`)
	} else if id == "network" {
		fmt.Fprintln(c, `VAR network output.frequency "50"`)
	}
	fmt.Fprintf(c, "END LIST VAR %s\n", id)
}
