# PowerAcorn-Dev

[![License: PowerAcorn](https://img.shields.io/badge/license-PowerAcorn-8CEDC8?labelColor=30685D)](LICENSE) [![Free to use: yes](https://img.shields.io/badge/free_to_use-yes-8CEDC8?labelColor=30685D)](LICENSE)

PowerAcorn is a self-hosted UPS monitor for homes and small offices. It uses [Network UPS Tools (NUT)](https://networkupstools.org/) to collect readings and shows them in a browser. During an outage, PowerAcorn can shut down a NAS, router or computer over SSH. Choose one or two [shutdown conditions](docs/INSTALL.md#remote-device-shutdown) for each device. The first one reached while on battery starts its shutdown. NUT handles shutdown of the Linux server independently.

This repository holds the source code, tests and packaging tools. Development happens on [`work`](https://github.com/JustASquirrelinAround/PowerAcorn-Dev/tree/work). For a ready-to-install build, see [PowerAcorn releases](https://github.com/JustASquirrelinAround/PowerAcorn/releases) and the [installation guide](https://github.com/JustASquirrelinAround/PowerAcorn/blob/main/INSTALL.md).

PowerAcorn uses the same signed Linux downloads on x86-64 and ARM64 across Debian and Ubuntu, Fedora and Enterprise Linux, Arch Linux, and openSUSE. See [host requirements and test coverage](docs/INSTALL.md#host-requirements) for package names and repository requirements.

## Run the demo

On Linux, install Git, Make and Go 1.27.5 or later. Run these commands as a regular user.

```sh
git clone --branch work https://github.com/JustASquirrelinAround/PowerAcorn-Dev.git
cd PowerAcorn-Dev
make build
./bin/poweracorn demo -scenario cycle
```

Open [https://localhost:8443](https://localhost:8443/) on the same computer. Your browser may show a warning because the demo creates its own certificate. The terminal prints the path to a file with a one-time access code. Sign in with that code within ten minutes.

The demo repeats a cycle of normal power, battery discharge, low battery, lost communication and recovery. It uses two simulated UPS units. It doesn't need root or NUT, and it never sends a shutdown command. Omit `-scenario cycle` for steady utility power. Press Ctrl+C to stop it.

## How it works

The Go executable embeds the React and TypeScript dashboard. On an installed server, systemd runs the same executable in several roles. The services communicate over local Unix sockets.

| Service | What it does |
| --- | --- |
| `poweracorn-web` | Serves the dashboard over HTTPS, manages sign-ins and streams readings to the browser. |
| `poweracorn-automation` | Polls NUT, records history in SQLite, evaluates shutdown rules and sends SSH requests. |
| `poweracorn-mail` | Delivers email through the configured SMTP server. |
| `poweracorn-setup` | Applies supported NUT configuration changes, verifies readings and handles recovery. |
| `poweracorn-certificate` | Checks the local HTTPS certificate on a systemd timer and renews it when needed. |

Automatic remote shutdown requires fresh on-battery readings that meet the device’s threshold. A restart or lost connection can’t trigger it. Once a command may have reached the device, PowerAcorn won’t send it again during that outage. See [how the outage logic works](docs/ARCHITECTURE.md#outage-state-machine) and the [safety rules](docs/SECURITY.md).

If utility power returns after SSH shutdown, some devices stay off because their outlets never lost power. [Automatic power recovery](docs/NATIVE-PROTECTION.md#automatic-power-recovery) can ask NUT to shut down the server and restart the UPS output on compatible installations. It starts off. Confirm the hardware behavior before using it.

Choose a threshold that gives each device time to shut down before NUT stops this server. PowerAcorn never sends an SSH shutdown in response to NUT’s forced shutdown flag (FSD). Allow extra time for a router or switch that other devices depend on.

**Shutdown → Other devices → Test shutdown** lets an administrator send the saved SSH command once while the UPS is on utility power. This can turn the device off immediately. Use **Test connection** for a read-only check. See [testing a device](docs/INSTALL.md#test-a-real-shutdown).

The signed-in monitor shows when [protected devices respond again](docs/INSTALL.md#check-devices-after-an-outage). The [Windows and macOS guides](docs/INSTALL.md#protect-a-windows-pc-or-mac) cover SSH setup and read-only permission checks.

New Windows setups force apps to close so a prompt about unsaved work can’t hold up shutdown. Unsaved work can be lost. Existing commands stay as saved.

### Hardware checks

Check the [hardware reports and device guides](docs/COMPATIBILITY.md) for results by model. Use the [1.0 testing checklist](docs/TESTING-1.0.md) to record candidate results, including a full outage and recovery. See [known limits](docs/INSTALL.md#known-limits) and the [release gates](docs/ROADMAP.md#release-gates).

## Where to start in the code

| If you’re working on… | Start here |
| --- | --- |
| Startup and service roles | [cmd/poweracorn](cmd/poweracorn) and [packaging/systemd](packaging/systemd) |
| NUT readings and the simulator | [internal/monitor](internal/monitor) |
| Device rules and SSH delivery | [internal/protection](internal/protection), [internal/live](internal/live) and [internal/sshcheck](internal/sshcheck) |
| History and email | [internal/history](internal/history) and [internal/relay](internal/relay) |
| USB setup and recovery | [internal/setup](internal/setup) |
| HTTP handlers and service communication | [internal/web](internal/web) and [internal/ipc](internal/ipc) |
| Dashboard and browser tests | [ui/src](ui/src) and [ui/tests](ui/tests) |

## Updates

Installed builds check GitHub daily. Administrators can change daily checks and **Include beta versions** independently in **Settings → About**. Beta installations before 1.0 include betas by default. Upgrading to 1.0.0 switches to stable releases until you opt back in. The web service only reports available versions. On signed installations from Build 28 onward, use `sudo poweracorn -up` on the server. The CLI and dashboard share version selection in [internal/updates](internal/updates). See [updates and recovery](docs/INSTALL.md#updates-and-removal).

## Change the dashboard

The repository includes the compiled dashboard. You can build the Go executable without Node.js. To edit the UI or run browser tests, install Node.js 24 and npm. The UI uses Radix for controls, Sonner for notifications and Vite for the build.

After editing `ui/src`, rebuild the UI and the executable from the repository root.

```sh
make ui
make build
```

Restart the demo to see your changes. Commit the rebuilt files in `internal/web/dist` together with the source changes.

## Run the tests

- `make test` runs the Go tests.
- `make check` checks service isolation, runs the tests and race detector, runs Go vet and checks formatting. The race detector needs a C compiler.
- `make verify-ui` rebuilds the dashboard and compares it with the checked-in files.
- `make cross` builds Linux executables for amd64 and arm64 in `bin/`.

For browser tests, stop the demo so Playwright can use port 8443. After `make ui`, run the following from the repository root.

```sh
(cd ui && npx playwright install chromium)
make browser
```

Don't run real shutdown commands or UPS hardware changes on a development machine. Use the simulator or a virtual machine. The [testing guide](docs/TESTING.md) explains both.

## Further reading

- [Architecture](docs/ARCHITECTURE.md), [design decisions](docs/DECISIONS.md) and [interface guidelines](docs/DESIGN.md)
- [Requirements](docs/REQUIREMENTS.md), [roadmap](docs/ROADMAP.md) and [dashboard screenshots](docs/screenshots/current/README.md)
- [First UPS setup](docs/QUICKSTART.md), [installation details](docs/INSTALL.md) and [native server protection](docs/NATIVE-PROTECTION.md)
- [Building signed releases](docs/BUILD-BUNDLES.md) and [reporting a security issue](SECURITY.md)

## Licensing

PowerAcorn is free to install and use, including for commercial purposes. You can inspect the source code and build PowerAcorn for yourself or your organization.

JustASquirrelinAround owns PowerAcorn. You need prior written permission to redistribute original or modified copies, even for free. You can always share a link to the [official downloads](https://github.com/JustASquirrelinAround/PowerAcorn/releases). See the [PowerAcorn License](LICENSE) for details.

See the [third-party notices](THIRD-PARTY-NOTICES.txt) for the versions and license texts of the Go, SQLite and dashboard components.

The installer gets NUT from the operating system. NUT retains its own license. The development tools in [`.agents/skills`](.agents/skills) carry their own notices and stay out of the Linux builds.

## Dependencies and releases

[Dependabot](.github/dependabot.yml) checks Go modules, npm packages and GitHub Actions weekly. It groups routine minor and patch updates by ecosystem. Major upgrades come separately, except for Vite and its React plugin, which often need to change together. Review each pull request before merging. For a dashboard update, run `make ui` on the proposed changes, review the generated assets and inventory, and include them in the change. Check the [third-party notices](THIRD-PARTY-NOTICES.txt) whenever a dependency changes.

[Release builds](docs/BUILD-BUNDLES.md#build-32-and-later) include a signed CycloneDX software bill of materials. GitHub records build provenance against the Dev source tag. See [verification instructions](https://github.com/JustASquirrelinAround/PowerAcorn/blob/main/INSTALL.md#verify-build-provenance).
