package monitor

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

// Protocol reads the bounded subset of upsd used for monitoring.
type Protocol struct {
	Connect func(context.Context) (net.Conn, error)
}

const maxUPS = 64
const maxVariables = 256
const maxExchange = 512 << 10
const maxRuntimeSeconds = 1<<31 - 1

type driverError struct{ quality DeviceQuality }

func (e driverError) Error() string { return "NUT UPS readings unavailable: " + string(e.quality) }

func (p Protocol) Read(ctx context.Context) ([]Device, error) {
	return p.read(ctx, "")
}

func (p Protocol) read(ctx context.Context, only string) ([]Device, error) {
	conn, err := p.Connect(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if err = conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return nil, err
	}
	scan := bufio.NewScanner(io.LimitReader(conn, maxExchange))
	scan.Buffer(make([]byte, 1024), 2048)
	list := func(command, kind string, limit int) ([][]string, error) {
		if _, err := fmt.Fprintln(conn, "LIST "+command); err != nil {
			return nil, err
		}
		if !scan.Scan() {
			if err := scan.Err(); err != nil {
				return nil, err
			}
			return nil, errors.New("incomplete list header")
		}
		if scan.Text() != "BEGIN LIST "+command {
			switch scan.Text() {
			case "ERR DRIVER-NOT-CONNECTED":
				return nil, driverError{DriverDisconnected}
			case "ERR DATA-STALE":
				return nil, driverError{DeviceStale}
			case "ERR UNKNOWN-UPS":
				return nil, driverError{DeviceNotListed}
			}
			if kind == "VAR" && strings.HasPrefix(scan.Text(), "ERR ") {
				return nil, driverError{DeviceUnavailable}
			}
			return nil, errors.New("invalid list header")
		}
		var rows [][]string
		invalid := false
		for scan.Scan() {
			line := scan.Text()
			if line == "END LIST "+command {
				if invalid {
					return nil, driverError{DeviceUnavailable}
				}
				return rows, nil
			}
			if invalid {
				continue
			}
			fields := strings.SplitN(line, " ", 3)
			if kind == "VAR" && len(fields) == 3 && fields[0] == kind && len(rows) >= limit {
				// Keep scanning through END LIST for late measurements and
				// duplicate safety fields. Bound memory for vendor extensions.
				key, raw, ok := strings.Cut(fields[2], " ")
				if !ok || fields[1] != strings.TrimPrefix(command, "VAR ") || !strings.HasPrefix(raw, "\"") {
					invalid = true
					continue
				}
				if _, err := strconv.Unquote(raw); err != nil {
					invalid = true
					continue
				}
				if !reportedKey(key) {
					continue
				}
				if len(rows) < limit+64 {
					rows = append(rows, fields)
					continue
				}
			}
			if len(fields) != 3 || fields[0] != kind || len(rows) >= limit {
				// Drain only an exactly framed per-UPS response. The scanner
				// deadline and total exchange cap still apply to discarded rows.
				if kind == "VAR" {
					invalid = true
					continue
				}
				return nil, errors.New("invalid list row")
			}
			rows = append(rows, fields)
		}
		return nil, errors.New("incomplete list")
	}
	ups, err := list("UPS", "UPS", maxUPS)
	if err != nil {
		return nil, err
	}
	devices := []Device{}
	seen := map[string]bool{}
nextUPS:
	for _, row := range ups {
		id := row[1]
		if len(id) == 0 || len(id) > 64 || strings.Trim(id, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-") != "" || seen[id] {
			return nil, errors.New("invalid UPS id")
		}
		seen[id] = true
		if only != "" && id != only {
			continue
		}
		vars, err := list("VAR "+id, "VAR", maxVariables)
		if err != nil {
			var unavailable driverError
			if errors.As(err, &unavailable) && (unavailable.quality != DeviceUnavailable || len(ups) > 1) {
				devices = append(devices, Device{ID: id, State: "unknown", Quality: unavailable.quality})
				continue
			}
			return nil, err
		}
		d := Device{ID: id, State: "unknown"}
		keys := map[string]bool{}
		for _, v := range vars {
			key, raw, ok := strings.Cut(v[2], " ")
			if !ok || v[1] != id || keys[key] {
				if len(ups) == 1 {
					return nil, errors.New("ambiguous variable")
				}
				devices = append(devices, Device{ID: id, State: "unknown", Quality: DeviceUnavailable})
				continue nextUPS
			}
			keys[key] = true
			value, err := strconv.Unquote(raw)
			if err != nil || !strings.HasPrefix(raw, "\"") {
				if len(ups) == 1 {
					return nil, errors.New("invalid variable")
				}
				devices = append(devices, Device{ID: id, State: "unknown", Quality: DeviceUnavailable})
				continue nextUPS
			}
			switch key {
			case "ups.status":
				d.Flags = displayFlags(value)
				d.State = state(d.Flags)
			case "ups.load", "input.voltage":
				n, ok := numericReading(value, 0)
				if !ok {
					continue
				}
				if key == "ups.load" {
					d.Load = &n
				} else {
					d.Voltage = &n
				}
			case "battery.charge", "battery.runtime":
				n, ok := numericReading(value, 0)
				if !ok || n > maxRuntimeSeconds {
					continue
				}
				// Round down so fractional readings cannot overstate charge or runtime.
				whole := int(n)
				if key == "battery.charge" {
					if n <= 100 {
						d.Charge = &whole
					}
				} else {
					d.Runtime = &whole
				}
			default:
				d.addReportedVariable(key, value)
			}
		}
		devices = append(devices, d)
	}
	return devices, nil
}
