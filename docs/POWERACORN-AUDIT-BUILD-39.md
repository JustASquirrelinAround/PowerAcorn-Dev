# PowerAcorn audit: Build 39 and the path to 1.0.0

Reviewed source: `work` at `af08226` (Build 39). Scope: device setup and SSH changes in Builds 34 to 39, then the work needed for 1.0.0. This is advice. AGENTS.md takes precedence where they conflict.

The review was read-only. Nothing was changed in the code while it was done.

## Checks run

| Check | Result |
| --- | --- |
| `gofmt -l cmd internal` | Clean |
| `go vet ./...` | Pass |
| `go test ./...` | Pass |
| `go test -race ./...` | Pass |
| `npx tsc --noEmit` in `ui` | Pass |
| `npx playwright test` (full suite, 80 tests) | 80 passed in 2.3 minutes. Run as an unprivileged user, because the demo refuses root. |
| Coverage by package | 67 to 96 percent. `internal/secret` has no direct tests. |
| `govulncheck` | Not run. The review environment blocks `vuln.go.dev`. CI runs it in the Foundation workflow. |
| `packaging/check-isolation.sh` | Failed in the review environment only, because it found an older Go install on `PATH`. Not a project defect. |

Physical hardware, real shutdowns and real power loss were not tested.

## Part 1: Device setup and SSH changes

### What works well

- **Test shutdown** (`internal/live/service_linux.go` `testShutdown`, `internal/web/devices.go` `testDeviceShutdown`). It requires the administrator password on every test. It needs fresh verified utility power, checked before login and again right before sending. It never queues or retries, never changes the automatic switch, refuses to run during an automatic attempt and warns when the device provides the network.
- **Login check before save** (`internal/web/ssh_login.go`). A mistyped device password is caught during setup, not during an outage. The HMAC receipt binds the session, settings revision, endpoint, fingerprint, username and password, so no unsaved password stays on the server and any later change forces a new check.
- **Device guides** (`ui/src/SSHFields.tsx`). The steps are specific and accurate in tone.

### Findings and tasks

Ordered by importance.

#### 1. Background reachability checks conflict with AGENTS.md and can block real shutdowns

AGENTS.md still says "No … background watches". Build 36 added `internal/live/availability_linux.go` and `reachability_linux.go`, which check every enabled device around the clock: an ICMP echo, then a TCP connection to the SSH port if the echo fails. The interval is 30 seconds normally and 10 seconds during and after an outage.

Windows blocks ICMP echo by default and macOS stealth mode can hide from it, so those devices get the TCP fallback about 2,880 times a day. Each one appears in the device's SSH log as a connection closed before login. Tools such as fail2ban or sshguard may count those and block the PowerAcorn server, which would then fail to deliver the real shutdown.

- [ ] Probe only from the first verified on-battery reading until about 15 minutes after verified utility power returns. Stop all probes outside that window.
- [ ] Update AGENTS.md, REQUIREMENTS.md and SECURITY.md so the rules describe exactly what runs, or remove the feature.
- [ ] Add a test that no probe runs on steady utility power.

#### 2. Remove the redundant password confirmation field

`ui/src/SSHPassword.tsx` asks for a new password twice, offers a reveal control and then verifies the login. The login check already proves the password is correct.

- [ ] Remove the confirmation field and its `match`/`mismatch` states. Keep the reveal control and the login check.
- [ ] Update the related browser tests and SECURITY.md ("compare both entries in the browser").

#### 3. Default the Synology and macOS presets to `sudo -S`

Both presets use `sudo -n`, but administrator accounts on DSM and macOS normally require a password for sudo. Users have to notice the help text and switch. `internal/sshcheck/command_test.go` already uses `sudo -S /sbin/shutdown -h now` for the Mac case.

- [ ] Change the Synology preset to `sudo -S /usr/syno/sbin/synopoweroff` and the macOS preset to `sudo -S /sbin/shutdown -h now`.
- [ ] Update the help text to match.

#### 4. Reduce presets and mark untested ones

There are 11 presets against the three in the brief. "Generic Linux" and "Linux · systemd" use the same command. ROADMAP.md says physical validation is still open, and AGENTS.md says not to claim device compatibility before testing.

- [ ] Merge "Generic Linux" and "Linux · systemd".
- [ ] Label presets that haven't been tested on the device itself, for example "Setup guide, not yet tested on this device". Remove the label as hardware tests pass.

#### 5. Shorten the new-device wizard

`ui/src/Protection.tsx` has six steps: details, Prepare the device, SSH connection, Verify SSH login, Shutdown command and timing, Review and save. Test connection, turning the switch on and Test shutdown come after.

- [ ] Fold "Prepare the device" into the SSH connection step as collapsible help.
- [ ] Move the command step before the login check, so one check covers login and the read-only permission query. This removes the separate Test connection on first setup.

#### 6. Remove the saved password when a device is removed

The editor says "If you saved a password, remove it in the SSH connection step first."

- [ ] Removing a device should also remove its encrypted password and stored keys in the same confirmed action.

#### 7. Smaller issues

- [ ] **Windows timeout.** `shutdown.exe /s /t 0` can wait on apps with unsaved work, which drains the battery during an outage. Microsoft documents that a timeout above 0 implies `/f`. Consider `shutdown.exe /s /t 5` and update the exact match in `internal/sshcheck/command.go`.
- [ ] **Windows privilege check.** The `whoami /priv` check hasn't been tested on a real PC. Validate that a passing result means the SSH account can actually shut the PC down.
- [ ] **Test shutdown blocks some normal utility states.** `VerifiedPower` accepts only `OL` and `OL CHRG`, so a UPS reporting `BOOST` or `TRIM` can't run a test. Keep the strict rule, but say why in the dialog message.
- [ ] **Dropped connection during a test.** `ui/src/ShutdownTest.tsx` reports a timeout or lost connection as `shutdown_failed`. Losing the connection is expected when testing the router. Report it as uncertain, matching the server.

#### 8. Run the full browser suite in CI

`.github/workflows/foundation.yml` runs Playwright with a `--grep` list that skips most of `states.spec.ts`, including the new SSH setup and shutdown test flows.

- [ ] Run the full suite in CI. It took 2.3 minutes in the review.

## Part 2: Path to 1.0.0

ROADMAP.md defines 1.0 as tested multi-UPS and multi-device protection, independent native protection, recoverable setup and accessible management on supported Linux systems. Its release gates add owner approval of the release and license. Most of the software exists. The remaining work is mainly real-world validation and a scope decision.

### Required

1. **Cut the backlog.**
   - [ ] Move the "Pending within 0.1" items that aren't needed for a home user to a "Later" section: multi-user identity and roles, serial and SNMP provisioning, active UPS controls, general driver edits, browser-managed remote NUT, other drivers, and NUT configuration import and editing. Several conflict with AGENTS.md, for example UPS output control.
2. **Test on real hardware.** Everything so far uses simulators, VMs and containers. The owner should run these on their own equipment:
   - [ ] A real power pull on one USB UPS, including native shutdown of the PowerAcorn server.
   - [ ] One real SSH shutdown each for a Synology NAS, a UniFi console and a Linux computer.
   - [ ] Power returning and devices restarting.
   - [ ] An install on a Raspberry Pi (arm64).
   - [ ] Record the tested hardware as the supported list in the README.
3. **Reliability (roadmap 0.3).**
   - [ ] Upgrades from older builds.
   - [ ] About a week of continuous monitoring.
   - [ ] History retention, backup and restore.
   - [ ] Interrupted setup on at least Debian, Ubuntu and Fedora.
4. **Freeze safety behavior.**
   - [ ] Resolve finding 1, then stop adding device features until 1.0. Recent builds each added a safety-relevant path, and 1.0 needs a stable target to validate.
5. **License.**
   - [ ] Owner decides whether to keep the custom PowerAcorn License. GitHub reports it as unidentified. It's a listed release gate.
6. **Version tag.**
   - [ ] Tag `v1.0.0`. `internal/updates/releases.go` already handles the transition: preview installs treat `v1.0.0` as newer, and stable installs ignore previews.
   - [ ] Update INSTALL.md and the release checklist for stable releases.

### Recommended

- [ ] **Docs.** The docs folder is about 44,000 words, and ROADMAP.md is mostly a build log. For 1.0, users need short INSTALL, QUICKSTART and SECURITY pages and a known-limits section. Move build history to release notes.
- [ ] **Shutdown order.** PowerAcorn deliberately never acts on the UPS forced-shutdown (`FSD`) flag, so other devices must shut down before the server's own low-battery shutdown. Make sure Preview and the README say this plainly.
- [ ] **Encryption tests.** Add direct tests for `internal/secret`. It has only indirect coverage through `internal/sshcheck`.

## Suggested order

1. Finding 1, because it's the only one that could stop a real shutdown.
2. Findings 2 to 6, which simplify setup.
3. The hardware test pass.
4. Everything else.
