# PowerAcorn agent instructions

PowerAcorn is a private LAN app for homes and small offices. Design for a nontechnical person protecting a few devices with NUT and SSH. Simplicity is a safety feature. A setup people cannot finish protects nothing. Apply this direction to every subsequent change. Earlier audits and proposals are advice. This brief takes precedence where older material conflicts.

Read README.md and the documentation in docs, especially ARCHITECTURE, REQUIREMENTS, SECURITY, TESTING, DECISIONS and DESIGN before development.

## Product safety rules

1. Only fresh, verified on-battery readings meeting the user's threshold can cause automatic remote shutdown. Never act on a restart, missing data or a lost connection. Resume a recorded outage after restart only with fresh evidence. Retry connection failures only before dispatch. Never repeat a sent request during that outage.
2. Native NUT shutdown of this server stays independent of PowerAcorn.
3. Use SSH trust on first use. Show and save the first fingerprint. Warn and block on a change.
4. Encrypt saved device passwords. Never redisplay or log them.
5. Require an administrator login for settings. Confirm the administrator password once when switching a device on. Reconfirm an active address, login or command change. Preserve switches and outage history on edits. No other arming steps.

Before adding any security control, identify the realistic home LAN attack it stops and whether that benefit justifies the extra step. If it does not, leave it out.

## Product experience

Use one Off/On switch, Test connection (login and read-only permission queries, never run the shutdown command) and Preview (local explanation) per SSH device. Keep Test shutdown separate. Only an installed administrator confirming the password for this one action can send the saved command during verified utility power. Never retry a manual test or change automatic protection as a side effect. Offer editable Synology, UniFi and generic Linux presets. No signed operator grants, witnesses, generations, device or firmware gates, fixed trigger, mode selector, rehearsal tools or background rehearsals, maintenance controls, redundant supplies, estimates or power-on plans. Recommend “turn on when power returns” on the device. For uncertain delivery log “Shutdown sent, couldn't confirm” and continue. Never block the next outage.

## Decisions to preserve in future reviews

These choices reflect the home and small-office workflow. Check for regressions against them. Reopen a decision when there is new evidence or the owner changes direction.

- Keep the five-step SSH setup. Show device instructions inside SSH connection, expanded for a new login and collapsed on edit. Confirm a new device password locally to catch typos before a network attempt. Keep Show passwords and immediate match feedback. Login verification checks the account. Review checks permission. Neither sends a shutdown command.
- Allow one or two conditions per device, whichever comes first. Keep the network role explicit. Give other devices on the same UPS a brief head start when both are due together. Never wait for a remote power-off or delay native NUT shutdown. Treat charge warnings, low limits and actual low-battery signals separately. UPS delays are read-only. History can explain an outage but cannot authorize an action.
- Automatic power recovery is a separate, optional request to native NUT after utility power returns. Default to off. Require a single managed primary, shutdown.return support, explicit confirmation of safe restart behavior, accepted automatic SSH shutdowns and fresh stable power. Never issue direct outlet commands, change delay settings, delay native shutdown or retry a handoff. Use injected fakes in tests. See [the recovery procedure](docs/NATIVE-PROTECTION.md#automatic-power-recovery).
- Keep background reachability for enabled SSH devices so people can see what came back after an outage. These are informational checks, separate from rehearsals. Ping first. Limit SSH port checks on utility power and suspend them on battery until that device has dispatched for this outage. Yield to shutdown attempts and retries. A skipped check proves nothing. Network status never authorizes, cancels or confirms a shutdown.
- Treat presets as editable guides. Record actual models, versions and results in [hardware reports](docs/COMPATIBILITY.md). Distinguish login, manual power-off and automatic recovery. Do not infer compatibility from a suggested command.
- Keep the initial browser instructions short. The installer checks local HTTPS readiness. Users do not have to compare a certificate code. Preserve release signature verification and SSH host key checks.
- Keep the faster UI-only push checks. Full Foundation runs the entire browser suite on backend, installer, workflow and release changes. Check both jobs before reporting a coverage gap.
- Keep the PowerAcorn License. The preview version stays in place until the owner approves a stable candidate. Follow the [1.0 testing checklist](docs/TESTING-1.0.md) and [stable packaging steps](docs/BUILD-BUNDLES.md#stable-release-checklist).

## Engineering workflow

- Use Go, React/TypeScript, embedded assets, pure-Go SQLite where practical, systemd and native Linux packages. Support amd64 and arm64; no required Node runtime, Docker, desktop GUI or cloud.
- Preserve existing NUT configuration and unknown settings. Validate, back up and roll back changes. Do not silently overwrite external changes.
- No real shutdown, UPS output control, privileged installation, or physical hardware test on the development host without explicit operator approval. Use isolated VMs and simulators.
- Add tests for each behavioral change; run formatting, lint, unit/integration tests, race and vulnerability checks as appropriate. Report tests not run and limitations.
- Keep docs synchronized. Do not claim device or distro compatibility before testing. Do not commit credentials or generated private keys.
- For every task that changes the repository, record the completed work in one or more new, reviewable commits and push them to the remote before reporting completion. If the current branch has no upstream, push it to origin under the same name and set its upstream. Verify that the remote branch contains the new commits. If the push is blocked, report the commit and the blocker.
- Force-pushing and publishing releases require explicit owner authorization.

## Interface and writing standards
- Follow docs/DESIGN.md for every user-facing change. Build an original PowerAcorn visual identity; do not clone another product or rely on generic AI dashboard templates.
- Use concise, natural, technically precise copy throughout the UI, notifications, installer and documentation. Avoid AI-style filler, hype and unnecessary decorative elements.
- Review rendered layouts and wording across viewport sizes and themes; retain accessibility, operational clarity and all safety controls. Report checks actually performed.
