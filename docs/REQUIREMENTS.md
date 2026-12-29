# Functional requirements

These requirements describe the release target. Implementation progress is tracked in [the roadmap](ROADMAP.md). MUST denotes safety/first-release baseline, SHOULD denotes planned functionality subject to roadmap.

## Installation and setup
- MUST provide minimal privileged CLI installer with architecture/distro detection, service users, permissions, TLS and an initial administrator password. Check the dashboard over HTTPS using the installed certificate and print the dashboard addresses when ready.
- MUST provide browser wizard: detect existing NUT, install trusted distribution packages, discover UPS, choose driver and mode, verify communication, configure network/access, power policies and notifications. No manual config editing for supported setups.
- MUST import without destructive overwrite; preview changes, backup, validate, rollback and detect configuration drift. Manage nut.conf, ups.conf, upsd.conf, upsd.users, upsmon.conf and upssched.conf only where needed. Preserve existing custom settings; surface unsupported options.
- SHOULD support uninstall retaining NUT, repair, migration, diagnostics, update management and package distribution (DEB/RPM).

## Monitoring and UPS management
Monitor UPS devices independently. Show battery charge, runtime, load, voltage, status, freshness, events and associated devices. Explain when NUT cannot supply a measurement. Use local NUT readings for shutdown. Remote NUT sources are for monitoring.

## Protection and automation
Follow the [five safety rules](SECURITY.md). Keep native server shutdown independent. For each SSH device support a persistent Off/On switch with one administrator password confirmation on enable, Test connection with read-only permission checks, and a local Preview. Offer editable Synology, UniFi, Linux, Windows and macOS presets. Show signed-in users when enabled SSH devices last replied. Allow recovery alerts per UPS. A network check must never trigger, cancel or confirm a shutdown. Use trust on first use, block changed fingerprints and encrypt saved passwords.

Check the supplied SSH login before command selection. Check permissions with read-only queries on review. Skip the permission check for an empty command. Keep the switch off on save for a new device. New Windows setups prioritize shutdown over unsaved work. Warn before forcing apps to close and preserve existing commands. Removing a device must also remove its unshared local credentials.

Ping enabled devices during normal operation and more often during an outage and recovery. Back off when only the SSH port is available. On battery, defer port checks until that device’s shutdown request has been sent. Show the last reply between checks and count only fresh responses as reachable. Pause checks during automatic shutdown attempts and retries. Never count a deferred probe as a missed reply. Keep recovery alerts available for the full configured delay.

Choose one or two distinct shutdown conditions per device. Either can start the same single attempt. Show the reported UPS limits and delays. If network equipment and other devices on the same UPS become due together, give the other devices a brief head start. Require fresh local on-battery evidence before automatic delivery, resume saved progress after restart and count only observed battery time. Pause the timer across gaps of up to eight seconds and reset it for longer gaps or a return to utility. Retry a failed connection twice at most, only before sending. Record uncertain results once per device per outage. Keep enabled devices on across edits. Confirm an active address, account or command change. Save each device’s network role independently of its name. Warn about potential loss of network access in Preview and when enabling shutdown. Advise users to set “turn on when power returns” on their equipment.

Offer **Test shutdown** separately for a saved SSH device on utility power. Confirm the administrator password for each real test. Send the saved command at most once and report the outcome without changing automatic protection.

## Notifications
SMTP including local relay, TLS and certificate validation; per-event/UPS/device rules, recipients, test, queue, bounded retry/backoff, deduplication/cooldown, delivery history, recovery and outage summaries. Later ntfy, Gotify, Discord, Telegram and webhooks.

## History and maintenance
Configurable retention, sampling/downsampling, bounded database/log size, CSV export, outage history and battery runtime comparisons. Battery install date, replacement reminders and supported self-test history; distinguish inferred health from reported data. Diagnostics: driver, USB, NUT connectivity, permissions, systemd, SSH, SMTP and redacted logs/bundles. Backup/restore and migration; no secrets in ordinary exports.

## UI
Responsive browser-only light/dark interface; dashboard, UPS devices, protected devices, automation, notifications, history, battery health, diagnostics, system. Accessible keyboard controls, explicit units, freshness/unknown states, progress streaming. Administrator settings and optional read-only monitoring.

The installed dashboard offers a guest view of current UPS readings. Full device details, history, and configuration require administrator sign-in. Administrators can change their password after confirming the current one.

MUST follow [interface design and product language](DESIGN.md): original PowerAcorn visual identity, task-driven layouts, natural concise wording, no copied product designs or generic AI-generated dashboard styling. Validate rendered pages across viewport sizes and themes without sacrificing accessibility or safety.

## Integrations
REST API with scoped credentials; optional Prometheus, Home Assistant/MQTT, Glance, Uptime Kuma, syslog, webhooks and mDNS. No mandatory cloud or telemetry.

## Optional power recovery

Support a default-off, single-supply [automatic power recovery](NATIVE-PROTECTION.md#automatic-power-recovery) preference, stable utility wait, minimum device shutdown time, cancellation before handoff, status, event history and selectable email alerts. Require acceptance by every enabled SSH device on that UPS. Never initiate it from manual tests, reachability or stale readings. Keep all UPS delays read-only.
