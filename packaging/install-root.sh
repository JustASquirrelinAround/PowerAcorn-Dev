#!/bin/bash
set -euo pipefail
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
umask 077
cd -- "$(dirname -- "${BASH_SOURCE[0]}")"

fail() { printf '%s\n' "$*" >&2; exit 1; }
# shellcheck source=packaging/deploy.sh
source ./deploy.sh
for pending in /etc/poweracorn-credentials/{smtp,ssh}-master.key.next; do
    [[ ! -e "$pending" && ! -L "$pending" ]] || fail 'Complete the pending PowerAcorn master key rotation before upgrading.'
done
unset stage password confirmation
if [[ $# == 2 && $2 == --password-stdin && $EUID == 0 && ! -t 0 ]]; then
    set +x
    # Read just one bounded line before invoking package tools. Never export it.
    read_initial_password || fail 'Supply a password of 12 to 256 bytes followed by a newline.'
    exec </dev/null
    export DEBIAN_FRONTEND=noninteractive
elif [[ $# != 1 ]]; then
    fail 'Run the installer using ./install.sh or ./install-bundle.sh.'
fi
[[ $EUID == 0 && -f "$1" ]] || fail 'Run the installer using ./install.sh or ./install-bundle.sh.'
[[ -d /run/systemd/system ]] || fail 'PowerAcorn requires a running systemd host.'
# os-release is administered by the operating system.
# shellcheck source=/dev/null
. /etc/os-release
select_distribution "${ID:-}"
[[ $(getconf LONG_BIT) == 64 ]] || fail 'PowerAcorn needs a 64-bit Linux installation.'
case "$(uname -m)" in
    x86_64|amd64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) fail 'PowerAcorn requires 64-bit x86 or ARM Linux.' ;;
esac
[[ ! -e architecture || $(cat architecture) == "$arch" ]] || fail 'Bundle architecture does not match this host.'

exec 9>/run/poweracorn-install.lock
flock -n 9 || fail 'Another PowerAcorn install is running.'
floor=/etc/poweracorn-generation
if [[ -e release ]]; then
    check_generation release "$floor" || fail 'Older or conflicting signed build. Check the installed PowerAcorn generation.'
fi
if [[ ${POWERACORN_UPDATE:-} == 1 ]]; then
    [[ -f "$floor" && -f release && -d /etc/poweracorn ]] || fail 'This update requires an existing signed installation.'
    if cmp -s release "$floor"; then
        printf 'PowerAcorn is already up to date.\n'
        exit 0
    fi
    /usr/bin/poweracorn check-update-power
fi
if [[ -d /var/lib/poweracorn-setup ]]; then
    exec 8</var/lib/poweracorn-setup
    flock -n -x 8 || fail 'UPS setup is busy. Finish setup before upgrading.'
    check_setup_journals /var/lib/poweracorn-setup
fi

missing=()
plan_packages
if [[ ${POWERACORN_UPDATE:-} == 1 ]]; then
    if (( ${#missing[@]} )) || ! command -v ss >/dev/null; then
        fail 'Required system packages are missing. Use the public installer to repair this installation.'
    fi
    backup_configuration
fi

if ! command -v ss >/dev/null; then
    printf '\nInstalling network tools to check the HTTPS port…\n'
    install_packages "$ip_package"
fi
listeners=$(ss -H -ltnp 'sport = :443') || fail 'Could not check whether TCP port 443 is free.'
if [[ -n "$listeners" ]]; then
    web_pid=$(systemctl show --property=MainPID --value poweracorn-web.service 2>/dev/null || :)
    while IFS= read -r listener; do
        # Allow an upgrade when the installed PowerAcorn web service owns the port.
        if [[ ! "$web_pid" =~ ^[1-9][0-9]*$ || "$listener" != *",pid=$web_pid,fd="* ]]; then
            fail 'TCP port 443 is already in use. Free the port before installing PowerAcorn, then run the installer again.'
        fi
    done <<< "$listeners"
fi

if [[ -e /etc/poweracorn || -L /etc/poweracorn ]]; then
    unset password
    [[ -d /etc/poweracorn && ! -L /etc/poweracorn ]] || fail 'Invalid /etc/poweracorn directory.'
    for name in password.json localhost.key localhost.crt; do
        [[ -f "/etc/poweracorn/$name" && ! -L "/etc/poweracorn/$name" ]] || fail "Missing or invalid /etc/poweracorn/$name."
    done
else
    if [[ ! -v password ]]; then
        printf 'Choose the password you will use to sign in to the PowerAcorn web dashboard. Choose at least 12 characters. The limit is 256 bytes, and some characters use several bytes.\n'
        IFS= read -r -s -p 'Password: ' password </dev/tty
        printf '\n'
        IFS= read -r -s -p 'Confirm password: ' confirmation </dev/tty
        printf '\n'
        [[ "$password" == "$confirmation" ]] || fail 'The passwords did not match. Run the installer again and enter the same password twice.'
    fi
    stage=$(mktemp -d /etc/.poweracorn-install.XXXXXXXX)
    trap 'rm -rf -- "$stage"' EXIT
    printf '%s\n' "$password" | "$1" provision "$stage"
    unset password confirmation
fi

if (( ${#missing[@]} )); then
    printf '\nInstalling required packages from your Linux distribution…\n'
    new_rpm=false
    if [[ $nut_dir == /etc/ups && ! -e /etc/ups && ! -L /etc/ups && ! -e /etc/nut && ! -L /etc/nut ]] &&
        ! rpm -q nut >/dev/null 2>&1 && ! rpm -q nut-client >/dev/null 2>&1; then
        new_rpm=true
    fi
    install_packages "${missing[@]}"
    for package in "${nut_packages[@]}"; do
        version=$(installed_version "$package") || fail "$repo_help"
        check_nut_version "$package" "$version"
    done
    check_nut_units
    if $new_rpm; then prepare_stock_nut; fi
fi
[[ -d $nut_dir && ! -L $nut_dir ]] || fail "Check the packaged NUT configuration directory $nut_dir."
if [[ -e /sys/fs/selinux/enforce ]]; then
    printf 'SELinux is active. If access is denied, check the audit log with sudo ausearch -m AVC -ts recent.\n'
fi

printf '\nSetting up PowerAcorn services…\n'
# Read the staged file directly instead of asking systemd to resolve a config path.
systemd-sysusers - < sysusers.d/poweracorn.conf
if ! getent passwd poweracorn-web >/dev/null ||
    ! getent passwd poweracorn-automation >/dev/null ||
    ! getent passwd poweracorn-mail >/dev/null ||
    ! getent group poweracorn-outbound >/dev/null ||
    ! getent group poweracorn-ipc >/dev/null ||
    ! getent group poweracorn-secrets >/dev/null; then
    fail 'PowerAcorn service accounts could not be created.'
fi
if [[ -n "${stage:-}" ]]; then
    chgrp poweracorn-web "$stage" "$stage"/{password.json,localhost.key,localhost.crt}
    chmod 0750 "$stage"
    chmod 0640 "$stage"/{password.json,localhost.key,localhost.crt}
    mv -T -- "$stage" /etc/poweracorn
fi
provision_master() (
    local purpose=$1
    local directory=/etc/poweracorn-credentials
    local key="$directory/$purpose-master.key"
    local gid temporary_key
    gid=$(getent group poweracorn-secrets | cut -d: -f3)
    if [[ ! -e "$directory" && ! -L "$directory" ]]; then
        install -d -o root -g poweracorn-secrets -m 0750 "$directory"
    fi
    [[ -d "$directory" && ! -L "$directory" && $(stat -c '%u:%g:%a' -- "$directory") == "0:$gid:750" ]] ||
        fail 'Invalid PowerAcorn credential directory.'
    if [[ ! -e "$key" && ! -L "$key" ]]; then
        if [[ "$purpose" == ssh ]]; then
            [[ ! -e /var/lib/poweracorn-automation/ssh-keys.json && ! -L /var/lib/poweracorn-automation/ssh-keys.json ]] ||
                fail 'The SSH master key is missing. Restore the original key before reinstalling.'
        elif [[ -e "$directory/.smtp-provisioned" ]]; then
            fail 'The SMTP master key is missing. Restore the original key before reinstalling.'
        fi
        temporary_key=$(mktemp "$directory/.$purpose-master.XXXXXXXX")
        trap 'rm -f -- "$temporary_key"' EXIT
        openssl rand -out "$temporary_key" 32
        chown root:poweracorn-secrets "$temporary_key"
        chmod 0640 "$temporary_key"
        mv -nT -- "$temporary_key" "$key"
    fi
    [[ -f "$key" && ! -L "$key" && $(stat -c '%u:%g:%a:%s' -- "$key") == "0:$gid:640:32" ]] ||
        fail "Invalid PowerAcorn $purpose master key. Preserve the original key."
)
provision_master ssh
approval_dir=/var/lib/poweracorn-ssh-approvals
[[ ! -L "$approval_dir" ]] || fail 'Invalid SSH approval directory.'
install -d -o root -g poweracorn-secrets -m 0750 "$approval_dir"
provision_master smtp
touch /etc/poweracorn-credentials/.smtp-provisioned
network_addresses=$("$1" configure-web-certificate)
readarray -t dashboard_addresses <<< "$network_addresses"
if [[ ${POWERACORN_UPDATE:-} == 1 ]]; then
    /usr/bin/poweracorn check-update-power
fi
deploy_poweracorn "" "$1" "${dashboard_addresses[0]}"
if [[ -e release ]]; then
    next_generation=$(mktemp /etc/.poweracorn-generation.XXXXXXXX)
    install -m 0600 release "$next_generation"
    mv -T "$next_generation" "$floor"
fi

printf '\nPowerAcorn is ready.\n'
printf 'From a phone or computer on the same network, open one of these HTTPS addresses:\n'
printf '  https://%s/\n' "${dashboard_addresses[@]}"
firewall_advice
printf 'Your browser may warn you because this server signs its own certificate.\n'
printf 'Before signing in, compare every pair of digits in the SHA-256 fingerprint with the certificate details in your browser.\n'
fingerprint=$(openssl x509 -in /etc/poweracorn/localhost.crt -noout -sha256 -fingerprint)
printf '  %s\n' "${fingerprint#*=}" | sed -E 's/(([0-9A-Fa-f]{2}:){3}[0-9A-Fa-f]{2}):/\1  /g'
printf 'If your phone hides certificate details, use a desktop browser first. Stop if the fingerprints differ.\n'
printf 'Guest readings are enabled by default on new installations. Sign in to manage this server.\n'
printf '1. Connect the UPS data cable and open UPS devices > Add a UPS.\n'
printf '2. Open Shutdown > This server to review automatic shutdown for this server.\n'
printf '3. To receive email alerts, open Alerts > Set up email alerts.\n'
