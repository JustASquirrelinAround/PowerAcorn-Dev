# Device compatibility

PowerAcorn suggests an SSH command based on the guide you choose. Firmware, the account’s permissions and the location of the shutdown program can all affect whether it works. See [device setup](INSTALL.md#remote-device-shutdown) and [what a connection test checks](INSTALL.md#test-a-real-shutdown).

## Hardware reports

These are the physical results the maintainer has reported so far. A dash means no separate result was recorded. The original reports did not include the PowerAcorn build number.

| Equipment | Firmware | SSH login | Manual shutdown | Automatic shutdown and recovery |
| --- | --- | --- | --- | --- |
| Ubiquiti Dream Machine SE | UniFi OS 6.0.19 | Passed | — | — |
| UniFi NAS, model unspecified | Not recorded | Passed during manual test | Passed | — |

A successful login checks the account. A permission check can confirm some command privileges without running the command. Only an observed power-off demonstrates shutdown. An automatic outage test also checks timing and what comes back when utility power returns.

## Setup guides

Treat these as starting points. Record the exact device, OS or firmware and test outcome before extending a hardware report to another model. The NAS result above does not qualify the UniFi console guide.

| Guide | What to check on the device |
| --- | --- |
| Ubiquiti UniFi OS console | Use the console SSH account. Leave enough time for equipment that depends on its network. |
| Synology NAS · DSM | Enable SSH in Terminal & SNMP. Check the administrator account can use sudo and the Synology power utility. |
| Linux, including Debian and Ubuntu | Check the systemd or shutdown program path and the account’s sudo policy. |
| Proxmox VE | Check the host account and allow time for guests to stop. |
| TrueNAS SCALE | Check SSH service startup, the login account and the power command path. |
| QNAP NAS · QTS | Check SSH access and whether the login can shut down the NAS. |
| macOS | Enable Remote Login and verify that the account can use sudo. |
| Windows · OpenSSH | Check the OpenSSH Server service and shutdown privilege. New setups force apps to close and can lose unsaved work. |
| pfSense or OPNsense | Check shell access, the shutdown program and the network path other devices need. |

Use **Custom command** for other equipment. Keep passwords out of the command field. The [1.0 checklist](TESTING-1.0.md) includes a results table for new reports. For PowerAcorn server requirements, see [supported Linux hosts](INSTALL.md#host-requirements).

## Accelerated discharge

The maintainer reported this field test during Build 43 testing. The exports did not identify the exact build or the device firmware for this run. The server ran Debian 13.8 with NUT 2.8.1, `usbhid-ups` and CyberPower HID 0.8. The CyberPower PR750LCD3C identified itself as CPS. It reported a 35% charge warning, no low-charge limit, 300 seconds of low runtime and 20/30 seconds for outlet shutdown/startup. Actual outlet timing was unmeasured.

The operator deliberately increased the load. Runtime went from 2,680 to 1,477 seconds in three minutes. At 448 seconds on battery, NUT reported low battery with 35% charge and 360 seconds remaining. Forced shutdown followed four seconds later. Those readings do not establish which internal limit caused the signal.

| Device | Runtime threshold | Command result before low battery | Observed outcome |
| --- | ---: | ---: | --- |
| Mac mini | 8 min | 14.381 s | Command succeeded. Power-off unverified. |
| UniFi NAS | 8 min | 13.272 s | Shutdown started. Outlet power was lost before completion. |
| Dream Machine | 7 min | 5.491 s | Shutdown started. Outlet power was lost before completion. |

The maintainer received emails for the switch to battery, low battery and forced shutdown. No restoration or device recovery email arrived. The exact alert selections and delivery logs for this run are unknown. Check the restoration alert after a server restart on the next test.

The recorded times are results, so the exact trigger, dispatch and power-off times remain unknown. The operator confirmed native server shutdown and subsequent loss of outlet power. All three devices later replied on the network. Automatic restart, service readiness and the exact return of utility power remain unverified.
