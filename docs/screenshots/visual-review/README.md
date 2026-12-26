# PowerAcorn page review (archive)

These examples preserve the layout and behavior under review in earlier builds. See the [current dashboard gallery](../current/README.md) for the latest examples.

These Chromium screenshots use the embedded PowerAcorn interface with test UPS readings, simulated service responses and local timestamps. The sign-in examples render the installed HTML template and stylesheet. No hardware was connected.

## Build 28 updates

The [sidebar notice](update-badge.png) opens the release details on [desktop](update-dialog-1280.png) and [phone](update-dialog-360.png). The examples use a fictional newer release so the button stays visible during tests. The About page below shows the daily check setting.

## Shutdown markers on the UPS monitor

With 51 minutes left, follow the right mark to the NAS at 8 minutes and the left mark to the Dream Machine at 5 minutes. Compare [desktop](shutdown-lines-1440.png), [tablet](shutdown-lines-768.png) and [phone](shutdown-lines-360.png). The [long name example](dense-360.png) shows how the lines extend when a name wraps.

Compare the same three names on [desktop](long-1280.png), [tablet](long-720.png) and [phone](long-360.png). Words stay intact and each number stays with its unit. When [a single word is too wide](unbroken-720.png), the limits stay on the bar and the names move to **Automatic shutdown**.

With [four runtime limits](summary-1440.png), the bar shows the range and **Automatic shutdown** lists the four device names. The two charge limits still have their own lines. Compare the [tablet](summary-768.png) and [small phone](summary-320.png) layouts. In the [440 px example](shutdown-lines-440.png) both names fit under the bar, so the extra section disappears.

Compare the same on-battery reading on [desktop](markers-1280.png), [tablet](markers-768.png) and [phone](markers-360.png). The gateway and NAS share a mark at 4 and 5 minutes. The [online monitor](runtime-online.png) shows the current estimate once. On battery, the UPS has 18 minutes left and the label above the bar shows the 27-minute estimate from before the outage. In the [lighter load example](runtime-expanded.png), the estimate rises to 36 minutes and the mark stays at 27 minutes. Storage uses 35% charge. Compare the [80% charge example](charge-80-360.png) to see the label follow its mark. The workstation uses elapsed time and the switch uses the UPS low battery signal. These are example settings, not recorded shutdowns.

## Combined Build 24

| View | Phone | Tablet | Desktop |
| --- | --- | --- | --- |
| Shutdown results | [360](shutdown-history-360.png) | [768](shutdown-history-768.png) | [1280](shutdown-history-1280.png) |
| About and release check | [360](update-check-360.png) | [768](update-check-768.png) | [1280](update-check-1280.png) |

The [driver editor](driver-settings.png) shows a reviewed interval. The [restore dialog](match-ups.png) matches a former UPS identifier to the new server. Version and release responses in screenshots are fixtures.

## Installed interface

Use **Edit** to update a device, **Test connection** to check login and permissions, and **Preview** to review timing. The switch shows whether automatic shutdown is on. Server protection has its own page.

| Editor | Desktop | Tablet | Phone |
| --- | --- | --- | --- |
| SSH connection | [1280 px](ssh-login-1280.png) | [768 px](ssh-login-768.png) | [360 px](ssh-login-360.png) |
| Choose events | [1280 px](alert-filters-1280.png) | [768 px](alert-filters-768.png) | [360 px](alert-filters-360.png) |
| Remove a USB UPS | [1280 px](remove-usb-1280.png) | [768 px](remove-usb-768.png) | [360 px](remove-usb-360.png) |

## Gallery

Inspect [a battery sample at 320 px](inspect-320.png). The screenshots use a sample source ref. A running installation displays its own ref when available.

Compare the [network role and timer](network-role-1280.png), [Preview warning](router-order-768.png), [enable warning](device-enable-360.png), [sudo password option](sudo-setup-1280.png) and [permission result](sudo-permission-768.png) in Dev Build 24. Each view is available at 360, 768 and 1280 pixels.

Compare the date and time controls during USB setup on [desktop](date-setup.png) and [phone](date-setup-phone.png) with Preferences and Remember these UPS devices below.

The [single-UPS monitor](desktop-single-ups.png) opens directly to readings. The expanded view includes status codes and device details on [desktop](desktop-expanded-monitor.png), [tablet](tablet-expanded-monitor.png) and [phone](phone-expanded-monitor.png). Compare the [phone during an outage](outage-all-360.png) with [server protection settings](desktop-native-evidence.png). Last known states carry timestamps. The monitor never infers automatic shutdown from a live reading.

| Page | Desktop, light | Tablet, dark | Phone, dark |
| --- | --- | --- | --- |
| Removing an inactive shutdown rule | [1280 px](retired-monitor-1280.png) | [768 px](retired-monitor-768.png) | [360 px](retired-monitor-360.png) |
| Sign in | [1280 px](sign-in-1280.png) | [768 px](sign-in-768.png) | [360 px](sign-in-360.png) |
| First UPS connection help | [1280 px](first-ups-setup.png) | [768 px](first-ups-setup-768.png) | [360 px](first-ups-setup-360.png) |
| UPS monitor | [1280 px](ups-monitor-1280.png) | [768 px](ups-monitor-768.png) | [360 px](ups-monitor-360.png) |
| Signed-out monitor | [1280 px](guest-credit-1280.png) | [768 px](guest-credit-768.png) | [360 px](guest-credit-360.png) |
| History → Events | [1280 px](history-1280.png) | [768 px](history-768.png) | [360 px](history-360.png) |
| History → Outages | [1280 px](history-outages-1280.png) | [768 px](history-outages-768.png) | [360 px](history-outages-360.png) |
| History → Readings | [1280 px](hourly-history-1280.png) | [768 px](hourly-history-768.png) | [360 px](hourly-history-360.png) |
| History → Readings with a selected sample | [1280 px](inspect-1280.png) | [768 px](inspect-768.png) | [360 px](inspect-360.png) |
| History → Readings before the first sample | [1280 px](empty-readings-1280.png) | [768 px](empty-readings-768.png) | [360 px](empty-readings-360.png) |
| Shutdown → This server | [1280 px](this-server-1280.png) | [768 px](this-server-768.png) | [360 px](this-server-360.png) |
| Shutdown → Other devices | [1280 px](device-switches-1280.png) | [768 px](device-switches-768.png) | [360 px](device-switches-360.png) |
| Turn on device shutdown | [1280 px](device-enable-1280.png) | [768 px](device-enable-768.png) | [360 px](device-enable-360.png) |
| UPS devices | [1280 px](ups-devices-1280.png) | [768 px](ups-devices-768.png) | [360 px](ups-devices-360.png) |
| UPS devices → Edit | [1280 px](ups-edit-menu-1280.png) | [768 px](ups-edit-menu-768.png) | [360 px](ups-edit-menu-360.png) |
| UPS devices → Add a UPS | [1280 px](add-a-ups-1280.png) | [768 px](add-a-ups-768.png) | [360 px](add-a-ups-360.png) |
| USB changes with protection active | [1280 px](usb-protected-1280.png) | [768 px](usb-protected-768.png) | [360 px](usb-protected-360.png) |
| UPS devices → Add a UPS → Remember these UPS devices | [1280 px](remember-these-ups-devices-1280.png) | [768 px](remember-these-ups-devices-768.png) | [360 px](remember-these-ups-devices-360.png) |
| Returning to import | [1280 px](returning-import-1280.png) | [768 px](returning-import-768.png) | [360 px](returning-import-360.png) |
| Alerts | [1280 px](alerts-1280.png) | [768 px](alerts-768.png) | [360 px](alerts-360.png) |
| Troubleshooting | [1280 px](troubleshooting-1280.png) | [768 px](troubleshooting-768.png) | [360 px](troubleshooting-360.png) |
| Settings → Password and sign-ins | [1280 px](password-and-sign-ins-1280.png) | [768 px](password-and-sign-ins-768.png) | [360 px](password-and-sign-ins-360.png) |
| Settings → Sharing and access | [1280 px](sharing-and-access-1280.png) | [768 px](sharing-and-access-768.png) | [360 px](sharing-and-access-360.png) |
| Settings → Preferences | [1280 px](preferences-1280.png) | [768 px](preferences-768.png) | [360 px](preferences-360.png) |
| Settings → Backup and restore | [1280 px](backup-and-restore-1280.png) | [768 px](backup-and-restore-768.png) | [360 px](backup-and-restore-360.png) |
| Settings → About | [1280 px](about-1280.png) | [768 px](about-768.png) | [360 px](about-360.png) |

## Alerts

Compare email delivery results on [desktop](mail-1280.png) and [phone](mail-360.png). [Choose events](phone-operations-inbox.png) filters Recent alerts independently of the email rules.

## Sidebar

The [dark sidebar](sidebar-dark.png) and [light sidebar](sidebar-light.png) show the six destinations and the GitHub link on the author name and logo at 1041 CSS pixels. At 1040 pixels the [compact selector](ups-monitor-768.png) takes over and keeps the selected page.

## Navigation and forms

- [Settings menu on desktop](settings-menu.png), [Settings menu on a phone](settings-menu-phone.png) and [compact navigation](choice-list.png) with keyboard focus
- Setup checklist with [steps remaining](setup-checklist.png), [all steps complete](setup-complete.png) and [a battery review due on mobile](setup-review-360.png)
- [Email provider](email-provider.png)

## Theme and confirmations

- [Desktop theme menu](theme-desktop.png) and [phone theme menu](theme-phone.png)
- [Saved battery dates](battery-saved.png) and [cleared dates on a phone](battery-toast-phone.png)

## Editing battery dates

- Review estimates on [desktop](battery-estimate.png) and [phone](battery-estimate-phone.png)
- [Centered desktop editor](battery-dialog-1440.png), [tablet](battery-dialog-768.png) and [phone](battery-dialog-360.png)
- [Unsaved changes](battery-unsaved.png), [retry after a failed save](battery-retry.png) and [confirmed save](battery-saved.png)

## Other states

- [First UPS](first-ups-setup.png) and [USB review](browser-ups-setup.png)
- [Multiple UPS alerts](overload-768.png) and [one unavailable driver](phone-one-driver-unavailable.png)
- [Email server configuration](smtp-360.png) and sampled readings on [desktop](trends-1280.png) and [phone](trends-360.png)

The layout test also checks 320 px. See [testing notes](../../TESTING.md) for the fixture and command.

## About

The [system information example](about-system.png) uses a simulated NUT driver and an example source revision. Compare a search for React DOM on [desktop](about-components-1280.png) and [phone](about-components-360.png).
