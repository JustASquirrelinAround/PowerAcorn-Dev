# Road to 1.0

PowerAcorn is in public beta. The first stable release covers monitoring, native NUT protection for the server, SSH shutdown for other devices and email alerts on a private network. See [known limits](INSTALL.md#known-limits) and the [published release history](https://github.com/JustASquirrelinAround/PowerAcorn/releases) for what ships today.

## Build 46 (in development)

- Show charge margin warnings below 10 percentage points and highlight gaps under five. Keep the existing suggested settings.
- Offer [automatic power recovery](NATIVE-PROTECTION.md#automatic-power-recovery) on eligible single-supply installations. Leave it off by default and record the outcome of the NUT request separately from a physical restart.
- Verify the whole sequence on isolated equipment before claiming hardware support.

## Build 45

- Flag saved plans that may leave too little time. Keep existing thresholds and outlet settings intact.
- Show each automatic shutdown result once and compare dispatch and result times with low battery under **History → Outages**.
- Send the selected utility restoration alert when monitoring resumes after a recorded outage. Explain the gap in readings.
- Record [observed shutdown durations and recovery](TESTING-1.0.md#outage-and-return-to-utility-power) during the next isolated test.

## Build 44

- Suggest shutdown conditions using the UPS’s reported limits. Allow a second condition and give network equipment a later turn when several devices are due together.
- Show read-only outlet delays and driver information. Capture faster readings, shutdown timing and the first observed return after a restart.
- Repeat the [accelerated discharge test](COMPATIBILITY.md#accelerated-discharge) at normal load on isolated equipment before closing the outage gate.

Build 44 passed [Foundation and static security](https://github.com/JustASquirrelinAround/PowerAcorn-Dev/actions/runs/52440486206), [eight Linux installer jobs](https://github.com/JustASquirrelinAround/PowerAcorn-Dev/actions/runs/52440486195) and [three native NUT guest tests](https://github.com/JustASquirrelinAround/PowerAcorn-Dev/actions/runs/52440486203). The [public installer checks](https://github.com/JustASquirrelinAround/PowerAcorn/actions/runs/52443593371) passed on amd64 and arm64. Repeat the automated checks on the stable candidate. Physical Raspberry Pi and outage tests remain open.

## Build 43

- Keep SSH port checks out of the way during an outage. Show when a protected device last replied between checks.
- Put the device guide and SSH login together in a five-step setup. Keep keyboard focus on the destination without outlining the whole dashboard.
- Track [hardware reports](COMPATIBILITY.md) and record [1.0 test results](TESTING-1.0.md) separately from automated checks.

## Build 42

- Make password recovery and interrupted USB setup easier to find. Show which UPS the server uses when viewing a different UPS.
- Preview restored devices, dates and alert filters. Explain what to check after restoring.
- Combine the Linux guides, keep existing commands and distinguish checking login or permissions from testing a shutdown.
- Check upgrades from signed releases, recovery with distribution defaults, independent outages, retention, credentials and the first stable upgrade. See [automated checks](TESTING.md#build-42-reliability-checks).

## Release gates

Use the [1.0 testing checklist](TESTING-1.0.md). Before publishing 1.0.0, record the build, hardware model, firmware or OS, and outcome for each applicable check. A login result, a manual shutdown and an automatic outage are different tests.

- [ ] Run the [Linux installer matrix](TESTING.md#linux-installer-guests), independent NUT guests and rollback checks on the release candidate. Resolve critical safety, security and accessibility failures.
- [ ] Verify installation and restart on a physical ARM64 Raspberry Pi. Check the USB driver after a reboot.
- [ ] Monitor a real installation for a week. Check gaps, disk usage, retention, backup and restore, password recovery, key rotation and renewal after an address change.
- [ ] Verify a full outage and return to utility power on isolated equipment. Include native shutdown without PowerAcorn, device timing, startup after power returns and separate UPS supplies. Record what needed manual intervention.
- [ ] Validate SSH shutdown on the intended UniFi console, Synology NAS and Linux computer. Check Windows privileges and forced app closure and macOS sudo before claiming support. Keep unverified combinations labeled as guides.
- [ ] Follow the [stable packaging checklist](BUILD-BUNDLES.md#stable-release-checklist). Verify both platforms, signatures, SBOM, provenance and the default switch to stable updates. Obtain owner approval before publication. Keep the [PowerAcorn License](../LICENSE).

See [physical hardware results](COMPATIBILITY.md#hardware-reports) for the scope of each report.

## Later

Consider serial and SNMP provisioning, more drivers, remote NUT setup in the browser, more NAS clients and multiple administrator accounts after 1.0. Individual outlet control remains outside the scope of 1.0. Keep native NUT independent and follow the [five safety rules](SECURITY.md#five-rules).
