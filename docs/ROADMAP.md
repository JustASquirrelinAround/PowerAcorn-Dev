# Roadmap

## 0.1 Foundation
Scaffold Go module, React/TypeScript UI, interfaces and simulator; service accounts and IPC contracts; installer and supported distro discovery; TLS/bootstrap/auth/session/roles; encrypted secrets; read-only UPS dashboard and SSE; guided NUT install/import, validated config and rollback; independent native protection tests. Start with mock and read-only vertical slice. Signed artifacts before distributing privileged installer.

### Foundation progress

The [home LAN safety rules](SECURITY.md) guide development. See [Testing](TESTING.md) for the checks that cover power events, shutdowns and recovery.

- Implemented the Go service entry points, dedicated account and systemd unit templates, authenticated read-only local IPC, in-process NUT protocol simulator, read-only API and SSE dashboard. Local development uses an ephemeral TLS identity and one read-only session.
- The development simulator offers sample readings and settings previews without installed automation.
- The shared installer targets systemd hosts using APT, DNF, Pacman or Zypper, installs missing distro NUT packages and provisions a persistent local administrator password and TLS identity for browser access at the host IP over standard HTTPS. Installed monitoring connects to local upsd in read-only mode.
- The installer checks NUT package versions and systemd units. The signed installer accepts a protected password stream for unattended root installs and reports active UFW or firewalld without changing firewall rules. The automation watchdog tracks completed polls independently of power state.
- The bundle build cross-compiles amd64 and arm64 archives and signs each archive with a maintainer-provided key. The standalone installer verifies the signature before requesting sudo.
- The browser can discover and set up one to four supported USB devices together on a fresh NUT installation, with individual display names, configuration backup, live verification, rollback, and USB permissions troubleshooting. The installed dashboard includes live UPS inventory, display name editing, diagnostics, setup, and administrator sign-out.
- Each UPS receives a generated NUT identifier. Identical models require distinct supported USB serials. Start over can restore an eligible PowerAcorn-created USB configuration from its backup as a group after administrator reauthentication and live utility-power verification for every member.
- The monitor highlights forced shutdown and UPS output off, explains reported NUT status codes, and shows available input, output, battery, and hardware data from the read-only poll.
- The monitor isolates per-UPS driver failures and accepts fractional battery charge and runtime values from NUT. History records individual communication changes and UPS entries appearing in or leaving NUT’s device list.
- The installed dashboard can review and import existing local NUT devices into saved inventory for offline reference.
- The automation service stores a bounded power-event journal in SQLite. History records verified changes detected after reading gaps and offers outage reports with observed battery minimums, UPS and event filters, and CSV exports. Configurable retention and time-series analysis are part of 0.3.
- The installed dashboard offers battery records, SSH device settings, backups and alerts.
- Sharing and access can require sign-in for live readings. About reports the installed build. Troubleshooting guides first-UPS setup, the monitor can show a time-stamped last known power state, and Prometheus offers fresh power-state and NUT status metrics.
- The installed monitor shows all supported electrical readings in its guest view. The administrator can change the sign-in password in Access & security. The Linux administrator can reset it from the host terminal and revoke all browser sessions.
- Installed administrators can stay signed in from multiple browsers, review and revoke sessions, and bookmark workspaces. Password checks are throttled per IPv4 address or IPv6 /64 at sign-in. Signed-in traffic has its own HTTPS request capacity.
- The Sharing and access page on HTTPS can enable or disable the optional HTTP guest listener on a private or Tailscale IPv4 address and show its status.
- Troubleshooting and UPS setup report changes to managed NUT files after a verified first USB setup. The UPS devices table compares service dates, current charge and reported self-tests across UPSes.
- Troubleshooting checks for local upsmon primary entries, server and monitor boot settings and managed USB driver states. The installer attempts rollback of replaced application files and service startup changes after detected failures. The installed timer checks machine name, IPv4 and IPv6 addresses and certificate expiry, with same-key reload in the web process. Administrators can remove individual imported inventory records and inspect recent security activity. History compares minimum charge and runtime across completed outages. Five-minute samples support 24-hour battery, runtime, load and voltage charts and CSV export. Longer windows optionally retain hourly readings for 7 or 30 days.
- Optional native system shutdown setup supports one local primary on verified PowerAcorn USB installs, including upgrades. Debian 13 dummy-driver tests cover cold boots on amd64 and arm64. Individual USB changes require an unprotected managed configuration. An inactive, disabled managed primary can be cleaned up after host retirement. Interrupted USB additions can revert when a missing new driver cannot start and all remaining supplies are verified safe. The dashboard lists standard capabilities, supports selected Qx devices and can monitor one additional host-provisioned mutual TLS source.
- Verify service isolation, independent upsmon operation, upgrade and recovery on installed systems before release.
- [NUT sharing](INSTALL.md#nut-network-sharing) stages a native secondary for one managed primary on supported NUT versions. Client setup remains on the NAS.

## 0.2 Protection

Build 40 adds a permission check during review, clearer shutdown warnings, forced app closure for new Windows setups, credential cleanup on removal and less frequent SSH port checks. Existing commands remain unchanged. Keep this behavior stable during the 1.0 validation pass.

Dev Build 24 includes the [interface review](screenshots/visual-review/README.md) and supports [independent SSH shutdown switches](INSTALL.md#remote-device-shutdown) with persistent progress, first-use fingerprints, device-specific thresholds, connection retries, permission checks, a brief timer pause for missed readings and network timing warnings. Thresholds remain independent. Validate preset paths and permissions on physical equipment before claiming compatibility.

Build 36 adds [guided Windows and macOS setup](INSTALL.md#protect-a-windows-pc-or-mac), device reachability, last reply times and optional per-UPS recovery emails. Physical Windows and Mac validation remains open.

Build 35 added a [manual SSH shutdown test](INSTALL.md#test-a-real-shutdown) on utility power. Verify actual power-off and startup on the intended hardware separately from the outage triggers.

### Build 24

- Bound elapsed battery time across service restarts. Cancel a reserved SSH attempt if the final check fails before submission. Keep ambiguous deliveries blocked for this outage.
- Record shutdown results by device with CSV export, optional SMTP alerts, battery review reminders and changes to self-test results reported by NUT.
- Add polling interval edits for eligible managed USB drivers, version 2 backups with UPS matching, on-demand update checks, host removal that preserves NUT and saved data, and troubleshooting guidance with a filtered diagnostics export.
- Validate the combined build on isolated and physical installations before production. Automatic web upgrades, arbitrary driver configuration and full host backups are outside this scope.

### Outbound notifications

Installed automation supports a browser-managed remote SMTP relay with required STARTTLS or implicit TLS, optional password authentication, an encrypted route, per-UPS and event filters, cooldowns and observed outage minima. The host-managed loopback option remains available. A bounded SQLite queue provides event-key deduplication, finite retries, test delivery and delivery history. Remote connection checks verify the saved TLS identity and login. Independent routes per recipient, OAuth, other channels and real relay validation remain pending.

## 0.3 Reliability

Build 41 adds a server-wide beta preference under **Settings → About**. The first stable upgrade switches beta updates off. Before releasing 1.0.0, check the version embedded in both signed packages, the release tag and the software inventory against the stable version.

Verify upgrades from older builds, a week of monitoring, history retention and backup restore. Interrupt setup in isolated Debian, Ubuntu and Fedora installations. Check service startup, automated certificate renewal, local password recovery and key rotation.

## 1.0 Stable
Test multiple UPSes and devices, independent native protection, recoverable setup and accessible management on supported Linux systems.

Record exact models and software versions for a USB outage, native host shutdown, SSH shutdown, power restoration and restart. Check multi-UPS behavior and a Raspberry Pi ARM64 install. Keep unverified guides clearly marked. Verify Windows shutdown privilege and forced app closure on an actual PC before claiming compatibility.

## Later

Consider serial and SNMP setup, more drivers, general NUT configuration editing, browser-managed remote sources, additional NAS clients, multi-user roles and broader credential support after 1.0. Active UPS output controls are outside the current scope.

## Release gates
All safety invariant tests pass, no unresolved critical security bugs, reproducible build instructions, tested native NUT independence and rollback, documented limits and operator warnings. Owner approves release and license. No delivery dates assumed.
