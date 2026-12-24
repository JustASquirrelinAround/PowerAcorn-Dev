#!/bin/bash
set -euo pipefail
[[ $(systemd-detect-virt --container) == systemd-nspawn && -d /fixture ]]
exec > /fixture/results 2>&1
trap 'journalctl -b --no-pager -n 45' ERR
cd /fixture
# shellcheck source=/dev/null
source /etc/os-release
# shellcheck source=packaging/deploy.sh
source ./deploy.sh
select_distribution "$ID"
ip link add lan type dummy
ip address add 192.168.179.4/24 dev lan
ip link set lan up
sha256sum "$nut_dir"/{nut.conf,ups.conf,upsd.conf,upsd.users,upsmon.conf} >stock
installer=(bash install-bundle.sh)
bundle=(packages packages/signatures/public.pem)
"${installer[@]}" --verify-only "${bundle[@]}"
openssl rand -hex 24 | "${installer[@]}" --password-stdin "${bundle[@]}"
sha256sum /etc/poweracorn/password.json /etc/poweracorn-credentials/*-master.key >credentials
layout=$(systemctl show -p Environment --value poweracorn-setup | tr ' ' '\n' | sed -n 's/^POWERACORN_NUT_LAYOUT=//p')
POWERACORN_NUT_LAYOUT=$layout POWERACORN_TEST_GUEST=1 ./probe -test.run '^TestInstalledDistribution$' -test.v
"${installer[@]}" "${bundle[@]}"
POWERACORN_UPDATE=1 "${installer[@]}" "${bundle[@]}" | grep 'already up to date'
sha256sum -c stock
sha256sum -c credentials
if poweracorn check-update-power; then exit 1; fi
poweracorn uninstall --confirm
[[ ! -e /usr/bin/poweracorn ]]
sha256sum -c stock
sha256sum -c credentials
touch passed
