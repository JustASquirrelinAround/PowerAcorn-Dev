# Report a security issue

If you find a vulnerability in PowerAcorn, please use **Security → Report a vulnerability** on GitHub when available. You can also contact the maintainer through an existing private channel. If neither option is available, open an issue asking how to reach the maintainer privately. Leave the vulnerability details out of the issue.

Include the affected commit or installed version, the impact and the steps needed to reproduce the problem in the simulator or an isolated test environment. For installed builds, look under **Settings → About** for the version and source ref.

Keep real equipment running. Use simulated UPS readings and test credentials. Remove passwords, tokens, keys, addresses and identifying details from any examples or screenshots. Backups and shutdown logs can include account names and command text.

For information about password storage, SSH connections, shutdown behavior, release verification and what PowerAcorn sends over the network, see the [PowerAcorn security policy](https://github.com/JustASquirrelinAround/PowerAcorn/blob/main/SECURITY.md).

The [security rules on the development branch](https://github.com/JustASquirrelinAround/PowerAcorn-Dev/blob/work/docs/SECURITY.md) are the technical requirements for how PowerAcorn handles shutdowns, credentials and access to the dashboard.
