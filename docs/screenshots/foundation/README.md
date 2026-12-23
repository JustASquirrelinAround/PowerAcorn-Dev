# Foundation screenshots

See the [current page review](../visual-review/README.md) for all installed pages. This folder also retains screenshots from earlier development passes.

The expanded monitor shows grouped input, output, and battery readings, with NUT codes explained under **NUT status details**. See [desktop in light mode](desktop-expanded-monitor.png) and [phone in dark mode](phone-expanded-monitor.png) with test readings.
The [first UPS screen](first-ups-setup.png) shows what to do before the installed monitor receives readings.
The [USB setup review](browser-ups-setup.png) shows the display name, selected device, and driver. The [phone setup screen](phone-setup-usb-permissions.png) shows USB permission recovery after a driver start failure.
The start-over review identifies the UPS and explains the interruption before confirmation on [desktop](ups-start-over-light.png) and [phone](ups-start-over-dark.png).
The installed view shows [live UPS inventory and display name editing](installed-ups-devices.png) and [Settings during a NUT outage](phone-installed-settings.png).
Existing local devices can be selected in [Add a UPS → Remember these UPS devices](desktop-nut-import.png) and reviewed later in the [saved inventory on a phone](phone-saved-inventory.png) during a NUT outage.
The installed History page shows retained power events and CSV export controls in a [desktop table](desktop-power-history.png) and a [phone list](phone-power-history.png).
The React review also includes the [monitor on a phone in dark mode](phone-dark.png) and [stale readings on a tablet](tablet-stale.png).

For the current menus and editors, see the [installed dashboard](../visual-review/README.md).

## Responsive review

The installed-profile review uses fixture data for the [phone inventory](review-phone-inventory.png), [phone device mappings](review-phone-mappings.png), [tablet monitor](review-tablet-monitor.png), and [desktop History](review-desktop-history.png). The History capture uses the full 512-event fixture.

## Wording and help review

The browser review captures the [installed sign-in help](phone-installed-signin-help.png), [battery guidance on a narrow phone](phone-battery-guidance.png), [monitoring tool instructions](phone-integration-help.png), and [backup restore dialog](desktop-backup-help.png). The captures use test data and temporary local credentials.

## Guest monitor and administrator password

The [phone guest monitor](phone-guest-monitor.png) and [desktop password change](desktop-password-change.png) show the installed interface with fixture data.

## Interrupted setup and service health

The [desktop setup recovery review](desktop-setup-recovery.png) shows the password confirmation for interrupted USB setup. The [phone Diagnostics view](phone-service-health.png) shows current UPS readings alongside an unavailable history journal and independently reported native NUT service states. Both captures use test fixtures.

## Read-only HTTP monitor

The [desktop monitor](desktop-http-monitor.png) and [phone monitor](phone-http-monitor.png) show the second UPS selected in the HTTP browser fixture. Both screens show current guest readings and the read-only label.
The [desktop System panel](desktop-http-monitor-settings.png) shows the listener address after enabling the monitor. The [phone configuration dialog](phone-http-monitor-settings.png) shows a port conflict. Both use test fixtures.

## Independent UPS readings

The [desktop monitor](desktop-one-driver-unavailable.png) shows current battery readings on the rack UPS during a driver disconnect on the desk UPS. The [phone monitor](phone-one-driver-unavailable.png) shows the reason the desk UPS readings are unavailable. Both captures use test fixtures.

## Critical UPS status

The [phone monitor](phone-forced-shutdown.png) shows forced shutdown and low battery. The [desktop monitor](desktop-ups-output-off.png) shows the UPS output off while the NUT readings are current. Both captures use test fixtures.

## Monitor access and last known power

The System page shows sign-in required, the HTTP monitor blocked, and the installed build on [desktop](desktop-monitor-access.png) and [phone](phone-monitor-access.png). The [phone outage view](phone-last-known-power.png) shows the last observed power state and timestamp for a UPS whose driver disconnected. The captures use test fixtures.

## Signed-in browsers

Access & security lists the current browser and a second session by address and activity time on [desktop](desktop-administrator-sessions.png) and [phone](phone-administrator-sessions.png). Both captures use fictional sessions from the browser test.

## Outage reports

History shows two battery events for the rack UPS on [desktop](desktop-outage-reports.png) and [phone](phone-outage-reports.png). One report shows an observed duration. The other identifies a reading gap. Both captures use fixture readings.

## Multi-UPS maintenance and configuration changes

Battery health compares three UPSes on [desktop](desktop-battery-records.png), [tablet](tablet-battery-records.png) and [phone](phone-battery-records.png). The fixture includes a missing reading, an overdue review and a UPS replacement warning. [Diagnostics](desktop-configuration-changes.png) and [UPS setup](phone-configuration-changes.png) show a changed managed file. The Diagnostics fixture also shows a failed native shutdown monitor alongside current UPS readings.

## First setup with matching USB devices

- [Select and name two units on desktop](desktop-usb-group.png) and [review the group on a phone](phone-usb-group.png). The fixtures use two devices with the same model and different Linux USB ports.
- [Sign-in help on a phone](phone-installed-signin-help.png) shows the local administrator command in the installed form.

## Installed operations and access

- The [single-UPS monitor](../visual-review/desktop-single-ups.png) shows current readings and session events. Shutdown checks are in [Troubleshooting](../visual-review/troubleshooting-1280.png).
- [Native protection diagnostics](desktop-native-evidence.png) shows a running monitor with incomplete primary coverage and disabled boot startup.
- [Security activity](desktop-security-activity.png) shows a reset from the host terminal, successful inventory removal and a failed sign-in.
- [Email on desktop](mail-1280.png) and [email on a phone](mail-360.png) distinguish relay acceptance from failed delivery. These are fixture results.
- [Desktop outage chart](desktop-outage-reports.png) and [phone outage chart](phone-outage-reports.png) exclude the outage with a reading gap from comparison.

## Remote email and sampled readings

- [SMTP editor on desktop](smtp-1280.png) and [on a phone](smtp-360.png) show an implicit TLS relay with empty SMTP credential fields. The [disable confirmation](smtp-disable-360.png) explains what will be removed.
- [Desktop history](trends-1280.png) and [phone history](trends-360.png) show a gap in input voltage samples.
- [Driver startup information](desktop-native-evidence.png) uses installed-profile fixtures.

## Email previews

These Chromium previews use synthetic messages decoded locally, with the embedded logo resolved from each message.

- Test email on [desktop](email-test-720.png) and [phone](email-test-375.png)
- [On battery alert in dark mode](email-on-battery-375.png)
- [Utility restored with interrupted readings](email-utility-restored-720.png)

The optional system shutdown review is available after setup on [desktop](system-shutdown-1280.png) and [phone](system-shutdown-360.png). Installed fixtures also cover [adding a USB UPS](desktop-usb-change.png), [driver capabilities](phone-driver-capabilities.png) and [SSH password setup](../visual-review/ssh-login-360.png).

## Second audit follow-up

Playwright captured these screens in Chromium with fixture readings and local API responses.

- UPS overload and replacement warning on [desktop](overload-1280.png), [tablet](overload-768.png) and [phone](overload-360.png).
- [Communication loss for three UPSes](outage-all-360.png) with timestamps and a link to shutdown diagnostics.
- [Interrupted Start over review](recover-reset.png).
- Voltage history and filter placement on [desktop](trends-1280.png) and [phone](trends-360.png).

## Third audit follow-up

These browser fixtures use synthetic data and never activate a live NUT service.

- [Choose the host supply on desktop](system-shutdown-1280.png) and [compare identical units on a phone](system-shutdown-360.png).
- [Failed protection check](shutdown-failed.png) and [confirmed native monitoring](shutdown-enabled.png).
- [Recover a USB membership change on a tablet](recover-usb-change.png).
- [Remote NUT connection help and simultaneous low battery and overload](remote-offline.png).
