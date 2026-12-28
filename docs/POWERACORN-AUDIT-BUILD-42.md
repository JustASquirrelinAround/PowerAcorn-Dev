# PowerAcorn follow-up audit: Build 42

Reviewed source: `work` at `cfcd206` (Build 42), 13 commits after the [Build 39 audit](POWERACORN-AUDIT-BUILD-39.md). Build 43 (`0366a4e`) landed afterward. It only removes the dashboard page outline and adds a test, so these findings still apply.

This is advice. AGENTS.md takes precedence where they conflict. The review was read-only.

## Checks run

| Check | Result |
| --- | --- |
| `gofmt -l cmd internal` | Clean |
| `go vet ./...` | Pass |
| `go test ./...` | Pass |
| `go test -race ./...` | Pass |
| `npx tsc --noEmit` in `ui` | Pass |
| `npx playwright test` (full suite, 81 tests) | 81 passed in 3.5 minutes. Run as an unprivileged user, because the demo refuses root. |
| Coverage | `internal/secret` 87 percent (was 0), `internal/live` 75.4, `internal/web` 82.6, `internal/updates` 68.2 |
| `govulncheck` | Not run. The review environment blocks `vuln.go.dev`. CI runs it. |

Physical hardware, real shutdowns and real power loss were not tested.

## Build 39 findings: status

| # | Finding | Status |
| --- | --- | --- |
| 1 | Background reachability checks | Improved, not as recommended. Checks still run continuously. The TCP fallback now backs off from 1 minute to 15 minutes, about 96 bare connections a day per device instead of about 2,880. Probes yield to shutdown attempts and retries. AGENTS.md was changed to allow the checks. |
| 2 | Password confirmation field | Not done. `ui/src/SSHPassword.tsx` still asks for new passwords twice. |
| 3 | Synology and macOS `sudo -S` default | Done. |
| 4 | Presets | Mostly done. The two Linux presets were merged into one with an alternative command, leaving 9 presets. The app has no "untested" labels, although the roadmap requires unverified combinations to stay labeled as guides. |
| 5 | Wizard length | Partly done. The permission check now runs automatically before saving, so first setup needs no separate Test connection. The wizard still has six steps, and "Prepare the device" is still a separate step. |
| 6 | Device removal | Done. Removal deletes the saved password and keys unless another device uses the same login. |
| 7 | Smaller issues | Done. Windows defaults to `shutdown.exe /s /f /t 0` with an unsaved-work warning. Test shutdown explains BOOST/TRIM, replace-battery and other blocking states. A dropped connection reports uncertain. |
| 8 | Full browser suite in CI | Partly done. CI runs 26 of 81 tests. |

## Open tasks from Build 39

- [ ] **Owner decision on AGENTS.md.** Confirm the new rule that allows informational ping checks with infrequent TCP fallback. Clarify "background rehearsal watches", for example "rehearsal tools or watches that act on devices".
- [ ] **TCP fallback during outages.** While on battery and in the five minutes after power returns, `internal/live/availability_linux.go` resets the TCP backoff to 30 seconds. Devices that ignore ping, common on Windows and macOS, get a bare SSH connection every 30 seconds when shutdown matters most. Skip the TCP fallback while on battery until that device's shutdown has been sent.
- [ ] **Password confirmation field.** Remove it. The login check already proves the password.
- [ ] **Untested preset labels.** Label presets that haven't passed a hardware check, as the roadmap's release gate requires.
- [ ] **Wizard.** Fold "Prepare the device" into the SSH connection step as collapsible help.
- [ ] **CI browser tests.** Run all 81 tests in the Foundation workflow instead of the `--grep` subset.

## Path to 1.0.0

### Done since Build 39

- ROADMAP.md is now "Road to 1.0" with release gates. SNMP, more drivers, browser-managed remote NUT and multiple administrators moved to "Later".
- The owner kept the PowerAcorn License.
- INSTALL.md explains choosing a trigger early enough for each device to stop before NUT shuts down the server. The app warns about low-battery triggers.
- INSTALL.md has a known-limits section.
- CI covers upgrades from signed releases, independent outages, retention and the first stable upgrade.
- The installer no longer asks users to compare a certificate fingerprint. It checks the dashboard locally and explains the browser warning.
- `internal/updates/releases.go` handles the move from preview to stable. Preview installs treat `v1.0.0` as newer, and stable installs ignore previews.

### Release gates still open

These are the unchecked gates in ROADMAP.md.

- [ ] Run the Linux installer matrix, independent NUT guests and rollback checks on the release candidate.
- [ ] Install and restart on a physical ARM64 Raspberry Pi. Check the USB driver after a reboot.
- [ ] Monitor a real installation for a week. Check gaps, disk use, retention, backup and restore, password recovery, key rotation and renewal after an address change.
- [ ] Run a full outage and return to utility power on isolated equipment. Include native shutdown without PowerAcorn, device timing and startup after power returns.
- [ ] Validate SSH shutdown on the intended UniFi console, Synology NAS and Linux computer. Check Windows and macOS before claiming support. So far the roadmap records a manual shutdown of a UniFi NAS and a login on a Dream Machine SE. Neither completes the outage test.
- [ ] Follow the stable packaging checklist and obtain owner approval.

### Cleanups

- [ ] Update the public README in the PowerAcorn repo. It still tells users to compare the certificate fingerprint.
- [ ] Trim the docs. They grew from about 44,000 to 47,000 words.
- [ ] Change `packaging/version` from `0.1.0-preview` to `1.0.0` during the stable packaging checklist.

## Suggested order

1. Start the week-long run on a real installation, since it takes the longest.
2. Run the outage, Raspberry Pi and SSH device tests during that week.
3. Finish the open Build 39 tasks and the cleanups.
4. Run the packaging checklist and release.
