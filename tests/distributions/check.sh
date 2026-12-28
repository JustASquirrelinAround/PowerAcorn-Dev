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
bundle=(previous previous/signatures/public.pem)
"${installer[@]}" --verify-only "${bundle[@]}"
openssl rand -hex 24 | "${installer[@]}" --password-stdin "${bundle[@]}"
if [[ -f previous/version ]]; then
    [[ $(poweracorn version) == *"$(cat previous/version)+"* ]]
fi
sha256sum /etc/poweracorn/localhost.key /etc/poweracorn/password.json /etc/poweracorn-credentials/*-master.key >credentials
layout=$(systemctl show -p Environment --value poweracorn-setup | tr ' ' '\n' | sed -n 's/^POWERACORN_NUT_LAYOUT=//p')
POWERACORN_NUT_LAYOUT=$layout POWERACORN_TEST_GUEST=1 ./probe -test.run '^TestInstalledDistribution' -test.v
# The earlier build should refuse the update until the simulator is online.
openssl req -x509 -newkey rsa:2048 -nodes -subj /CN=localhost -addext subjectAltName=IP:127.0.0.1 \
    -keyout mirror.key -out mirror.crt -days 1 2>/dev/null
export SSL_CERT_FILE=/fixture/mirror.crt CURL_CA_BUNDLE=/fixture/mirror.crt
./mirror "$(cat tag)" &
curl -qfsS --retry 5 --retry-connrefused https://127.0.0.1:8443/install.sh >/dev/null
upgrade() {
    if [[ -f previous/version ]]; then
        # Unmodified releases trust only the official signer. Exercise the
        # signed offline upgrade entry point with the local candidate key.
        POWERACORN_UPDATE=1 bash install-bundle.sh packages packages/signatures/public.pem
    else
        poweracorn -up
    fi
}
if upgrade >paused 2>&1; then exit 1; fi
grep 'update paused' paused || { cat paused; exit 1; }
./mirror nut &
wait_for_power() {
    for i in {1..30}; do
        if poweracorn check-update-power 2>/dev/null; then return 0; fi
        sleep 1
    done
    return 1
}
wait_for_power
upgrade
[[ $(poweracorn version) == *"$(cut -c 2- tag)"* ]]
test -s /var/backups/poweracorn-config.tar
curl -qfsS https://127.0.0.1:8443/install.sh | bash
bundle=(packages packages/signatures/public.pem)
POWERACORN_UPDATE=1 "${installer[@]}" "${bundle[@]}" | grep 'already up to date'
sha256sum -c stock
sha256sum -c credentials
wait_for_power
poweracorn uninstall --confirm
[[ ! -e /usr/bin/poweracorn ]]
sha256sum -c stock
sha256sum -c credentials
touch passed
