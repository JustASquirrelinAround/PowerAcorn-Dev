#!/usr/bin/env bash
# No base image, downloads, host mounts, service manager or host credentials.
set -euo pipefail
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.."
scratch=$(mktemp -d)
image=
cleanup() {
    rm -rf -- "$scratch"
    if [[ -n "$image" ]]; then docker image rm "$image" >/dev/null; fi
}
trap cleanup EXIT
mkdir -p "$scratch"/{usr/bin,etc/poweracorn-credentials,var/lib/poweracorn-automation}
CGO_ENABLED=0 go build -trimpath -o "$scratch/poweracorn" ./cmd/poweracorn
CGO_ENABLED=0 go build -trimpath -tags rotationfixture -o "$scratch/fixture" ./tests/rotation
ln -s /fixture "$scratch/usr/bin/systemctl"
printf 'root:x:0:0::/:/bin/false\npoweracorn-automation:x:4101:4103::/:/bin/false\npoweracorn-web:x:4102:4102::/:/bin/false\n' > "$scratch/etc/passwd"
printf 'root:x:0:\npoweracorn-secrets:x:4103:\n' > "$scratch/etc/group"
printf '192.168.1.8:22\n' > "$scratch/etc/poweracorn-ssh-targets"
chmod 755 "$scratch" "$scratch"/{usr,usr/bin,etc,var,var/lib,fixture,poweracorn}
chmod 644 "$scratch"/etc/{passwd,group,poweracorn-ssh-targets}
image=$(tar --owner=0 --group=0 -C "$scratch" -cf - . | docker import -)
docker run --rm --network none --read-only --security-opt no-new-privileges \
    --cap-drop ALL --cap-add SETUID --cap-add SETGID --cap-add CHOWN \
    --tmpfs /etc/poweracorn-credentials:mode=0750,gid=4103,noexec,nosuid,nodev \
    --tmpfs /var/lib/poweracorn-automation:uid=4101,gid=4103,mode=0700,noexec,nosuid,nodev \
    "$image" /fixture
