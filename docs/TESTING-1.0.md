# PowerAcorn 1.0 testing checklist

Copy this file for each release candidate. Keep the completed copy private until you’ve removed addresses, usernames, serial numbers and any secrets. Link redacted results from the [roadmap](ROADMAP.md#release-gates). Leave items unchecked until you have evidence. Record failures and rerun affected checks after fixes.

| Test record | Fill in |
| --- | --- |
| PowerAcorn version, build and source ref from Settings → About | |
| Tester, dates and time zone | |
| Server model, CPU, Linux version and NUT version | |
| UPS models, firmware, drivers and which equipment each powers | |
| Previous build, backup location and recovery plan | |
| Results, issue links and retest build | |

## Before you start

- [ ] Back up PowerAcorn settings and NUT separately. Confirm you can recover device logins. Settings exports omit passwords.
- [ ] Use isolated, nonessential equipment for power tests. Save work and arrange local access and a way to restart each device, especially the router. Keep the development host and production network out of the test.
- [ ] Verify current readings and utility power. Check the selected UPS under **Shutdown → This server** against the actual wiring. Record each device’s threshold. Leave the network and PowerAcorn server running long enough to reach every device.
- [ ] Stop if the wiring is unclear, communications fail, the UPS alarms or the remaining runtime is unsafe. Follow the equipment manufacturer’s safe test procedure. Never defeat grounding or deliberately exhaust a battery.

## Installation and restart

- [ ] Link the candidate’s [Foundation checks](TESTING.md#checks-on-github), [Linux installer matrix](TESTING.md#linux-installer-guests) and [independent NUT guests](TESTING.md#native-protection-in-a-disposable-vm). Record any skipped platform. Check rollback on a disposable guest.
- [ ] Test a fresh install, upgrade from the previous signed release and reinstall. Verify settings, credentials, TLS identity, automatic switches and existing NUT files survive a normal update. Verify a modified download is rejected.
- [ ] Install on a physical ARM64 Raspberry Pi. Reboot on utility power. Confirm the USB driver reconnects without a manual permissions fix, readings resume, CPU use settles and no remote shutdown occurs.

## Seven days of normal operation

Record the same disk and history measurements each day. Check **History**, **Troubleshooting** and the service logs for gaps, restarts, missed alerts or unexpected growth. Record planned interruptions separately.

| Day | Date | Gaps or restarts | Disk use and oldest retained readings | Notes |
| --- | --- | --- | --- | --- |
| 1 | | | | |
| 2 | | | | |
| 3 | | | | |
| 4 | | | | |
| 5 | | | | |
| 6 | | | | |
| 7 | | | | |

- [ ] Confirm old samples expire according to the selected retention window. Check the UPS monitor from a phone and a desktop. Verify guests cannot see protected device names or settings.
- [ ] On a test installation, [restore a backup](INSTALL.md#backups-and-integrations). Confirm the preview, UPS matches, removed records and filters. Re-enter omitted credentials. Check restored devices start with automatic shutdown off.
- [ ] Exercise password recovery on the test server. Old sessions must end. Check [key rotation](INSTALL.md#rotate-a-master-key) and verify saved credentials still work using **Test connection** and a test email.
- [ ] Verify certificate renewal after a controlled test address change. Reconnect at the new HTTPS address. Check the certificate covers it, sign-in works and readings continue.

## SSH devices

Start with **Test connection** and **Preview**. **Test shutdown** sends a real command and may disconnect you. Use it only with the owner’s approval on isolated hardware while utility power is stable. Check actual power-off locally. A lost SSH reply alone proves nothing. Bring the equipment back up before testing an outage.

| Device and exact model | OS or firmware | Login and permission | Manual power-off | Automatic power-off and time | Seconds from dispatch to observed power-off | Restart or manual action |
| --- | --- | --- | --- | --- | --- | --- |
| UniFi console | | | | | | |
| Synology NAS | | | | | | |
| Linux computer | | | | | | |
| Windows PC | | | | | | |
| Mac | | | | | | |
| Other | | | | | | |

- [ ] Check Windows shutdown privileges and forced app closure using disposable work only. Check macOS Remote Login and sudo. Leave unverified combinations listed as [guides](COMPATIBILITY.md).
- [ ] Check a ping-capable device and a device that blocks ping. Look for a dated last reply between SSH port checks. Confirm a delayed check never creates a missed-reply alert.

## Outage and return to utility power

The [accelerated test](COMPATIBILITY.md#accelerated-discharge) confirmed native server shutdown and subsequent outlet cutoff. It left remote completion and automatic restart open. Record the exact build and repeat under normal load with earlier triggers, unchanged UPS delays and someone present. Compare the trigger observation, dispatch attempt and command result against low battery, local shutdown, actual device power-off and outlet cutoff. Verify power return and service readiness locally. Leave gaps unmeasured.

Record the time of battery operation, each threshold crossing, each observed power-off, utility restoration and first successful reply. Repeat on a separate UPS to confirm devices on the unaffected supply stay up.

- [ ] On the isolated rig, verify native NUT can protect its server with PowerAcorn stopped. Restore utility and confirm normal monitoring before the next run.
- [ ] With PowerAcorn running, check that a short outage ending before the threshold sends nothing. A reading gap or restart alone must never initiate shutdown.
- [ ] During a qualifying outage, confirm each device receives at most one command and the network stays available long enough. Check that no background SSH port checks precede that device’s dispatch on battery.
- [ ] Confirm power restoration ends the outage, network checks resume and the dashboard reports returning equipment. Verify service readiness separately. Check recovery emails and History. Record anything you had to restart yourself.
- [ ] Measure each device locally from dispatch to actual power-off. Use the same time reference as the server. If either time is missing, leave the duration unknown. A successful SSH reply or a lost ping cannot establish power-off.
- [ ] With **Utility power restored** selected, check for one email after monitoring resumes. Compare its observation time with History. Record SMTP acceptance and inbox receipt separately. Check any selected device recovery notices separately.
- [ ] Export **History → Readings** for each UPS using **24 hours** as soon as possible after the test. Save **Events**, **Shutdowns** and **Outages** too. Export within 24 hours and before further tests. Only the newest 720 extra readings per UPS are kept, so a long outage can replace earlier samples sooner.
- [ ] Verify recovery is off on install and upgrade. Use injected fakes to exercise stable power, interruptions, cancellation, late replies, low battery, missing commands, changed plans, failed handoff, service restart and host reboot. Confirm a canceled notice is removed from the email queue.
- [ ] Only with separate owner approval on isolated, expendable loads, verify the distribution’s final NUT hook, output interruption on restored utility power, server startup and restart of each protected device. Record model, firmware, NUT version, delays, time of handoff and actual results. A successful SSH response or NUT request alone leaves this open.
- [ ] Check a second outage can trigger protection again. Use the simulated fixtures for failed logins, interrupted delivery and clock changes.

## Release decision

- [ ] Record failures, fixes and repeat results. Resolve critical safety, security and accessibility issues. Update [hardware reports](COMPATIBILITY.md#hardware-reports) with evidence.
- [ ] Follow the [stable release checklist](BUILD-BUNDLES.md#stable-release-checklist). Verify both Linux architectures, the signing key, checksums, SBOM, provenance and beta-to-stable update behavior. Check beta updates turn off at 1.0 and can be enabled again.
- [ ] Record owner approval and candidate ref before publication. After publication, verify the public installer and upgrade without a GitHub token.
