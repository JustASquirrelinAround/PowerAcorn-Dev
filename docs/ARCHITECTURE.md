# Architecture

## Deployment

PowerAcorn runs as systemd services on 64-bit x86 or ARM Linux. Each signed archive contains the same installer for all [target distributions](INSTALL.md#host-requirements). It selects the native package manager and NUT layout from the OS identifier. Only the setup service gets write access to the selected NUT directory. The update command verifies the same archive and uses installed dependencies without changing repositories or upgrading NUT.

Vite builds the React and TypeScript dashboard into `internal/web/dist`. Go embeds those files in the executable. The installed server needs neither Node.js nor a desktop environment.

## Services

The [systemd units](../packaging/systemd) run the same Go program with different arguments. Each service has access to the files and sockets it needs.

- **Web** serves HTTPS on port 443, manages browser sessions and handles API requests. The web account can bind the HTTPS port without running as root. It has no access to the SSH master key.
- **Automation** polls NUT, records readings in SQLite, evaluates device thresholds and handles SSH delivery. Closing the browser or stopping the web service leaves this loop running.
- **Mail** receives SMTP requests from automation. It has no public listener, database or master key.
- **Setup** runs as root. It accepts specific NUT configuration and service operations over a local socket. The browser cannot submit arbitrary shell commands to this helper.
- **Certificate renewal** runs on a timer. It checks the host addresses and certificate expiry and updates the local certificate when needed.

NUT runs its own drivers, data server (`upsd`) and shutdown monitor (`upsmon`). Once configured, native shutdown works even if all PowerAcorn services stop.

## Data and event flow

The browser talks to the web service over HTTPS. The web service uses typed requests over Unix sockets to reach automation and setup. Each endpoint checks the caller’s Linux identity and validates the request.

Automation reads the UPS status from NUT and timestamps each sample. The web service sends readings to browsers using server-sent events. Automation keeps the event journal, samples and shutdown state in SQLite. The web service stores browser-managed settings separately. A service restart never counts as a change in utility power.

## Manual SSH shutdown test

The installed web service accepts a same-origin administrator POST at `/api/v1/protected-devices/shutdown-test` with a device name, settings revision and current administrator password. It checks the password locally and derives the plan under the settings lock. The automation socket carries the validated plan as `device-shutdown-test`. The password confirmation stays in the web service.

Automation accepts one manual test at a time. It checks the local UPS for verified utility power before login and immediately before SSH execution. It uses the existing 12-second SSH delivery path with a separate final check. It never creates an outage, changes the switch or retries. The device manager remains available to the poller during the SSH exchange. The web service records security activity. The journal labels test outcomes **Manual test** and existing shutdown alert filters apply.

## Outage state machine
Each enabled device tracks its own outage. The installed Linux poller passes local NUT snapshots to `internal/live`. Two consecutive verified battery polls establish continuity. Missing or conflicting data breaks continuity. A new process needs new readings. The service counts only observed time and rechecks the threshold just before the SSH request.

Automation stores each enabled plan, its elapsed time, connection failures, retry time and last result in `/var/lib/poweracorn-automation/devices.db`. A gap of up to eight seconds from the last good sample pauses the timer. A longer gap or a verified return to utility power resets it. The same limit applies after a restart. The first fresh battery reading sets a baseline. The next consecutive reading can advance the timer.

If a connection or login fails before submission, automation can try twice more at 25-second intervals while readings still qualify. It checks the saved credential revision again before sending. A changed SSH host key blocks the request.

Automation records the attempt before submitting the SSH command so a crash can’t cause a repeat. If the final power check fails before submission, it saves the cancellation and waits for fresh readings. If it can’t save that cancellation, the attempt stays recorded. Once a command may have reached the device, an interrupted reply leaves the outcome uncertain. Other devices continue independently. Switching a device off after submission preserves the record until fresh readings show utility power has returned.

The admin HTTPS route `/api/v1/protected-devices/shutdown` reads status and changes one device at a time. Enabling requires the saved settings revision and one password confirmation. The server derives the command and threshold from the saved mapping. Switching Off removes the active plan and prevents a pending SSH submission. Restoring settings clears all switches. Old drafts remain readable for migration only.

The status response includes each enabled plan’s UPS identifier and threshold from the automation service alongside the switch state and result. It excludes the SSH account and command. The signed-in monitor refreshes status every ten seconds while visible and on return to the tab. It filters the response to the selected local UPS and clears the markers if status is unavailable. Guest, HTTP and demo monitors never request the plan list. Reading status cannot start a connection or change an outage decision.

The editor posts a new SSH login to the administrator-only `/api/v1/protected-devices/ssh-login` route. Automation discovers the fingerprint without authenticating. The web service checks for conflicts with the old mapping, other devices and system records. Automation then verifies the pinned host and tries only the supplied password. Both operations share the exclusive SSH connection slot with separate cooldowns. This writes no device settings, host grants or credentials.

A successful check returns a session-bound receipt for this exact login. Save checks it against the submitted password, account, fingerprint and settings revision before registering the endpoint and encrypting the password. A guide label only resolves ties when multiple presets have the same command. It never determines what runs.

Setup review verifies the same receipt before checking the draft command. It uses the pinned identity and supplied password, with a separate cooldown in the same connection slot. Test connection derives its command from the saved revision. Both return only a local classification.

Explicit device removal checks unshared credential revisions under the settings lock. It turns off automatic shutdown and writes settings before deleting old keys and finally the encrypted password. On a reported cleanup failure it attempts to restore the mapping for retry with shutdown off. Settings and the credential vault are separate stores. A crash between writes can leave an unused credential, and restoring a mapping cannot recover keys already removed.

The SSH client supports RFC 1918 IPv4 and IPv6 unique local addresses. A device update replaces the enabled plan in place and invalidates pending login callbacks. Changing SSH accounts requires the new login to work with the original host key before staging an encrypted password. Saving retires the old credential if no other mapping uses it.

## Files
/usr/bin/poweracorn (one binary with distinct service modes proposed)
/etc/poweracorn/ (root-owned configuration and restricted keys)
/var/lib/poweracorn/ (service-owned databases)
/run/poweracorn/ (restricted IPC sockets)
Use journald and bounded logs. Service permissions and actual paths validated per distro.

## Config lifecycle
Discover existing files/services and version-specific paths. Preview diff, validate allowlisted values including executable-bearing directives, stage, backup, apply atomically, restart only necessary components, verify and roll back. Preserve unsupported directives without granting editing authority. Detect external changes. Avoid applying during outages by default. Do not interrupt native protection unnecessarily.

## Failure model
A 60-second systemd watchdog monitors the installed automation poll loop. Each completed observation, including an offline reading, sends a heartbeat. A stalled loop triggers a restart of PowerAcorn automation alone. The web and automation units use a 15-second restart delay with no start-rate lockout. Web outage does not stop automation; all PowerAcorn failures leave native NUT independent. Unknown data fails closed for remote commands. Disk full/corruption must not alter native protection. SSH failures have bounded retries, uncertain outcomes require reconciliation. Startup/recovery adapters disabled by default.

## Foundation runtime

`internal/monitor` owns the protocol source, poller and normalized snapshot. The installed service reads local upsd and the demo uses an in-memory source. It polls every two seconds. Monotonic sample age above ten seconds marks a snapshot stale. Failed exchanges report offline. A sample carries a source, quality, last successful UTC timestamp (when available), and a list of devices with nullable metrics. Recognized per-UPS NUT errors leave the other devices current. An affected device carries `quality: "driver-disconnected"`, `"stale"`, or `"not-listed"` and its metrics are withheld. Current devices omit the optional field. Unknown or contradictory power flags yield an unknown power state. Optional `readings` and `details` maps add allowlisted numeric and text fields from the same `LIST VAR` exchange. Recognized NUT codes can be displayed even when they do not establish the power state.

The monitor keeps a runtime reference in memory for each UPS. On utility power it takes the median of three consecutive fresh positive runtime estimates, using the latest until three are available. On battery it carries that value forward even if the live estimate rises or temporarily goes missing. A break in poll continuity, an untrusted power state or a service restart clears the reference. The optional `runtimeReferenceSeconds` field travels with both signed-in and guest readings, so a browser opened during an outage can show the starting estimate. Shutdown decisions use the live `runtimeSeconds` reading exclusively for runtime thresholds.

The automation socket at `/run/poweracorn-automation/monitor.sock` handles typed snapshot, history, health, mail and SSH operations plus `device-shutdown.v1`. Both sides check peer UIDs with SO_PEERCRED.

`internal/web` serves sign-in, embedded static assets, authenticated `GET /api/v1/snapshot` and `GET /api/v1/events`, and installed-only `GET /api/v1/history`. The installed root page serves the guest monitor by default and honors the administrator's access setting. Guest telemetry comes from `GET /api/v1/monitor/snapshot` and `GET /api/v1/monitor/events`. Both guest endpoints use the same allowlisted projection with numbered UPS labels, optional administrator-shared display names and the same electrical measurement allowlist as the NUT reader. IPC failure returns HTTP 503 for a snapshot or history request and an offline frame for a stream. The browser hides old measurements on disconnection, labels the last observed power state with its time, and resumes on fresh samples.

The optional HTTP monitor binds a single configured private or Tailscale IPv4 address on port 80. A separate handler serves the guest page, assets and the same projected telemetry, sharing the guest stream budget. The authenticated Sharing and access page on HTTPS reads and edits this listener through `/api/v1/system/http-monitor`. The web process binds the proposed address before saving the private setting and closes the old listener only after a successful save. It does not need privileged IPC or a restart. At service startup, it retries a saved address that has yet to come up.

`/api/v1/system/monitor-access` applies one guest policy across both listeners. An installed administrator saves the policy with a revision check. The web process revokes active stream permits on every saved access change. It keeps the HTTP address independently so guest access can resume there when allowed again.

The browser leaves transient SSE retry to EventSource. On a terminal closure, it checks session access with a bounded snapshot request before reopening the stream. The access check never supplies readings to the monitor. Session expiry and denial stop retries and withhold telemetry.

The installed web service manages in-memory browser sessions through `/api/v1/access/sessions`. The session mutex protects credentials and session state while Argon2 runs on a copy in a bounded worker slot. A password change through `POST /api/v1/access/password` rechecks the credential and requesting session under the mutex. A successful write to the private web state directory precedes the in-memory credential update and revocation of all sessions. Credential changes require no privileged IPC. The existing root-owned configuration provides the initial password and TLS identity.

The installed automation service owns `/var/lib/poweracorn-automation/history.db`. The journal records observed power transitions, low battery while discharging, and communication changes for the NUT server and individual UPSes. A fresh ambiguous sample preserves the last unambiguous reported power for history, even with fault or voltage regulation flags. During a communications gap, it remembers the last independently verified power state for UPSes that were still listed. If the next verified reading shows a change, the event carries the last verified time and the time of detection. Startup, removal, and a backward clock adjustment establish a new baseline. This evidence is for reporting. Power timers and safety checks continue to use consecutive live samples.

The recorder marks an outage with a per-UPS identifier and tracks minimum reported charge and runtime across available battery samples in memory. It saves these values on power events, including restoration. The report derives from the bounded retained events. An observed duration requires a recorded start and restoration from the same recorder run and uninterrupted readings. The SQLite schema upgrades v1 in a transaction, preserving older events. Writes use bounded transactions and a bounded retry queue. The journal retains up to 512 real events for 30 days. Polling serves current telemetry even when the history store is unavailable. The automation service opens the journal in the background and retries opening an unavailable store every 30 seconds. The typed, peer-checked `health.v1` operation reports the journal state independently of telemetry.

The installed web service listens on `/run/poweracorn-web/recovery.sock` in its private runtime directory. The root terminal command and service check each other’s UID. One Unix sequenced packet carries the version marker, 16-byte salt and 32-byte hash. The web service owns the update to `administrator.json`, serializes it with browser password changes and invalidates sessions under the same lock. Recovery requires an operational installed web service. Failure to open this socket leaves HTTPS available.

The installed web service also serves `/api/v1/ups-setup`, `/api/v1/ups-setup/reset`, and `/api/v1/ups-names`. Setup and reset call a dedicated root helper over `/run/poweracorn-setup/setup.sock`. The helper keeps pre-setup and pre-reset backups under `/var/lib/poweracorn-setup`. The web service persists non-secret display names under `/var/lib/poweracorn-web`. The monitor and automation service continue to use NUT identifiers. Before the helper edits the first USB configuration, it publishes a durable intent with fingerprints of all reviewed NUT files. An authenticated recovery request checks that intent against the backup, on-disk files and service states. It recognizes a fully verified running setup or restores the original files only when the relevant services are confirmed inactive. Troubleshooting reads this state and the native NUT unit states through a fixed read-only setup operation. The setup socket handles one bounded JSON request at a time. It rejects unknown fields, checks both peer UIDs and allows 48 seconds for the operation plus time for rollback. After successful USB verification, the helper records fingerprints of the two managed files. Status compares those files on demand and reports only the result and changed filenames.

First USB setup handles one to four supported USB devices in one transaction. The web service pairs display names with ordered selections and writes them together after verification. The helper reserves one identifier per selection. The first identifier’s backup directory holds both original files. Additional directories only reserve identifiers. The version 2 journal records all driver sections and supports recovery of version 1 single-device journals. A fresh local NUT snapshot must cover exactly the selected identifiers, with verified power on every unit. Recovery only keeps a matching running group with verified readings, or restores the backup when all relevant units are inactive. Mixed first-setup states require review on the host. Start over uses a version 3 intent referencing a private, digest-checked copy of the managed files. Recovery reconstructs the factory pair and accepts only exact original or staged versions with unchanged metadata. Missing managed services may be started only with an intact managed pair and an inactive monitor.

The installed web service uses the existing local automation snapshot to preview and verify `/api/v1/nut-import`. It stores selected identifiers and hardware labels in its private `ups-inventory.json` file and serves the saved inventory via `/api/v1/ups-inventory`. This permits inventory access during monitoring outages. Import operates entirely in the unprivileged web service.

The web service owns `operations-settings.json`. Revision checks and atomic replacement protect concurrent edits and backup restores. The file contains battery dates, device mappings, thresholds, legacy plans and alert filters. Each device’s optional `router` flag stores the network role, including an explicit false value. Only the user interface uses that role for timing advice. The file contains no saved passwords or active switches.

`internal/buildinfo` reports the running Linux binary's architecture, toolchain, version, and executable digest. The installed administrator sees the same information in `GET /api/v1/system/build` and the diagnostics report. The CLI can report its own build without running either service. The dashboard HTML receives only the version string and its optional short source ref. Reading this label does not hash the executable or require a second request.

The NUT poller derives reported power from an exclusive `OL` or `OB` and retains bounded status codes for display. Setup verification and power timers use a stricter rule. Verified utility samples require `OL` with optional `CHRG`. Verified battery samples require `OB` with optional `LB`, `DISCHRG`, `RB` or `ALARM`. History can retain a power transition during `FSD` if all other flags agree. That exception applies only to recording. Forced shutdown, output off, bypass, wait, lost communication and unrecognized tokens fail verification. Samples must arrive at most ten seconds apart. Missing or ambiguous data, a backward clock, and restart discard the previous interval. The published durations are tied to the current sample and support manual condition checks.

The [account definitions](../packaging/sysusers.d/poweracorn.conf) create separate web, automation and mail users. The web and automation accounts share the `poweracorn-ipc` group. Automation and mail share `poweracorn-outbound`. The automation service can reach loopback and private IPv4 and IPv6 networks. Its systemd unit has no dependency on native NUT shutdown.

## Installed notification and maintenance paths

The automation service adds an independent outbox table to the v2 SQLite journal. New event and queue rows share a transaction with a unique event key. Only live mode loads the host mail configuration. A single worker claims one eligible message every five seconds, releases the database before connecting and records the outcome afterward. Startup marks unfinished sends uncertain and cancels queued work whose envelope or TLS identity changed. Retention is capped at 256 entries and 30 days, with a one-hour sending window. Expiry and retries use the host clock.

The versioned peer-checked operations `mail-status.v1` and `mail-test.v1` take no parameters. Installed administrators can view the most recent 20 results and request a fixed test through `/api/v1/notifications/mail`. Neither operation can supply an endpoint, recipient, subject or message body. Simulation has no delivery worker.

The installed HTTPS endpoint also accepts `save`, `disable` and `check` via `mail-route.v1`. The web service authorizes changes using the active administrator session and same-origin check. Only SMTP credentials are accepted in the nested credentials field. Automation validates the route and revision. A single transaction replaces the encrypted profile and cancels queued deliveries. The new revision binds all subsequent queue entries. A transport lock serializes changes, connection checks and submissions. Polling never takes that lock. Only the active SMTP job crosses the peer-checked `smtp-submit.v1` socket at `/run/poweracorn-mail/smtp.sock`. Only automation can open a request. The service returns fixed outcome codes. The pre-existing local relay override stays inside automation.

A separate bounded table stores five-minute observations for 24 hours with a ceiling of 18,720 rows for up to 64 local devices and one remote source. The installed admin endpoint `GET /api/v1/history/samples?device=...&days=1` returns one UPS series and available identifiers. Missing observations stay absent. The first available UPS is used if no identifier is supplied.

The recorder owns the retention setting and a separate hourly table in the same journal. At 7 or 30 days it stores the first eligible sample per hour, up to 46,800 rows. Each query returns at most 288 five-minute or 720 hourly observations. The IPC request selects a device and period or compares the previous period and updates the installation setting. Only 1, 7 and 30 are valid. The server clamps reads immediately to the shortest pending limit. The next sample transaction applies that limit with the recorder's elapsed-time cutoff before clearing it. Neither backups of operations settings nor power event quotas change. Upgrade both services together.

The setup helper returns fixed labels for monitor unit startup and local primary matches. The certificate timer runs a separate short-lived command with writes limited to the certificate directory. Web checks for changes each minute and updates the TLS identity, Host allowlist and displayed expiry under one lock. Neither maintenance task changes NUT services.

## Installed management operations

- `/api/v1/ups-setup/shutdown` offers review and separately confirmed apply. The root helper keeps a private `pending-native` directory with originals, file digests, the selected supply and a generated credential. It reloads the local server, starts the distribution monitor and enables the NUT target, server, monitor and managed drivers. A matching interrupted transaction can resume. A failed activation can restore the files only while the monitor remains inactive and the expected files and utility readings still match. Uncertain active states retain the journal for investigation. PowerAcorn services have no shutdown hooks or dependency on the native monitor.
- `/api/v1/ups-setup/devices` accepts one change to a reviewed USB group. Adding requires a disjoint selector and a reserved identifier. Removing requires a remaining group and no protected mappings for the removed identifier. The original factory files follow the remaining group. The helper backs up the current settings, changes only the managed driver list, reloads the server and verifies fresh readings before updating the baseline. A hard interruption during a membership change can require manual restoration.
- `/api/v1/ups-setup/capabilities` sends a typed local identifier to the helper. It reads recognized driver command and writable-setting names on demand. There is no command dispatch endpoint.
- First connection reads a saved private SSH endpoint’s public key before authentication. The browser saves the fingerprint with the mapping revision. Password enrollment records the address and fingerprint through the helper automatically. The vault and SSH client check the pinned identity for subsequent logins.
- An optional automation reader polls one host-managed remote NUT source in parallel with loopback. It requests variables only for the selected remote UPS. The profile supplies a stable `remote_` alias. An unavailable endpoint contributes no stale measurements. Local-only import, configuration and primary verification remain separate. The combined limit is 64 devices, with local inventory taking priority at capacity.

## Offline key rotation

The root command checks for inactive automation and locks the root-owned credentials directory exclusively. The running service normally holds a shared lock. The root process handles only fixed key paths. It invokes the same executable with the automation UID, the secrets group, no supplementary groups, a fixed environment and the inherited directory lock. That worker authenticates the existing records, re-encrypts them under the staged key and verifies the result in a separate pass. The SSH vault uses atomic file replacement. SQLite replaces only the SMTP ciphertext in a transaction, preserving the route revision and queue binding. The original key remains until verification. An interrupted attempt can recognize ciphertext already written under the staged key.

## Shutdown reporting and service dates

Automation reports one final SSH outcome after releasing the device lock. A history write has a separate timeout and never changes the persisted dispatch decision. The journal stores target, command and result in a companion table keyed by event ID. Retain details while the event or its queued mail exists. SMTP reads only the target and result. Large history responses keep whole records in newest-first order within the Unix packet limit.

The installed web service sends the current map of UPS identifiers and review dates over the internal mail socket, even when no browser is open. Only automation owns the due-date markers. It commits each marker with its event and any selected mail. The recorder compares the NUT self-test result to the previous value, including the most recent retained result after a restart.

Version 2 settings exports add inventory and names. The browser remaps identifiers throughout the document before submission. The server validates all records, merges local metadata under the store locks and saves operations with remote shutdown off. File replacement is atomic per file. An incomplete metadata write returns a recovery message.

The setup helper accepts one reviewed polling interval per edit. It verifies the prior value and reconstructs the new configuration from the saved driver identity and an allowed interval. The existing USB change journal covers interruptions. Native monitoring and client checks also apply to these edits.

## Release checks and installation

The installed web service stores the daily check preference, last attempt and last successful public result in its private `update-check.json`. Browser tabs read this cache and never start background GitHub requests. A failed check leaves monitoring and the previous result available. The demo does not check GitHub.

The CLI shares release selection with the web service but fetches fresh metadata independently. The automation socket admits a root peer only for the read-only `update-power.v1` query. The CLI verifies the automation UID and requires fresh online NUT readings before and after staging. The signed installer checks again under its install lock and before deployment. See [upgrade recovery](INSTALL.md#upgrade-recovery) for rollback limits.

## Device availability

A separate loop in automation snapshots enabled SSH endpoints, checks them concurrently outside the shutdown lock and discards results for changed plans. Linux datagram ping sockets need no extra capabilities. A bounded TCP connect to the saved port covers filtered ICMP or unavailable ping sockets. Ping runs about every 30 seconds, or every 10 while on battery, for five minutes after recovery or for two minutes after a send. Fallback connections back off to 1, 2, 4, 8 and 15 minutes on steady power, even after success. In the faster polling period they normally run 30 seconds apart. Power transitions and sends reset the backoff. At the recovery alert deadline and every 15 minutes while recovery remains incomplete, the observer can refresh all members together. A deferred port check leaves the last observation unchanged. Automatic delivery cancels an outstanding probe and blocks new ones through retries. Three completed misses establish loss. A single reply restores reachability. Checks older than 45 seconds show as unknown.

Automation keeps transition times, last replies and per-UPS recovery progress in a disposable private availability.json cache. It replaces the cache on transitions and checkpoints it about every five minutes. After restart it requires new probes. It never restores availability as command authority. Only a fresh utility reading after battery operation starts the recovery clock. After at least 30 seconds, fresh replies from every member can complete recovery. A delayed warning can fire once per outage. Both events enter history and use the saved SMTP filters.
