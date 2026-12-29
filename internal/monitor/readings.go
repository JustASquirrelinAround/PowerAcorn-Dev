package monitor

import (
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

func numericReading(value string, minimum float64) (float64, bool) {
	n, err := strconv.ParseFloat(value, 64)
	return n, err == nil && n >= minimum && !math.IsInf(n, 0)
}

func detailKey(key string) bool {
	switch key {
	case "ups.mfr", "ups.model", "device.mfr", "device.model", "ups.firmware", "driver.name", "driver.version", "driver.version.internal", "driver.version.data", "battery.type", "ups.beeper.status", "ups.test.result":
		return true
	}
	return false
}

func reportedKey(key string) bool {
	switch key {
	case "ups.status", "ups.load", "input.voltage", "battery.charge", "battery.runtime":
		return true
	}
	return key == "ups.delay.start" || key == "ups.delay.shutdown" || detailKey(key) || electricalReading(key, 0)
}

// Publish a fixed set of useful fields from LIST VAR. Driver parameters and other variables stay private.
func (d *Device) addReportedVariable(key, value string) {
	switch {
	case key == "ups.delay.start" || key == "ups.delay.shutdown":
		if _, err := strconv.ParseUint(value, 10, 31); err != nil {
			return
		}
		if d.Details == nil {
			d.Details = make(map[string]string)
		}
		d.Details[key] = value
	case detailKey(key):
		value = strings.TrimSpace(value)
		if value == "" || len(value) > 48 || !utf8.ValidString(value) ||
			strings.ContainsFunc(value, func(r rune) bool { return !unicode.IsPrint(r) }) {
			return
		}
		if key == "ups.beeper.status" && value != "enabled" && value != "disabled" && value != "muted" {
			return
		}
		if d.Details == nil {
			d.Details = make(map[string]string)
		}
		if suffix, generic := strings.CutPrefix(key, "device."); generic {
			key = "ups." + suffix
			if d.Details[key] != "" {
				return
			}
		}
		d.Details[key] = value
	default:
		n, err := strconv.ParseFloat(value, 64)
		if err != nil || !electricalReading(key, n) {
			return
		}
		if d.Readings == nil {
			d.Readings = make(map[string]float64)
		}
		d.Readings[key] = n
	}
}

func electricalReading(key string, value float64) bool {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return false
	}
	switch key {
	case "input.frequency", "input.voltage.nominal", "input.transfer.low", "input.transfer.high", "input.current", "input.current.nominal",
		"output.voltage", "output.voltage.nominal", "output.frequency", "output.current", "output.current.nominal",
		"ups.realpower", "ups.realpower.nominal", "ups.power", "ups.power.nominal",
		"battery.voltage", "battery.voltage.nominal", "battery.runtime.low":
		return value >= 0
	case "battery.charge.low", "battery.charge.warning":
		return value >= 0 && value <= 100
	case "ups.temperature", "battery.temperature":
		return value >= -273.15
	case "battery.current":
		return true
	}
	return false
}

// ElectricalReadings exposes only the approved measurements to read-only guests.
func ElectricalReadings(readings map[string]float64) map[string]float64 {
	if len(readings) == 0 {
		return nil
	}
	result := make(map[string]float64, len(readings))
	for key, value := range readings {
		if electricalReading(key, value) {
			result[key] = value
		}
	}
	return result
}

// Accept bounded status tokens, including newer NUT codes, without publishing arbitrary text.
func displayFlags(value string) string {
	if len(value) > 96 {
		return ""
	}
	flags := strings.FieldsFunc(value, func(r rune) bool { return r == ' ' })
	for _, flag := range flags {
		if len(flag) > 16 || flag[0] < 'A' || flag[0] > 'Z' || strings.ContainsFunc(flag, func(r rune) bool {
			return (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' && r != '-'
		}) {
			return ""
		}
	}
	return strings.Join(flags, " ")
}
