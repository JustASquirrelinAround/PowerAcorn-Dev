#!/bin/bash
set -euo pipefail
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.."
# shellcheck source=packaging/deploy.sh
source packaging/deploy.sh

scratch=$(mktemp -d)
trap 'rm -rf -- "$scratch"' EXIT
check_setup_journals "$scratch"
mkdir "$scratch/pending-native"
if check_setup_journals "$scratch" 2>/dev/null; then exit 1; fi
rmdir "$scratch/pending-native"
ln -s missing "$scratch/pending-usb-setup.json"
if check_setup_journals "$scratch" 2>/dev/null; then exit 1; fi

if read_initial_password <<<"too short"; then exit 1; fi
if read_initial_password <<<"                 "; then exit 1; fi
if read_initial_password < <(printf '%s' 'missing newline'); then exit 1; fi
if read_initial_password < <(printf '%0257d\n' 0); then exit 1; fi
read_initial_password < <(printf '%0256d\n' 0)
[[ ${#password} == 256 ]]
read_initial_password < <(printf '%0256d\r\n' 0)
[[ ${#password} == 256 ]]
if read_initial_password < <(printf '%0257d\r\n' 0); then exit 1; fi
if read_initial_password < <(printf '%011d\r\n' 0); then exit 1; fi
read_initial_password < <(printf '  fixture password  \r\n')
[[ "$password" == '  fixture password  ' ]]

# No package operations, firewall changes or access to the host's service manager.
# shellcheck disable=SC2329
dpkg-query() {
    if [[ $3 != nut-* ]]; then echo installed; return; fi
    if [[ $installed == missing ]]; then return 1; fi
    if [[ $2 == *Version* ]]; then echo "$installed"; else echo installed; fi
}
# shellcheck disable=SC2329
apt-cache() { printf '  Candidate: %s\n' "$available"; }
# shellcheck disable=SC2329
refresh_index() { refreshed=yes; }
# shellcheck disable=SC2329
systemctl() {
    [[ "$*" == "show --property=LoadState --value nut"* ]] || return 99
    if [[ $4 == "$blocked" ]]; then echo masked; else echo loaded; fi
}

select_distribution debian
blocked=''
installed=2.8.0-7
available=2.8.1-3
refreshed=no
plan_packages
[[ ${#missing[@]} == 0 && $refreshed == no ]]
for blocked in nut.target nut-driver@poweracorn-probe.service nut-server.service nut-monitor.service; do
    if plan_packages 2>/dev/null; then exit 1; fi
done
blocked=''
installed=1:2.7.4-13
if plan_packages 2>/dev/null; then exit 1; fi
[[ $refreshed == no ]]
installed=missing
for available in '2.7.4-14ubuntu2' '(none)' ''; do
    if plan_packages 2>/dev/null; then exit 1; fi
done
available=2.8.0-7+deb12u1
plan_packages
[[ ${missing[*]} == 'nut-server nut-client' && $refreshed == yes ]]

# shellcheck disable=SC2329
ufw() { [[ $1 == status ]] && echo "Status: $firewall"; }
# shellcheck disable=SC2329
firewall-cmd() { [[ $1 == --state && $firewall == active ]]; }
firewall=inactive
[[ -z $(firewall_advice) ]]
firewall=active
advice=$(firewall_advice)
[[ $advice == *'UFW is active'* && $advice == *'Firewalld is active'* ]]
