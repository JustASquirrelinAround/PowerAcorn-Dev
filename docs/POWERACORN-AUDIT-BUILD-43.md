# PowerAcorn follow-up audit: Build 43

Reviewed source: `work` at `0da6e5a` (Build 43), 2 commits after the [Build 42 audit](POWERACORN-AUDIT-BUILD-42.md). Earlier audit: [Build 39](POWERACORN-AUDIT-BUILD-39.md).

This is advice. AGENTS.md takes precedence where they conflict. This review checks for regressions against the "Decisions to preserve" section in AGENTS.md and doesn't reopen those decisions. The review was read-only.

## Checks run

| Check | Result |
| --- | --- |
| `gofmt -l cmd internal` | Clean |
| `go vet ./...` | Pass |
| `go test ./...` | Pass |
| `go test -race ./...` | Pass |
| `npx tsc --noEmit` in `ui` | Pass |
| `npx playwright test` (full suite, 81 tests) | 81 passed in 3.6 minutes. Run as an unprivileged user, because the demo refuses root. |
| `govulncheck` | Not run. The review environment blocks `vuln.go.dev`. CI runs it. |

Physical hardware, real shutdowns and real power loss were not tested.

## Correction to the Build 42 audit

The Build 42 audit said CI runs 26 of 81 browser tests. That was wrong. The UI-only job in `.github/workflows/foundation.yml` runs a 26-test subset. The full Foundation job runs `make browser`, which runs the whole suite, on backend, installer, workflow and release changes. No change is needed.

## Build 43 review

| Area | Result |
| --- | --- |
| SSH port checks during outages | Fixed. In `internal/live/availability_linux.go`, the TCP fallback runs on utility power, or on battery only after that device has dispatched. A skipped fallback returns `deferred`, which isn't counted as a miss, so it can't raise a false missed-reply alert. Tests cover it. |
| Last reply display | Added. `ui/src/Availability.tsx` shows "Last seen" between deferred checks, which helps with devices that block ping. |
| Setup wizard | Five steps: device details, SSH connection with the device guide, verify login, command and timing with the permission check, and review. Matches AGENTS.md. |
| Presets | Handled as guides. `docs/COMPATIBILITY.md` separates hardware reports from setup guides, and states that the UniFi NAS result doesn't qualify the UniFi console guide. |
| 1.0 checklist | `docs/TESTING-1.0.md` adds a test record, a 7-day log, an SSH device results table and outage steps, including a check that no SSH port checks precede a device's dispatch on battery. |
| Docs | DECISIONS.md trimmed. The public README on `main` no longer mentions comparing a certificate fingerprint. |

No open code findings.

## Path to 1.0.0

Software, scope, license, docs and CI are in place. All release gates in ROADMAP.md are still open and need the owner's equipment. Follow `docs/TESTING-1.0.md`.

- [ ] Run the Linux installer matrix, independent NUT guests and rollback checks on the release candidate.
- [ ] Install and reboot on a physical ARM64 Raspberry Pi. Check the USB driver reconnects.
- [ ] Run a real installation for seven days and fill in the daily log.
- [ ] Run a full outage on isolated equipment, with PowerAcorn running and with it stopped.
- [ ] Shut down the UniFi console, Synology NAS and a Linux computer over SSH. Check Windows and macOS before claiming support. Record results in `docs/COMPATIBILITY.md`.
- [ ] Follow the stable packaging checklist, change `packaging/version` from `0.1.0-preview` to `1.0.0`, and record owner approval.

### Minor

- [ ] The docs are about 47,000 words. INSTALL.md is long for a first-time home user. This doesn't block 1.0.

## Suggested order

1. Start the seven-day run.
2. Run the Raspberry Pi, outage and SSH device tests during that week.
3. Run the installer matrix on the release candidate.
4. Run the packaging checklist and release.
