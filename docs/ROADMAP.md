# Road to 1.0

PowerAcorn is in public beta. The first stable release covers monitoring, native NUT protection for the server, SSH shutdown for other devices and email alerts on a private network. See [known limits](INSTALL.md#known-limits) and the [published release history](https://github.com/JustASquirrelinAround/PowerAcorn/releases) for what ships today.

## Build 42

- Make password recovery and interrupted USB setup easier to find. Show which UPS the server uses when viewing a different UPS.
- Preview restored devices, dates and alert filters. Explain what to check after restoring.
- Combine the Linux guides, keep existing commands and distinguish checking login or permissions from testing a shutdown.
- Check upgrades from signed releases, recovery with distribution defaults, independent outages, retention, credentials and the first stable upgrade. See [automated checks](TESTING.md#build-42-reliability-checks).

## Release gates

Before publishing 1.0.0, record the build, hardware model, firmware or OS, and outcome for each applicable check. A login result, a manual shutdown and an automatic outage are different tests.

- [ ] Run the [Linux installer matrix](TESTING.md#linux-installer-guests), independent NUT guests and rollback checks on the release candidate. Resolve critical safety, security and accessibility failures.
- [ ] Verify installation and restart on a physical ARM64 Raspberry Pi. Check the USB driver after a reboot.
- [ ] Monitor a real installation for a week. Check gaps, disk usage, retention, backup and restore, password recovery, key rotation and renewal after an address change.
- [ ] Verify a full outage and return to utility power on isolated equipment. Include native shutdown without PowerAcorn, device timing, startup after power returns and separate UPS supplies. Record what needed manual intervention.
- [ ] Validate SSH shutdown on the intended UniFi console, Synology NAS and Linux computer. Check Windows privileges and forced app closure and macOS sudo before claiming support. Keep unverified combinations labeled as guides.
- [ ] Follow the [stable packaging checklist](BUILD-BUNDLES.md#stable-release-checklist). Verify both platforms, signatures, SBOM, provenance and the default switch to stable updates. Obtain owner approval before publication. Keep the [PowerAcorn License](../LICENSE).

The maintainer confirmed a manual SSH shutdown on a UniFi NAS and a successful login on a Dream Machine SE running UniFi OS 6.0.19. Neither result completes the outage test.

## Later

Consider serial and SNMP provisioning, more drivers, remote NUT setup in the browser, more NAS clients and multiple administrator accounts after 1.0. PowerAcorn does not manage UPS outlets. Keep native NUT independent and follow the [five safety rules](SECURITY.md#five-rules).
