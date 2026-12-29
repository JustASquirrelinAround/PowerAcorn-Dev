# Security on a private LAN

PowerAcorn runs inside a home or small office. Keep it off the public internet. The person setting it up may never have used a terminal. A setup they cannot finish protects nothing.

## Five rules

1. **Power evidence.** Only fresh NUT readings that say the UPS is on battery and meet at least one selected condition on that same reading can cause an automatic SSH shutdown. Recheck before sending. Application, host and NUT restarts, missing readings and lost connections are never triggers. Resume recorded progress on fresh on-battery evidence. Do not count unobserved time. Pause elapsed battery time through a gap of up to eight seconds from the last good poll. Reset it on a longer gap or observed utility power. A brief restoration during a gap may be invisible. Require two consecutive verified battery polls before proceeding again. Only a fresh utility reading clears a sent request.
2. **Separate host protection.** Native NUT protects this server even when every PowerAcorn service is stopped. The remote device switch never changes NUT or cycles an outlet.
3. **Trust on first use.** On the first SSH connection, show and store the fingerprint. Register the endpoint and pin during the device save without a separate approval step. Later connections must match it before sending a password. Block and explain a changed key. Never replace it silently. A device impersonating the real one at first contact can still be trusted, so set up devices on a known network.
4. **Saved passwords.** Encrypt device passwords and never show them again. Keep them out of logs, backups, previews and command fields.
5. **Administration.** Settings require an administrator login. Ask once for the administrator password when enabling shutdown for a device. Off works immediately. A new setup or import starts off. Reconfirm changes to an active address, account or command so a person using an unattended browser cannot redirect a shutdown. Routine edits keep the switch on. No terminal approval, expiry or further arming steps.

## Monitor visibility

Anyone allowed to view the monitor can see the running version and short source ref, including on the optional HTTP monitor. Architecture, Linux distribution, kernel, component inventory, toolchain and executable checksum remain behind administrator sign-in. Loading the monitor requires no GitHub request. The optional repository link opens in a separate tab with no referrer or access to the dashboard window.

## When a device drops the connection

Retry a failed connection or login at most twice while fresh readings still qualify. Block a changed fingerprint. Record the attempt durably before sending the SSH execution request. If the final power check fails before SSH starts, cancel that reservation and require fresh readings again. Keep the reservation if cancellation cannot be saved. Log “Shutdown sent, couldn't confirm” if a request may have reached the device. A disconnect does not prove shutdown. Remember the attempt for this outage, keep working through other devices and allow the next outage normally. No witness or manual clearance is required.

## One-time shutdown test

An installed administrator can request a real shutdown from **Other devices** while the mapped local UPS has fresh, verified utility power. Check power before SSH login and again immediately before sending. Testing never changes the automatic switch or consumes an outage attempt.

Require the current administrator password on every test. This keeps someone at an unlocked dashboard from turning off the router. The same-origin HTTPS request identifies one saved device and settings revision. Reject changed settings and browser-supplied commands. Use the same SSH pin, encrypted credential and sudo handling as automatic shutdown. Never queue or retry the test. Treat a missing reply as uncertain.

## Checking permissions

For a new or replacement SSH password, compare both entries in the browser. Only one copy goes to the login check. Verify the host key before supplying it. The login check disconnects after authentication. Review may sign in again with the supplied password to check the proposed command. Require the successful login receipt for that exact session, settings revision, endpoint, account, fingerprint and password. Only use read-only queries. Never start the shutdown command in setup. Check an explicit host policy even before saving. The login result cannot authorize shutdown.

Setup review and Test connection use the same read-only queries. For sudo, query policy for the exact proposed or saved executable and arguments. A passwordless listing alone cannot prove passwordless execution. Treat ambiguous results as unconfirmed. When the user selects `sudo -S`, answer one matching sudo prompt on the pinned SSH channel using the supplied or saved login credential. Never place it in command text. Discard remote output after classification.

## Deciding whether to add a control

Which realistic attack on a home LAN does it stop? Is that worth an extra step for the user? If either answer is missing, leave it out. A changed key could send the NAS password to a different computer at the same IP, so blocking it is worthwhile. Asking for a signed terminal grant every time a user turns on shutdown fails this test. Treat conflicting historical audit advice accordingly.

See [installation and storage notes](IMPLEMENTATION-NOTES.md) for existing implementation details.

## Password recovery and restore

**Forgot password?** explains how a Linux administrator can [reset access locally](INSTALL.md#recover-a-forgotten-password). The browser cannot perform a forgotten-password reset. A successful reset signs out all browsers. The saved device passwords, tokens and native NUT settings stay in place.

Review device addresses and thresholds before restoring settings. The server still validates the backup, checks the administrator password and turns automatic SSH shutdown off. Test each connection before switching it back on.

## Maintenance and support

The installed web service checks the fixed GitHub releases endpoint over HTTPS once a day by default. GitHub sees the server's IP address. No installed version, UPS readings, settings or credentials accompany automatic checks. Only administrators can see the results, disable checks or request a manual lookup. Reject redirects and discard one-time manual tokens and private results after the request. Render release notes as plain text.

Only a local administrator can install updates. The root CLI verifies the signed checksum list against the embedded release key before executing the installer. Both the installer and the architecture-specific archive must match. Only HTTPS redirects to GitHub's release asset host are accepted. The installer independently checks the payload signature and build number. Treat the root-only configuration archive as sensitive because it includes master keys.

Keep backup files and shutdown CSVs private. They can reveal network addresses, usernames or command text. Store passwords only through the password field. The diagnostics download includes UPS identifiers and selected readings and strips command text, target names and raw event details. Uninstalling PowerAcorn retains credentials and application state for reinstallation. Protect the server and its data accordingly.

## Device checks

Only administrators can see protected device names and replies. Only an enabled plan supplies a private numeric address and port. Background probes send no credentials or commands and never affect SSH trust, automatic decisions or native NUT. TCP fallback may appear in the remote SSH log as a connection closed before login. To limit log noise and avoid triggering SSH blocking rules, back off TCP attempts to 15 minutes on steady power. On battery, reserve each port for its real shutdown until dispatch. Skip fallback when the UPS power state is unclear. Cancel checks during automatic delivery and pause through connection retries. Deferred checks do not refresh the last reply. Keep the recovery cache private to automation. Recovery email can include device names and requires an explicit event selection.

When removing one device, check the settings revision, stop automatic delivery, save the updated settings and remove only credentials no longer referenced by any mapping. Match the password revision and old key fingerprints. Remote authorized keys remain the owner’s responsibility.

For the Windows preset, permission review uses fixed where.exe and whoami.exe queries with a filter for SeShutdownPrivilege. Recognize both the original immediate shutdown and the new forced app closure command. Discard remote output and report uncertain results as unconfirmed. The Mac guide uses the same pinned SSH session and sudo prompt handling as Linux.

## Optional recovery after utility power returns

A person using an unattended admin session could arrange an unexpected outage for every load on the UPS. Require the administrator password and explicit acknowledgment of the equipment risk to enable recovery or change its timers. An administrator can switch it off immediately before handoff. No browser endpoint can initiate recovery on demand.

Only the automation account can use the private recovery socket. The setup helper checks the Linux peer, request expiry, single managed supply, unchanged configuration, advertised return command and fresh online reading. The helper has CAP_KILL to let the fixed NUT client signal its unprivileged monitor. Web and automation receive no signal capability. There is no generic command field. The helper never changes the native emergency path. See [automatic power recovery](NATIVE-PROTECTION.md#automatic-power-recovery).
