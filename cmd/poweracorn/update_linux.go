package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	"poweracorn/internal/buildinfo"
	"poweracorn/internal/ipc"
	"poweracorn/internal/monitor"
	"poweracorn/internal/updates"
	"poweracorn/internal/web"
)

func checkUpdatePower(ctx context.Context) error {
	account, err := uid("poweracorn-automation")
	if err != nil || account == 0 {
		return errors.New("cannot find the PowerAcorn automation account")
	}
	sample, err := ipc.UpdatePower(ctx, ipc.Socket, account)
	if err != nil {
		return errors.New("cannot check UPS power. Check poweracorn-automation.service and try again")
	}
	return utilityPower(sample, time.Now())
}

func utilityPower(sample monitor.Snapshot, now time.Time) error {
	age := now.Sub(sample.Sampled)
	if sample.Source != "nut" || sample.Quality != "fresh" || age < 0 || age > 10*time.Second || len(sample.Devices) == 0 {
		return errors.New("update paused. Check that the UPS monitor has fresh readings and try again")
	}
	for _, device := range sample.Devices {
		if device.State == "on battery" {
			return errors.New("update paused. A UPS is on battery. Wait for utility power to return")
		}
		if device.ObservationPower() != "online" {
			return errors.New("update paused. Confirm all UPS devices are online in the monitor")
		}
	}
	return nil
}

type updater struct {
	check   func(context.Context) (updates.Release, error)
	power   func(context.Context) error
	stage   func(context.Context, string, string, string) error
	install func(string, string, io.Writer) error
}

func updateInstalled(ctx context.Context) error {
	if os.Geteuid() != 0 {
		return errors.New("run sudo poweracorn -up to update")
	}
	current := buildinfo.Version()
	if _, err := os.Stat("/etc/poweracorn-generation"); err != nil || strings.Contains(current, "-dev") {
		return errors.New("use the public installer first. This command updates signed installations")
	}
	beta, err := web.BetaUpdates(webStateDir, current)
	if err != nil {
		return errors.New("could not read update settings. Check Settings → About before updating")
	}
	u := updater{
		check: func(ctx context.Context) (updates.Release, error) { return updates.Check(ctx, nil, current, beta, "") },
		power: checkUpdatePower, stage: updates.Stage, install: installUpdate,
	}
	return u.run(ctx, current, os.Stdout)
}

func (u updater) run(ctx context.Context, current string, out io.Writer) error {
	fmt.Fprintf(out, "PowerAcorn update\n\nInstalled version  %s\nChecking GitHub…\n", current)
	release, err := u.check(ctx)
	if err != nil {
		return err
	}
	if release.Tag == "" {
		fmt.Fprintln(out, "No stable release is available yet. You can include beta versions in Settings → About.")
		return nil
	}
	if !updates.Newer(current, release.Tag) {
		fmt.Fprintln(out, "PowerAcorn is up to date.")
		return nil
	}
	fmt.Fprintf(out, "Available version  %s\nChecking UPS power…\n", release.Tag)
	if err = u.power(ctx); err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "poweracorn-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	fmt.Fprintf(out, "Downloading and verifying the signed Linux %s update…\n", runtime.GOARCH)
	if err = u.stage(ctx, dir, release.Tag, runtime.GOARCH); err != nil {
		return err
	}
	if err = u.power(ctx); err != nil {
		return err
	}
	if err = u.install(dir, release.Tag, out); err != nil {
		return err
	}
	fmt.Fprintf(out, "PowerAcorn updated to %s. Refresh the dashboard.\n", release.Tag)
	return nil
}

var signedBuild = regexp.MustCompile(`(?m)^PowerAcorn build ([1-9][0-9]{0,8}) \([0-9a-f]{40}\)$`)

func installUpdate(dir, tag string, out io.Writer) error {
	// The installer is authenticated by Stage. Run in a private directory,
	// with no inherited shell startup files, and check the signed manifest first.
	command := func(args ...string) *exec.Cmd {
		cmd := exec.Command("/bin/bash", append([]string{"./install-bundle.sh"}, args...)...) // #nosec G204 -- Fixed verified installer, no user-supplied arguments.
		cmd.Dir = dir
		cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "HOME=/root", "POWERACORN_UPDATE=1"}
		cmd.Stderr = out
		return cmd
	}
	report, err := command("--verify-only").Output()
	if err != nil {
		return errors.New("could not verify the signed update")
	}
	match := signedBuild.FindSubmatch(report)
	_, generation, preview := strings.Cut(tag, "-preview.")
	if match == nil || (preview && generation != string(match[1])) {
		return errors.New("signed build does not match the selected release")
	}
	cmd := command()
	cmd.Stdout = out
	if err = cmd.Run(); err != nil {
		return errors.New("update failed. Review the installer output above and check PowerAcorn service status")
	}
	return nil
}
