#!/bin/bash
# Read one line into a shell variable. Match the provisioning limit in bytes.
read_initial_password() {
    local LC_ALL=C
    IFS= read -r -n 258 password || return 1
    password=${password%$'\r'}
    [[ ${#password} -ge 12 && ${#password} -le 256 && "$password" == *[![:space:]]* ]]
}

# Called under the same directory lock as the setup helper.
check_setup_journals() {
    local directory=$1 journal
    for journal in pending-usb-setup.json pending-native; do
        if [[ -e "$directory/$journal" || -L "$directory/$journal" ]]; then
            echo 'Finish or recover interrupted UPS setup under UPS devices > Add a UPS before upgrading.' >&2
            return 1
        fi
    done
}
# Distribution choices are fixed here, including the only two NUT directories
# the setup service may use. Never guess from ID_LIKE or installed commands.
# shellcheck disable=SC2034 # ip_package is consumed by install-root.sh.
select_distribution() {
    nut_dir=/etc/nut
    nut_group=nut
    ip_package=iproute2
    nut_packages=(nut-server nut-client)
    repo_help='Check your distribution repositories for NUT 2.8 or newer.'
    case "$1" in
        debian|ubuntu|raspbian|dietpi) manager=apt ;;
        fedora|rhel|rocky|almalinux)
            manager=dnf
            nut_dir=/etc/ups
            nut_packages=(nut nut-client)
            ip_package=iproute
            if [[ $1 != fedora ]]; then
                repo_help='Check that EPEL and its dependencies (CRB or CodeReady Builder) are enabled for your Linux version, then retry.'
            fi ;;
        arch|archarm)
            manager=pacman
            nut_packages=(nut)
            repo_help='Check your Arch repositories and complete a full system update before retrying.' ;;
        opensuse|opensuse-leap|opensuse-tumbleweed)
            manager=zypper
            nut_dir=/etc/ups
            nut_group=upsd
            nut_packages=(nut) ;;
        *) echo 'Use Debian, Ubuntu, Raspberry Pi OS, DietPi, Fedora, RHEL, Rocky Linux, AlmaLinux, Arch Linux or openSUSE Leap or Tumbleweed.' >&2; return 1 ;;
    esac
}

apt_options=(-o Acquire::AllowInsecureRepositories=false -o Acquire::AllowDowngradeToInsecureRepositories=false -o APT::Get::AllowUnauthenticated=false)
apt_index_updated=false
refresh_index() {
    if [[ "$apt_index_updated" == false ]]; then
        apt-get "${apt_options[@]}" update || return 1
        apt_index_updated=true
    fi
}

install_packages() {
    [[ ${POWERACORN_UPDATE:-} != 1 ]] || return 1
    case "$manager" in
        apt) refresh_index && apt-get "${apt_options[@]}" install -y --no-remove --no-install-recommends "$@" ;;
        dnf) dnf -y install "$@" ;;
        pacman) pacman -S --needed --noconfirm "$@" ;;
        zypper) zypper --non-interactive install --no-recommends "$@" ;;
    esac || { echo "$repo_help" >&2; return 1; }
}

installed_version() {
    case "$manager" in
        apt)
            [[ $(dpkg-query -W -f='${db:Status-Status}' "$1") == installed ]] || return 1
            dpkg-query -W -f='${Version}' "$1" ;;
        dnf|zypper) rpm -q --qf '%{VERSION}\n' "$1" ;;
        pacman) pacman -Q "$1" | awk '{print $2}' ;;
    esac
}

check_nut_version() {
    local version=${2#*:}
    if [[ "$manager" == apt ]]; then
        if [[ -n $version && $version != '(none)' ]] && dpkg --compare-versions "$version" ge 2.8.0; then return 0; fi
    elif [[ "$version" =~ ^([0-9]+)\.([0-9]+)\.[0-9]+([.-]|$) ]] &&
        (( BASH_REMATCH[1] > 2 || (BASH_REMATCH[1] == 2 && BASH_REMATCH[2] >= 8) )); then
        return 0
    fi
    printf 'PowerAcorn needs NUT 2.8.0 or newer. Found %s %s. %s\n' "$1" "${2:-unavailable}" "$repo_help" >&2
    return 1
}

# The updater checks installed packages only. It cannot refresh repositories,
# enable external sources or upgrade the host's independent NUT installation.
plan_packages() {
    local package version
    missing=()
    for package in "${nut_packages[@]}"; do
        if version=$(installed_version "$package" 2>/dev/null); then
            check_nut_version "$package" "$version" || return 1
            continue
        fi
        if [[ ${POWERACORN_UPDATE:-} == 1 ]]; then
            missing+=("$package")
            continue
        fi
        case "$manager" in
            apt)
                refresh_index || return 1
                version=$(LC_ALL=C apt-cache policy "$package" | awk '$1 == "Candidate:" {print $2}') || return 1
                check_nut_version "$package" "$version" || return 1
                missing+=("$package") ;;
            pacman)
                version=$(LC_ALL=C pacman -Si "$package" | awk '$1 == "Version" {print $3}') || { echo "$repo_help" >&2; return 1; }
                check_nut_version "$package" "$version" || return 1
                missing+=("$package") ;;
            dnf|zypper) missing+=("$package >= 2.8.0") ;;
        esac
    done
    if (( ${#missing[@]} == 0 )); then check_nut_units || return 1; fi
    command -v curl >/dev/null || missing+=(curl)
    command -v openssl >/dev/null || missing+=(openssl)
    command -v cmp >/dev/null || missing+=(diffutils)
}

# Only for a newly installed RPM on a host with no previous NUT directory.
# Never translate imported configs, or a file that differs from the package.
prepare_stock_nut() (
    set -euo pipefail
    local root=${1:-} dir="$nut_dir" file stage backup digest hasher
    local files=(ups.conf nut.conf upsd.conf upsd.users upsmon.conf)
    local -a verified=()
    dir="$root$dir"
    [[ -d $dir && ! -L $dir ]] || exit 1
    if [[ $manager == dnf && $(stat -c %G "$dir/upsd.users") == nut ]]; then exit 0; fi
    if [[ $manager == zypper ]] && ! grep -Fxq '[myups]' "$dir/ups.conf"; then exit 0; fi
    for file in "${files[@]}"; do
        [[ -f "$dir/$file" && ! -L "$dir/$file" ]] || exit 1
        digest=$(rpm -q --dump nut | awk -v f="$nut_dir/$file" '$1 == f {print $4}')
        if [[ -z $digest && $manager == dnf ]]; then
            digest=$(rpm -q --dump nut-client | awk -v f="$nut_dir/$file" '$1 == f {print $4}')
        fi
        hasher=sha256sum
        if [[ $digest =~ ^[0-9a-f]{128}$ ]]; then hasher=sha512sum; fi
        verified+=("$(sha256sum "$dir/$file")")
        if [[ -z $digest || $digest != "$("$hasher" "$dir/$file" | cut -d' ' -f1)" ]]; then
            echo 'NUT files differ from the package. Leaving the current settings in place.' >&2
            exit 0
        fi
    done
    grep -Fxq MODE=none "$dir/nut.conf" || exit 0
    if systemctl is-active --quiet nut-server.service nut-monitor.service nut.target; then exit 0; fi
    if [[ $manager == zypper ]]; then
        grep -Eq '^[[:space:]]*driver = undefined$' "$dir/ups.conf" || exit 0
        grep -Fxq 'MONITOR myups@localhost 1 upsmaster @UPSD_INITIAL_MASTER_PASSWORD@ master' "$dir/upsmon.conf" || exit 0
    fi
    backup=$(mktemp -d "$root/etc/.poweracorn-nut-original.XXXXXXXX")
    stage="$backup/staged"
    cp -a -- "$dir" "$stage"
    if [[ $manager == zypper ]]; then
        # openSUSE ships an undefined driver and placeholder login. Disable
        # only the reviewed examples, retaining comments and monitor policy.
        sed -i -E '/^(\[myups\]|[[:space:]]+(driver = undefined|port = \/dev\/undefined|desc = "Local UPS"))$/s/^/# /' "$stage/ups.conf"
        sed -i -E '/^(\[ups(master|slave)\]|[[:space:]]+(password = @UPSD_INITIAL_(MASTER|SLAVE)_PASSWORD@|upsmon (master|slave)))$/s/^/# /' "$stage/upsd.conf"
        sed -i '/^MONITOR myups@localhost /s/^/# /' "$stage/upsmon.conf"
        if grep -Eq '^[[:space:]]*[^#[:space:]]' "$stage"/upsd.{conf,users}; then
            echo 'Unrecognized NUT package settings. Leaving the current settings in place.' >&2
            exit 0
        fi
        chown root:upsd "$stage"/{upsd.conf,upsd.users,upsmon.conf}
        chmod 0640 "$stage"/{upsd.conf,upsd.users,upsmon.conf}
    else
        # Some EL10 package transactions create root:root files before
        # systemd-sysusers creates the nut group.
        for file in "${files[@]}"; do chgrp nut "$stage/$file"; done
    fi
    printf '%s\n' "${verified[@]}" | sha256sum --check --status
    printf 'Saving original NUT package files in %s/original\n' "$backup"
    mv -T -- "$dir" "$backup/original"
    if ! mv -T -- "$stage" "$dir"; then
        mv -T -- "$backup/original" "$dir"
        exit 1
    fi
)

check_nut_units() {
    local unit state
    # Ask systemd to resolve the driver template without starting a driver.
    for unit in nut.target nut-server.service nut-monitor.service nut-driver@poweracorn-probe.service; do
        state=$(systemctl show --property=LoadState --value "$unit") || state=unavailable
        if [[ "$state" != loaded ]]; then
            if [[ "$unit" == nut-driver@* ]]; then unit=nut-driver@.service; fi
            printf 'NUT unit %s is unavailable (%s). Review the distribution packages and masked units before installing PowerAcorn.\n' "$unit" "$state" >&2
            return 1
        fi
    done
}

firewall_advice() {
    local status
    if command -v ufw >/dev/null && status=$(LC_ALL=C ufw status 2>/dev/null) && [[ "$status" == 'Status: active'* ]]; then
        printf 'UFW is active. Check access to TCP 443 from your trusted network with sudo ufw status verbose.\n'
    fi
    if command -v firewall-cmd >/dev/null && firewall-cmd --state >/dev/null 2>&1; then
        printf 'Firewalld is active. Check HTTPS access in your trusted zone with sudo firewall-cmd --list-all-zones.\n'
    fi
}

show_dashboard_instructions() {
    printf '\nPowerAcorn is ready.\n'
    printf 'Open the dashboard on a phone or computer on the same network.\n'
    printf '  https://%s/\n' "$@"
    printf 'Your browser may show a warning because PowerAcorn creates its own certificate.\n'
    firewall_advice
    printf '\nBy default, anyone on your network can view readings. Sign in to change settings.\n'
    printf '1. Connect the UPS data cable and open UPS devices > Add a UPS.\n'
    printf '2. Open Shutdown > This server to review automatic shutdown for this server.\n'
    printf '3. To receive email alerts, open Alerts > Set up email alerts.\n'
}

# Keep the last pre-update configuration in a root-only archive. Live SQLite
# history and device state stay in place and are never copied mid-transaction.
backup_configuration() (
    set -euo pipefail
    local root=${1:-} directory temporary
    directory="$root/var/backups"
    mkdir -p -- "$directory"
    temporary=$(mktemp "$directory/.poweracorn-config.XXXXXXXX")
    trap 'rm -f -- "$temporary"' EXIT
    printf 'Backing up PowerAcorn configuration…\n'
    tar -C "${root:-/}" -cf "$temporary" etc/poweracorn etc/poweracorn-credentials var/lib/poweracorn-web
    mv -Tf -- "$temporary" "$directory/poweracorn-config.tar"
    printf 'Configuration saved to %s/poweracorn-config.tar\n' "$directory"
)

# Sourced by the signed installer. Only the binary and the packaged systemd
# units participate in this rollback. Never stop, enable or disable NUT here.
deploy_poweracorn() (
    set -euo pipefail
    local root=$1 binary=$2 address=$3 backup temp='' i file unit state
    local services=(poweracorn-{mail,automation,web,setup}.service)
    local startup=("${services[@]}" poweracorn-certificate.timer)
    local units=("${startup[@]}" poweracorn-certificate.service)
    local sources=("$binary") destinations=("$root/usr/bin/poweracorn")
    local -a changed=() running=() newly_enabled=() initially_stopped=()
    local started=false failed=false committed=false
    umask 077
    for unit in "${units[@]}"; do
        sources+=("systemd/$unit")
        destinations+=("$root/etc/systemd/system/$unit")
    done
    for unit in "${startup[@]}"; do
        state=$(systemctl show --property=LoadState --value "$unit") || [[ "$state" == not-found ]]
        if [[ "$state" == not-found ]]; then
            initially_stopped+=("$unit")
            newly_enabled+=("$unit")
            continue
        fi
        state=$(systemctl show --property=ActiveState --value "$unit")
        case "$state" in
            active) running+=("$unit") ;;
            inactive|failed) initially_stopped+=("$unit") ;;
            *) printf 'Check the current state of %s before upgrading.\n' "$unit" >&2; exit 1 ;;
        esac
        state=$(systemctl show --property=UnitFileState --value "$unit")
        case "$state" in
            enabled) ;;
            disabled|'') newly_enabled+=("$unit") ;;
            *) printf 'Review the startup setting of %s before upgrading.\n' "$unit" >&2; exit 1 ;;
        esac
    done

    backup=$(mktemp -d "$root/var/lib/.poweracorn-upgrade.XXXXXXXX")
    # shellcheck disable=SC2329 # Invoked by the EXIT trap.
    restore_deployment() {
        local result=$? dest name
        trap - EXIT
        set +e
        if [[ -n "$temp" ]]; then rm -f -- "$temp"; fi
        if [[ "$committed" == false && ${#changed[@]} -gt 0 ]]; then
            printf 'Installation interrupted. Restoring previous PowerAcorn files…\n' >&2
            if [[ "$started" == true ]]; then
                for name in "${initially_stopped[@]}"; do
                    systemctl stop "$name" || failed=true
                done
                for name in "${newly_enabled[@]}"; do
                    if systemctl is-enabled --quiet "$name"; then systemctl disable "$name" || failed=true; fi
                done
            fi
            for i in "${changed[@]}"; do
                dest=${destinations[i]}
                if [[ -L "$dest" ]] || ! cmp -s -- "$dest" "${sources[i]}"; then
                    failed=true
                elif [[ -f "$backup/$i" ]]; then
                    temp=$(mktemp "$dest.restore.XXXXXXXX") &&
                        cp -p -- "$backup/$i" "$temp" && mv -Tf -- "$temp" "$dest" || failed=true
                else
                    rm -f -- "$dest" || failed=true
                fi
            done
            if [[ "$started" == true ]]; then
                systemctl daemon-reload || failed=true
                if [[ "$failed" == false && ${#running[@]} -gt 0 ]]; then
                    systemctl restart "${running[@]}" || failed=true
                fi
            fi
        fi
        if [[ "$failed" == true ]]; then
            printf 'Could not confirm rollback. Review PowerAcorn services and backup files under %s.\n' "$backup" >&2
            exit 1
        fi
        rm -rf -- "$backup"
        exit "$result"
    }
    trap restore_deployment EXIT
    trap 'exit 1' HUP INT TERM
    for i in "${!destinations[@]}"; do
        file=${destinations[i]}
        if [[ -L "$file" || ( -e "$file" && ! -f "$file" ) ]]; then
            printf 'Unsafe PowerAcorn file %s.\n' "$file" >&2
            exit 1
        fi
        if [[ -f "$file" ]]; then cp -p -- "$file" "$backup/$i"; fi
    done
    for i in "${!destinations[@]}"; do
        file=${destinations[i]}
        temp=$(mktemp "$file.install.XXXXXXXX")
        if (( i == 0 )); then
            install -m 0755 -- "${sources[i]}" "$temp"
        elif [[ $file == */poweracorn-setup.service && ${nut_dir:-} == /etc/ups ]]; then
            sed -e 's|ReadWritePaths=/etc/nut |ReadWritePaths=/etc/ups |' \
                -e "/^\[Service\]/a Environment=POWERACORN_NUT_LAYOUT=$nut_group" "${sources[i]}" >"$temp"
            chmod 0644 "$temp"
        else
            install -m 0644 -- "${sources[i]}" "$temp"
        fi
        if [[ -f "$backup/$i" ]]; then
            [[ ! -L "$file" && -f "$file" ]] && cmp -s -- "$backup/$i" "$file" || exit 1
        elif [[ -e "$file" || -L "$file" ]]; then
            exit 1
        fi
        mv -Tf -- "$temp" "$file"
        changed+=("$i")
        temp=''
    done
    if [[ -z $root && -e /sys/fs/selinux/enforce ]]; then
        restorecon "${destinations[@]}" || { echo 'Check the SELinux labels for PowerAcorn and install policycoreutils.' >&2; exit 1; }
    fi
    started=true
    systemctl daemon-reload
    printf 'Restarting PowerAcorn services…\n'
    systemctl restart "${services[@]}"
    printf 'Checking PowerAcorn service health…\n'
    for unit in "${services[@]}"; do systemctl is-active --quiet "$unit"; done
    # Some curl versions print each failed attempt even with --silent.
    # Keep the last diagnostic only if the entire verified request fails.
    local diagnosis
    if ! diagnosis=$(curl --disable --noproxy '*' --proto '=https' \
        --cacert "$root/etc/poweracorn/localhost.crt" --retry 10 --retry-delay 1 \
        --retry-connrefused --max-time 3 --fail --silent --show-error \
        "https://$address/" --output /dev/null 2>&1); then
        printf 'Could not confirm HTTPS readiness at https://%s/. Check poweracorn-web.service and the network address.\n' "$address" >&2
        if [[ -n "$diagnosis" ]]; then tail -n 1 <<<"$diagnosis" >&2; fi
        exit 1
    fi
    # HTTPS alone cannot confirm that the other services have bound
    # their IPC endpoints. Bound the wait and recheck for late exits.
    local socket
    for socket in poweracorn-{setup/setup,automation/monitor,mail/smtp,web/recovery}.sock; do
        for i in {1..40}; do
            [[ -S "$root/run/$socket" ]] && break
            sleep 0.25
        done
        [[ -S "$root/run/$socket" ]] || { printf 'Service socket %s did not become ready.\n' "$socket" >&2; exit 1; }
    done
    for unit in "${services[@]}"; do systemctl is-active --quiet "$unit"; done
    systemctl enable --now poweracorn-certificate.timer
    systemctl enable "${services[@]}"
    committed=true
)

# The host's highest installed signed generation survives removal of web
# state. Only an identical build may be reinstalled at the same generation.
check_generation() {
    local incoming=$1 floor=$2 sequence revision digest extra old
    read -r sequence revision digest extra <"$incoming" || return 1
    [[ $sequence =~ ^[1-9][0-9]{0,8}$ && $revision =~ ^[a-f0-9]{40}$ && $digest =~ ^[a-f0-9]{64}$ && -z $extra ]] || return 1
    [[ ! -L "$floor" ]] || return 1
    [[ -e "$floor" ]] || return 0
    [[ -f "$floor" ]] || return 1
    read -r old revision digest extra <"$floor" || return 1
    [[ $old =~ ^[1-9][0-9]{0,8}$ && $revision =~ ^[a-f0-9]{40}$ && $digest =~ ^[a-f0-9]{64}$ && -z $extra ]] || return 1
    (( sequence > old )) || cmp -s "$incoming" "$floor"
}
