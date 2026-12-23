package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// Deliberately retain NUT, service accounts, credentials, saved state and the
// installed generation. No package manager or NUT service is involved.
func uninstall(ctx context.Context, args []string) error {
	if len(args) != 2 || args[1] != "--confirm" {
		return errors.New("removing PowerAcorn stops alerts and remote shutdowns. Switch devices off first. To keep NUT and saved settings and remove PowerAcorn, run poweracorn uninstall --confirm as root")
	}
	if os.Geteuid() != 0 {
		return errors.New("run the installed program as root")
	}
	exe, err := os.Stat("/proc/self/exe")
	if err != nil {
		return err
	}
	installed, err := os.Lstat("/usr/bin/poweracorn")
	if err != nil || !os.SameFile(exe, installed) {
		return errors.New("run /usr/bin/poweracorn uninstall --confirm")
	}
	lock, err := os.OpenFile("/run/poweracorn-install.lock", os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errors.New("another install is running")
	}
	// Check for a concurrent upgrade after acquiring the installer lock.
	installed, err = os.Lstat("/usr/bin/poweracorn")
	if err != nil || !os.SameFile(exe, installed) {
		return errors.New("installation changed. Retry with the installed program")
	}
	setup, err := lockCredentials("/var/lib/poweracorn-setup", true)
	if err != nil {
		return errors.New("could not lock UPS setup. Finish setup first")
	}
	defer setup.Close()
	run := func(args ...string) error {
		cmd := exec.CommandContext(ctx, "/usr/bin/systemctl", args...) // #nosec G204 -- fixed program and fixed PowerAcorn units only.
		cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
		cmd.Stderr = os.Stderr
		return cmd.Run()
	}
	if err := removeApplication("/", run); err != nil {
		return fmt.Errorf("removal incomplete. Check PowerAcorn services before retrying: %w", err)
	}
	fmt.Println("PowerAcorn removed. NUT and saved data remain. Reinstalling can resume previously enabled device shutdowns.")
	return nil
}

func removeApplication(root string, systemctl func(...string) error) error {
	for _, file := range []string{"var/lib/poweracorn-setup/pending-usb-setup.json", "var/lib/poweracorn-setup/pending-native", "etc/poweracorn-credentials/ssh-master.key.next", "etc/poweracorn-credentials/smtp-master.key.next"} {
		if _, err := os.Lstat(filepath.Join(root, file)); !os.IsNotExist(err) {
			return errors.New("finish setup, recovery or key rotation first")
		}
	}
	const folder = "etc/systemd/system"
	var units []string
	for _, unit := range []string{"poweracorn-certificate.timer", "poweracorn-web.service", "poweracorn-automation.service", "poweracorn-mail.service", "poweracorn-setup.service", "poweracorn-certificate.service"} {
		info, err := os.Lstat(filepath.Join(root, folder, unit))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("check %s before removal", unit)
		}
		units = append(units, unit)
	}
	for _, unit := range units {
		if err := systemctl("stop", unit); err != nil {
			return err
		}
		if unit != "poweracorn-certificate.service" {
			if err := systemctl("disable", unit); err != nil {
				return err
			}
		}
	}
	for _, unit := range units {
		if err := os.Remove(filepath.Join(root, folder, unit)); err != nil {
			return err
		}
	}
	if err := systemctl("daemon-reload"); err != nil {
		return err
	}
	return os.Remove(filepath.Join(root, "usr/bin/poweracorn"))
}
