# Testing requirements

For a release candidate, copy the [1.0 testing checklist](TESTING-1.0.md). For development, start with [the local demo and test commands](../README.md#run-the-tests). Use simulated NUT readings, test clocks and local SMTP and SSH fixtures. Run systemd and USB setup tests in disposable guests. Keep all tests on the development host away from real shutdown commands, UPS output controls and the host’s NUT configuration.

Cover combined status flags, malformed or stale readings, shutdown decisions, persistence, configuration changes, authorization and credential encryption. Verify that the simulator cannot reach the installed shutdown path.

Run `go test ./internal/web -run "IPv6Privacy|QuotaKey"` to check limits with 1,000 IPv6 addresses in one subnet, another administrator on a different prefix, IPv4-mapped peers and full session addresses. The native guest workflow tracks module files, the application, internal packages, the VM harness, installer, packaging and CI workflows.

Run `cd ui && npm run test:e2e -- -g "runtime reference|shutdown markers|guest monitor uses"` after building the demo. The 51-minute example checks that the lines from 8 and 5 minutes reach the correct device names at six screen widths. It also checks widely spaced limits. The long-name test checks that words and units stay intact, that a name without spaces can move to the full list and back on resize, and that a long charge label leaves runtime labels in place. The crowded bar test checks the three-device cutoff independently for charge and runtime, a shared limit, missing readings, and the full list of settings. Check that a merged band has a single connector, an empty shutdown section disappears, and the summary fits on one line down to 320 px. The installed monitor fixture covers multiple UPS devices, disabled switches, shared, nearby and separate limits, accessible bar descriptions, outage-only runtime labels, steady bar positions across power changes, rising runtime, a mid-outage reload, restoration of utility power, missing measurements, an unavailable status endpoint and all four triggers. The guest fixture checks that the browser never requests the private device list.

After `make build`, run `cd ui && npm run test:e2e -- -g "date and time|installed page layout|battery review estimate"`. Fixtures exercise both setup routes, clock and date choices, local midnight, leap days west of UTC, storage failures, tab synchronization and the Preferences layout down to 320 px.

## Manual SSH shutdown

Run `go test -race ./internal/live ./internal/web ./internal/ipc ./internal/protection ./internal/relay` and, after building the dashboard and binary, `cd ui && npm run test:e2e -- -g "manual shutdown|per-device shutdown controls|Release tools and shutdown history"`. The loopback SSH recorder captures command strings without invoking programs. The browser fixtures intercept test requests.

Check direct and sudo execution, an incorrect password, a changed key, stale settings, stale readings, loss of utility during login, concurrent submissions, rejection and a dropped reply. Confirm a manual test leaves automatic settings intact and the next outage still works. Only an operator testing their own equipment can verify physical power-off and restart.

## Refresh the screenshots

Run these commands from PowerAcorn-Dev with Node 24. Playwright uses the embedded dashboard in `internal/web/dist`. Run `make ui` first if you changed the UI and still need to rebuild those files.

```sh
cd ui
npm ci --ignore-scripts
npx playwright install chromium
node tests/screenshots.ts
```

For later runs with the same dependencies, use `node ui/tests/screenshots.ts` from the repository root. To use a local Chrome or Chromium, skip the browser install and set `PLAYWRIGHT_CHROMIUM_EXECUTABLE` to its absolute path. An optional argument selects a different staging directory.

The script uses a fixed clock, US English and the Chicago time zone. It reads the build label from `packaging/sequence` and `packaging/preview/source`. The data in `ui/tests/screenshotData.ts` goes through the same simulated stream as the browser tests. The script intercepts dashboard requests, rejects writes and unexpected endpoints, checks the font and waits for the selected chart reading. It also opens Shutdown timing and checks for recorded send attempts before a simulated low-battery signal. Refresh release images after signing so the sidebar shows the matching source revision. It never needs a running installation, credentials or hardware.

Review the images under `bin/screenshots/` before copying them into the matching checkouts.

| Directory in the staging area | What to check |
| --- | --- |
| `PowerAcorn-Dev/docs/screenshots/current/` | Compare the desktop, tablet and phone images with the [gallery index](screenshots/current/README.md). Keep earlier build reviews intact. |
| `PowerAcorn/screenshots/` | The website and README share these files. Check both themes, tablet and phone splits, zoom, captions and full-size links. |
| `PowerAcorn/site/` | Check the project link preview at 1200 × 630. |
| `justasquirrelinaround.com/assets/` | Check the rack screen and its link preview. To capture the latter, keep a checkout named `justasquirrelinaround.com` beside PowerAcorn-Dev. The preview uses the new monitor image directly. |

Check the image dimensions against each site's HTML and CSS. If a screenshot changes shape, update its dimensions and review the layout again. The command only generates files. Review, commit and publish each affected repository separately.

## Required safety scenarios

- Use fresh local battery polls for each supported threshold. Reject missing measurements, contradictory flags, lost communication, stale data, simulation and restarts alone.
- Resume observed time on fresh evidence after restart. Persist a single attempt before submission. Test Off before submission and after a lost reply, including a restart. Restore utility and verify the next outage proceeds.
- Check the first SSH fingerprint, block a changed key before password authentication, verify password encryption and ensure Test connection sends only read-only checks. Preview must make no device request.
- Verify administrator access for settings and one password confirmation for On. Keep native NUT protection running independently.

## Security and packaging
Test unauthorized role/IPC access, CSRF/origin/Host, SQL/XSS/SSRF, injection, symlink/traversal, malformed requests, backup bombs, key rotation, session revocation, signed updates and tampered artifact rejection. Test secret redaction. CI gofmt, go vet, go test, race, fuzz, frontend checks, govulncheck, gosec, OSV, Gitleaks, ShellCheck. Verify install/import/upgrade/uninstall and rollback on clean supported distro VMs and arm64 Raspberry Pi; physical UPS and individual device firmware validation before support claims.

## Checks on GitHub

Foundation compares the branch before and after each push. An update confined to frontend source, browser tests and generated web assets can include related Markdown and screenshots. It runs the UI job with TypeScript, an embedded asset rebuild and comparison, the demo build, npm audit, secret scanning and focused Chrome tests covering sign-in, monitoring, navigation, layout and accessibility. Run `tests/ci/scope.sh` to check the selection rules.

Both Foundation browser jobs use Chrome from the GitHub-hosted Ubuntu runner through `PLAYWRIGHT_CHROMIUM_EXECUTABLE`. The **Check preinstalled Chrome** step logs the browser version and fails if it is missing. Local Playwright runs still use the bundled Chromium by default.

Backend, installer, workflow, dependency, build configuration and release changes keep the full Foundation jobs. So do mixed pushes, new branches, unknown inputs, pull requests and manual Foundation runs. The Native NUT workflow skips generated dashboard files. It still runs for backend, installer, packaging, workflow and VM test changes. Both workflows support manual runs from Actions. A release push always runs the full checks even if its only product change is visual.

## Running the Foundation checks

Run from the repository root on Linux:

```sh
make check
make cross
make verify-ui
go test ./internal/monitor -fuzz=FuzzPowerState -fuzztime=10s
make vuln
```

Use Go 1.27.5 or later, a C compiler for race builds, Make and Node 24/npm for frontend checks. Install govulncheck on the development PATH for `make vuln`. Dependency scans need access to their vulnerability databases. CI also runs gosec and Gitleaks.

Tests exercise the in-memory NUT exchange, status flags, invalid data, clock-driven freshness, loss and recovery, authenticated Linux socket traffic, wrong peer UIDs, unknown requests, bootstrap replay and expiry, session limits and sanitized SSE errors. A service-unit contract test checks independent unprivileged entry points and rejects lifecycle hooks or dependencies that could couple them to native protection. It does not exercise a real upsmon installation.

For a browser smoke test run the README's cycle demo, sign in and observe two devices. During communication loss the page must hide device values. Confirm that samples return after reconnection, then stop the process. Check light and dark rendering at phone, tablet and desktop widths. Foundation review exercised Chromium at 360, 768 and 1280 pixels, including sign-in, connection loss and recovery.

Run the [installed guest checks](#installed-automation-in-the-guest) with inert recorders only.

## React browser tests

Open **UPS devices → Edit** with the keyboard. Verify that Escape returns focus to the same UPS after editing dates and that only local UPS devices with current readings offer **Supported features**. Check **Add a UPS → Remember these UPS devices** from a fresh install and with an existing inventory. Follow the old import bookmark to the same checklist.

Check that the server protection page and wizard show **Open Troubleshooting** on failure and hide it after a successful check. For Other devices, compare the threshold in **Preview** with the sentence in the turn-on dialog using simulated devices. Check that **Remove old SSH key** disappears after removing the key.

The sidebar test checks all six destinations, the Settings menu, the current page and keyboard navigation. Opening Backup and restore or About moves focus into the page without outlining the entire workspace. Pressing Tab highlights the next control. The legacy bookmark test covers the old hashes, keyboard tab activation, reload, Back and Forward. It covers both color schemes at 1041 CSS pixels and verifies that **Go to** keeps the selection at 1040 pixels.

Run `make ui build` and then `cd ui && npm run test:e2e -- --grep 'theme menu|guest theme|battery dialog|installed workspaces save'` for targeted coverage. Check keyboard and pointer selection, system changes, persistence after reload and sign-out, tab synchronization, storage denial, and console errors under the Go server’s content security policy. Confirm unsaved Recent alerts filters survive closing the disclosure and one Refresh retrieves both the event list and delivery history. Battery tests check retry, toast timing, dismissal, reduced motion and focus. The review estimate test covers leap-day anniversaries, interval selection, date limits, manual overrides, explicit saves and independent UPS replacement warnings. See the [theme and notification examples](screenshots/visual-review/README.md#theme-and-confirmations).

With Go and Node available, run:

```sh
make ui
(cd ui && npx playwright install chromium)
make browser
```

The browser fixture checks for console reports of content security policy violations. Exercise the Radix controls with `cd ui && npm run test:e2e -- --grep 'sidebar separates|remote SMTP setup|one device save|monitor explains|fault labels|battery dialog'` after rebuilding. Check keyboard focus when closing menus and nested selects, manual SSH tab activation, reopening collapsed email rules after validation, and the runtime popover. Check missing load and readings above 100% against the displayed value.

The installed page layout test checks all 14 installed views at 320, 360, 768 and 1280 CSS pixels, including alignment of disclosure arrows, table labels and theme cards. The navigation test checks the text and selection mark in open menus. The per-device test checks switch labels, button sizes and left-side indicators across screen sizes, after confirmation, after reloading and after disabling shutdown.

The Playwright test named `battery dialog stays centered` checks both viewport axes at desktop, tablet and phone sizes. It covers keyboard focus after Escape and save, a delayed write, failed and incomplete responses, retry with entered dates intact and clearing an existing record. The operations and SSH tests verify action-specific confirmations.

The first USB setup test checks the collapsed Advanced connection check arrow at rest before taking screenshots at 1280, 768 and 360 pixels. Returning import tests keep the first visit editable and skip saved formats on later visits.

The installed page layout test uses fixture data across the dashboard, including both Shutdown tabs and UPS setup flows. It checks the page title, heading, console, horizontal overflow, masthead edges and top alignment of adjacent panels. Run it with `cd ui && npx playwright test -g "installed page layout"` after `make build`. It checks 320, 360, 768 and 1280 CSS pixels and captures the three larger widths under `ui/test-results`. Compare with the [current dashboard gallery](screenshots/current/README.md). The outage test also checks that the administrator can reach shutdown diagnostics while measurements are unavailable.

The Playwright suite builds and starts the real HTTPS demo, signs in with its disposable access code, and checks the monitor through a complete outage and recovery. It exercises the six destinations, session filters, CSV export and local preferences without contacting management endpoints. Deterministic browser fixtures cover stale and malformed readings, an interrupted stream, permission denial, session expiry, and the USB setup review, rollback feedback and retry. Setup fixtures do not reach the privileged helper. The Go tests cover its configuration and authorization behavior separately. Interrupted setup fixtures cover both file writes, already-running verified setups, changed files, unknown and active service states, and password confirmation. Troubleshooting tests cover a missing setup service alongside available automation data. Journal tests verify retry and successful opening after an initial failure.

Layout and axe checks cover desktop, tablet and phone widths in Chromium with light and dark themes and reduced motion enabled. Screenshots and failure traces go into `ui/test-results`. Set `PLAYWRIGHT_CHROMIUM_EXECUTABLE` to use an installed Chromium binary.

The installed-profile browser fixtures also exercise USB permissions help, naming a first UPS, renaming an existing device, diagnostics during a NUT outage, and signing out. The Go tests cover display-name persistence and authorization with temporary state and fake NUT readings.

Guest monitor tests verify the public HTTPS page and stream projection and check that guests cannot reach administrative endpoints or the full snapshot. Password-change tests cover session and origin checks, reauthentication and rate limits, file permissions, failed persistence, session revocation, and signing in with the new password after a restart.

Sign-in tests exercise repeated failures from one client, ignored forwarding headers, a successful sign-in from a different client, separate password-confirmation capacity, and concurrent session checks during hashing. Session tests cover idle and absolute expiry, passive monitor updates, same-origin revocation, and password changes ending multiple browser sessions. Admission tests verify that anonymous request pressure cannot consume signed-in request slots. Chromium tests cover loading a bookmarked workspace, reloading it, Back and Forward navigation, and selecting and signing out another browser at desktop and phone widths.

Monitor access tests exercise administrator authorization, origin checks, stale revisions, persistence, invalid saved state, and revocation of an open HTTPS guest stream. Both listeners are checked before and after the change. Browser fixtures cover Sharing and access, diagnostics before the first sample, and historical power labels during reading gaps. They check that historical readings disappear on access denial. Metrics tests cover missing and ambiguous power states and fixed NUT status labels. Bundle checks compare the native executable's version report with the archived binary's SHA-256.

The HTTP monitor tests cover private and Tailscale addresses, peer and Host checks, session and token isolation, and the guest snapshot and stream projections. System settings tests cover authentication and origin checks, stale revisions, live listener replacement, port conflicts, write failures, and a saved off setting taking precedence over legacy configuration. Browser fixtures check the guest monitor and the HTTP monitor dialog at phone and desktop sizes. In a clean systemd VM, verify port 80 is off by default, enable it on one address, and check that a conflict on TCP 80 leaves HTTPS available. Test Safari on an iPhone through a Tailscale subnet router and verify disabling the listener closes port 80.

Run the Playwright tests matching `one device save|guided setup for|per-device shutdown controls` for the five-step SSH flow. Check device instructions open on first setup, collapse without losing the login fields and start closed on edit. A mismatched confirmation makes no request. A failed login blocks Next and offers retry. Check that a successful login permits review, new credentials require another test and keeping the saved password skips it. The IPC tests cover immediate discovery, one login, one permission review and rate limiting of repeat requests. The UI-only workflow includes setup, removal, native client, preview, permission, switch and manual test coverage. Full Foundation runs all browser tests.

Check both Windows commands against a recording SSH fixture. Only the executable lookup and privilege query may run. Verify the forced closure warning on new setups and the unchanged setting on old ones. Check interrupted responses, ambiguous permissions, changed fingerprints, stale revisions and interrupted credential cleanup. Use temporary keys to test rotation, ownership, permissions, link rejection and authenticated encryption. Simulate blocked ping, fallback backoff, shutdown preemption and a two-hour recovery delay without contacting a device.

Browser tests check that SSH is selected for new devices, a saved NUT choice survives edits and all 11 setup choices fit at phone width. Password tests cover both themes, exact matches including spaces, disabled Next and Enter on mismatch, and reuse of saved credentials. Other checks cover editable device presets, first-use fingerprints, independent switches, password confirmation, local Preview and Test connection results including sudo warnings. The network role test renames and reloads devices, checks warnings on both affected devices and verifies that an unchecked role survives a UniFi preset selection.

Start-over tests cover legacy and generated identifiers, original configuration restoration, backing up the current setup, refusal after external edits or unsafe power readings, native monitor guards, reauthentication, and returning to first setup. The Go tests use temporary files and fake systemd operations. Browser tests use fixture responses and cover desktop and phone layouts.

Expanded monitor coverage checks optional and malformed readings, the public variable allowlist, a larger multi-UPS IPC reply, status code explanations, and hiding readings when a sample becomes stale. Browser checks exercise the monitor disclosures at desktop, tablet, and phone widths.

Multi-UPS tests put a disconnected, stale, or unlisted driver before a healthy UPS in the NUT response. They check that the healthy readings survive, malformed exchanges still fail as a whole, and only the affected UPS receives communication events. Guest projection, metrics, and a phone and desktop monitor fixture verify that measurements disappear for the affected UPS and return when NUT reports it again. Battery fixtures cover decimal values, rounding down, and invalid ranges.

Inventory import tests verify administrator authorization, same-origin writes, stale or changed review rejection, atomic concurrent saves, and persistence when NUT goes offline. Browser tests exercise selection and retry on the installed-profile fixture and check the favicon on sign-in and the dashboard.

History tests migrate and reopen a temporary SQLite journal, retry canceled writes, exercise count and age retention, and check gap boundaries, duplicate samples, invalid readings, device removal, startup, and backward clock changes. They verify that outage minimums accumulate only from available battery observations. The typed IPC fixture sends a full journal with outage metadata through the existing packet limit. IPC and HTTP tests verify history authorization. Installed-profile browser fixtures cover retry, event and UPS filtering, reading-gap labels, outage duration and minimums, and both CSV exports. Reports keep simulated outages without an associated restoration separate from later observations.

Status fixtures cover contradictory power flags, forced shutdown, output off, recognized modifiers, and bounded unfamiliar tokens. Tests check that special modes cannot satisfy power verification, and that device list and status changes are recorded only between consecutive NUT observations. Browser checks verify the critical headlines, filter a saved forced shutdown event, and check that a policy draft cannot pass on forced shutdown or an unfamiliar code.

Operations settings tests exercise revision conflicts, validation and references, backup scope, and password-confirmed restore. Integration tests check token scope, rotation, expiry, and withholding stale per-UPS metrics. Installed-profile browser fixtures exercise battery service dates, mapped hosts, per-device switches, recent alert filters, backup review, and token issuance and revocation.

The Reading chart Playwright test checks hover, touch, keyboard selection, gaps, flat and single-point series, missing measurements and the responsive build credit down to 320 px. The sidebar test checks that the author name fits on one line with its GitHub logo. It clicks the logo, intercepts the link locally and checks the destination, referrer and opener in the new tab. Guest tests check both monitor layouts, including a build with no source ref.

The browser regression tests cover keyboard navigation between History tabs, direct links, Back and Forward, empty states, CSV scope, reading gaps and history paging against a 512-event fixture, CSV export across pages, recovery after a closed EventSource, preservation of an unsaved display name and battery record through a monitoring interruption, and retrying an unavailable integration status. The workspace review exercised the simulator and installed-profile fixtures at 320, 390, 768, 1024, and 1280 CSS pixels in both themes. Automated axe checks ran on each workspace at the smallest and largest review widths.

Contextual help checks cover keyboard disclosure, field descriptions, a malformed backup, an unexpected upstream error, and the instructions shown when an API token is issued. Setup tests verify that deliberate error messages are marked for display without changing authorization or HTTP status codes.

For the source installer, start from a clean systemd VM with Go and sudo. Verify the password prompt masks input, the NUT packages install, the printed HTTPS address opens and the password works after a service restart. Repeat the install and check that the TLS key and password are preserved. Exercise an upgrade from port 8443 and open the verified address as `https://<host-ip>/`. Check that the web unit binds port 443 as the `poweracorn-web` user and that an unrelated listener on 443 makes the installer stop before replacing the services. The HTTP tests cover both HTTPS authorities, cleartext rejection, and rejection of the old port for both Host and Origin. Before and after configuring a fixture driver, verify the dashboard shows unavailable data and then current telemetry. Check that PowerAcorn startup and restart leave existing NUT configuration untouched.

Run `tests/packaging/preflight.sh` to exercise NUT versions (including Debian epochs), missing APT candidates, DNF, Pacman and Zypper package selections, offline dependency checks during upgrades, masked units, password input limits, active firewall hints and dashboard instructions using shell fixtures. Check that the installer lists the HTTPS addresses without a fingerprint comparison. The rollback fixture covers a refused connection followed by success and a final certificate error. The bundle fixture checks root-only password input, preserved whitespace, log output and embedded source revision.

Run `go test -race ./cmd/poweracorn -run 'Watchdog|UnitsAreIndependent'` for notification and service isolation tests. A fake reader blocks, then returns offline. A private Unix datagram socket receives a heartbeat only after the poll completes. In a disposable systemd VM, verify a stalled poll restarts automation alone, an unavailable UPS does not cause a restart and the unit can recover after five failed starts. Confirm native NUT services are unaffected.

Run `tests/packaging/preview.sh` to exercise the private helper against a simulated GitHub API. Temporary signatures cover both architectures. The test harness generates JSON fixtures in Python, then runs the helper with a minimal PATH that excludes Python and jq. Check nested metadata, escaped release notes, malformed JSON, release ordering and pagination, draft visibility, incomplete or duplicate assets, the token file and inline PAT, password input, tampered files and cleanup. No real token or network access is needed.

Run `tests/packaging/preview.sh` to check the generated public installer and the private preview helper with simulated GitHub responses and a disposable signing key. It covers the piped install command, verification-only mode, both architectures, stable and preview selection, draft exclusion, incomplete uploads, mismatched generations and altered files. These checks never run the host installer.

Run `tests/packaging/bundles.sh` as a regular user to build both Linux bundles with a temporary signer, inspect their binary architectures, and verify rejection of tampered archives, untrusted keys, renamed architecture bundles and unsupported hosts. A stub checks that a root shell installs directly, a regular account uses sudo, and verification-only mode skips installation. Confirm package installation and the first-password prompt in a clean systemd VM.

SSH tests use a loopback SSH fixture to verify success, changed host keys and deadline handling, and prove the check stops before user authentication. Additional tests cover exact endpoint approval, unsafe allowlist files, guest and origin restrictions, stale settings, IPC peers and concurrent telemetry. Chromium fixtures exercise the editor, saved command, password replacement, saved Synology guide and result dialog. Renewal tests use temporary credentials and check that the same IP can receive a renewed certificate. On-battery duration tests cover power restoration, gaps, ambiguous flags and a missing UPS. The browser checks the threshold on both sides and after the observed timer resets.

SSH enrollment tests cover encrypted persistence, record binding, replacement with an expected public fingerprint, tampering, and unsafe master key permissions. An SSH fixture observes whether it received a public key attempt, rejected anonymous login as proof, and whether any session or global request was opened. Web and IPC tests exercise peer checks, password reconfirmation, settings revision, and protection against orphaning a key on a mapping edit. The editor only offers removal of previously stored test keys. Browser tests cover this upgrade path and key-only login guidance.

Run `go test -race -cover ./internal/live ./internal/protection ./internal/sshcheck ./internal/web` for all four triggers, retry limits, restarts, missed readings, edits, utility return, key changes and lost replies. Timer tests cover a missed poll at minute nine, the eight-second boundary, an expired pause across restart and an observed utility transition. The loopback recorder accepts SSH request text without executing it. Verify sudo listing requests, one prompt response and no retried execution.

Login-only password tests use a loopback SSH server and generated host key. Check one attempt on success or rejection, zero attempts for changed host keys or anonymous acceptance, and no channels or global requests. Cover key-only accounts, partial success and automatic keyboard-interactive login, including servers that also advertise public keys. If both password methods are available, verify that direct password login wins and rejection ends the test. Check that Test connection reads the saved revision, sends one authentication request and reports the method under Details. Refuse echoing, repeated, multi-question, OTP and instructional challenges. Verify a final informational message gets zero answers. Check typed IPC and that the browser report discards unknown results. Test vault reopening, tampering, binding, missing approval, stale revisions, password replacement and removal, maximum-size IPC, peer rejection, web reauthentication, redaction and mapping protection. Run `go test -race ./internal/sshcheck ./internal/ipc ./internal/web` and, after rebuilding, `cd ui && npm run test:e2e -- --grep 'one device save|key-only login|per-device shutdown'`. The device wizard fixture checks password entry, preserved whitespace, first-use fingerprint display and replacement. Run `go test ./internal/web -run TestDeviceWizardCredentialLifecycle` to check the saved binding, stale revisions, rollback and conflicting fingerprints. Viewports include desktop light and phone dark. No vendor hardware or real shutdown command participates.

Sudo policy checks use an isolated SSH fixture. The fixture records the exact client request and supplies matching, stale, oversized, or unsuccessful output. The test never launches sudo or the saved command. Web and IPC tests verify that the browser cannot override the saved draft and that the scoped key survives mapping edits correctly. The Chromium fixture covers unsupported drafts, setup and failed and successful listings at desktop and phone widths.

## Configuration and multi-UPS regressions

The setup tests use temporary files, simulated service states and fake UPS readings. They cover changes during verification and rollback, a failed stop, altered file modes, same-directory symlinks, oversized output, and comparison after setup, recovery and Start over. The setup IPC test sends valid, malformed, oversized and wrong-peer messages over a temporary Linux sequenced-packet socket. A separate socket test holds a network check open while checking key status and refusing key creation.

Web tests exercise missing, incomplete and null settings on save and restore, state file links, size limits and preservation of the last saved document. CLI tests check password size in bytes at the input boundary. Run `go test -coverpkg=./... -coverprofile=/tmp/poweracorn.cover ./...` followed by `go tool cover -func=/tmp/poweracorn.cover` for aggregate statement coverage. Run `shellcheck install*.sh packaging/*.sh tests/packaging/*.sh` to check installer and fixture scripts.

Chromium fixtures edit distinct shutdown and recovery targets on one UPS, change the available devices during edits, review invalid backups, and display an external file change and a failed native monitor. Battery checks in UPS devices cover 320, 360, 768 and 1280 CSS pixels, including light and dark modes, horizontal overflow, page errors and accessibility checks. A real power-cut test of durable writes and interruption tests under systemd remain VM work.

## Native checks, certificate reload, activity and SMTP

Run `go test -race ./internal/setup ./internal/web ./internal/relay ./internal/history ./internal/ipc`. Fixtures cover local and remote monitor entries, legacy roles, zero power, ambiguous input, inactive boot settings, credential redaction, same-key certificate reload and Host changes, invalid files, activity retention, inventory conflicts and administrator authorization. SMTP tests use in-memory connections and a temporary test certificate. They check peer trust and hostname, success, temporary and permanent failures, a lost final reply, bounded retries, deduplication, test cooldown, process interruption and changed recipients. They do not contact a real relay.

Run `go test ./internal/relay` to parse the messages captured from local and remote SMTP fixtures. Check the plain-text and HTML alternatives, inline PNG, header validation, escaped device names, missing and zero readings, outage lows and coverage gaps. For layout review, resolve the HTML image reference from the associated MIME part locally. Check the [email previews](screenshots/foundation/README.md#email-previews) at phone and desktop widths in both themes and with images and stylesheet removed. Browser previews cannot verify a specific inbox’s styling or delivery.

Run `make ui build browser` for the installed-profile browser checks. Test the timer, boot after certificate expiry, a DHCP change, trust renewal, real relay compatibility, emergency monitoring across reboot and independence from PowerAcorn in an isolated installation before release. Use the dummy driver and harmless recorder described above. Keep real shutdown and output control disabled.

## Password recovery and grouped USB setup

Go tests exercise the root requirement, confirmation mismatch, invalid input, peer checks over temporary Linux Unix sockets, packet size, failed persistence, verifier reload, sign-in counters, session revocation and activity records. In a clean installed VM, repeat the reset from a root terminal with two browsers signed in. Check terminal echo restoration on cancellation, verify both sessions expire after success and confirm the new password still works after a service restart. Check that an ordinary user cannot reset it.

USB fixtures use temporary configuration files, synthetic sysfs entries, fake service actions and simulated snapshots. They exercise the four-unit bound, repeated models, missing or unsafe serials, stale selection, second-driver failure, incomplete readings, interrupted setup, version 1 journals and refusal of a group reset on battery power. Chromium fixtures cover selection and naming, review, arriving telemetry, Start over and the host reset entry in Security activity. See [desktop and phone examples](screenshots/foundation/README.md#first-setup-with-matching-usb-devices).

Before claiming hardware support, check actual driver serial matching and service enumeration on an isolated test host. Verify that the names and NUT identifiers still map to the correct devices after reconnecting in reverse order. Confirm partial failures preserve the original config and independently configured native protection always blocks setup and reset. Keep shutdown and UPS output operations disabled.

## Remote delivery, telemetry and upgrade checks

- Run `go test -race ./...`. The mail tests use in-memory SMTP peers and disposable TLS identities. They cover implicit TLS, required STARTTLS, PLAIN and LOGIN, refused upgrades, wrong hostnames, rejected authentication, and a check that stops before sending an envelope. Injected DNS answers and fake dialers test network scope and numeric address pinning. Temporary Unix sockets check peer identity, rejected packets and typed requests.
- SQLite tests cover encrypted route reload, tampering, stale revisions, replacement during delivery, pending cancellation, independent event and device filters and cooldowns. Sampling tests cover zero readings, absent measurements, unavailable drivers, expiry and duplicate buckets. Web tests cover SMTP saves and removal with an active administrator session, missing and expired sessions, missing and foreign origins, rejection of the obsolete top-level password field, activity logging and SMTP credential validation and redaction. The browser test creates and edits a relay, checks its connection, cancels removal and then confirms removal without an administrator password prompt.
- Run `make browser` after building the embedded assets. The installed-profile Chromium fixtures save an authenticated relay, verify a check, reopen without the password, disable delivery and inspect a history gap and CSV. Screenshots use fixture data. The browser uses intercepted installed endpoints. No live mail provider or privileged installer is needed.
- Run `tests/packaging/rollback.sh` for isolated deployment tests. A temporary filesystem and fake systemctl, curl and installer commands inject each file and service boundary failure. The bundle suite runs these tests before signature and architecture checks. No real units are changed.
- Repeat in clean Debian-family VMs for both target architectures before declaring support. Verify the outbound account can submit only typed jobs from automation, cannot read the SMTP key or database, and can resolve a controlled trusted relay. Check that loss of transport leaves NUT polling and native emergency protection independent. Test interruption, disk exhaustion and upgrades with pre-existing unit overrides. Use a mail sink with no onward delivery.

## Native protection in a disposable VM

Run `tests/vm/native.sh amd64` and `tests/vm/native.sh arm64` as an ordinary user on Linux with Go, QEMU system emulators for the selected architecture, GNU cpio, Python 3.11+, dpkg-deb, curl, sqv, xz and a current Debian archive keyring. The default is Debian 13 (trixie). For Debian 12 use `tests/vm/native.sh amd64 bookworm`. Each command verifies signed metadata for the selected suite, checks Valid-Until when present and verifies package hashes and unpacks a temporary root without running package maintainer scripts. Software emulation needs no KVM, network interface inside the guest, host USB passthrough or privileged installation.

The Native NUT workflow runs this matrix on pushes that change the guest harness, backend, module files, installer, packaging or CI workflows. It retains boot result logs for 30 days. Foundation also checks ShellCheck, staticcheck SA diagnostics, systemd sandbox analysis and dependency vulnerabilities.

The first boot uses a simulated managed USB configuration, a dummy driver socket and the real helper review and apply operations under the setup service sandbox. Only the guest monitor’s private copy of the settings substitutes a harmless file recorder. The harness saves the NUT files and enabled unit links to a temporary virtual disk, ends the emulator and boots again. It checks current readings and client login, driver loss and recovery, no recorder event on ordinary battery power, and a recorder event on simulated low battery with no PowerAcorn process running. Never point a test at production hardware or substitute a real shutdown command.

Both architectures passed the Debian 13 NUT 2.8.1 fixture. The Debian 12 NUT 2.8.0 fixture also passed on amd64 (`tests/vm/native.sh amd64 bookworm`). Before the native setup check, the package path watcher detects an ups.conf change and enables and starts the dummy driver. This demonstrates that an explicit helper start can race distribution enumeration. Never assume a newly written section stays stopped. This is a minimal systemd guest. It does not test the installer, physical USB discovery, actual power loss, appliance firmware, all systemd hardening features, a full OS upgrade or other distributions. Keep those release checks open. Go fixtures exercise interrupted native setup, rollback, service guards, drift, local capability filtering, remote mutual TLS and failed endpoint isolation. Playwright fixtures exercise post-install setup, USB edits, host approval, key import, device guides and shared drafts.

## Installed automation in the guest

Use the [two-boot test](#native-protection-in-a-disposable-vm) without any network interfaces except loopback. The guest runs the installed automation service and disposable NUT and SSH fixtures. The SSH endpoints record the requested text and never execute it. The first drops its reply. Verify the second device still receives its own request, a restart cannot repeat either request, utility allows a new outage and Off survives restart.

Run `go test -race ./internal/live ./internal/protection ./internal/web ./internal/sshcheck` and `go test -race -tags qualification ./...`. For the browser, rebuild the UI and run `npm run test:e2e` in ui. Check **Other devices** on a phone, tablet and desktop. Hardware compatibility still requires an owner test on the device itself.

## Combined Builds 23 and 24 checks

- Use the simulated clock and SSH transport in `internal/live` to lose the last sample after reservation, restart and recover, and cross the eight-second boundary with 58 seconds already saved. Include a two-hour interruption and a backward clock jump. Check final results separately from login retries.
- Run `go test ./internal/history ./internal/relay ./internal/web` for review deduplication, changing self-test values, two devices on one UPS, mail rendering, backup migration and the restricted release lookup. The mail sender and release transport are fixtures.
- Exercise managed polling, rejected settings and rollback in `internal/setup`. Test removal using a temporary filesystem and fake service manager in `cmd/poweracorn`. Never run the removal command on the development host.
- Playwright covers the shutdown tab, CSV, private update prompt, filtered diagnostics, polling dialog and replacement UPS matching. Before production, verify upgrades, rollback, removal and reinstallation in disposable Linux guests. Check that independent NUT protection and retained data survive.

## Build 28 update tests

Run `go test ./internal/updates ./internal/ipc ./internal/web ./cmd/poweracorn` for release ordering, signatures, damaged downloads, daily checks across restarts, access controls and power changes during download. The installer handoff uses a harmless shell fixture. Run `tests/packaging/bundles.sh` for configuration backup, staged installation and rollback with simulated service failures. The Playwright update test uses a fictional newer version. Verify published artifacts separately with the public installer’s `--verify-only` option.

## Build 42 reliability checks

Run `make check` and `make browser`. The following cases use temporary files, fake readings, local credentials and a test transport. No real shutdown or change to the host’s NUT files is needed.

- `TestIndependentUPSOutages` checks overlapping outages, a missing UPS and separate returns to utility power. Only the affected device becomes eligible again.
- `TestContinuousMonitoringRetention` advances the recording clock through ten days for two supplies. It reopens SQLite and checks 288 five-minute readings and 168 hourly readings per UPS and a database below 4 MiB for that fixture. Check actual uptime and disk use separately.
- `TestRestoreAcrossInstallations` exports from one installation and restores on another. Check local names, inventory, thresholds, administrator credentials and the reset of automatic switches. Playwright covers UPS matching and the follow-up checklist.
- `TestRenewExpiredCertificate` covers unchanged and changed addresses with the same key. `TestLocalResetInvalidatesBrowserCookies` signs in twice and verifies both sessions expire after a reset.
- `TestUpgradeSelectionAcrossStableTransition` checks selection before and after 1.0, including explicit opt-in. Run `tests/packaging/stable.sh` after committing to check a simulated 1.0.0 build and its signed artifacts.

## Linux installer guests

The **Linux installers** workflow fetches native packages in disposable distribution images. Each distribution gets three minutes for network setup and one retry in a fresh container if setup fails or stalls. The job limit is 11 minutes. Once setup succeeds, a failed installer check fails the job without a retry. It then boots each extracted filesystem under systemd-nspawn on an ephemeral GitHub runner, without an external network or hardware. It checks the actual NUT files, service permissions, signed installation, upgrade, repeat installation and removal. It compares NUT configuration, login and master key files before and after.

Test the stable transition with `go test ./internal/updates ./internal/web ./cmd/poweracorn -run 'Update|Latest|StableOnly|OnePointZero'`. Cover legacy settings, stable-only checks before 1.0, the first stable upgrade, opting back in, and changing the setting during a request. The browser test “daily update badge” exercises the two switches independently and checks the badge and empty result on a phone.

Debian 13 and Ubuntu 24.04 start with the published Build 39 archive. Fedora 43 starts with Build 41. Check the pinned SHA-256 and release signature before installation. These guests use the offline signed update path because the published executable trusts only the release signer. All guests exercise interrupted first setup on copies of their stock NUT files at each write boundary. The live guest files must remain unchanged.

The other five guests build an earlier version from the same checkout with a temporary signer and loopback release URLs. This checks that `poweracorn -up` pauses with no UPS, then starts the read-only simulator and upgrades to the current signed fixture. The piped installer uses that same local release. The disposable signer, server and test certificates never enter published bundles.

These amd64 guests share the runner kernel. Test separately on subscribed RHEL, enforcing SELinux hosts and physical USB devices before claiming hardware support. Check the trusted firewall zone, USB hotplug, an existing NUT installation and cold boot, leaving independent native shutdown enabled. Use the existing Debian QEMU checks for arm64 coverage.

Run `cd ui && npm run test:e2e -- -g "About shows"` after building the demo. Check names, licenses, empty results, versioned links, the driver report and narrow layouts. The installed build API test requires a session. Guest responses omit the driver details. The component test compares the database version with SQLite itself. Run `tests/packaging/bundles.sh` to check signed checksum coverage, reproducibility, version, source, package identifiers and exclusion of the test runner.

## Device recovery and desktop guides

Run `go test -race ./internal/live ./internal/sshcheck ./internal/history ./internal/web`. Cover port backoff, the 45-second transition to Last seen, stalled polling, separate endpoints, restart, return to utility, opt-in alerts and a second outage. Verify a prior test or outage cannot enable port checks on battery before dispatch. Check that an inactive plan causes no probes. Use a recording SSH fixture for Windows privilege output and exact macOS sudo policy queries. No test should execute the power command.

After `make build`, run `cd ui && npm run test:e2e -- --grep 'network replies|guided setup for|remote SMTP'`. Review the signed-in panel at desktop and phone widths, check guest privacy, and verify the alert delay survives editing. Test physical Windows and Mac configurations separately before claiming compatibility.

## Build 44 outage timing

- Run `go test ./internal/monitor ./internal/history ./internal/protection ./internal/live ./internal/web`. Check the two-condition rule, fresh readings before submission, same-poll network priority, restored power during the handoff, one dispatch across restart, retained history gaps and sample periods.
- In the browser suite, exercise command and timing, save and reopen both conditions, and compare CPS, APC, Eaton and missing manufacturer data. Check the timing fields and CSV in History. These tests use fixtures and never connect to the physical UPS or remote devices.
- The rapid-discharge fixture uses synthetic readings around the reported 8- and 7-minute limits. The original exports lack the intervening polls. Keep [physical results](COMPATIBILITY.md#accelerated-discharge) separate from simulated results.

## Build 45 shutdown feedback and recovery

Run `go test ./internal/history ./internal/live ./internal/relay`. Confirm that a restart cancels obsolete outage mail, respects the selected restoration event and queues one gap-aware notice. Verify that repeated successes have distinct IDs and a restart preserves the previous result.

After building the demo, run `cd ui && npm run test:e2e -- --grep 'History separates|per-device shutdown|one device save'`. Verify the network defaults, earlier margins, separate outlet warning, charge suggestion and two consecutive successes. In Outages, check for mixed UPSes, manual tests, missing times and late results. Use the [physical checklist](TESTING-1.0.md) for actual shutdown duration and email delivery.

## Build 46 shutdown wording and timing suggestions

Run `go test ./internal/relay -run TestNotificationEmail`. Check the subject and both message formats for automatic and manual successes. Opening the saved event in History should give the same result as the email.

After building the demo, run `cd ui && npm run test:e2e -- --grep 'per-device shutdown flags|shutdown markers|Release tools and shutdown|bookmarked workspaces|Sharing and access enables|inventory review, security activity'`.

- With an eight-minute trigger, a five-minute UPS limit and a 35% charge warning, look for 15 minutes or 60% on a regular device before expanding the timing help. The saved trigger stays at eight minutes. Check network devices, absent readings and limits too high to suggest a useful change.
- Check the monitor list on a phone with crowded bars. Device limits should read as conditions. Check the CSV header **Send attempt (UTC)** against the attempt and result times.
- Refresh the signed-in browsers, security activity and HTTP monitor separately. Each control should reload its own data and become available again.
