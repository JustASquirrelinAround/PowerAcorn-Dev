# Architecture decisions

The baseline guides development. The Foundation decisions below describe the current implementation.

| Decision | Rationale |
|---|---|
| PowerAcorn | Distinct NUT-inspired project name |
| Go over Rust | Network/service workload, simple deployment and cross-builds |
| Web-first, no desktop GUI | Headless Linux and mobile browser access |
| Native install, no required Docker | systemd, USB, package and host power integration |
| React/TypeScript + embedded assets | Single frontend with no runtime Node |
| SQLite pure-Go preferred | Lightweight local storage, simple deployment |
| Three service roles | Separate web exposure, automation secrets and root operations |
| Native NUT retains authority | Protection independent of PowerAcorn |
| SSH separate from shutdown hooks | Reboots must never trigger remote shutdown |
| Fresh OB evidence and durable ledger | Avoid stale/duplicate/uncertain commands |
| Field encryption by default | Protect credentials without native DB encryption dependency |
| Self-signed HTTPS by default | Works on a private network without DNS or a cloud account |
| Signed releases | Privileged update supply-chain risk |
| Recovery opt-in | Avoid unexpected energization |
| Multiple UPS data model early | Avoid single-device architectural assumptions |

## Foundation implementation decisions

- Use one Linux Go binary with explicit `web` and `automation` service modes. Both verify their service UID and reject root. A separate `demo` mode runs both read-only components in process so a contributor can exercise the browser flow without provisioning accounts.
- Use an in-memory byte stream for the simulated upsd exchange. A complete, bounded poll publishes one multi-device snapshot. An exact driver error on a per-device request marks only that UPS unavailable. Invalid framing or loss of the NUT connection invalidates the whole exchange. Keep integer battery fields compatible with existing integrations by rounding valid decimal charge and runtime down to whole units.
- Preserve reported power and bounded status modifiers for the monitor. Setup verification, timing, and policy checks use a strict flag allowlist. The history journal records UPS entries appearing in or leaving NUT’s list only between consecutive successful polls.
- Use Linux Unix-domain sequenced packets for the first IPC contract. Message boundaries and kernel peer credentials allow a single fixed request and bounded JSON response without a general-purpose RPC router. This makes Linux a compile-time requirement.
- Limit privileged operations to first USB setup, discovery and resetting an eligible monitoring-only setup. The dedicated setup service uses its own socket and validates, backs up, verifies, and rolls back changes.
- Use an ephemeral localhost certificate, expiring one-use file-delivered code and in-memory read-only session for the simulator. Ending the web process invalidates its certificate identity for the next run and revokes its session. Durable identity, administrative roles and secret storage need separate implementation before installation on managed hosts.
- Commit the Vite output alongside React/TypeScript source so a native build needs only Go. CI rebuilds assets from the npm lockfile and checks for drift. The Go module targets 1.26 or later. React and Playwright run on development machines, and the installed Go service serves static assets.

- Model future workflows with typed browser fixtures, isolated from the authenticated read-only telemetry API. This allows review of failure states, role permissions and configuration changes before any operational adapters exist. Preview actions are ephemeral.
- Store UPS display names by NUT identifier in `/var/lib/poweracorn-web/ups-names.json`. The web service owns this bounded, atomically updated file. Display names can be changed after setup without renaming a driver section or disturbing existing NUT clients. The authenticated installed dashboard exposes live inventory and diagnostics independently of telemetry availability, with separate fixture pages in the demo.
- Generate the first UPS identifier at apply time using two random words and an eight-digit number. Reserve it by exclusively creating a root-owned pre-setup backup directory and keep that reservation across resets. A start-over operation restores exact original configuration bytes after checking the current files, including legacy setups whose `poweracorn` section can be reproduced from a matching pre-setup backup. This avoids runtime identifier changes for existing NUT clients.
- Extend the read-only snapshot with optional values keyed by allowlisted NUT variable names. Use the existing polling exchange so each panel represents the same sample. Keep watts and volt-amperes distinct, display ratings separately from current power, and omit optional values the driver does not report or that fail validation.
- Import existing local UPSes from the running NUT inventory. Confirm the selection against a digest of current device identities and hardware labels, then persist those labels through the existing web state boundary. Live readings remain an independent source of power state. Editing imported NUT configuration files is a separate Foundation deliverable.
- Store the first durable power-event journal in automation-owned SQLite using `ncruces/go-sqlite3` and its embedded SQLite engine. This keeps native amd64 and arm64 builds free of CGO and shared database access. Version the schema and bound retention by event count and age. The journal compares consecutive verified observations and exposes them through a fixed read-only IPC query.
- Estimate battery review dates in the browser from the installed calendar day and a user-selected interval. The three-year starting point assumes lead-acid chemistry. A NUT model or chemistry string cannot identify a replacement pack’s rated life. Persist only the dates the operator saves, keeping existing records, backups and the checklist compatible.
- Keep operator-authored service dates, device mappings, draft policy settings, and recent alert filters in a bounded web-owned document with revision checks. Drafts have a closed schema with no arming or execution fields. Use the same validated schema for settings changes and the versioned backup. Issue one expiring, read-only integration token with a separately stored digest.
- Add an installed guest monitor with its own read-only snapshot projection and stream budget. Keep the full telemetry interfaces authenticated so guest access can grow independently of administrative data. Use a private web-owned Argon2id verifier for password changes. The original installer verifier seeds existing deployments, and password changes need neither root access nor a service restart.
- Extend the closed shutdown policy schema with one trigger per UPS. Existing runtime-only records and backups retain their behavior. Backups with new trigger types require a build that supports those types. Measure stable utility time in the poller so recovery checks use consecutive samples from the same source and survive browser reloads. Keep this interval in process and use it only for read-only checks at this stage.

- Split SSH identity verification from remote authentication and command dispatch. Only an exact, root-approved private IPv4 endpoint and its independently obtained fingerprint reach automation. This keeps the browser test useful without granting the web boundary a general-purpose network or command interface. Draft commands can be saved and backed up but never run by the check.
- Renew the installed self-signed certificate during an installer rerun if its expiry is within 30 days or has passed. Preserve the existing key and administrator credential.
- Serve installed dashboards on standard HTTPS port 443 so the URL needs only the host IP. Grant the systemd web unit the bind capability and keep its dedicated user. Check for an occupied port before replacing the current services. The development simulator uses its existing loopback listener.
- Add an opt-in HTTP listener for read-only LAN and Tailscale monitoring when clients cannot trust the installed certificate. Bind one explicit address and use a separate allowlist router. Manage it in the HTTPS System page and store the selected address independently of operations backups. A saved address or explicit off selection takes precedence over the legacy host file. Binding or persistence failures preserve the previous listener.
- Apply one persisted guest access policy to both listeners. Revoke stream permits when requiring sign-in. Keep the policy outside operations settings restore so restores cannot reopen guest access. Browser memory retains time-stamped power observations for the open session only.
- Identify the installed build by its version and running executable digest. Resolve the Linux executable through `/proc/self/exe` so replacing the installed path cannot misidentify the running image. This supports preview builds even when a version string is shared across several builds.
- Keep administrator sessions in a bounded process-local table with an idle timeout and a separate absolute deadline. Browser telemetry does not extend idle time. Bound password-verification workloads independently for sign-in and authenticated confirmation. Keep workspace navigation in validated URL fragments so the guest server and authorization surface can continue to use a single page route.
- Retain the last verified power sample for each listed UPS across reading gaps. Persist the last verified and first changed times when power is verified again. Give outages a recorder-local identifier and record minimums on power events. Keep this historical evidence outside all action and timing decisions.

- Generate a distinct Ed25519 enrollment per approved SSH endpoint, account and pinned host identity. Keep an AES-256-GCM key document in automation state and provision its master key separately with root ownership. Keep credentials out of operations backups. Use the administrator session for creation and a separate password check for removal. Retain a mapping until its key is removed. Use authentication-only checks and a restricted public key entry so enrollment does not depend on any shutdown or shell adapter.

- Offer password login as an independent credential for equipment without key enrollment. Use the same SSH master key with a separate purpose, authenticated binding, fixed-size padded password and a revision derived from randomized ciphertext. Require a matching revision for login, removal and replacement. Authenticate only on explicit request, require actual password use, and never retry with another method or run a command.
- Keep device guides in the editor. Only the reviewed optional draft is saved. Never infer a device family from an existing command or replace an edited command without confirmation. Guides confer no privilege or firmware compatibility.

- Check Linux sudo policy with a separate purpose-bound SSH key. The generated OpenSSH restriction lists the exact saved command with noninteractive sudo. The client sends only an inert request and compares the bounded output to the saved command. The existing login key cannot open a diagnostic session. A listing does not establish passwordless execution permission.

- Record first-time USB setup intent before writing NUT settings. Recovery preserves a setup with verified readings or restores the previous files when relevant services are confirmed inactive and all reviewed files match. Keep interrupted setup recovery separate from Start over and expose both journal and service status in signed-in Diagnostics.
- Retry opening the power-event journal in the automation service independently of telemetry. Connection status and successful readings do not imply that history is recording.

- Track the exact bytes, permissions and ownership of `ups.conf` and `nut.conf` after first USB setup or successful running-setup recovery. Keep fingerprints with the private helper backups. A current file on an older installation has no verified baseline, so upgrades leave it untracked. This avoids treating external edits as approved. Comparison is read-only and does not restart services. A completed Start over clears the baseline.
- Require a complete operations document for saves and restores. Empty maps and an empty notification list explicitly clear records. Missing and null collections are invalid. Sync the private state directory after atomic replacement. A sync failure after rename is logged because the change is already visible and in-memory credentials and access rules must follow it.

- Check the dashboard locally over HTTPS using the installed certificate before reporting success. Show the addresses and explain the browser warning in one sentence. Comparing a long fingerprint is difficult on phones. The local check confirms service readiness but cannot authenticate a connection from another device, so keep setup on a trusted network.
- Use a dedicated systemd timer for certificate checks so address changes and renewal do not require another installation. The web service follows same-key renewals and preserves its last usable identity on reload errors. Keep the private key under host control.
- Compare native primary rules and service enablement as separate pieces of evidence. An active unit cannot establish that a host has usable emergency protection. Keep automatic primary setup gated on isolated lifecycle tests.
- Limit initial email to a fixed local relay over verified implicit TLS. The host controls the envelope and certificate name. This supports notification testing without creating a general network client or taking custody of mail passwords. Use a durable claim before submission and stop on an ambiguous outcome to reduce duplicates.
- Keep inventory removal separate from NUT configuration, identity labels and linked policies. Require review of the exact record and password confirmation. Use event minimums for outage comparisons and keep planning estimates local to the policy dialog.

- Keep password recovery on the host terminal. Direct edits to a running web service’s verifier could leave sessions active or a cached password usable. A narrow root-authenticated local socket lets the web account handle persistence and revocation together. An unavailable web service must be repaired first.
- Limit the first USB transaction to four units within the existing helper deadline. All devices share configuration files and a NUT server, so setup, rollback and Start over act on the whole group. Extending an existing installation needs a separate change review and remains pending.
- Show Linux ports to distinguish matching models during selection. A port can change after reconnecting, so NUT uses a validated serial match for those units. The helper binds vendor, product, port and serial into a truncated HMAC-SHA256 selection token with an ephemeral key. Restarting the helper invalidates those selections. Require another scan after a change and block ambiguous sets.

## Remote SMTP and operational recovery

- Use one embedded email template for the local and remote relays. Send a plain-text alternative and an HTML version with the dashboard PNG referenced by Content-ID. This keeps messages usable away from the LAN and avoids remote image requests. Escape dynamic text, restrict headers to validated fields and finish rendering before starting the SMTP envelope. Preserve the event subject and message ID across retries.

- Extend the initial loopback-only mail decision with a separate unprivileged SMTP transport. Keep automation’s network policy and the host-managed loopback option intact. The transport has outbound IPv4 access but no direct web interface or stored key access. Limit destinations to SMTP ports, check every DNS answer and verify the original TLS name. A request for an active saved profile cannot substitute a new host or recipient.
- Use an authenticated, encrypted route with a dedicated key in the automation service. Use the installed administrator session and a same-origin request to authorize SMTP edits and removal. A person with access to that session can redirect or stop alerts. Record changes in security activity and keep an explicit disable confirmation. Require fresh SMTP credentials for every authenticated edit so a saved password can never follow an edited endpoint. Serialize mutation with active submissions and cancel pending jobs in the same transaction as the change. This also cancels pending work on a filter-only edit.
- Collect five-minute point samples separately from power events. Limit retention to one day and avoid recording synthetic data during communication gaps. Export all available measurements for one selected UPS.
- Replace each installer-managed executable and unit via a sibling temporary file. Keep a private copy of previous files until service and HTTPS checks pass. Limit automatic rollback to known files and PowerAcorn service changes. Package management, credential provisioning and host NUT settings have separate lifecycles.
- Store optional device and host shutdown time estimates with disarmed drafts. Keep runtime comparisons advisory. Driver startup status comes from read-only queries for recognized USB sections. Native monitor configuration and dispatch remain gated by the isolated safety suite.

## Native setup, device management and host trust

- Make system shutdown an explicit, resumable step on both new and existing installations. USB connection alone cannot establish which supply powers the host. Use one confirmed local primary, retain the distribution’s emergency path and never infer redundant supplies from the monitored device list. The isolated two-boot recorder test covers the supported Debian fixture. Custom NUT settings and active protection remain outside automatic editing.
- Enable native units through systemd with SysV synchronization disabled in the helper. The legacy startup tool may require unrelated filesystem access. Keep the helper’s existing protection against writes outside its approved directories. Report startup state for monitoring-only setup.
- Keep SSH grants separate from the manually managed policy. An approval binds a private endpoint and a fingerprint. A manual file always takes precedence. Imported dedicated Ed25519 seeds use the existing vault, with no export or overwrite operation.
- Allow one optional remote UPS through systemd credentials and mutual TLS. Keep the remote participant outside native host protection and local setup. Polling uses no NUT monitor login, so a read-only dashboard cannot delay the primary’s shutdown synchronization.
- Treat extra shutdown targets as a shared disarmed trigger. Dependencies, scheduling and action authorization still need the separate safety design.

## Licensing

The owner approved free installation and use, including commercial use and internal builds from source. JustASquirrelinAround retains ownership. Redistribution requires prior written permission, even for unchanged copies supplied free of charge. Include the [PowerAcorn license](../LICENSE) and [third-party notices](../THIRD-PARTY-NOTICES.txt) with each release. Further license changes require owner approval.

## Open decisions

Future privileged IPC contracts, distro minimums, packaging, service sandbox profiles, backup format, custom certificate trust workflow and update signing key management require implementation decisions and tests. ARMv7, Rocky/Alma, TPM, local CA, advanced integrations and device-specific commands are not guaranteed. Full DB encryption deferred. Document new decisions with context, alternatives and consequences.

## Second audit follow-up

- Keep reported power, historical evidence and verified power separate. Preserve the last verified observation across ambiguous samples only for event reporting. Coalesce fast transfers in the journal with a 30-second stable utility interval after five changes in one minute. Never use grouped history to advance automation timers.
- Keep the strict verified-on-battery list of OB with optional LB and DISCHRG. RB, ALARM, OVER and FSD can be simultaneous urgent faults. Show them explicitly and keep native NUT independent. They cannot authorize a remote action. Revisit with hardware-specific evidence and the safety table before arming is implemented.
- Preserve the protocol exchange limits. After a framed per-device error, consume only through the matching list terminator. Reject an incomplete or desynchronized exchange. Keep other devices fresh when their responses can be independently validated.
- Retry five-minute samples per UPS until a usable observation is committed. Limit retention pruning to elapsed process time after startup. A clock correction can change which records are visible. Keep the hard row limits and do not treat a wrong clock at startup as reliable proof of expiry protection.
- Store a Start over intent before the first stop. Serialize upgrades with accepted transactions and let the helper drain one bounded operation on service stop. The development and guest tests cannot certify recovery from arbitrary power cuts.
- Share display names only by explicit administrator choice on both guest transports. Numbering stays unique even for duplicate display names. Keep device details and identifiers out of the guest projection.

## Third audit follow-up

- Journal a USB addition or removal before the first driver stop or configuration write. Version 4 binds one possible change to the exact original files and plan. Recovery follows the atomic rename of `ups.conf`. Refuse unknown contents and require administrator reauthentication. Never adopt another configuration as the comparison baseline.
- Preserve `before-usb-*` identifier reservations and `before-change-*` and `before-reset-*` backups. They prevent identifier reuse and support manual recovery. A retention policy that accounts for references and recovery is still needed. Limit automatic cleanup to validated staging and retire the generated native token after durably archiving the journal.
- Refine the earlier reporting rule. Across ambiguous fresh readings compare the last unambiguous reported power, including explicit faults and voltage regulation. Continue to require stricter evidence across communication failures. Neither historical evidence nor grouped power events are eligible for shutdown decisions.
- Use the exact validated system hostname and interface addresses in the installed certificate. Keep the existing IPv4 listener unless the operator elects to expose HTTPS over IPv6 as well.
- Keep the native setup helper's ownership operations available to preserve NUT file metadata. Other services additionally deny the systemd privileged syscall group. Keep MemoryDenyWriteExecute unchanged pending installed service testing.
- Distribute development snapshots by immutable revisions and sign both the archive payloads and a checksum manifest. The preview key is disposable. A release still needs separately established signing trust and a deployment process independent of the branch.

## Shared editors and save feedback

- Use Radix Dialog for editors and Alert Dialog for confirmations. Portal both to the document body so table and panel layout cannot offset them. Focus the title, keep focus inside the editor and return it to the opener unless another editor or page has taken focus. Outside clicks never discard edits. Block dismissal during a pending write.
- Scope confirmations to the page that owns the operation. Dismiss them when that page closes or the editor clears the result. Keep errors, setup outcomes, token copy instructions and SSH evidence beside their controls.

## PowerAcorn theme and notifications

- Use Radix Themes with jade and sage tokens mapped to the existing PowerAcorn palette. Import only the needed tokens and keep the responsive application styles. Use Radix primitives for menus, tabs, selection controls, disclosures, progress and contextual help. Keep form fields mounted inside closed disclosures to preserve edits. Reveal invalid fields before browser validation moves focus.
- Use Themes buttons, text fields, text areas, badges, spinners and table sections. Keep the native table element so its accessible name and responsive layout survive without a scroll wrapper. Keep browser date and file pickers, the custom history chart and the standalone HTML sign-in forms. The sign-in pages share the palette without requiring React.
- Deliver styles as static assets. Vite removes the injected Select scrollbar and scroll-lock styles from the pinned dependencies. Keep the browser scrollbar in lists and use the lock counter on the body to prevent background scrolling. Review both transforms when upgrading Radix and test with the installed content security policy.
- Use Sonner for brief, dismissible confirmations after successful responses. At build time Vite imports the package’s stylesheet in place of its runtime style injection. Review this transform on upgrades. All assets stay local and the existing content security policy remains in force.

## Guided setup and SSH trust

- Allow an administrator to save an SSH mapping without supplying a fingerprint. An empty fingerprint means setup is incomplete. It never authorizes a connection, an approval or a credential operation. Keep the strict account check in the web service and the automation service.
- Accept an independently obtained OpenSSH public host key in the browser. Hash the decoded wire-format key with Web Crypto. Only the SHA-256 fingerprint belongs in the saved settings. Do not discover or trust keys over the network.
- Reuse a stepped React form for long editors. Keep normal field values mounted for Back, validate each step and clear confirmations or credentials when their context changes.
- Separate server shutdown evidence from UPS telemetry. Read existing administrator diagnostics on demand and at one-minute intervals, independent of the live stream. Never infer protection from a power reading. Keep the public monitor free of configuration and status requests.
- Default new SSH devices to password login. Reuse a confirmed, exact trusted record or parse a trusted terminal result locally. Accepting whatever key appears on a first connection would expose the password to impersonation. A change of identity still requires independent verification.
- Keep approval and password storage separate in the services. One explicit confirmation can cover both for initial password setup. Only automation handles the encrypted credential, and a separate user action starts a login test.

- Read effective SSH permission each time a verified device opens. A browser can close between verification and approval, so setup state cannot stand in for permission. Keep password entry mounted while users expand advanced tools.
- Use the active administrator session throughout SSH setup. A separate five-minute timer interrupted enrollment and prompted users for a second password while entering device credentials. Accept the increased risk from unattended sessions described in SECURITY.md. Keep separate password checks for revocation, deletion, API token changes, restore, administrator password changes and native NUT protection changes.
- Show a read-only SSH login report based on local outcomes. Login verification needs no terminal or exit command. Select the method during the original handshake to avoid a second connection and extra confirmation for devices with keyboard-interactive login. Prefer direct password login when available. Otherwise accept a single hidden password prompt. A failed attempt ends the test.

## Record shutdown decisions before qualifying hardware

- Use one evaluator for synthetic and observed outages. Keep simulation free of SSH, command runners and live controls. A configured SSH step models success. Incomplete setup or an independent native client blocks later steps because there is no reliable completion signal.
- Keep the saved target first and preserve the order of additional targets. This supports putting a router last without inferring network topology from a device name. More general dependencies remain future work.
- By default require reported runtime above the entire group estimate plus host reserve at each check. New runtime triggers default to eight minutes. Existing limits and the three-minute work and two-minute reserve defaults remain intact.
- Leave recovery to the operator. A UPS may cycle outlets and a console may boot on restored input. Neither behavior is universal, and a second outlet cycle can interrupt running equipment.

## Keep test mode independent of maintenance and arming

Put test mode in the automation journal so all administrators see the same state after a restart. A browser preference cannot enforce an installation-wide setting. Use separate revisions for settings, test mode and rehearsal progress. Make temporary enrollment explicit. Reject it if the mode changed while the page was open.

Keep synthetic data in memory and continue monitoring the actual UPS. Suppress new background rehearsal emails by default while testing. A genuine outage still needs alerts and independent native protection. Never turn a rehearsal into an armed policy on exit.

## Fifth audit decisions

- Keep completed rehearsal steps through gaps. Recheck fresh evidence before continuing. Require explicit opt-in for a short or unknown budget and record the warning. Preserve the reported host reserve. FSD alone cannot authorize a remote action.
- Use the distribution’s native secondary role for compatible clients. Require optional LAN listener support so loss of that address does not prevent local upsd startup. Stage changes for a maintenance window. Keep Test mode persistent and separate from native shutdown.
- Separate the rehearsal journal from the future dispatch ledger. A simulated step has no adapter capability. An uncertain result consumes its idempotency key until separately reconciled.
- Sign the build generation, source revision and binary hash with the payload. Keep preview signing outside Git and CI. Rebuild from detached signatures in Actions to avoid adding a new pair of archives to Git with each source change.

## Preview 4

- Group IPv6 request quotas by /64 so a client rotating privacy addresses cannot obtain a fresh sign-in budget. Keep the full TCP address for incident review. IPv4 clients retain individual quotas.
- Store display formats alongside browser preferences. A shared appliance can serve operators in different regions. No time or date setting participates in a policy, notification, server clock or backup. The browser keeps calendar-only service records independent of time zones.

## Automation modes and interactive examples

- Only Test mode allows background watches. Move existing persistent watches into Test mode on upgrade, preserving email behavior and progress. End all watches atomically on return to Monitoring only. Retain history and leave native protection independent.
- Keep interactive examples in the web process. The browser holds virtual time and the controls. Reuse the Go rule evaluator and bound each request. Never let a browser submit a decision to the automation service.
- Keep Live mode unavailable. Before any future action the automation authority must supply an approved plan and consecutive fresh local evidence. Bind identity, command, credential, order, policy and mode generation together. Require a new outage after approval. Only test doubles exercise the dispatch boundary.

## Installed navigation and saved links

The installed dashboard groups work by task. Each Shutdown tab, UPS setup flow and settings page has a stable hash independent of its label. The router replaces old bookmarks in place so Back and Forward keep their normal meaning. Both former System and Integrations links open Sharing and access. The standalone demo keeps its sample routes. Guest and HTTP monitor sessions cannot enter management pages through a hash.

Battery dates join the UPS list by NUT identifier, including saved records when readings disappear. The revisioned settings editor remains separate from live telemetry and hardware inventory. A failed settings request must leave readings available. Only Order and tests edits automation mode. The monitor and Troubleshooting share the same service checks for automatic shutdown. Neither a plan nor a successful status check demonstrates a safe physical shutdown.

## Rehearsal dependencies, history and recovery

- Keep each policy a linear sequence. A second supply means either can sustain the complete group. Require both local observations and enough runtime on each for a shutdown rehearsal. Keep the power-on walkthrough in the browser. Live dispatch rejects paired plans.
- Use different public keys for approval and independent completion. Persist a claim before the fake transport and bind the outcome to that claim. Never infer success from a disconnect. Keep key provisioning and live actions outside the installed path pending qualification.
- Keep five-minute sampling for one day by default. Make longer storage opt-in. Preserve real observations and gaps instead of interpolating averages. Protect shortening with administrator confirmation and a conditional update.
- Restrict removal of a managed native primary to a previously retired monitor. Never stop or disable native emergency protection from the dashboard. Preserve the original backup for local recovery.
- Filter temporary, tentative, deprecated and failed IPv6 addresses using Linux interface flags when selecting certificate names. A rotating client address or temporary host address should not require trusting a new certificate.

## Background recovery and master keys

- Keep the manual power-on walkthrough in the browser. Allow a separate, explicitly selected Test mode continuation only after an entire modeled shutdown. A gap after the first power-on step ends the attempt. No network adapter receives these decisions.
- Store the start time for new Test mode sessions. Remind the operator after a day and never change modes based on a time limit.
- Rotate one master key at a time during offline maintenance. Use a root-owned staged key and the unprivileged automation account for the data migration. Keep existing ciphertext bindings and withhold the affected store if recovery is pending. No NUT service participates.

## Qualify the outage controller outside the installed service

- Keep release builds and rehearsal packages independent of `internal/dispatch`. Local builds and signed bundle assembly check both Linux architectures for direct and transitive imports. Tests passing never enable a service or change the selected automation mode.
- Consume a signed generation for one outage while utility power is stable. Preserve each attempt before requesting anything. On restart, halt active cycles and allow independent reconciliation only. Requiring a new decision avoids resuming an old command after an update or extended loss of readings.
- Validate explicit dependency edges against the reviewed order. Use serial execution and stop the remaining sequence on failure. Reverse provider dependencies on recovery. Require fresh proof even for equipment expected to return automatically. Never cycle outlets to recover a device.
- Test SSH negotiation and the fixed request over a private Unix socket pair. Restrict Wake-on-LAN to an in-memory frame recorder. Keep production credentials, signing keys, networking and device-specific completion evidence outside this harness.

## Qualify service integration and independent power evidence

- Use a Linux qualification build in the existing two-boot Debian harness. Start the packaged systemd web and automation units and use the actual monitor, journal and web account. The normal build has an empty attachment function. The release dependency check rejects the qualification build. There is no runtime toggle.
- Separate SSH acceptance, device power state and application readiness. For equipment with an independent management controller, use two authenticated Redfish ComputerSystem reads. A matching power state says nothing about application readiness or why power changed. SSH disconnects, ping failures and elapsed time cannot establish that the device powered down.
- Keep signing keys and read-only management credentials out of the web and automation accounts. The guest operator issues a one-use approval. The observer signs only the challenge for the reviewed system. Nothing in this test establishes support for a specific commercial device.

## Pass 6 safety and setup decisions

- Keep warning flags visible during verified battery operation. A battery replacement warning alone cannot establish utility stability. Forced shutdown stays under native NUT control. It cannot trigger a remote action.
- Keep live execution outside installed builds. A delayed login can span one provably consecutive battery poll. Re-evaluate the entire gate and fail closed on uncertainty. A signed abandonment ends a blocked claim as failed. Never infer completion from silence or retry after restart.
- Preserve manual Test mode for existing users. Make the 24-hour limit explicit and expire to Monitoring only. Background watches explain where the controller would stop.
- Keep session-based SSH setup and explicit host verification. A just-verified host can preselect the approval checkbox in that flow. Require fresh administrator confirmation for removal and revocation. A session cannot arm a plan. Independent authorization remains a production gate.
- Separate the cable and outlet acknowledgements. Check the installed NUT listener capability before requesting a sharing credential. Keep vendor examples unqualified until tested on hardware.

## Remote shutdown delivery and release boundary

- Use the real SSH client and a bounded IPv4 TCP connection for delivery. Exercise the entire request against servers that only compare protocol packets. No guest fixture may start a shell, run the received text or contact a LAN.
- Convert the canonical administrator backup to an unsigned candidate. Only fixed command profiles, verified SSH accounts and single local supplies qualify. Require separate credential revisions, per-device management identities and an independent signature. Keep the operator key and device observation key separate.
- Tie each approval to an automation process as well as a persistent generation. Discard unused permission on restart. Allow reconciliation against the original signed plan without reopening an SSH credential.
- Keep login tests, sudo listing and shutdown keys separate. The new dispatch key stays in the encrypted automation vault under a purpose-specific binding. Re-encryption changes the approval revision. A password-based plan explicitly binds one encrypted password revision. Neither method falls back to the other.
- Keep the adapter out of release builds. A simulated SSH success and two independently observed simulated power states establish protocol behavior only. Test power loss, service interruption and actual firmware behavior on separately authorized isolated equipment before proposing activation.

## Attended console qualification

A gateway may be the only route to its own management address. Losing that route tells us nothing about its power state. Separate a supervised, single-device inspection from the automatic plan that requires a management controller for every target.

The inspection is a signed qualification input, never inferred from a command, vendor name or missing management endpoint. It binds the operator-reported UDM-SE model and UniFi OS version to one reviewed host, command, credential revision and process. It requires one minute on battery, a known budget with at least two minutes reserved for the host, and a grant of at most ten minutes. These are conservative trial limits. The trial excludes other devices, recovery, secondary supplies, automatic confirmation and retries. A pending request halts the cycle and blocks a new generation. Signed abandonment records failure.

The existing disconnected guest still accepts only its two fixed recorders. Unit tests exercise the separate inspection path over a socket pair. Shipping a supervised trial needs an independently reviewed deployment path and explicit operator authorization. This decision does not enable a networked service.

## Installed operator bridge for attended delivery

This supersedes the earlier build-wide prohibition on linking dispatch for one attended UDM SE procedure. The explicit owner request enables a real request in the installed build after host approval. The general automation, automatic recovery and Redfish fixture remain isolated. Shipping a binary, importing settings, starting a service and selecting a mode never arm equipment. The independent operator is the root terminal on the installed host. It approves only the saved pinned target and fixed command. The web account can cancel and cannot authorize. The installed path shares the tested ledger, controller, transport and evidence checks with the disconnected guest. This procedure was retired in [Build 11](INSTALL.md#remote-device-shutdown).

## Web switch for an attended shutdown

Keep host authorization separate from the administrator's on/off switch. With `live approve` the operator signs the same one-outage plan and explicitly opts into a hold controlled by authenticated administrators. The switch starts off and exists only for that controller. It cannot sign, enroll or restart a plan. A new hold invalidates stale browser confirmations. An outage while held, switching off during an outage, a reboot, or explicit revocation consumes the opportunity. This preserves the original deadline and independent NUT protection.

## Persistent single-console web authorization

Dev Build 10 supersedes the terminal delegation and ten-minute window for the web switch. Administrators need to leave protection enabled across sign-outs and restarts. The installed HTTPS service now authorizes activation after a fresh password check. This removes the independent root approval boundary for this profile. A compromise of the web service therefore carries additional risk. Retain the separate SSH pin, service-owned vault, control revision, constrained command and independent automation validation. Legacy temporary grants stay separate.

Persist only the reviewed selection. Every generation must establish utility first, then see a new outage. An interruption cannot resume a timer. Off and relevant settings changes revoke the selection before unsent delivery. No automatic retries, recovery or inferred completion are permitted. Every accepted or uncertain submission blocks the next one pending physical inspection and a password-confirmed review. The switch can remain on during this block. Installation, import, backup restore and simulation grant no authority.

## Home and small-office shutdown (Dev Build 11)

The [home LAN brief](SECURITY.md) supersedes conflicting audit recommendations and previous decisions about operator signatures, independent witnesses, activation generations, rehearsal modes, fixed firmware and shutdown timing. The owner confirms one device switch in the browser. The service stores that device’s progress and attempts, resumes only on fresh battery evidence and treats lost replies as uncertain without stopping other devices or future outages. Trust the first SSH fingerprint and block subsequent changes. Keep native NUT independent. Device firmware controls startup after power returns.

For each proposed security control, identify a realistic LAN attack and weigh the benefit against the extra work for the person setting it up. Omit controls that fail this test. Signing release archives remains separate from configuring a device.

## Connection reliability and device edits (Dev Build 12)

Allow two more SSH logins after connection failures. Wait 25 seconds after each failure and recheck power, continuity and the threshold. A lost reply after submitting a command could mean that the device already stopped. Keep the durable attempt until verified utility power returns. Reset observed minutes on a broken reading sequence to avoid combining two outages. Preserve elapsed time through an application restart when the next readings confirm battery operation.

Use read-only sudo policy and executable queries for Test connection. Some systems allow listing without authenticating, require a terminal, or restrict shutdown in other ways. Report uncertainty and avoid claiming that the device shut down. Offer the saved password on request for sudo over the existing encrypted connection. Use a prompt to avoid sending a password to the target program when sudo skips authentication.

Keep switches and outage history across edits. Require confirmation to redirect an active plan. Check the existing host fingerprint and a freshly entered login before changing its SSH identity. Give routers a later suggested charge threshold and show ordering risks in Preview. A router must still be able to stop if a storage device fails to respond, so the warning does not create a dependency.

## Short NUT gaps and network roles (Dev Build 14)

Preserve observed battery minutes across interruptions of up to eight seconds from the last good sample. This permits a few missed two-second polls. PowerAcorn derives the timer from consecutive local observations, which works across UPS models. Pause during uncertainty, abandon any pending login on a break and require fresh evidence before continuing. A short utility restoration entirely inside this window can go unseen. Reset elapsed time after a longer gap. Only verified utility power clears a sent request.

Use the saved network role for timing warnings. Names can describe anything and the same router may be renamed. The UniFi preset can suggest the role until the user chooses. Keep v1 ordering advisory. A mandatory delay could outlast the battery or wait for a device that never reaches its own threshold. Warn both when previewing and when enabling shutdown.

## Dev Build 16 · One SSH editor

The device editor supersedes the separate host approval, key enrollment and sudo policy tabs. Automatic shutdown and Test connection use the same encrypted device password. The browser submits it separately from the settings document. The server discovers the first fingerprint without credentials, rejects conflicts with existing pins and registers the target while saving the password. No second user action or policy file is needed. An explicitly configured host policy still applies. Older test keys remain removable.

A failed first save rolls back new access and staged credentials. Password replacement checks the credential revision, keeps the old password until settings are written and reports a partial save if replacement cannot be confirmed. The confirmation for enabling shutdown or changing an active destination remains separate.

USB removal from a device row uses the existing managed list review. A last-device reset must independently confirm that the selected identifier is still the only one. Removing stored hardware details remains a different action.

## Dev Build 18 · History navigation

History and Shutdown share a keyboard-accessible Radix tab layout. Existing History links still open Events. Outages and Readings have their own addresses. Filter choices stay in memory while switching tabs. Bookmarks identify only the view so they do not contain device identifiers.

Events and Outages share one journal request and one UPS selection. Outages use the full event sequence for that UPS because event-type filtering can omit the recovery that ends an outage. Local NUT server events have no UPS identifier, so Outages defaults to all UPS devices for that selection. Readings uses its own device list, measurements and time range. Leaving Readings cancels the sample request. Opening it pauses journal polling. Each view builds its CSV from its own dataset.

## Dev Build 19 · Chart inspection and build labels

Use one keyboard control to inspect recorded points in time order, even when a month of samples would otherwise create hundreds of tab stops. Pointer selection uses the distance to an actual sample in screen pixels. Missing intervals stay disconnected.

Use the signed bundle sequence for the preview version and Go’s embedded source revision for the ref. The monitor identifies the running service without a network lookup or access to administrator diagnostics. Omit the ref when the build has no Git metadata.

## Maintenance and reporting after Build 22

Keep the shutdown decision separate from its history. Only the pre-submit check can release a durable reservation, and only after saving the cancellation. When restarting, anchor timer continuity to the last verified sample. Reporting failures have no effect on dispatch.

Use the existing automation journal and mail queue for device results and battery reminders. Share only dates and UPS identifiers from the web settings store. Mark a due date once, so restarts and event expiry cannot repeatedly alert the household.

Keep host changes local. The browser can check releases and match backup records to replacement UPS identifiers. It cannot run a downloaded program, import master keys or enable shutdown from a backup. Removal targets only the installed PowerAcorn units and binary so that native NUT and local data survive.

## Build 28 · Dashboard notices and local upgrades

Let the installed web service check for releases once a day, with an opt-out for offline networks. Leave the installation decision and root privileges on the server. This keeps a compromised dashboard session from installing software. The server command reuses the signed installer and stops if it cannot confirm utility power, so it does not deliberately restart monitoring during an outage.

## Build 30 · Linux distribution support

Keep one signed archive per CPU architecture. The public installer, private helper and installed updater all select the same payload. Only the signed root installer selects OS packages. It uses explicit OS identifiers so an unrelated derivative cannot accidentally get a different distribution’s NUT settings.

Use the packaged NUT services and user accounts. Bind the setup service to the system’s NUT directory and credential group. Preserve the supplied shutdown command and reject unrecognized monitor directives. Special handling of RPM examples applies only to newly installed, unchanged files when neither NUT nor its configuration was present. Save a private copy first. Upgrades never run this step.

Keep the LAN firewall, SELinux policy and repository selection under the owner’s control. The installer reports issues and leaves these policies in place.

## Build 32 · Package inventory and build provenance

Generate the dashboard inventory from the modules in the final JavaScript, the imported Radix CSS packages and the browser helpers generated by the build tools. Use lockfile versions and licenses. The web service reads this embedded inventory and the Go executable's module metadata. The packaging tool reads the corresponding metadata without running a cross-compiled program. Both Linux builds must produce the same CycloneDX inventory. Sign its digest alongside the archives. Host packages and UPS readings stay out of the SBOM.

The signed preview commit follows the source commit. Trigger provenance from a Dev tag on the source so GitHub records the actual revision in the attestation. Rebuild against the matching public signatures and compare the signing key with the one at that source revision. Keep the private key outside Actions. PowerAcorn release tags still point to the separate documentation repository.

## Dashboard builds with Vite 8

The React plugin now requires Vite 8. Group major updates to the pair so the lockfile can satisfy both packages. Vite 8 uses Rolldown. Keep React and its scheduler in a separate chunk and count the Rolldown runtime in About and the SBOM. An import that only re-exports Radix controls can disappear from the final JavaScript. Count the controls that ship and keep the extra package notice for reference.

Rebuild the embedded assets and inventory with `make ui` when reviewing dashboard dependencies. Keep the static stylesheet transforms for Radix and Sonner so the dashboard works under the existing content security policy.

## One-time SSH shutdown test

An SSH permission check cannot tell a user whether a NAS or router will actually power off. Keep the existing read-only check and provide a separate administrator-confirmed action that sends the saved command once, even with automatic shutdown off. Use verified utility power so testing cannot compete with an outage on that UPS. Keep this request out of the outage state machine so a test never arms a device, consumes a future shutdown or schedules a retry. An SSH exit status describes the command. Physical power-off still needs direct observation.

## Build 36 · Network replies and computer setup

People want to know which machines to check when the lights come back. Observe enabled SSH endpoints with ping and a short TCP fallback. This needs no agent, additional account or raw socket privilege. Keep the shutdown result separate so losing the router cannot make every shutdown look successful. Keep alerts opt-in.

Reuse the device editor, saved host key and password path for Windows and macOS. Windows OpenSSH can use different shells. Query the executable and the stable Windows privilege name with fixed Windows tools. On macOS use the existing sudo policy check. A setup guide needs no new privileged service.

## Verify the device login before saving

A typo in the SSH password could leave an apparently configured device unreachable during an outage. Test the supplied login once before choosing timing. Confirming the password is local to the browser. The SSH test creates no persistent credential or host permission. The server uses a process-local HMAC key to bind the successful result to the session, settings revision, original mapping, SSH endpoint, fingerprint, username and exact password. This lets Save reject changed details without a second login or keeping an unsaved password on the server. Keep the separate permission check after command selection.

## Build 40 · Checking the plan before an outage

Keep the six steps and browser-side password confirmation. A successful login alone cannot tell us whether sudo or Windows will allow shutdown. Review checks the chosen command on the pinned device with the same read-only queries as Test connection. PowerAcorn can save an unconfirmed plan with shutdown off. A changed fingerprint blocks the login. A real test still requires a separate administrator confirmation.

For unattended Windows computers, a save prompt can outlast the battery. Start OS shutdown immediately and explicitly request forced app closure with `/f`. Warn about losing unsaved work and keep existing commands unchanged. Synology and macOS suggest password-assisted sudo. Merge the duplicate systemd guide into Generic Linux.

Keep last-reply information on utility power. Back off port connections even after success because devices that block ping can log every unauthenticated connection. Prioritize sending the shutdown command over collecting network status. Keep recovery checks running for late alerts.

## Build 41 · Beta updates

During the initial beta, existing installations should keep getting updates. The server saves the beta switch with a marker indicating whether the decision was made before 1.0. Older files belong to that period. A pre-1.0 installation prefers the first available stable series over later previews. On entering the stable series, ignore the old beta choice and its cached result while preserving the daily check setting. This works even if the CLI runs before the web service starts. A new opt-in survives restarts, later betas and stable upgrades.

Changing channels never installs software. Turning off betas on a preview leaves the existing build in place until a newer stable release is available.
