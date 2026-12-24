#!/bin/bash
set -euo pipefail
[[ -f /.dockerenv && ! -d /run/systemd/system ]]
# shellcheck source=/dev/null
source /etc/os-release
# shellcheck source=packaging/deploy.sh
source /fixture/deploy.sh
select_distribution "$ID"
case "$manager" in
    apt)
        export DEBIAN_FRONTEND=noninteractive
        install_packages systemd systemd-sysv dbus openssl curl ca-certificates ;;
    dnf)
        if [[ $ID != fedora ]]; then dnf -qy install epel-release; fi
        dnf -qy install systemd dbus-daemon openssl util-linux ;;
    pacman) pacman -Syu --needed --noconfirm systemd dbus >/dev/null ;;
    zypper) zypper --non-interactive install --no-recommends systemd dbus-1 gawk util-linux >/dev/null ;;
    *) exit 1 ;;
esac
[[ ! -e $nut_dir ]]
plan_packages
install_packages "${missing[@]}" "$ip_package"
if [[ $nut_dir == /etc/ups ]]; then prepare_stock_nut; fi
