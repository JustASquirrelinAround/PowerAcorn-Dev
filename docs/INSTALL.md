# Install PowerAcorn

Use the [release installation guide](https://github.com/JustASquirrelinAround/PowerAcorn/blob/main/INSTALL.md) for a signed download, or [connect your first UPS](QUICKSTART.md) if PowerAcorn is already installed. This reference covers host requirements, signed downloads, configuration and recovery.

## Install

On a 64-bit Linux server with systemd, run this in a terminal. Check [host requirements](#host-requirements) for supported packages and NUT versions.

```sh
curl -qfsS https://raw.githubusercontent.com/JustASquirrelinAround/PowerAcorn/main/install.sh | bash
```

Choose a dashboard password and open the HTTPS address printed by the installer. [Connect your UPS](QUICKSTART.md) or [troubleshoot access](#check-access-from-another-device). To update an existing installation, run `sudo poweracorn -up` on stable utility power. Omit `sudo` as root.

[Forgot your password?](#recover-a-forgotten-password) · [Setup interrupted](#recover-interrupted-setup) · [Move to another server](#backups-and-integrations) · [Upgrade recovery](#upgrade-recovery)

The public installer needs no GitHub credentials. It uses the latest published beta until a stable release is available. Append `-s -- --verify-only` after `bash` to verify the download without installing. See [Upgrade PowerAcorn](https://github.com/JustASquirrelinAround/PowerAcorn/blob/main/INSTALL.md#upgrade-poweracorn) before updating.

For a manual installation, download the installer and matching signed archive from the [same release](https://github.com/JustASquirrelinAround/PowerAcorn/releases). Follow the [verification instructions](https://github.com/JustASquirrelinAround/PowerAcorn/blob/main/INSTALL.md#verify-and-install) before running the installer. The copy of `install-bundle.sh` at the root of this source tree is a packaging template.

## Known limits

- Keep PowerAcorn on your private network. Anyone who can reach the monitor can see readings until you [require sign-in](#require-sign-in-for-ups-readings).
- Guided setup handles up to four supported USB devices. Identical models need distinct serials. Native server setup handles one local supply. Trace the server’s power cord before choosing it. Selecting a different UPS on the monitor never changes that rule.
- An SSH login or permission check can’t confirm the device will power off. Review the [hardware reports](COMPATIBILITY.md) and test your exact model and software version.
- Give other devices time to finish before the PowerAcorn server and any router or switch they depend on shut down. When you choose two conditions for one device, either can start its shutdown. A reply to a network check doesn’t mean the device has finished starting up. Set automatic startup on the device itself.
- Back up NUT separately. A settings export leaves out passwords, API tokens, history and email delivery settings.

## Date and time

USB setup offers the same controls as **Settings → Preferences → Date and time**. During **Remember these UPS devices**, these controls appear only when the saved device list is empty and this browser has no saved format. Leave either setting on **Browser default** to follow your locale. Choose a 12-hour or 24-hour clock and check the example before leaving the page. Available date formats are DD/MM/YYYY, MM/DD/YYYY, YYYY-MM-DD, DD.MM.YYYY and DD-MM-YYYY.

Changes apply immediately to this browser profile at this address, including its signed-out monitor. Other devices and the separate HTTP address have their own preferences. Events use the browser’s time zone. Battery dates stay on the day you entered. The date picker follows your device settings. CSV timestamps remain in UTC. If local storage is blocked, the choices last until reload.

## Host requirements

Use a conventional, writable systemd installation on x86-64 or ARM64. The installer uses `uname -m` and `getconf LONG_BIT` to choose a download. Use Bash, curl, OpenSSL, awk, tar and gzip. Run as root or use an account with sudo. The installer uses the host’s repositories for missing packages.

| Distribution | Package manager | NUT packages | Configuration |
| --- | --- | --- | --- |
| Debian, Ubuntu, Raspberry Pi OS, DietPi | APT | `nut-server`, `nut-client` | `/etc/nut` |
| Fedora | DNF | `nut`, `nut-client` | `/etc/ups` |
| RHEL, Rocky Linux, AlmaLinux | DNF | `nut`, `nut-client` | `/etc/ups` |
| Arch Linux | Pacman | `nut` | `/etc/nut` |
| openSUSE Leap and Tumbleweed | Zypper | `nut` | `/etc/ups` |

NUT 2.8.0 or later is required. A stock Debian 11 or Ubuntu 22.04 installation with NUT 2.7.4 needs an OS or package upgrade first. On Enterprise Linux, enable [EPEL and its prerequisites](https://docs.fedoraproject.org/en-US/epel/getting-started/) if your repositories lack NUT. On Arch, complete any pending full system update before installing. PowerAcorn never enables additional repositories or refreshes the Arch package database on its own. Immutable installations such as Fedora Silverblue and openSUSE MicroOS are outside this installer’s scope.

When no NUT package or configuration is present, the installer checks the newly installed RPM files against their package digests. It can disable the openSUSE sample `myups` driver and example logins or repair the NUT group on Enterprise Linux. It saves the originals under `/etc/.poweracorn-nut-original.*/original`. If NUT is already installed, review any package examples yourself before using USB setup. Existing monitors and configurations stay in place.

PowerAcorn checks whether systemd can load `nut.target`, `nut-server.service`, `nut-monitor.service` and an instance of `nut-driver@.service`. These checks never start a driver or change a unit. Disabled units can pass. If a unit is masked, review why before making changes. If packages were missing, PowerAcorn checks the layout after package installation and before deploying its own services.

| Host | Recorded evidence |
| --- | --- |
| Debian 12 amd64 | NUT 2.8.0 native protection fixture |
| Debian 13 amd64 and arm64 | NUT 2.8.1 native protection fixture |
| Debian 13, Ubuntu 24.04, Fedora 43, Arch Linux, Rocky Linux 9, AlmaLinux 10, openSUSE Leap 16.0 and Tumbleweed | [Build 30 amd64 systemd guest checks](https://github.com/JustASquirrelinAround/PowerAcorn-Dev/actions/runs/51471688552) passed for package layout, signed installation, update, reinstall and removal |
| RHEL | DNF selection tested with a fixture. Enterprise Linux guests used Rocky Linux and AlmaLinux with EPEL |
| Raspberry Pi OS, DietPi | Package selection only |

The [Debian fixtures](TESTING.md) exercise native protection with a dummy UPS. The installer guests use a local release mirror, a simulated UPS and the runner kernel. Physical USB devices and SELinux enforcement still need separate checks.

### First startup

The script prompts for the administrator password without echoing it. It installs missing NUT packages through the system package manager, creates the PowerAcorn service accounts, and starts the web and monitoring services. Repeat runs preserve the password and TLS identity. The initial password verifier and TLS private key are stored in `/etc/poweracorn` with root ownership and restricted access for the web service.

Open one of the HTTPS addresses printed by the installer from a browser on your network. For example, if the host IP is `192.168.1.42`, open `https://192.168.1.42/`. Include `https://` when entering the address. The web service listens on TCP port 443 on all IPv4 interfaces. If the address is unreachable, check that the client can reach the host and that your firewall allows TCP port 443.

To move an existing installation from port 8443, rerun the updated installer. Use the new address for bookmarks, monitoring tools, and firewall rules. If another service already listens on TCP port 443, the installer stops before replacing PowerAcorn’s services. Free that port before retrying.

Your browser may show a warning because PowerAcorn creates its own certificate. Only sign in on a network you trust. The page opens in read-only mode by default. Anyone who can reach this address can view current power state, battery charge, estimated runtime, load, and any voltage, current, frequency, wattage, or temperature readings the driver supplies. Entries appear as numbered UPSes. Select **Sign in** to see named devices, device details, history, and settings.

Select **Theme** in the header to follow your system or choose **Light** or **Dark**. On phones, tap the monitor, sun or moon icon. The choice is local to this browser and address. HTTP and HTTPS remember separate choices. With browser storage disabled the change lasts until you reload.

The self-signed certificate lasts one year. The installer enables `poweracorn-certificate.timer`. It checks about two minutes after boot and hourly for changes to the Linux host name, network IPv4 and stable global unicast IPv6 addresses, or 30 days or less of certificate validity. The web service checks for a same-key replacement each minute. It updates the accepted HTTPS addresses without signing users out. A machine without a usable network IPv4 address retains the previous certificate.

If the certificate fails to renew, check `systemctl status poweracorn-certificate.timer` and `journalctl -u poweracorn-certificate.service` for problems. To check immediately after changing addresses, run `sudo systemctl start poweracorn-certificate.service` and allow a minute for the web service to load the certificate. The optional HTTP monitor stays bound to the separately selected address.

## Unattended installation

From a root shell, use the private helper with a root-owned private script or token file and a separate protected password stream. Supply a single LF- or CRLF-terminated password of 12 to 256 bytes. For example, if a secret manager already mounts a file readable only by root, run

```sh
bash install-preview.sh --password-stdin < /run/secrets/poweracorn-initial
```

For a locally verified bundle directory, use the development checkout’s `install-bundle.sh` with the same option before the directory and trusted public key. On Debian-based systems this also selects the noninteractive APT frontend. It cannot be combined with `--verify-only`. On upgrades the existing account retains its password. Keep passwords out of shell arguments, environment variables, scripts and logs. The source installer still prompts on the terminal.

## Check access from another device

On SELinux hosts, keep enforcement enabled. PowerAcorn uses `restorecon` from `policycoreutils` for its binary and units. If access is denied, check `sudo ausearch -m AVC -ts recent` and the service journal.

The installer reports active UFW and firewalld services when their tools are available. It never changes firewall rules. A successful local HTTPS check does not establish that a remote device can connect. Check routing and the firewall on the server and restrict access to your trusted subnet. Review `sudo ufw status verbose` or `sudo firewall-cmd --get-active-zones`. For example, if your trusted subnet is `192.168.1.0/24`, an administrator using UFW can allow just that source with `sudo ufw allow from 192.168.1.0/24 to any port 443 proto tcp`. With firewalld, first verify which sources the chosen zone covers before allowing HTTPS.

## Use a host name or IPv6

The installed certificate includes the exact Linux host name when it is a valid DNS name. Ensure that name resolves to the server on your network. PowerAcorn does not publish DNS records or accept arbitrary aliases.

HTTPS listens on IPv4 by default. Installation and renewal still need a usable IPv4 interface. On a dual-stack host, review the IPv6 firewall first. Anyone who can reach the listener can see the guest monitor unless you require sign-in. For dual-stack HTTPS, use `sudo systemctl edit poweracorn-web.service` to add this drop-in.

```ini
[Service]
Environment=POWERACORN_HTTPS_IPV6=1
```

During a maintenance window restart only `poweracorn-web.service`. This ends browser sessions. Use a bracketed URL such as `https://[fd00::45]/`. Remove that environment setting and restart the web service to return to IPv4 only. The optional HTTP monitor stays IPv4 only.

## Enable the HTTP monitor

The HTTP monitor shows current read-only UPS readings without a certificate prompt. It is off by default.

1. Sign in to the HTTPS dashboard and open **Settings → Sharing and access → Configure HTTP monitor**.
2. Select **Enable read-only HTTP monitor** and enter the server’s private IPv4 address. Use the LAN address when connecting through a Tailscale subnet router. If Tailscale runs on the server itself, you can use its Tailscale IPv4 address instead.
3. Select **Save HTTP monitor settings**. When the status shows **Listening**, open the displayed HTTP address. To turn it off, clear the checkbox and save again. Changes take effect without restarting the web service.

The monitor listens on TCP port 80 at the chosen address. Keep access limited to your LAN or tailnet. HTTP readings can be read or altered in transit. If it reports a port conflict, check which service owns that port. If it reports **Listening** and a remote device can’t connect, check that your firewall allows TCP 80 from the intended network.

PowerAcorn reads an existing `/etc/poweracorn/http-monitor.env` until you save the setting in **Settings → Sharing and access**. A saved **Off** setting also takes precedence over that file. Operations settings backups leave out the HTTP listener setting.

## Require sign-in for UPS readings

Open **Settings → Sharing and access → Monitor access**, then turn on **Require sign-in for UPS readings**. Both switches save immediately. The HTTPS home page will ask guests to sign in, and open guest streams will close. A configured HTTP monitor will show **Blocked by monitor access** and return HTTP 403. When you clear the setting, readings without sign-in resume on HTTPS and any configured HTTP address. API tokens retain their separate access. Operations settings backups leave out this access setting.

**Show UPS names without sign-in** makes saved names visible alongside UPS 1, UPS 2 and so on on both HTTPS and optional HTTP. Names can disclose a location or device role. The option defaults off and resets when you require sign-in. Existing guest streams close when access changes.

**Settings → Sign out** returns to the home page. It shows the read-only monitor when guest access is allowed and the sign-in form when readings require sign-in.

Look below **Troubleshooting** in the sidebar for the installed version and source ref. On smaller screens and signed-out monitors, look at the bottom of the page. The ref identifies the code used for this installation and appears when Git metadata is available. Select **JustASquirrelinAround** or the GitHub logo beside it to open PowerAcorn in a new tab.

## Updates and removal

PowerAcorn checks GitHub once a day. When a newer version is available, sign in and select **Update available** below the version number to read the release notes and copy the command. On a phone, scroll to the bottom of the page. Under **Settings → About** you can turn daily checks off or select **Check for updates** at any time. Nothing installs automatically.

Starting with Build 41, **Include beta versions** controls daily checks, manual checks and `poweracorn -up` for everyone on this server. It starts on during the beta. Turn it off to wait for a stable release. PowerAcorn keeps your current version until a newer eligible release is available.

When you upgrade to 1.0.0 or a later stable version for the first time, beta updates turn off. To keep testing early releases, turn **Include beta versions** back on in **Settings → About**. Later updates keep that choice. You can leave daily checks off and still check manually.

If you already have Build 28 or later, run this on the PowerAcorn server while utility power is stable.

```sh
sudo poweracorn -up
```

If you're signed in as root, run `poweracorn -up`. The updater pauses if any UPS is on battery or it can't confirm fresh online readings for every UPS. Check the monitor and try again when power and readings are back.

Before replacing the program, the updater saves a root-only copy of PowerAcorn configuration and credentials to `/var/backups/poweracorn-config.tar`. Each update replaces that copy. Keep it private. It excludes NUT configuration and the live databases, so keep separate backups. PowerAcorn services restart briefly. Native NUT protection stays running.

For Build 27 and earlier, use the public installer once. Follow the [upgrade instructions](https://github.com/JustASquirrelinAround/PowerAcorn/blob/main/INSTALL.md#upgrade-poweracorn). Confirm the version and check UPS readings, server protection and device switches after the upgrade.

To remove the installed app, turn off automatic shutdown for each remote device and finish any outstanding setup or recovery first. Run `sudo /usr/bin/poweracorn uninstall --confirm` on the server. Omit `sudo` when signed in as root. This stops the PowerAcorn services, removes their units and the program and ends remote shutdowns and alerts. It leaves NUT and native server protection running independently. Local accounts, credentials, settings, history and installation state remain. Reinstallation can resume switches left on. This is not a data wipe.

## Upgrade recovery

The installer waits for the HTTPS listener to start. A temporary connection refusal during startup is quiet if a later verified request succeeds. On failure it prints the final curl diagnostic and attempts rollback. Check `systemctl status poweracorn-web` and `journalctl -u poweracorn-web -b`.

During replacement of the executable and packaged systemd units, the installer saves the previous files under a private temporary directory in `/var/lib`. It checks HTTPS using the installed certificate, waits for service sockets and rechecks unit activity before finishing. The setup helper and installer coordinate on the setup directory lock. Complete any USB recovery or interrupted system shutdown setup before upgrading. Both pending journals block deployment. On a detected failure it attempts to restore the saved files, stop newly started PowerAcorn services and restart previously running ones. It preserves the backup and prints its path if rollback cannot be confirmed. Check the affected PowerAcorn units and the installed version before retrying. File names in the backup are numbered in deployment order, starting with the executable at `0`.

The rollback covers the application files and service startup changes. System package installation, service accounts, keys, certificate updates and database changes remain in place. A power cut or a killed installer can require manual recovery. Keep independent backups and schedule upgrades on stable utility power.

## Change the administrator password

Sign in and open **Settings → Password and sign-ins → Change password**. Enter your current password, enter and confirm the new one, then select **Save new password**. PowerAcorn signs out all browsers. Sign in again with the new password. The updated verifier is stored in the private web service state at `/var/lib/poweracorn-web/administrator.json` and takes precedence over the original installer credential.

## Review signed-in browsers

Open **Settings → Password and sign-ins → Signed-in browsers** to see each browser's client address, sign-in time, and last recorded activity. To end another browser's session, select **Sign out** on its row and confirm. You can stay signed in from several browsers with the local administrator account. Sessions end after 30 minutes without an authenticated request, 12 hours after sign-in, or when the web service restarts. Leaving the live monitor open does not extend a session.

Expand **Security activity** to review the latest 200 recorded authentication attempts and selected account and access changes. Browser entries show the direct client IP. A local password reset shows Linux root and Host terminal. A reverse proxy can cause several browsers to share one address. Failed password checks are recorded without the attempted password.

Use the browser's Back and Forward controls to move between workspaces. While signed in, bookmark `/#/history` for Events, `/#/history/outages` for Outages, `/#/history/readings` for Readings or `/#/history/shutdowns` for Shutdowns. Switching tabs keeps your filters until you leave History or reload.

## Recover a forgotten password

Select **Forgot password?** on the sign-in page for the command. Open a terminal on the PowerAcorn host, locally or through an interactive SSH session. Run the following command as the Linux administrator. Omit `sudo` if you are already root.

```sh
sudo poweracorn reset-password
```

Enter the new password twice at the hidden prompts. Use 12 to 256 bytes of text with at least one non-space character. The command takes no password argument. Success signs out all browsers and clears sign-in throttling. Sign in over HTTPS with the new password. The reset appears under **Settings → Password and sign-ins → Security activity**. API tokens and NUT settings stay unchanged.

The updated `poweracorn-web.service` must be running. If the command cannot connect, check `systemctl status poweracorn-web.service` and the installed version. If confirmation was interrupted after submitting the password, try signing in with the new one before repeating the reset. Preserve both credential files. Deleting the web verifier could reactivate the installer password.

## First NUT setup

On a fresh NUT installation, connect the USB data cables for the UPSes you want to monitor. Sign in and choose **Add a UPS** on the monitor or **UPS devices → Add a UPS**. Select up to four devices together. Give each an optional display name, review the list and choose **Apply setup**. Each receives a separate NUT identifier such as `cedar-river-12345678`. PowerAcorn backs up the original configuration once, checks live readings from every selected UPS and attempts to restore the original settings if any check fails.

**Matching models** appear with their Linux USB ports, for example `1-2` and `1-3`. Match names to ports before applying. When several devices share a vendor and product ID, every unit in that set must have a distinct USB serial of 1 to 64 ASCII letters, digits, underscores or hyphens. NUT matches those devices by serial. After moving a cable, scan again before applying.

If PowerAcorn cannot distinguish the devices, you can monitor just one by leaving only that unit’s USB data cable connected and scanning again. Keep the equipment powered. Leave the other matching data cables disconnected during monitoring because a single unit is matched by vendor and product alone. Use **UPS devices → Add a UPS → Scan for UPS** to add a device with a distinct USB vendor and product pair, or remove one member of a group. Back up the host and keep all data cables connected during the change. Remove protected-device references first. Removing a driver requires administrator confirmation. Display names remain editable in **UPS devices**. Custom NUT settings and a configured or running shutdown monitor block driver changes. Never stop a working monitor to bypass this check.

The wizard uses the packaged USB HID driver, including selected HP and PowerCOM IDs. It selects `nutdrv_qx` for `0665:5161` and Phoenixtec `06da` products `0002`, `0003`, `0004`, `0005`, `0201` and `0601`. These matches follow Debian’s NUT 2.8.1 USB rules. Check the driver in the review screen. Detection alone cannot establish driver compatibility. The wizard refuses an existing NUT configuration. Network, serial, and other USB drivers can be configured separately using the [NUT hardware compatibility list](https://networkupstools.org/stable-hcl.html) and your distribution’s NUT documentation.

If setup restores the previous settings, follow the stage named in the error. To see the reason reported by the driver, server, or setup helper on the most recent attempt, run:

```sh
sudo journalctl -b -u poweracorn-setup.service -u 'nut-driver@*.service' -u nut-server.service -n 100 --no-pager
```

If the USB HID driver reports a permission error, open **Fix USB permissions** in the setup wizard. Reconnect just the UPS **USB data cable** so Linux reapplies the NUT package’s USB permissions. Leave the UPS and connected equipment powered. The wizard also shows a command to refresh permissions for the selected USB vendor and product on the PowerAcorn host.

If `usbhid-ups` uses a full CPU core after setup, record the driver package version and check the journal for repeated USB errors or reload messages. If you already rebooted, query the previous boot if its journal was retained.

```sh
upsd -V
sudo journalctl -b -1 -u 'nut-driver@*.service' -u nut-server.service -n 100 --no-pager
```

Use `systemctl status poweracorn-setup` to inspect the setup service. A failed rollback leaves the original file contents in `/var/lib/poweracorn-setup`. USB setup verifies readings and reports boot settings. After successful setup, follow the automatic shutdown link or open **Shutdown → This server** later. Select **Turn on server protection** to review the requirements. The signed-in monitor shows the native monitor status separately from UPS readings. [Review the requirements and verification steps](NATIVE-PROTECTION.md).

Open **Setup checklist** on the signed-in monitor to check the selected UPS connection and battery dates, plus automatic host shutdown and email settings. A checkmark means that step is set up. Use a test email to confirm delivery. A battery review becomes due on its scheduled date. Select any row to open its settings. **Protect other devices** opens the optional SSH and NUT client setup. It doesn’t count toward the four setup steps. **Hide checklist** keeps shutdown status visible. Turn **Setup checklist** back on under **Settings → Preferences** in the same browser.

## USB driver settings

Open **UPS devices → Edit → USB driver settings** to check how often the managed driver polls a UPS. Keep the driver default unless you need to adjust it. The available intervals are 1, 2, 3 and 5 seconds. A longer interval can delay detection of power changes. Saving briefly interrupts readings for this UPS. Leave the data cable attached while PowerAcorn backs up the settings, restarts that driver, reloads the NUT server and verifies all readings. If the change fails, check the rollback result and follow any setup recovery prompt.

Changes require utility power on every UPS, the original managed configuration, no connected NUT clients and no active native shutdown monitor. Keep existing server protection in place. PowerAcorn leaves externally managed drivers alone.

## Check for NUT file changes

Troubleshooting also shows the NUT server’s boot setting and the active and boot states for recognized PowerAcorn USB driver units. A distribution may start a driver through the NUT enumerator. Verify operation after a planned reboot before relying on it.

After a new verified USB setup, **Troubleshooting → Details → Service health → Managed NUT files** compares `ups.conf` and `nut.conf` with the files saved at setup. Select **Refresh service status** to check again. UPS setup also identifies changes. Inspect the listed files under `/etc/nut` or `/etc/ups` as shown in the host requirements. Changes can include comments, permissions or ownership. PowerAcorn leaves external changes in place and blocks Start over when a saved comparison fails.

**No saved comparison** is expected for existing installations upgraded from older builds and for imported UPSes. You can keep monitoring. There is no need to reset the UPS to upgrade. A file match does not verify native shutdown protection.

## Recover interrupted setup

On the signed-in monitor, choose **Resume UPS setup** even if the UPS has stopped reporting. You can also open **UPS devices → Add a UPS → Review recovery** and confirm with your administrator password. PowerAcorn can keep a complete setup if the local NUT server and all selected drivers are running and readings are verified for every UPS. It can restore the original files when the saved setup matches and all selected drivers, the local NUT server, and native shutdown monitor are confirmed inactive. After a successful restore, scan again to finish setup. First-setup recovery does not start or stop services.

If PowerAcorn reports a service that is running unexpectedly, changed files, or an unverifiable backup, review `poweracorn-setup.service` and the backup under `/var/lib/poweracorn-setup` on the host. Recovery requires a journal written before the interruption, so older interrupted setups need host-side review.

If adding or removing a UPS is interrupted, return to **UPS devices → Add a UPS → Review recovery**. Check the original identifiers and keep every data cable connected. Confirm with your administrator password on stable utility power. The helper checks the exact saved backup, current files, clients and services. It uses the membership saved on disk, can start or stop the affected driver and reloads the local server. Check the result in **UPS devices**, including the display name. If the files have changed, keep the journal and backup for local review.

If a newly added UPS is missing and its driver fails to start, recovery can restore the previous USB list. It checks that the new driver has stopped, the other UPS devices are on utility power, the monitor is inactive and no clients are using the supplies. A restored list means the new UPS still needs to be added. If PowerAcorn cannot verify the result, keep the backup and review the host before retrying.

## Start over with a UPS configured by PowerAcorn

Open **UPS devices → Add a UPS → Reset USB setup → Start over**. Review all listed UPS identifiers and enter your administrator password to confirm **Restore and start over**. PowerAcorn saves the current `ups.conf` and `nut.conf`, stops all listed UPS drivers and the local NUT server, and restores the original files. The USB wizard opens again. The original `poweracorn` identifier is eligible when a matching setup backup is available.

If Start over is interrupted, reopen **UPS devices → Add a UPS → Review recovery**. Confirm the affected UPS identifiers. If all relevant services are inactive and the backup and file checks pass, recovery finishes the reset. If the complete managed settings remain and monitoring is partly running, recovery can restart missing services and verify the group. A running primary, external edits, changed file permissions or inconsistent backups require local review. Preserve the backup and journal.

**Start over affects the entire group.** Monitoring stops until you complete setup again. Reconfigure clients that used the old NUT identifiers. Start over requires normal utility power verified by NUT for every UPS, the original backup, and a first USB configuration without later driver or mode edits. Custom NUT server settings and native shutdown monitoring block this action.

## Manage the installed dashboard

Open **UPS devices** to see the monitored devices, their NUT identifiers, and their current power state. Choose **Edit → Edit display name** on the row for a connected UPS. The display name appears on the signed-in monitor. NUT clients still address the device by its NUT identifier.

For an existing local NUT installation, open **UPS devices → Add a UPS → Remember these UPS devices**. Select the devices you want in your saved inventory and choose **Save selected devices**. PowerAcorn takes the device identifiers and hardware details from current readings on `127.0.0.1:3493`. The monitor receives live readings as soon as NUT reports them. Saving the devices keeps those inventory entries available during an outage. The import writes only to PowerAcorn’s inventory. Native NUT continues to own its configuration and protection.

To remove a local UPS from NUT, select **Remove** on its row in **UPS devices**. Keep the USB cable attached. PowerAcorn checks the current setup and asks for confirmation. Removing the last managed UPS uses **Restore and start over**. If NUT is protecting this server or the configuration has changed, the review can block removal.

To forget an imported record, choose **UPS devices → Edit → Remove saved details**, review the identifier and confirm with the administrator password. Only the saved hardware details are removed. A UPS still reported by NUT remains visible as **Details available while connected**. Names, mappings, thresholds and past observations remain attached to the identifier.

Open **Troubleshooting** for a summary of current checks. If server protection is off or unverified, select **Review server protection**. Expand **Details** for individual service states. The monitoring panel shows the NUT endpoint and last reading time. **Service health** shows the automation service, power-event journal, setup recovery, NUT server and drivers, and HTTPS certificate expiry.

Under **Server protection**, check the NUT monitor (upsmon) and **Start at boot**. The latter reports the systemd unit file state. The **Shutdown rules for local UPS devices** check compares simple local UPS sections with positive-power primary or legacy master entries for localhost or 127.0.0.1 on the standard port. Other forms can yield missing or unknown results. Review the configuration and verify logins, supply requirements, actual boot behavior and independent emergency protection in a safe test environment. The optional automatic shutdown step configures one local primary on supported installations. **UPS devices → Edit → Supported features** lists recognized NUT commands and writable settings. It cannot send commands or change UPS settings. **Settings → Password and sign-ins** lets you sign out of the administrator session.

The **UPS monitor** translates power state into plain language. Open **NUT status details** to see codes such as `OL` and what they mean. Additional readings appear when the driver reports them. These can include input and output frequency, real power (W), apparent power (VA), battery voltage and temperature, and hardware information under **Device details**.

Open **History → Events** to review power and communication changes, UPS entries appearing in or leaving NUT’s device list, and changes in alarms, overload, bypass, forced shutdown, and replace-battery warnings. If one UPS driver disconnects or reports stale data, the monitor labels the affected UPS and continues to show current readings from the other units. The monitor can show the last observed power state and its timestamp from this page session. Old measurements stay hidden. When a verified power change is detected after a reading gap, History shows the time readings returned and the last verified time. The page can show up to 512 UPS events from the past 30 days. Filter by UPS or event type, then choose **Export CSV** to download the matching rows with UTC timestamps.

Open **History → Outages** to see the observed switch to battery, recorded restoration, and minimum charge and runtime while on battery. Select a UPS to compare minimum charge or runtime across up to eight completed outages with uninterrupted observations. Differences in load or outage length can change the minimum even when battery health is unchanged. If PowerAcorn restarts during an outage, the first verified return can close the retained report for that UPS. A gap leaves the duration unknown because power could have returned earlier. A report whose restoration was never observed has an empty end time. The selected UPS carries over from Events. The event type filter applies only to Events. **Export CSV** saves matching reports with UTC timestamps. Upgrading the history database preserves existing events. Reports use records created by this version, and older builds that support only the v1 schema cannot open the migrated journal.

Select **Shutdown timing** beside an outage to compare automatic shutdowns on that UPS. **Send attempt** shows when PowerAcorn tried to send the command. The result time is when it recorded the outcome. Older builds may have only the result. Intervals show how far before or after the first recorded low-battery signal each occurred. A missing signal or gap at that point leaves the comparison blank. Check the device itself to confirm power-off.

Open **History → Readings** to compare battery charge, runtime, input voltage or load. Select a UPS and measurement. The line follows that measurement and each dot marks a saved sample. Hover or tap a dot to see its value and local time. With the chart focused, use the arrow keys to step through readings, Home and End to jump to the first and last samples, and Escape to hide the value. Choose **Refresh** for newer samples or **Export CSV** for all four measurements on that UPS. The 24-hour view keeps one reading every five minutes. It also keeps up to 720 recent readings per UPS at shorter intervals, every five seconds on battery and every 15 seconds for five minutes after power returns. Missing values remain blank and the chart leaves gaps. Use the event list to investigate short outages.

Select **Change** beside **Keep readings for** to set the period for every UPS. The default is 24 hours. Choose **7 days** or **30 days** to also keep the first available reading in each hour. Collection starts with the next sample. Select **Time range** to view or export those readings. The chart uses the actual sample times. It cannot show spikes that occurred between samples. Export any older readings you need before shortening the period. The administrator password confirms this change. Older readings disappear from the chart immediately and are removed on the next successful recording cycle. Power event limits stay the same.

Open **UPS devices** to compare charge, self-test results and service dates across UPSes. Choose **Edit → Edit dates** on the UPS row. Enter the installation date of the current battery. **Review after** starts at three years as a planning estimate for lead-acid batteries. Choose an interval from 1 to 20 years using the battery manufacturer’s guidance. For a 3–5 year range, schedule the first review at three years. PowerAcorn does not look up a rating for your model.

Choose **Use date** to copy the suggestion or enter a date in **Replace battery by**, then choose **Save service record**. An installation date alone shows a suggestion in the table. Only a saved review date triggers **Review due**. If the battery was installed on February 29, the review falls on February 28 in a non-leap year. A review date cannot predict failure. Act on UPS replacement warnings even if the review date is years away. A missing reading leaves the saved dates visible.

The first observed NUT self-test result and later changes appear in **History → Events**. The time is when PowerAcorn saw the result. The UPS controls when it tests the battery. Identical consecutive results may represent multiple tests. PowerAcorn never starts a test.

A saved replacement review date produces one event when due. The web service checks on startup and every 15 minutes using the UTC date, even with the browser closed. Choose **Battery review due** under **Alerts → Email rules** before the date arrives. Enabling email later does not resend old events. Save the next review date to schedule a new reminder.

### NUT network sharing

Sharing is off by default. It requires a single PowerAcorn-managed USB UPS, the generated local primary monitor, verified utility power and an installed upsd with support for `ALLOW_NOT_ALL_LISTENERS` (upstream NUT 2.8.2 or newer). Stock NUT 2.8.0 and 2.8.1 installations can continue using local monitoring. Leave custom installations under the host administrator’s control.

1. Check that the NAS accepts a custom server address, UPS identifier, username and secondary password. Firmware with fixed values may be incompatible. Confirm its power cable and the network switch are on battery-backed outlets.
2. Restrict TCP 3493 to trusted clients on an isolated network or encrypted tunnel. Native NUT readings may be available without authentication and the secondary password may cross the network in cleartext. PowerAcorn makes no firewall changes.
3. Choose **Shutdown → This server → NUT sharing** or select **NUT sharing** for a device using **NUT – Device shuts itself down** in **Shutdown → Other devices**. Enter the server’s fixed private IPv4 address, confirm the restriction and enter the administrator password. Copy the generated MONITOR line to secure storage before closing. The primary password stays on this host.
4. During a planned maintenance window with reliable utility power, arrange a normal server restart. Before relying on protection, check the primary monitor and driver status in Troubleshooting. Configure the NAS as a network UPS client or add the displayed line to the secondary’s upsmon.conf following its own distribution instructions. Verify the exact UPS in the client’s UI, its shutdown behavior and its startup settings. The login count includes the local primary and cannot identify a particular client.
5. To stop sharing, restrict the firewall immediately, then use **NUT sharing → Remove sharing**. Removal takes effect at the next server start and affects every client using the account. Removing a mapping has no effect on NUT. If the credential is lost, remove sharing and set it up again.

The helper backs up the current files privately under `/var/lib/poweracorn-setup/before-secondary-*` and stages only the listener and secondary account. It never starts, stops or reloads NUT for this change. If interrupted, reopen sharing to remove a partial account. If custom changes block recovery, have the administrator compare the private backup before restarting. Never paste these files into a support ticket.

### Remote device shutdown

Each SSH device has an **Automatic shutdown** switch. Use **Test connection** to check SSH access and permissions. This is for a private LAN. Turning off your router can disconnect this page and prevent other devices from receiving their commands. Give storage and computers an earlier threshold than the router, and check how to start the router again.

1. Sign in and open **Shutdown → Other devices → Add device**. Give the device a name, enter its private IP address (for example, `192.168.1.20` or `fd12::20`) and select the UPS it’s plugged into. New devices default to **SSH**. Choose a **Device guide** for your model or operating system. If the device already monitors the UPS through Network UPS Tools (NUT), select **NUT – Device shuts itself down** instead. For a NUT client you can enter a host name instead of an IP address. Saving that choice records the power source. Set up [NUT sharing](#nut-network-sharing) separately if needed and check the shutdown settings on the device.
2. **SSH connection** opens the guide above the login fields. Follow it to enable SSH on the device or collapse it if you’re ready to sign in. Keep SSH on your private network. Commands vary by model and firmware.

   Check the address from the first step and enter the SSH port (usually 22) and username. Enter the device password twice. Both entries must match, including spaces. Select **Show passwords** to check what you typed. If the two entries differ, **Passwords don’t match** appears in red. **Next** stays disabled until both fields contain the same password. PowerAcorn hides them again when you leave this step.
3. **Verify SSH login** starts when you select **Next**. PowerAcorn checks the host fingerprint, signs in once and disconnects without running commands. Choose **Back** to correct the details or **Try again** after a connection problem. Continue once the login succeeds.
4. Review the editable command under **Shutdown command and timing**. UniFi suggests `/sbin/poweroff`, Synology DSM suggests `sudo -S /usr/syno/sbin/synopoweroff` and Linux suggests `sudo -n /usr/bin/systemctl poweroff`. The Linux guide includes Debian and Ubuntu. Choose **Use /usr/sbin/shutdown instead** if that is the program your system uses. Editing an existing device keeps its saved command. Verify the path and permissions on your device. Some guides use the same command. PowerAcorn remembers your selection on save. For an older entry without a saved guide, it shows the first match. Use an executable with plain arguments. Never enter passwords here.

   Under **When should this device shut down?**, choose **Battery charge**, **Remaining runtime**, **Time on battery** or **UPS reports low battery**. Choose a measurement your UPS reports. For a second way to start the same shutdown, select **Add another shutdown condition**. For example, choose 60% charge or 15 minutes remaining. The first one reached while on battery starts shutdown. You can keep just one condition.

   PowerAcorn suggests values for new devices based on the UPS readings. Existing settings stay as saved. Select **This device provides the network** for a router or switch that other devices rely on. The UniFi guide selects it initially. Give these devices later thresholds so the others stay reachable.

   For an existing plan, check the note under the device for any limit that leaves little time for shutdown. Expand **Review shutdown timing** for suggestions. Select **Edit** to change the plan. Older entries may show a previous display address in the editor. The IP address field shows the actual SSH destination.

   Check **UPS devices → Edit → Supported features → Shutdown timing**. A charge warning is an early indication and may differ from the UPS’s low-battery signal. An estimate can fall several minutes in seconds under heavy load. Allow time for the slowest device to finish before the outlets turn off. PowerAcorn warns if you wait for low battery, leave less than five minutes above the low runtime, or set the charge threshold less than 10 percentage points above the higher of the charge warning and low charge limit. A gap under five points appears in red. A gap of five to under ten appears in amber. For example, with a 35% warning and no higher low limit, 39% shows red, 40% shows amber and 45% clears the charge warning. Open **Review shutdown timing** beside an enabled device to see why. If you rely on runtime alone, consider adding battery charge as a second condition. You can still save your choice. The NUT forced shutdown flag (FSD) never triggers an SSH shutdown. See [why the outlets can turn off early](NATIVE-PROTECTION.md#allow-time-for-other-devices).

5. **Review and save** shows the destination, command and timing. If you entered a command, PowerAcorn signs in again and checks permission without running the command. If permission is unclear, you can go back to make a change or save with shutdown off. Choose **Save device** to store the verified fingerprint and login. Automatic shutdown starts off. The device password is encrypted and cannot be shown again. Use **Edit → SSH connection** to see the fingerprint or replace the password. If the key changes, PowerAcorn blocks login. Check that the address is correct and the device really was replaced or reset before setting it up again.

Use **Test connection** to repeat the permission check after saving. It verifies password login, including a single keyboard-interactive password prompt. It checks the saved command without running it. For sudo it asks which commands the account can run. For Windows it checks the executable and the account’s shutdown privilege. For a direct Unix command it checks the executable and whether the login is root. If sudo normally asks for your SSH password, edit the device, select **Use the saved SSH password for sudo** and test again. This uses `sudo -S` and requires existing sudo permission. **Preview** shows the UPS status, condition, destination and command locally. Neither button activates shutdown or guarantees it will work. Expand **Details** for the login method. Key-only accounts cannot be used for shutdown. If an older installation has a saved SSH key, remove it from the remote account first. Then use **Edit → SSH connection → Remove old SSH key**. This option appears only for existing keys.

Switch **On** and enter your PowerAcorn administrator password once. The setting survives sign-out and restart. Switch **Off** to stop future automatic sends immediately. A command already sent cannot be recalled. Renaming a device, editing its threshold or replacing its password keeps shutdown on. Confirm address, account or command changes with the administrator password. When moving a device, enter the SSH password for the new login. PowerAcorn checks it against the saved fingerprint. Removing the password or clearing the command turns shutdown off.

To remove a device, choose **Edit → Remove this device** and confirm with **Remove device**. This turns off automatic shutdown and deletes its saved password and old SSH keys from PowerAcorn. Credentials shared with another device stay in place. History stays available. Remove old public keys from the device itself if needed.

#### Protect a Windows PC or Mac

PowerAcorn runs on Linux. The computer you want to protect needs an SSH server. Give it a stable private address, for example with a DHCP reservation on your router. Keep it awake when you need it to receive shutdown requests.

Open **Shutdown → Other devices → Add device**, choose SSH and select a **Device guide**.

- **Windows 10 or 11** — Select **Windows · OpenSSH**. Search Settings for **Optional features** and install **OpenSSH Server**. In Services, set **OpenSSH SSH Server** to Automatic and start it. Allow inbound SSH in Windows Defender Firewall on your private network only. Use a local account with the **Shut down the system** right. Enter its account name and password. A Windows Hello PIN won’t work. New setups use `shutdown.exe /s /f /t 0`. Windows starts shutdown immediately and forces applications to close. **Unsaved work can be lost.** This keeps an unattended PC from waiting for someone to respond to a prompt as the battery runs down. Clear **Force apps to close** if you prefer to let applications delay shutdown. Existing commands stay as saved. To update an older Windows preset, open **Edit → Shutdown command and timing** and select **Force apps to close**.
- **macOS** — Turn on **System Settings → General → Sharing → Remote Login**. Allow the account you plan to use. Enter its short name and login password. The preset uses `sudo -S /sbin/shutdown -h now`. Leave **Use the saved SSH password for sudo** checked if sudo asks for that password. The account needs permission to run the command.

Confirm the password and wait for **Verify SSH login** to succeed. Review the command and threshold. PowerAcorn asks Windows about shutdown privileges or macOS about sudo permissions before you save. It leaves the computer running. Turn on **Automatic shutdown** when you’re ready.

For automatic startup after a power cut, check the PC’s BIOS or UEFI power settings or the Mac’s Energy settings. A normal shutdown with uninterrupted outlet power may still need a manual restart. FileVault can require someone at the Mac to unlock it.

#### Check devices after an outage

Sign in, select a UPS on **UPS monitor** and look under **Protected devices**. Each SSH device with automatic shutdown enabled shows its threshold, network status and last reply. **History** records when devices stop responding and come back.

PowerAcorn pings every 30 seconds on utility power and every 10 seconds on battery, for five minutes after power returns and briefly after a shutdown request. If the device blocks ping, PowerAcorn occasionally checks its SSH port without signing in. That can appear in the device’s logs. On steady power these checks can be up to 15 minutes apart. On battery they pause until PowerAcorn sends that device’s shutdown request. They resume when utility power returns, even if the threshold was never reached.

Only **Online** and **Back online** count toward the reachable total. After 45 seconds, **Last seen** tells you how old a successful reply is while the next port check waits. **Unknown** means there’s no reliable current result. Three completed checks without a reply mean **Unreachable**. A skipped check never counts as a failure. Check the router or firewall before assuming a device is off. A network reply doesn’t guarantee that file shares or other services are ready.

For email, open **Alerts**, set up or edit email alerts and expand **Email rules**. Choose the events you want. You can ask for one reminder if devices are still unreachable after power returns (5 minutes by default, adjustable from 1 to 120) and a separate message when all protected devices on that UPS respond.

#### Test a real shutdown

**This can turn the device off immediately.** Save your work and make sure you can power it back on. If you test a router or switch, you may lose access to PowerAcorn and other devices. Be on site for that test.

1. Wait for the local UPS to be on utility power with current readings. Voltage correction (BOOST or TRIM) and battery warnings block a test. Charging is fine. Under **Shutdown → Other devices**, choose **Test shutdown…** on the device you want to turn off. You can leave **Automatic shutdown** off.
2. Check the SSH account, address, port and command. Enter your PowerAcorn administrator password and select **Shut down now**.
3. Check the device itself. **Shutdown command accepted** means SSH reported success. If the connection drops, the device may already be shutting down. Check it before requesting another test.

PowerAcorn tries once and leaves the automatic settings alone. Find the result in **History → Shutdowns** under **Manual test**. If you only want to check the login and permissions, use **Test connection**.

#### Automatic shutdown during an outage

**Network timing.** Preview and the confirmation to turn on shutdown flag possible conflicts on the same UPS. For example, set a NAS to shut down after 5 minutes on battery and the network switch after 8 minutes. Allow time for SSH retries and check that the UPS can last that long. If both become due together, PowerAcorn gives the NAS a head start of about two seconds and checks the UPS again before trying the switch. A slow login can still finish later. Allow extra time between thresholds.

**Automatic connection retries.** PowerAcorn gives each SSH attempt up to 12 seconds. After a connection or login failure it waits 25 seconds before retrying, up to twice. Retries require fresh on-battery readings that still meet the threshold. A changed host key blocks login. Once a command might have been sent, it cannot be retried during that outage.

**After an outage.** Set **Turn on when power returns** on each device that supports it. Otherwise, you may need to restart it manually. If utility power comes back before the outlets turn off, even a device with automatic restart can stay off. See [Automatic power recovery](NATIVE-PROTECTION.md#automatic-power-recovery) for the optional whole-UPS restart and its risks.

**After a restart.** PowerAcorn resumes the plan after fresh on-battery readings meet the threshold. Only observed time counts. If a reading goes missing at minute 9 of a 10-minute timer, the 9 minutes still count when readings return within 8 seconds of the last good sample. The missing time does not count. PowerAcorn waits for two consecutive fresh battery readings. A longer gap, a clock moving backwards or a confirmed return to utility power resets the timer. This includes time spent restarting. Older builds without a saved observation time start the timer over on upgrade. A lost reply appears as “Shutdown sent, couldn't confirm”. Other devices continue independently. The same device can receive another request once the UPS reports utility power and a new outage occurs.

**Upgrading.** Build 44 preserves saved thresholds and switches. Review the timing on existing devices and add a second condition if needed. Upgrades from Builds 11 through 22 retain active switches. Check the network role on existing routers. Build 14 keeps saved choices and stops guessing from names. Devices restored from backup or upgraded from Build 10 or earlier start Off. A compatible single-supply threshold is reused where available. Review each preview before enabling. The older operator approval and witness files are ignored. Native NUT protection is unchanged.

### Shutdown results

Open **History → Shutdowns** to filter by UPS or device and export matching rows. The entry includes the configured command, final result and result time. New automatic attempts also show the first qualifying observation for the attempt, the charge and runtime when available, and when PowerAcorn tried to send the command. Compare these times with **History → Events** to see how much time remained before low battery. A connection failure may mean the command never ran. A completed command means the device returned success. Only the device can confirm it powered off. For **Shutdown sent, couldn't confirm**, check the device directly. PowerAcorn will not repeat a potentially sent request during the same outage.

Under **Alerts**, edit your email rules to select shutdown results, battery reviews or UPS self-test results. New email configurations include failures, uncertain results and due reviews by default. Successful commands and self-test results are optional. Existing selections stay unchanged. Device results bypass the repeat cooldown so that two devices on one UPS can both report. Emails omit the configured command.

### Email delivery

Email is off by default. Choose either a browser-managed relay or a host-managed loopback relay. Each configuration sends to one recipient. A distribution list can deliver to a team. The **Recent alerts** filters only affect the list in the dashboard. **Refresh** updates both the email delivery history and recent alerts.

#### Configure remote SMTP

1. Sign in over HTTPS and open **Alerts → Set up email alerts**. Choose Fastmail, Gmail, Outlook.com or a custom server. Presets fill in the server settings. Microsoft accounts that require OAuth need another relay. Enter or verify the relay’s fully qualified hostname or canonical IPv4 address. The certificate must match it and chain to a CA trusted by the PowerAcorn host.
2. Open **Advanced email settings** only if you need to change the defaults. Choose **587** for required STARTTLS or **465** for implicit TLS unless your provider specifies another supported combination. Ports **25** and **2525** are also available. Encryption is mandatory on all ports. Select **Use a private network relay** only for a relay that resolves exclusively to private IPv4 addresses.
3. New routes start with battery operation, low battery, restored utility power and lost NUT communication. Editing keeps your saved events. Expand **Email rules** to choose UPS devices and events. Leaving all UPS devices unchecked includes future devices. Server-wide connection events apply across the installation. Choose at least one event type. The optional cooldown suppresses repeated events of the same kind for the same UPS for up to 3,600 seconds or until the state reverses.
4. Enter the sender and recipient addresses. For authenticated submission, supply the SMTP username and password or provider-issued app password. For Fastmail and Gmail use an app password where supported. The relay must offer AUTH PLAIN or LOGIN after TLS. Providers that require OAuth alone need an intermediary relay. For a trusted relay that accepts connections without authentication, clear **Sign in to the relay**.
5. Select **Save email server**. This activates the route immediately. **Check connection** verifies TLS and any configured login without sending mail. Then select **Send test email** and check the delivery history and inbox. The connection check has a ten-second cooldown. A test email is limited to one per minute.

Your signed-in administrator session authorizes relay setup, edits and removal. Use **Edit email alerts** to update a route. Enter the SMTP credentials again on each authenticated save. **Disable email** removes the saved route and credentials. Both changes cancel pending deliveries. An active transmission must finish first. Connection and delivery errors distinguish blocked network addresses, certificate problems and rejected sign-ins. For repeated connection failures check `poweracorn-mail.service`, DNS, the relay port and firewall rules.

The remote mail service blocks loopback and link-local traffic on hosts with systemd IP filtering. It permits the local systemd-resolved DNS stubs at `127.0.0.53` and `127.0.0.54`. If your only DNS server is another loopback address, use a reachable network DNS resolver or the local relay option below.

Automation encrypts the route in its history database. Preserve the matching `/etc/poweracorn-credentials/smtp-master.key` separately through upgrades. An unreadable or modified route disables sending. Operations backups exclude SMTP settings and keys. The local activity log records relay changes, connection checks and test requests without credentials.

#### Keep an existing local relay

A host-managed configuration takes precedence and hides browser editing. Removing the override can reactivate a previously saved remote route. Disable the browser-managed route before switching to a local override if you want it removed.

Use an existing local SMTP relay on `127.0.0.1:465` with implicit TLS and a certificate trusted by the host. The relay must accept this local sender without SMTP authentication and handle onward delivery. Restrict submission to trusted local clients. Avoid an open relay. PowerAcorn does not install a mail server. Keep credentials out of the systemd environment.

On the host, use `sudo systemctl edit poweracorn-automation.service` to add a drop-in like the following. Replace the example addresses and the DNS name on the relay certificate. The name is used only for TLS verification. The connection always goes to loopback.

```ini
[Service]
Environment="POWERACORN_MAIL_FROM=ups@example.org"
Environment="POWERACORN_MAIL_TO=operator@example.org"
Environment="POWERACORN_MAIL_TLS_NAME=relay.example.org"
```

Apply during a maintenance window on stable power with `sudo systemctl restart poweracorn-automation.service`. The restart interrupts polling and resets observation timers. It leaves NUT services running. Open **Alerts → Send test email**, then **Refresh**. Only one test per minute is allowed. Relay acceptance confirms SMTP submission. Check the recipient’s inbox separately.

#### Power changes and repeat alerts

To receive a recovery email, select **Utility power restored** under **Alerts → Edit email alerts → Power events → Email rules**. Check that your UPS is included. If the server shuts down during a recorded outage, PowerAcorn can send this alert when it first sees verified utility power after restarting. The time shown is when monitoring resumed. Power may have returned earlier. An ordinary restart with no open outage sends nothing. Device reachability emails have separate checkboxes.

Cooldown applies to repeats for the same UPS. A new outage after a restoration can send another alert immediately. Low battery and repeated switching can alert again after a restoration, even if you disabled the restoration email. The journal compares unambiguous power readings across ambiguous samples and labels the gap. The time of the actual transfer can be unknown.

On the fifth or later transfer within a minute that moves to battery, History records **Power switching repeatedly**. Further rapid transfers share the incident until 30 seconds of continuous reported utility power, including voltage regulation (BOOST or TRIM). Low battery alerts and live readings remain independent. Select the new event under **Email rules** or **In-app notification rules** to receive it. Existing event selections are preserved.

#### Delivery history

Test emails show the sender, recipient and request time in UTC. UPS alerts show the recorded event time in UTC. Both include the PowerAcorn logo inside the message and a plain-text version. You can read them without loading remote images or opening access to the dashboard.

Each selected event queues a message with the event time, NUT identifier and available battery readings. Utility restoration messages include observed outage minima when retained and flag interrupted observations. The local override selects all events. Recent alert filters affect only the dashboard list. The page shows the last 20 messages. Temporary failures retry after one and five minutes, up to three total attempts. Check relay logs for failed or uncertain deliveries. A lost reply after submission can mean the message arrived. PowerAcorn avoids automatic resend in that case. Messages older than one hour expire before sending. At most 256 recent queue records are retained, so a sustained burst can displace older pending mail. Removing all three local settings and restarting automation returns control to the browser configuration. A destination change or disabling delivery cancels outstanding queued messages at startup.

### Rotate a master key

This maintenance operation replaces the local encryption key protecting saved SSH or SMTP credentials. Remote passwords and SSH public keys stay the same. If a remote credential was exposed, replace that credential separately.

Use a local administrator terminal during stable utility power. First make a protected, consistent backup of the automation state and matching keys. Keep keys separate from the encrypted files. The ordinary settings export excludes credentials. Schedule a short gap in PowerAcorn monitoring, history, device shutdown and email. Leave the NUT driver, server and monitor running.

1. Stop **only** PowerAcorn automation with `sudo systemctl stop poweracorn-automation.service`.
2. Run `sudo poweracorn rotate-key ssh` for a configured SSH vault or `sudo poweracorn rotate-key smtp` for the saved relay. Rotate one at a time. On a root shell, omit `sudo`.
3. After success, run `sudo systemctl start poweracorn-automation.service`. Verify current readings. Reopen the device editor to refresh credential revisions, then test login or check the relay connection.

**Interrupted rotation.** Preserve both files, including any `.next` key in `/etc/poweracorn-credentials`. Stop PowerAcorn automation and rerun the same rotation command. It can finish a previously committed re-encryption. Never rename or delete a staged key manually. If verification fails, keep the original files and matching backup together for investigation. You can restart PowerAcorn automation to resume monitoring. A pending key locks the affected store until rotation succeeds. Existing queued remote mail stays subject to retention. New remote alerts cannot be queued while that route is locked. Complete any pending rotation before upgrading.

### Backups and integrations

Use **Settings → Backup and restore** to download a backup or select **Restore from a backup** to review a file before applying it. Version 2 includes saved UPS names and inventory. Version 1 files still work. Both versions contain battery service records, protected-device mappings, device thresholds, older saved plans for compatibility and recent alert filters. Restore replaces that document after administrator password confirmation. Keep all five sections in the backup. Empty sections clear those records. Incomplete files are rejected. On a new host, set up NUT first. Under **Match UPS devices**, pair each old UPS with a distinct local identifier or keep the old one. The choice applies to dates, mappings and saved plans. Local names and inventory take priority.

Review **What will change** before confirming. Look for devices or battery dates that would disappear. Cancel and download a copy of the current settings if needed. All restored automatic SSH switches start off.

After restoring, check readings and the UPS powering the server. Re-enter missing credentials, test each connection and turn on each restored device individually. Send a test email if you use alerts. Keep this file private because it contains network addresses, accounts and commands. Back up NUT separately. SMTP settings, history, passwords and API tokens are excluded.

**Installed build** shows the version and platform. Expand **Technical build details** for the Go toolchain and executable SHA-256. `poweracorn version` prints the same fields from the CLI. **Troubleshooting** shows where to start first-UPS setup and exports status, build, current readings, recovery guidance and up to 25 recent event types with UPS identifiers and times. Review the file before sharing. It omits SSH device names, command text, passwords and raw event details.

Use **Settings → Sharing and access → Set up API access** to issue a 90-day read-only bearer token. Copy it when it is issued and use it over HTTPS at `/api/v1/integrations/snapshot` or `/metrics`. PowerAcorn supports one active token and provides reauthenticated rotation and revocation.

In Prometheus, `poweracorn_nut_fresh` describes the NUT exchange overall. When it is `1`, `poweracorn_ups_fresh` reports whether each listed UPS has current readings. For fresh devices, `poweracorn_ups_status{ups,flag}` reports known NUT status flags as 0 or 1, and `poweracorn_ups_low_battery{ups}` reports the low-battery flag directly. `poweracorn_ups_on_battery{ups}` is 1 for verified battery power and 0 for verified utility power. It is absent when the power state cannot be verified. Unavailable devices have no electrical, battery, or status samples.

Expand **Connect a monitoring tool** in **Settings → Sharing and access** for the addresses and request header. Expand **Manage API token** to replace or revoke a token. Either action immediately stops access for tools using the old token. **Recent alerts** lists up to 40 matching recorded events within PowerAcorn.

## Developer options

As a regular user with sudo access, run `./install.sh` from a trusted checkout to build from source with Go 1.27.5 or newer. To check a download without installing, run `bash install-preview.sh --verify-only`. See [Build signed bundles](BUILD-BUNDLES.md) for custom signing keys and archives.

## Monitor one remote NUT UPS

This optional host-managed connection adds a read-only UPS to live readings and history. It requires a NUT server that supports STARTTLS, requests and verifies client certificates, and has a certificate valid for the configured name. Use a dedicated private CA and client identity. Password-only servers and plaintext connections are unsupported. The connection does not register an upsmon secondary or take responsibility for shutdown.

Check the TLS backend on the remote server. In [NUT 2.8.1](https://github.com/networkupstools/nut/blob/v2.8.1/server/netssl.c), the OpenSSL path sets `SSL_VERIFY_NONE`. It cannot provide the required client certificate request. The NSS path implements `CERTREQUEST REQUIRE`. Verify client CA trust and enforcement there. PowerAcorn rejects a handshake without a certificate request. This source check does not certify a particular distribution build.

Provision the following three encrypted systemd credentials for `poweracorn-automation.service`, each under 32 KiB after decryption. Use the host’s `systemd-creds encrypt --name=NAME` workflow and private input files. Never put private keys in the unit, command line or repository.

- `nut-remote` contains JSON such as `{"address":"192.168.1.20","serverName":"nut.example.lan","ups":"rack","alias":"remote_rack"}`. Use a literal private IPv4 address on TCP 3493. The name is for certificate validation only. Choose a unique stable alias beginning with `remote_`. Do not reuse a local identifier.
- `nut-ca` contains the remote server’s trusted CA certificate in PEM format.
- `nut-client` contains the dedicated client certificate chain and matching private key in PEM format.

For example, use a root-managed systemd drop-in with encrypted files named as follows.

```ini
[Service]
LoadCredentialEncrypted=nut-remote:/etc/credstore.encrypted/nut-remote
LoadCredentialEncrypted=nut-ca:/etc/credstore.encrypted/nut-ca
LoadCredentialEncrypted=nut-client:/etc/credstore.encrypted/nut-client
```

On stable power, reload systemd and restart only PowerAcorn automation after provisioning. Review **UPS devices** and **Troubleshooting**. A systemd credential decryption failure can prevent automation from starting. Remove the optional drop-in and reload if necessary. The local native NUT services remain independent. Remote readings follow the same guest-monitor visibility preference as local readings. Remote identifiers and credentials are absent from the guest view. No endpoint or credential is added to operations backups.
