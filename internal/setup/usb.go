package setup

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Bound both the privileged transaction and the amount of live verification
// that must complete within the helper deadline.
const MaxUSB = 4
const serialPattern = "[A-Za-z0-9_-]{1,64}"

var serialValue = regexp.MustCompile("^" + serialPattern + "$")
var portName = regexp.MustCompile(`^[0-9]{1,3}-[0-9]{1,3}(\.[0-9]{1,3}){0,6}$`)
var selectionKey = []byte(rand.Text())
var selectionFormat = regexp.MustCompile(`^[a-f0-9]{4}:[a-f0-9]{4}(:[a-f0-9]{32})?$`)

func ValidSelection(id string) bool { return selectionFormat.MatchString(id) }

func ValidPoll(value string) bool {
	return value == "" || value == "1" || value == "2" || value == "3" || value == "5"
}

type usbDriver struct {
	Poll    string `json:"poll,omitempty"`
	QX      bool   `json:"qx,omitempty"`
	ID      string `json:"id"`
	Vendor  string `json:"vendor"`
	Product string `json:"product"`
	Serial  string `json:"serial,omitempty"`
}
type usbPlan []usbDriver

// Match exact USB pairs in the Debian NUT 2.8.1 device rules. Do not
// generalize these matches to unrelated products from the same vendor.
func qxPair(vendor, product string) bool {
	switch vendor + ":" + product {
	case "0665:5161", "06da:0002", "06da:0003", "06da:0004", "06da:0005", "06da:0201", "06da:0601":
		return true
	}
	return false
}

func (d usbDriver) driverName() string {
	if d.QX {
		return "nutdrv_qx"
	}
	return "usbhid-ups"
}

func (d usbDriver) supported() bool {
	if d.QX {
		return qxPair(d.Vendor, d.Product)
	}
	switch d.Vendor {
	case "0665":
		return false
	case "0d9f":
		return slices.Contains([]string{"0001", "0004", "00a2", "00a3", "00a4", "00a5", "00a6"}, d.Product)
	case "03f0":
		return slices.Contains([]string{"1f06", "1f08", "1f09", "1f0a", "1fe0", "1fe1"}, d.Product)
	}
	return vendors[d.Vendor] != "" && hexID.MatchString(d.Product)
}

func (p usbPlan) ids() []string {
	ids := make([]string, len(p))
	for i, d := range p {
		ids[i] = d.ID
	}
	return ids
}

func (p usbPlan) units() []string {
	units := make([]string, len(p))
	for i, d := range p {
		units[i] = driverUnit(d.ID)
	}
	return units
}

func (p usbPlan) valid() bool {
	if len(p) < 1 || len(p) > MaxUSB {
		return false
	}
	for i, d := range p {
		if !ValidPoll(d.Poll) || !(generatedID.MatchString(d.ID) || (i == 0 && d.ID == legacyIdentifier)) || !d.supported() || (d.Serial != "" && !serialValue.MatchString(d.Serial)) {
			return false
		}
		for _, prev := range p[:i] {
			if prev.ID == d.ID || (prev.Vendor == d.Vendor && prev.Product == d.Product && (prev.Serial == "" || d.Serial == "" || strings.EqualFold(prev.Serial, d.Serial))) {
				return false
			}
		}
	}
	return true
}

type discovery struct {
	devices   []Device
	drivers   map[string]usbDriver
	ambiguous bool
}

// Only the helper resolves selection tokens into driver settings. Serial
// numbers remain local, and a restarted helper invalidates old serial tokens.
func (s Service) discover() discovery {
	type candidate struct {
		port, pair string
		driver     usbDriver
	}
	var found []candidate
	counts := map[string]int{}
	serials := map[string]bool{}
	blocked := map[string]bool{}
	entries, _ := os.ReadDir(s.USB)
	for _, entry := range entries {
		port := entry.Name()
		if !portName.MatchString(port) {
			continue
		}
		dir := filepath.Join(s.USB, port)
		vendor, product := attribute(dir, "idVendor"), attribute(dir, "idProduct")
		driver := usbDriver{Vendor: vendor, Product: product, QX: qxPair(vendor, product)}
		if !driver.supported() {
			continue
		}
		for _, child := range entries {
			if !strings.HasPrefix(child.Name(), port+":") || (!driver.QX && attribute(filepath.Join(s.USB, child.Name()), "bInterfaceClass") != "03") {
				continue
			}
			pair := vendor + ":" + product
			serial := attribute(dir, "serial")
			counts[pair]++
			serialKey := pair + ":" + strings.ToLower(serial)
			if !serialValue.MatchString(serial) || serials[serialKey] {
				blocked[pair] = true
			}
			serials[serialKey] = true
			driver.Serial = serial
			found = append(found, candidate{port, pair, driver})
			break
		}
	}
	scan := discovery{drivers: map[string]usbDriver{}}
	for _, c := range found {
		d := c.driver
		id := c.pair
		label := vendors[d.Vendor] + " USB UPS (" + id + ")"
		if counts[c.pair] > 1 {
			if blocked[c.pair] {
				scan.ambiguous = true
				continue
			}
			mac := hmac.New(sha256.New, selectionKey)
			fmt.Fprintf(mac, "%s:%s:%s", id, c.port, d.Serial)
			id += fmt.Sprintf(":%x", mac.Sum(nil)[:16])
			label += " · USB " + c.port
		} else {
			d.Serial = ""
		}
		if d.QX {
			label += " · nutdrv_qx"
		}
		scan.devices = append(scan.devices, Device{ID: id, Label: label, Driver: d.driverName()})
		scan.drivers[id] = d
	}
	return scan
}

func (scan discovery) selectPlan(keys []string) usbPlan {
	if len(keys) < 1 || len(keys) > MaxUSB {
		return nil
	}
	plan := make(usbPlan, len(keys))
	for i, key := range keys {
		driver, ok := scan.drivers[key]
		if !ok || slices.Contains(keys[:i], key) {
			return nil
		}
		plan[i] = driver
	}
	return plan
}

func (s Service) verified(ctx context.Context, plan usbPlan, utility bool) bool {
	snap, err := s.ReadUPS(ctx, plan.ids())
	if err != nil || ctx.Err() != nil || snap.Source != "nut" || snap.Quality != "fresh" || len(snap.Devices) != len(plan) {
		return false
	}
	for _, d := range plan {
		matched := false
		for _, device := range snap.Devices {
			if device.ID != d.ID {
				continue
			}
			power := device.VerifiedPower()
			if power == "" || (utility && power != "online") {
				return false
			}
			matched = true
		}
		if !matched {
			return false
		}
	}
	return true
}
