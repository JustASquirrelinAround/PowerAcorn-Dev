# PowerAcorn follow-up audit: Build 45

Reviewed source: `work` at `fdeb7c9` (Build 45). Earlier audits: [Build 39](POWERACORN-AUDIT-BUILD-39.md), [Build 42](POWERACORN-AUDIT-BUILD-42.md), [Build 43](POWERACORN-AUDIT-BUILD-43.md), [Build 44](POWERACORN-AUDIT-BUILD-44.md).

This is advice. AGENTS.md and DESIGN.md take precedence where they conflict. The review was read-only.

## Checks run

| Check | Result |
| --- | --- |
| `gofmt -l cmd internal` | Clean |
| `go vet ./...` | Pass |
| `go test -race ./...` | Pass |
| `npx tsc --noEmit` in `ui` | Pass |
| `npx playwright test` (full suite, 84 tests) | 84 passed in 2.8 minutes. Run as an unprivileged user. |
| `ui/tests/screenshots.ts` | 88 screenshots at 1280, 768 and 360 px, light and dark, rendered in scratch |
| Extra captures | Device wizard steps 1 and 2, timing review expanded, outage timing dialog |
| `govulncheck` | Not run. The review environment blocks `vuln.go.dev`. CI runs it. |

Limits:
- The screenshots use the mocked data in `ui/tests/screenshotData.ts`.
- The edit dialog showed "Could not check the saved password" because that request isn't mocked, so the saved-password flow wasn't judged.
- The wizard timing step wasn't captured.
- The sidebar "Ref c347a2174156" comes from the unsigned build.
- No screen reader or keyboard-only testing was done.

## Build 44 items

| # | Item | Status |
| --- | --- | --- |
| 1 | Suggested network values trigger their own warning | Fixed. The warning uses `<`, and tests cover it. |
| 2 | Existing devices not flagged | Fixed. `TimingReview` shows "Review shutdown timing" under affected devices. |
| 3 | Runtime-only plans ignore the charge limit | Fixed. Suggests adding battery charge when the UPS reports a charge limit. |
| 4 | Completion pop-up implied power-off | Fixed. "Shutdown command accepted by {name}." A result ID makes it fire again for a repeated result. |
| 5 | Fast readings expire after 24 hours | Fixed. TESTING-1.0.md asks for exports within 24 hours and adds a measured shutdown duration column. |

Also added:
- A per-outage Shutdown timing dialog (`ui/src/OutageTiming.tsx`).
- A recovery email after a restart.
- Clearer server protection wording on the monitor.

## Visual audit

### Fix

- [ ] **Unstyled "Shutdown timing" button.** In History → Outages, the `.timing-action` button renders as a grey box with bold black text, unlike other outline buttons. Check for an override from the record table styles.
- [ ] **Cramped phone device rows.** At 360 px, Test connection, Preview and Test shutdown share one row. Test shutdown reaches the edge and sits beside safe actions. Put Test shutdown on its own row on phones.
- [ ] **Timing review hides the reason.** "Review shutdown timing" must be expanded, then shows general advice only. Show the numbers in the row, for example "Shuts down at 5 min. UPS signals low battery at 2 min. Suggested: 12 min or 60%." Add an Edit button.
- [ ] **Address entered twice.** Add device asks for "Host name or IP address" in step 1 and "SSH IP address" in step 2. The labels disagree on host names. Keep one field.

### Wording

- [ ] **Protected devices panel.** "10 min left" reads as a countdown. Use "Shuts down at 10 min remaining", matching the Shutdown page.
- [ ] **Server protection off.** "When the battery runs low, NUT can shut down this server even if PowerAcorn stops" reads as active. Try "Turn this on so NUT shuts down this server when the battery runs low, even if PowerAcorn stops."
- [ ] **Alerts.** "Select event types above to see alerts here" points the wrong way. Use "Choose events to see alerts here."
- [ ] **One term for success.** History says "Shutdown command completed", the timing dialog says "Accepted" and the pop-up says "accepted by". Use "accepted" everywhere.
- [ ] **History filters.** The "UPS" label shows the value "All sources". Use "All UPSes".
- [ ] **UPS devices.** "Shown while connected" is unclear. Explain or remove.
- [ ] **Consistent spelling.** `ui/src/powerEvents.ts` uses "couldn't" with a straight apostrophe, while other copy uses a curly one. Choose one of "Could not" and "Couldn't".
- [ ] **Timing dialog.** "Dispatch attempt" is jargon. Use "Command sent".

### Layout

- [ ] **Refresh controls.** Alerts uses a plain button, Troubleshooting an underlined link and History an icon button. Use one style.
- [ ] **UPS removal.** "Remove" on UPS devices has the same weight as "Edit". Use the destructive style used for devices.
- [ ] **Troubleshooting.** The single bullet under "What to check next" repeats the adjacent button.

### Add

- [ ] **Screenshot data.** The public gallery shows `sudo -n /usr/syno/sbin/synopoweroff`, but the Synology preset is `sudo -S`. The timing dialog shows "Not recorded" and "No low-battery signal" for every row. Add Build 45 timing and a low-battery event to `ui/tests/screenshotData.ts`.
- [ ] **Optional checklist item.** Add "Protect other devices" to the setup checklist. It currently covers UPS connection, server protection, email and battery dates.

### What works well

- The green theme is consistent in light and dark.
- The monitor's runtime bar with device markers is easy to read.
- The phone layout stacks cleanly with no horizontal scroll.
- The Test shutdown dialog shows the exact command and account, warns about the router and requires the administrator password.
- History → Shutdowns explains that a completed command doesn't confirm power-off.

## Suggested order

1. The four Fix items. They're small UI changes.
2. Wording and layout items, in one pass.
3. Update the screenshot data and regenerate the gallery.
4. Continue with the repeat outage test and the remaining release gates.
