#!/bin/bash
set -euo pipefail
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../packaging"
scratch=$(mktemp -d /tmp/pa-rollback.XXXXXXXX)
trap 'rm -rf -- "$scratch"' EXIT
mkdir "$scratch/bin"
cat >"$scratch/bin/systemctl" <<'STUB'
#!/bin/bash
set -eu
echo "$*" >>"$TEST_ROOT/calls"
[[ "$*" != *nut-* ]] || exit 99
if [[ $1 == show ]]; then
    if [[ $2 == --property=LoadState && $4 != poweracorn-web.service ]]; then
        echo not-found
        exit 4
    elif [[ $2 == --property=ActiveState ]]; then
        if [[ $4 == poweracorn-web.service ]]; then echo active; else echo inactive; fi
    else
        if [[ $4 == poweracorn-web.service ]]; then echo enabled; else echo disabled; fi
    fi
elif [[ "$1" == "$FAIL_AT" && ! -e "$TEST_ROOT/fired" ]]; then
    touch "$TEST_ROOT/fired"
    exit 1
fi
STUB
cat >"$scratch/bin/curl" <<'STUB'
#!/bin/bash
set -eu
[[ "$*" == *"--cacert $TEST_ROOT/etc/poweracorn/localhost.crt"* &&
   "$*" == *'--retry 10 --retry-delay 1 --retry-connrefused'* &&
   "$*" == *'--fail --silent --show-error'* &&
   "$*" == *'https://127.0.0.1/'* ]] || exit 98
echo 'curl: (7) Connection refused while starting' >&2
if [[ "$FAIL_AT" == readiness ]]; then
    echo 'curl: (60) Certificate verification failed' >&2
    exit 60
fi
STUB
cat >"$scratch/bin/install" <<'STUB'
#!/bin/bash
set -eu
if [[ "$FAIL_AT" == "file:${4#"$TEST_ROOT"/}" ]]; then exit 1; fi
exec /usr/bin/install "$@"
STUB
chmod +x "$scratch/bin/"*
export PATH="$scratch/bin:$PATH"
for fail_at in file:new file:systemd/poweracorn-{mail,automation,web,setup,certificate}.service file:systemd/poweracorn-certificate.timer daemon-reload restart is-active readiness sockets enable success; do
    export FAIL_AT="$fail_at"
    TEST_ROOT=$(mktemp -d "$scratch/test.XXXXXX")
    export TEST_ROOT
    mkdir -p "$TEST_ROOT"/{usr/bin,var/lib,etc/systemd/system}
    if [[ $fail_at != sockets ]]; then
        python3 - "$TEST_ROOT" <<'PYTHON'
import socket, pathlib, sys
for name in ["setup/setup","automation/monitor","mail/smtp","web/recovery"]:
    path=pathlib.Path(sys.argv[1])/"run"/("poweracorn-"+name+".sock")
    path.parent.mkdir(parents=True,exist_ok=True)
    with socket.socket(socket.AF_UNIX) as sock:
        sock.bind(str(path))
PYTHON
    fi
    echo old >"$TEST_ROOT/usr/bin/poweracorn"
    echo previous >"$TEST_ROOT/etc/systemd/system/poweracorn-web.service"
    echo replacement >"$TEST_ROOT/new"
    if bash -euc 'source ./deploy.sh; deploy_poweracorn "$TEST_ROOT" "$TEST_ROOT/new" 127.0.0.1' >"$TEST_ROOT/log" 2>&1; then
        [[ "$fail_at" == success ]] || { echo "$fail_at unexpectedly succeeded"; exit 1; }
        grep -Fx replacement "$TEST_ROOT/usr/bin/poweracorn" >/dev/null
        test -s "$TEST_ROOT/etc/systemd/system/poweracorn-mail.service"
        if grep -F 'curl:' "$TEST_ROOT/log"; then exit 1; fi
    else
        [[ "$fail_at" != success ]] || { cat "$TEST_ROOT/log"; exit 1; }
        grep -Fx old "$TEST_ROOT/usr/bin/poweracorn" >/dev/null
        grep -Fx previous "$TEST_ROOT/etc/systemd/system/poweracorn-web.service" >/dev/null
        [[ $(find "$TEST_ROOT/etc/systemd/system" -type f | wc -l) == 1 ]]
        if [[ "$fail_at" == readiness ]]; then
            grep -F 'Could not confirm HTTPS readiness at https://127.0.0.1/' "$TEST_ROOT/log" >/dev/null
            grep -Fx 'curl: (60) Certificate verification failed' "$TEST_ROOT/log" >/dev/null
            if grep -F 'curl: (7)' "$TEST_ROOT/log"; then exit 1; fi
            grep -Fx 'restart poweracorn-web.service' "$TEST_ROOT/calls" >/dev/null
        fi
    fi
    if grep -F 'nut-' "$TEST_ROOT/calls" >/dev/null; then exit 1; fi
done

# Use the fixture tree only, even if this test runs as root.
mkdir -p "$scratch"/{etc/poweracorn,etc/poweracorn-credentials,var/lib/poweracorn-web}
echo fixture > "$scratch/etc/poweracorn-credentials/fixture"
echo old > "$scratch/var/lib/poweracorn-web/settings"
touch "$scratch/var/lib/history.db"
bash -euc 'source ./deploy.sh; backup_configuration "$1"' _ "$scratch"
echo new > "$scratch/var/lib/poweracorn-web/settings"
bash -euc 'source ./deploy.sh; backup_configuration "$1"' _ "$scratch"
archive="$scratch/var/backups/poweracorn-config.tar"
[[ $(stat -c %a "$archive") == 600 ]]
[[ $(tar -xOf "$archive" etc/poweracorn-credentials/fixture) == fixture ]]
[[ $(tar -xOf "$archive" var/lib/poweracorn-web/settings) == new ]]
[[ $(tar -tf "$archive") != *history.db* ]]
