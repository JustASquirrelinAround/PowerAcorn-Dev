# Verify native NUT protection after USB setup

PowerAcorn’s USB wizard checks that NUT can read the UPS. The Linux host needs its own NUT monitor, `upsmon`, to respond to critical power conditions. Keep that path independent of PowerAcorn, SSH, email and the dashboard.

The commands below use `/etc/nut`. On Fedora, Enterprise Linux and openSUSE use `/etc/ups` instead.

This walkthrough is for a single Linux host with a single power supply backed by one local UPS. For multiple supplies, remote clients, shared UPSes or existing primary monitors, review the topology with the person responsible for NUT. A list of devices in PowerAcorn cannot tell you which outlets feed the host.

## Turn on server protection in the browser

When the wizard confirms readings, follow the server protection link to **Shutdown → This server**. Choose **Turn on server protection** there. Already monitoring a UPS, including an older device named `poweracorn`? Sign in and open **Shutdown → This server → Turn on server protection**. Keep your current identifiers and display names. Do not use **Start over**.

1. On stable utility power, trace the cable from this Linux host to its battery-backed outlet. Choose exactly that UPS and select **Next**. Only one unit counts toward the required supply, even when the host monitors others.
2. Confirm the single supply, absence of another primary and that all equipment on these outlets can safely lose power. After host shutdown the UPS may cut output to every load. Automatic restart depends on UPS and firmware settings. Enter the administrator password and select **Enable server protection**. Enabling this permits native NUT to shut down the Linux host during a critical power event. The installer and USB wizard never enable it automatically.
3. In **Troubleshooting → Details → Server protection**, check the host supply, monitor state, login count and startup at boot. Check the server and drivers under **Service health**. Verify again after the next planned maintenance reboot. A login count alone cannot identify a client or prove safe shutdown.

The helper accepts a verified PowerAcorn USB configuration with its original backup, local NUT 2.8, supported systemd units, reviewed package-default monitor directives, no custom server accounts or listeners, and credential files owned by `root:nut` (or `root:upsd` for openSUSE) at mode `0640`. It preserves the distribution shutdown command and flag. It appends a random local primary account and one monitor line, reloads the server, starts the monitor and enables startup. It never stops an active monitor. On an interrupted change, reopen the same step and confirm the original supply. If files changed, preserve the private backup in `/var/lib/poweracorn-setup` and review the installation locally.

For custom settings, a working monitor, multiple supplies or other NUT versions, use the manual review below. Never add a duplicate primary.

### Turn off system shutdown

Turning off the only native monitor removes automatic protection. While it is active, PowerAcorn hides **Scan for UPS** and **Start over** to avoid changing the protected supply.

Schedule a maintenance window on stable utility power. Have the Linux administrator check for other monitor roles and clients first. Protect and compare the current settings with the matching private `before-native-*` backup in `/var/lib/poweracorn-setup`. For PowerAcorn-managed installations, remove any NUT sharing while the primary is still active. Follow your package’s service procedure to retire only this local primary and return its monitor to the previous startup state.

On a managed USB installation, once the Linux administrator has retired the monitor, open **Shutdown → This server → Remove inactive shutdown rule**. Confirm the supply, acknowledge the risk and enter the administrator password. PowerAcorn requires an inactive monitor with startup disabled, zero logged-in clients, active drivers, verified utility power and an exact match to the original backup. It removes the generated account, reloads the NUT server and removes the matching rule. Drivers stay running. Verify the result in Troubleshooting. Automatic host shutdown is now off. To restore protection, run **Turn on server protection** and check the result.

If the removal was interrupted, keep the monitor off until the administrator has checked the files. Retry only when the original backup and remaining rule match. For custom configurations, have the administrator perform the cleanup manually. Remove the matching `poweracorn_local` monitor entry in `upsmon.conf` and its dedicated account in `upsd.users`. Preserve permissions and unrelated changes. Reload the server according to the distribution instructions and verify that other clients still work, readings are current and Troubleshooting reports the expected state. Never disable the shared NUT target or delete the original files as a shortcut.

## 1. Identify the power source

Trace the host’s power cord to a battery-backed outlet. In **UPS devices**, note the NUT identifier for that UPS. Use the identifier in the NUT configuration even if you renamed the device in PowerAcorn. From the host, compare the identifier with the output of the following read-only checks.

```sh
upsc -l localhost
systemctl list-unit-files 'nut*'
systemctl status nut-server.service nut-monitor.service --no-pager
```

In **Troubleshooting → Details**, check the driver and server under **Service health**. Check the monitor startup setting and local primary rules under **Server protection**. A missing unit can mean the distribution uses a different service name. A running monitor can still have an invalid login.

## 2. Review the native settings

Use your distribution’s NUT manual pages (`upsd.users`, `upsmon.conf` and `nut.conf`). Use a maintenance window on stable utility power. Back up the existing NUT directory with ownership and permissions preserved, keep the backup private and retain any working monitor rules. Never paste live credential files into a support request.

For a **new, single-UPS primary only**, the two fragments below illustrate the relationship between a server account and a local monitor. Replace both placeholders before applying anything. Generate a unique random secret locally and use the same value in both files. Keep it separate from PowerAcorn, SSH and SMTP passwords.

In `/etc/nut/upsd.users`, give the monitor only its required role.

```ini
[localmonitor]
    password = REPLACE_WITH_RANDOM_SECRET
    upsmon primary
```

In `/etc/nut/upsmon.conf`, reference that account and the actual UPS identifier.

```text
MONITOR REPLACE_WITH_NUT_ID@localhost 1 localmonitor REPLACE_WITH_RANDOM_SECRET primary
MINSUPPLIES 1
```

- The first `1` counts a supply that actually powers this host. `MINSUPPLIES 1` means this host needs one working supply. Counting an unrelated UPS as another supply could prevent a necessary shutdown.
- Older NUT versions may use `master` for `primary`. Check both local manual pages and use the spelling your installed version supports. Do not configure a second primary for an already managed UPS.
- Review existing directives before editing. Keep one effective `MINSUPPLIES` setting and preserve the distribution’s native `SHUTDOWNCMD`, power-down flag and shutdown integration. Never add SSH commands to NUT callbacks, service stop hooks or the host shutdown path.
- Keep the credential files readable only by root and the required NUT accounts. Review server listeners and keep local monitoring on loopback. The wizard sets `MODE=netserver` on its supported fresh installations. That setting alone does not establish monitor login or network exposure.

### Confirm the effective shutdown path

Use these read-only checks from a trusted terminal. Confirm your distribution uses these paths and review any overrides or duplicate directives. The commands filter out login lines. Do not paste configuration files into support requests.

```sh
sudo grep -E '^[[:space:]]*MODE[[:space:]]*=' /etc/nut/nut.conf
sudo grep -E '^[[:space:]]*SHUTDOWNCMD[[:space:]]' /etc/nut/upsmon.conf
sudo grep -E '^[[:space:]]*POWERDOWNFLAG[[:space:]]' /etc/nut/upsmon.conf
sudo grep -E '^[[:space:]]*(HOSTSYNC|FINALDELAY)[[:space:]]' /etc/nut/upsmon.conf
systemctl cat nut-monitor.service
```

- **Mode**. Confirm the mode starts the intended services. `MODE=none` disables native operation on Debian. The local PowerAcorn configuration uses `netserver`.
- **Host shutdown**. Confirm a single effective `SHUTDOWNCMD` points to the distribution’s approved executable and that it exists and is executable. Use `test -x /sbin/shutdown` for the supported Debian path. Never run the command as a test. A monitor login alone cannot establish this.
- **UPS output**. Compare `POWERDOWNFLAG` with the distribution’s late shutdown integration. On a primary, a critical shutdown can leave this flag so the distribution’s killpower hook requests UPS output off. That can cut power to **every load on the affected outlets**, including other servers or network equipment. Review shared loads and shutdown ordering before enabling protection. Never create the flag or invoke the hook to test it.
- **Timing**. `HOSTSYNC` limits how long a primary waits for secondary clients to disconnect. `FINALDELAY` gives local users and services time after the shutdown notice. The supported package defaults are 15 and 5 seconds respectively. Allow additional time for polling, host shutdown and battery aging. Review any changes against the shortest available runtime under load.

## 3. Verify operation and recovery

Follow the installed package’s instructions to apply the server account and activate the native monitor at boot. Review any service dependencies before restarting services. Do not interrupt an existing protection path during an outage. Check the local journal for confirmed monitor login and fresh data, including after a planned maintenance reboot.

```sh
systemctl is-enabled nut-server.service nut-monitor.service
systemctl is-active nut-server.service nut-monitor.service
journalctl -b -u nut-server.service -u nut-monitor.service -n 60 --no-pager
```

If login fails, compare the identifier, role, username, file permissions and secret locally. If the new configuration cannot be verified, restore the private backup with the original permissions and recheck the original service states. A matching **Shutdown rules for local UPS devices** indicator only confirms that PowerAcorn recognized a rule.

Use an **isolated VM** with NUT’s dummy driver, no real downstream clients, and a harmless recorder in place of the VM’s shutdown action for end-to-end tests. Verify boot, communication loss, recovery, and the native critical-power response with PowerAcorn stopped. Never perform a forced shutdown or cut power on the production UPS as a setup test. Keep the recorder out of the production configuration.

See the [NUT configuration guide](https://networkupstools.org/docs/user-manual.chunked/Configuration_notes.html) and [PowerAcorn safety scenarios](TESTING.md#required-safety-scenarios). The [two-boot VM test](TESTING.md#native-protection-in-a-disposable-vm) covers a Debian 13 fixture. Physical equipment and full distribution installs still need validation.

## Allow time for other devices

When the server shuts down on critical battery, the distribution’s final NUT hook may ask the UPS to cut power to its outlets. A NAS can still be writing data at that point. Keep the server’s shutdown path independent. PowerAcorn never waits inside NUT or changes outlet delays.

The time available after an SSH request depends on how long it takes to reach critical battery, the monitor’s final delay, the server’s shutdown time and any effective UPS delay. The battery can run out sooner. A one-minute difference between runtime thresholds can shrink to seconds if load rises. Charge and runtime can change independently. A charge warning alone does not establish what will trigger low battery.

In **UPS devices → Edit → Supported features**, compare the reported limits, NUT driver version and outlet delays with your UPS manual. A front-panel setting such as reserved runtime may affect the UPS’s own low-battery signal. The driver settings `offdelay` and `ondelay` concern outlet shutdown and startup. A reported setting does not guarantee the actual delay.

Some CyberPower USB models round down to whole minutes. A reported 20-second delay could therefore leave no extra time. The NUT [2.8.1 driver manual](https://github.com/networkupstools/nut/blob/v2.8.1/docs/man/usbhid-ups.txt) and [2.8.3 driver manual](https://github.com/networkupstools/nut/blob/v2.8.3/docs/man/usbhid-ups.txt) describe version-specific behavior. Other models vary. Start by moving remote shutdown earlier and leave the UPS settings alone.

For an owner-approved test, use isolated equipment, current backups, normal load and local access to power the devices back up. Record when each device finishes, when the outlets turn off and what actually restarts. Compare those observations with the Shutdowns, Events and Readings exports. A successful SSH reply or a lost ping alone cannot establish power-off.

## Automatic power recovery

A NAS that shuts down on battery may stay off if the power comes back before the UPS switches off its outlets. The NAS needs a real interruption to start again. If a manual restart is practical, leave automatic recovery off.

Under **Shutdown → This server**, PowerAcorn offers **Automatic power recovery** when it can verify a single managed local USB supply, active native protection, a matching configuration and the NUT command `shutdown.return`. It checks the command list automatically without sending a command. A pair of separate load-off and load-on commands is insufficient. The server might lose power before sending the second command.

**This affects the whole UPS.** NUT shuts down this server and may shut down other NUT clients. The distribution’s final shutdown hook asks the UPS to switch off its output. Some units skip the cycle or stay off when utility power is already present. The command list, model and reported delays cannot prove what happens. Before enabling, verify this behavior on isolated equipment, check that every attached load can safely lose power and set each device, including the server, to start when power returns. Leave recovery off if any of these checks are uncertain.

1. While on utility power, turn on the switch, choose the wait and confirm with your administrator password. Both waits default to five minutes. Each accepts 1 to 60 minutes.
2. PowerAcorn starts waiting only after an automatic SSH shutdown command succeeds. **Test shutdown**, a network check and a previous History entry cannot start it. Every enabled SSH device on that UPS must have accepted its command before the restart request. A successful command does not prove shutdown finished.
3. The wait for continuous utility power starts at the first verified online reading. **Advanced timing** sets the minimum time for devices to finish, counted from the last accepted command. The later deadline wins. For example, a command at 7:00 and power returning at 7:02 give an earliest request of 7:07 with both defaults.
4. Check **UPS monitor** or **Shutdown → This server** for the scheduled time. Turn the switch off to cancel before handoff. An interruption or reading gap restarts the stable power wait. Low battery or forced shutdown takes priority. Native NUT never waits for these timers.
5. PowerAcorn asks NUT once. It cannot cancel an accepted request or guarantee the outlets restarted. Check the server and devices locally. If any stayed off, start them manually. Check **History → Events** for scheduled, canceled, requested and failed recovery. In **Alerts**, select **Power recovery scheduled** and **Power recovery needs attention** for email. An offline router may prevent delivery.

If the automation service restarts on the same boot it needs a full new interval of stable readings. A host reboot clears the pending request. A request more than two hours after the last accepted shutdown is skipped. If support changes, an enabled setting stays visible so you can turn it off. PowerAcorn never writes UPS delay settings or modifies the native shutdown command for recovery.
