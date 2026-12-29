package relay

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"poweracorn/ui"
)

//go:embed message.html
var messageHTML string

var notification = template.Must(template.New("notification").Parse(messageHTML))

type eventCopy struct {
	Category, Title, Summary, Accent string
}

const (
	mint  = "#5edbb5"
	amber = "#ffbf57"
	coral = "#ff8479"
)

var descriptions = map[string]eventCopy{
	"device_unreachable":        {"Network status", "Device unreachable", "PowerAcorn received no reply to three consecutive checks. Check power and network access.", amber},
	"device_back_online":        {"Network status", "Device back online", "The device is answering network checks again.", mint},
	"devices_recovered":         {"Power restored", "All protected devices reachable", "Every enabled SSH device on this UPS responded after power returned.", mint},
	"devices_still_unreachable": {"Power restored", "Devices still unreachable", "Check these devices and their network connection. A missing reply doesn't prove a device is off.", amber},
	"recovery_scheduled":        {"Power recovery", "Power recovery scheduled", "If utility power stays stable, NUT will shut down this server and request a restart of the UPS output.", amber},
	"recovery_requested":        {"Power recovery", "Power recovery requested", "Check that the UPS and connected devices restart. This request does not confirm that power cycled.", amber},
	"recovery_cancelled":        {"Power recovery", "Power recovery canceled", "The pending restart of the UPS output was canceled.", amber},
	"recovery_failed":           {"Power recovery", "Power recovery needs attention", "Check the UPS and restart any devices that stayed off.", coral},
	"shutdown_completed":        {"Device shutdown", "Shutdown command accepted", "The device accepted the command and returned success. This does not confirm power is off.", mint},
	"shutdown_failed":           {"Device shutdown", "Shutdown failed", "Check the device and its SSH connection under Shutdown → Other devices.", coral},
	"shutdown_uncertain":        {"Device shutdown", "Shutdown sent, couldn't confirm", "Check the device directly. PowerAcorn will not repeat the command during this outage.", amber},
	"battery_review":            {"Battery service", "Battery review due", "Check the battery and the manufacturer’s advice. Update its service dates under UPS devices.", amber},
	"battery_test":              {"Battery service", "UPS self-test result", "The UPS reported a different self-test status. Check the result under History.", mint},
	"test":                      {"Test email", "Email delivery confirmed", "Your SMTP relay delivered this test message through the same route PowerAcorn uses for UPS alerts.", mint},
	"power_unstable":            {"Power alert", "Power switching repeatedly", "The UPS switched power sources repeatedly. Check live readings. Recovery requires 30 seconds of steady utility power.", amber},
	"on_battery":                {"Power alert", "Switched to battery", "The UPS switched to battery power. Check the remaining runtime and utility supply.", amber},
	"low_battery":               {"Battery alert", "Low battery", "The UPS reported a low battery. Check the remaining runtime and the status of connected equipment.", coral},
	"utility_restored":          {"Recovery", "Utility power restored", "The UPS reported that it was back on utility power.", mint},
	"communication_lost":        {"Connection alert", "NUT communication lost", "PowerAcorn stopped receiving current readings. Check the connection before relying on the last reported values.", amber},
	"communication_restored":    {"Recovery", "NUT communication restored", "PowerAcorn started receiving readings again.", mint},
	"device_added":              {"Inventory", "UPS detected", "The UPS appeared in the local NUT device list.", mint},
	"device_removed":            {"Inventory", "UPS no longer listed", "The UPS disappeared from the local NUT device list. Check the driver and connection.", amber},
	"replace_battery_reported":  {"Battery alert", "Battery replacement requested", "The UPS reported a replace-battery warning. Review the battery service history and manufacturer guidance.", amber},
	"replace_battery_cleared":   {"Recovery", "Battery warning cleared", "The UPS stopped reporting the replace-battery warning.", mint},
	"overload_reported":         {"Load alert", "UPS overload", "The UPS reported an overload. Check the power demand of connected equipment.", coral},
	"overload_cleared":          {"Recovery", "Overload cleared", "The UPS stopped reporting an overload.", mint},
	"bypass_entered":            {"Power alert", "UPS entered bypass mode", "Battery backup may be unavailable in bypass mode. Check the UPS status.", amber},
	"bypass_left":               {"Power update", "UPS left bypass mode", "The UPS stopped reporting bypass mode.", mint},
	"alarm_reported":            {"UPS alert", "UPS alarm reported", "Check the UPS monitor and the device for details about the alarm.", coral},
	"alarm_cleared":             {"Recovery", "UPS alarm cleared", "The UPS stopped reporting the alarm.", mint},
	"forced_shutdown_reported":  {"Shutdown alert", "NUT signaled forced shutdown", "NUT reported its forced shutdown flag. Check the status of protected equipment.", coral},
	"forced_shutdown_cleared":   {"Power update", "Shutdown signal cleared", "NUT stopped reporting its forced shutdown flag.", mint},
}

type detail struct{ Label, Value string }
type emailView struct {
	eventCopy
	LogoID                    string
	Details, Readings, Minima []detail
	Gap, Test                 bool
}

func duration(seconds int) string {
	h, m, s := seconds/3600, seconds/60%60, seconds%60
	var values []string
	if h > 0 {
		values = append(values, fmt.Sprintf("%d h", h))
	}
	if m > 0 {
		values = append(values, fmt.Sprintf("%d min", m))
	}
	if s > 0 || seconds == 0 {
		values = append(values, fmt.Sprintf("%d s", s))
	}
	return strings.Join(values, " ")
}

func measurements(charge, runtime *int) []detail {
	var rows []detail
	if charge != nil {
		rows = append(rows, detail{"Battery charge", fmt.Sprintf("%d%%", *charge)})
	}
	if runtime != nil {
		rows = append(rows, detail{"Estimated runtime", duration(*runtime)})
	}
	return rows
}

func (c Config) view(m Message) emailView {
	info, ok := descriptions[m.Kind]
	if !ok {
		info = eventCopy{"UPS event", "Power event recorded", strings.ReplaceAll(m.Kind, "_", " "), amber}
	}
	v := emailView{eventCopy: info, LogoID: "mark-" + m.ID + "@poweracorn.local", Test: m.Kind == "test"}
	at := m.At.UTC().Format("2 Jan 2006 · 15:04:05 UTC")
	if v.Test {
		v.Details = []detail{{"From", c.from}, {"To", c.to}, {"Requested", at}}
		return v
	}
	source := "Local NUT server"
	if m.Device != "" {
		// Make control characters visible even in mail clients that strip styles.
		quoted := strconv.Quote(m.Device)
		source = quoted[1 : len(quoted)-1]
	}
	v.Details = []detail{{"Source", source}, {"Recorded", at}}
	if m.Target != "" {
		v.Details = append(v.Details, detail{"Device", m.Target})
	}
	if m.Detail != "" {
		v.Details = append(v.Details, detail{"Details", m.Detail})
	}
	v.Readings = measurements(m.Charge, m.Runtime)
	if m.Kind == "utility_restored" {
		v.Minima = measurements(m.MinCharge, m.MinRuntime)
		v.Gap = m.Interrupted
	}
	return v
}

func (c Config) plainText(m Message, v emailView) string {
	if v.Test {
		return fmt.Sprintf("PowerAcorn test message\r\n\r\n%s\r\nFrom: %s\r\nTo: %s\r\nRequested: %s\r\n", v.Summary, c.from, c.to, m.At.UTC().Format(time.RFC3339))
	}
	source := "Local NUT server"
	if m.Device != "" {
		source = fmt.Sprintf("UPS %q", m.Device)
	}
	if m.Target != "" {
		source += fmt.Sprintf("\r\nDevice: %q", m.Target)
	}
	if m.Detail != "" {
		source += fmt.Sprintf("\r\nDetails: %q", m.Detail)
	}
	return fmt.Sprintf("%s\r\n%s\r\n%s\r\nObserved: %s\r\n%s", v.Title, source, v.Summary, m.At.UTC().Format(time.RFC3339), m.readings())
}

func textPart(w *multipart.Writer, format, text string) error {
	part, err := w.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {format + "; charset=utf-8"},
		"Content-Transfer-Encoding": {"quoted-printable"},
	})
	if err != nil {
		return err
	}
	enc := quotedprintable.NewWriter(part)
	if _, err = io.WriteString(enc, text); err != nil {
		return err
	}
	return enc.Close()
}

func logoPart(w *multipart.Writer, id string) error {
	part, err := w.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {"image/png"},
		"Content-ID":                {"<" + id + ">"},
		"Content-Disposition":       {"inline"},
		"Content-Transfer-Encoding": {"base64"},
	})
	if err != nil {
		return err
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(ui.PowerMarkPNG()))
	for len(encoded) > 0 {
		n := min(76, len(encoded))
		if _, err = io.WriteString(part, encoded[:n]+"\r\n"); err != nil {
			return err
		}
		encoded = encoded[n:]
	}
	return nil
}

// Render the complete MIME tree before starting the SMTP envelope. A template
// error must never result in a partially submitted message.
func (c Config) render(m Message) ([]byte, error) {
	if !validAddress(c.from) || !validAddress(c.to) || !safeEvent.MatchString(m.Kind) || !safeID.MatchString(m.ID) || len(m.Device) > 128 || len(m.Target) > 256 || len(m.Detail) > 256 {
		return nil, errors.New("invalid mail fields")
	}
	subject := strings.ReplaceAll(m.Kind, "_", " ")
	if m.Kind == "shutdown_completed" {
		// Use the dashboard wording in both MIME parts without changing the stored event.
		subject = descriptions[m.Kind].Title
		m.Detail = strings.Replace(m.Detail, "Shutdown command completed.", subject+".", 1)
	}
	v := c.view(m)
	if strings.HasPrefix(m.Kind, "shutdown_") && strings.HasPrefix(m.Detail, "Manual test · ") {
		subject = "Manual test - " + subject
		v.Category = "Manual shutdown test"
		if m.Kind == "shutdown_uncertain" {
			v.Summary = "Check the device directly. PowerAcorn won’t retry this test."
		}
	}
	var html strings.Builder
	if err := notification.Execute(&html, v); err != nil {
		return nil, err
	}
	var raw bytes.Buffer
	alternatives := multipart.NewWriter(&raw)
	fmt.Fprintf(&raw, "From: %s\r\nTo: %s\r\nDate: %s\r\nMessage-ID: <%s@poweracorn.local>\r\n"+
		"Subject: PowerAcorn - %s\r\nMIME-Version: 1.0\r\n"+
		"Content-Type: multipart/alternative; boundary=\"%s\"\r\n\r\n",
		c.from, c.to, m.At.UTC().Format(time.RFC1123Z), m.ID, subject, alternatives.Boundary())
	if err := textPart(alternatives, "text/plain", c.plainText(m, v)); err != nil {
		return nil, err
	}
	var rich bytes.Buffer
	related := multipart.NewWriter(&rich)
	if err := textPart(related, "text/html", html.String()); err != nil {
		return nil, err
	}
	if err := logoPart(related, v.LogoID); err != nil {
		return nil, err
	}
	if err := related.Close(); err != nil {
		return nil, err
	}
	contentType := mime.FormatMediaType("multipart/related", map[string]string{"type": "text/html", "boundary": related.Boundary()})
	part, err := alternatives.CreatePart(textproto.MIMEHeader{"Content-Type": {contentType}})
	if err != nil {
		return nil, err
	}
	if _, err = rich.WriteTo(part); err != nil {
		return nil, err
	}
	if err = alternatives.Close(); err != nil {
		return nil, err
	}
	return raw.Bytes(), nil
}
