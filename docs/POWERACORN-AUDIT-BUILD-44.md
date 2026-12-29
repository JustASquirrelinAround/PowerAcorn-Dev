# PowerAcorn follow-up audit: Build 44

Reviewed source: `work` at `bc0108f` (Build 44 plus two later commits), after the [accelerated discharge test](COMPATIBILITY.md#accelerated-discharge). Earlier audits: [Build 39](POWERACORN-AUDIT-BUILD-39.md), [Build 42](POWERACORN-AUDIT-BUILD-42.md), [Build 43](POWERACORN-AUDIT-BUILD-43.md).

This is advice. AGENTS.md takes precedence where they conflict. The review was read-only.

## Checks run

| Check | Result |
| --- | --- |
| `gofmt -l cmd internal` | Clean |
| `go vet ./...` | Pass |
| `go test ./...` | Pass |
| `go test -race ./...` | Pass |
| `npx tsc --noEmit` in `ui` | Pass |
| `npx playwright test` (full suite, 82 tests) | 82 passed in 2.7 minutes. Run as an unprivileged user, because the demo refuses root. |
| `govulncheck` | Not run. The review environment blocks `vuln.go.dev`. CI runs it. |
| CI runs linked in ROADMAP.md | Not checked by the reviewer. |

Physical hardware, real shutdowns and real power loss were not tested.

## What's good

- **Safety boundaries.** PowerAcorn never waits inside NUT, never edits `offdelay` or `ondelay` and only reads UPS delays. AGENTS.md records this.
- **Suggested thresholds from UPS limits** (`ui/src/ShutdownTiming.tsx`). For the tested CyberPower (35% charge warning, 300 seconds low runtime), clients get 60% or 15 minutes, and network equipment gets 50% or 10 minutes. The field test used 7 and 8 minutes.
- **Second condition, whichever comes first** (`internal/protection/devices.go`). This covers the field result where low battery arrived at 35% charge with 360 seconds of runtime left. Both conditions share one switch, retry count and dispatch record, so a device still receives one command.
- **Network head start** (`internal/live/service_linux.go`). When network equipment and another device on the same UPS cross their thresholds together, the other device gets up to about 2 seconds to dispatch first. A slow login cannot hold the router. The docs say the order isn't guaranteed.
- **Shutdown timing panel** in UPS devices → Edit → Supported features. It shows the manufacturer, charge warning, low limits, outlet delays, NUT version and driver, and warns about CyberPower delay rounding below 60 seconds.
- **Outage records.** Readings every 5 seconds on battery and every 15 seconds for 5 minutes after power returns, newest 720 kept per UPS. Each shutdown records when the threshold was crossed and when the command was sent. The first reply after a restart links to the open outage.
- **Hardware report.** `docs/COMPATIBILITY.md` records exact versions, per-device results and unverified power-off without overstating which UPS limit fired.
- **Docs.** `docs/NATIVE-PROTECTION.md` "Allow time for other devices" explains the time budget, CyberPower rounding, front-panel versus driver settings and safe testing.

## What needs work

### 1. Suggested network equipment values trigger their own warning

Found by reading the code. Not confirmed on screen.

In `ui/src/ShutdownTiming.tsx`, `suggested()` gives network equipment the low limit plus 15 points or plus 5 minutes. `TimingWarning` fires at `limit <= caution + 15` and `limit <= seconds / 60 + 5`. The values are equal, so every new router plan opens with "NUT may shut down the PowerAcorn server first." On the tested UPS this happens at 50% and at 10 minutes.

- [ ] Compare with `<` instead of `<=`, or give network equipment a smaller warning margin.
- [ ] Add a browser test that a suggested value shows no timing warning, for clients and network equipment.

### 2. Existing devices aren't flagged

Saved plans correctly keep their thresholds. The Mac mini, NAS and Dream Machine are still at 7 to 8 minutes. `TimingWarning` appears only in Preview, the turn-on dialog and Edit.

- [ ] Show the timing caution in the device list row for enabled devices.

### 3. Runtime-only plans ignore the charge limit

A runtime condition is compared only with `battery.runtime.low`. The field test reached low battery on charge.

- [ ] When the UPS reports a charge warning or low charge and the plan has no charge condition, suggest adding one.

### 4. The completion pop-up can read as power-off

`ShutdownResult` in `ui/src/DeviceShutdown.tsx` shows "Shutdown command completed for {name}." The hardware report shows a completed command doesn't prove power-off.

- [ ] Reword, for example "Shutdown command accepted by {name}. Check that it powered off."

### 5. Fast readings expire after 24 hours

- [ ] Add a step to `docs/TESTING-1.0.md`: export Readings, Events and Shutdowns within a day of a power test.

## What to add

- [ ] **Repeat outage test.** Use the new suggested thresholds and normal load, and optionally a longer driver `offdelay` set manually on the server. Time each device until power-off. Check outlets return with utility power. ROADMAP.md lists this.
- [ ] **Measured shutdown duration.** Add a column to the SSH device table in `docs/TESTING-1.0.md` for how long each device takes to power off.
- [ ] **After 1.0, optional.** Show the time between the last command sent and the UPS low-battery signal in the outage report. The data is already recorded.

## Suggested order

1. Fix items 1 to 4. They're small UI changes that can share one browser test.
2. Raise the saved device thresholds.
3. Run the repeat outage test on the next build and update `docs/COMPATIBILITY.md`.
