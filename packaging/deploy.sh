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
check_nut_version() {
    local package=$1 version=$2
    # Compare the upstream part, without a Debian packaging epoch.
    if [[ -z "$version" || "$version" == '(none)' ]]; then
        printf 'No APT candidate for %s. Check your distribution repositories.\n' "$package" >&2
        return 1
    fi
    if ! dpkg --compare-versions "${version#*:}" ge 2.8.0; then
        printf 'PowerAcorn needs NUT 2.8.0 or newer. Found %s %s. Check your distribution version before installing.\n' "$package" "$version" >&2
        return 1
    fi
}

check_installed_nut() {
    local version
    version=$(dpkg-query -W -f='${Version}' "$1") || return 1
    check_nut_version "$1" "$version"
}

# Populate the installer's missing package list. Check installed versions
# before refreshing APT, and candidates before requesting installation.
plan_packages() {
    local package status candidate
    missing=()
    local -a missing_nut=()
    for package in nut-server nut-client curl openssl; do
        status=$(dpkg-query -W -f='${db:Status-Status}' "$package" 2>/dev/null || :)
        if [[ "$status" != installed ]]; then
            missing+=("$package")
            if [[ "$package" == nut-* ]]; then missing_nut+=("$package"); fi
        elif [[ "$package" == nut-* ]]; then
            check_installed_nut "$package" || return 1
        fi
    done
    if (( ${#missing_nut[@]} )); then
        refresh_index || return 1
        for package in "${missing_nut[@]}"; do
            candidate=$(LC_ALL=C apt-cache policy "$package" | awk '$1 == "Candidate:" {print $2}') || return 1
            check_nut_version "$package" "$candidate" || return 1
        done
    else
        check_nut_units
    fi
}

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
