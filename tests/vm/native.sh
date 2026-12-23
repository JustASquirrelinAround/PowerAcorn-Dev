#!/usr/bin/env bash
# Unprivileged two-boot lifecycle test. Package files are extracted only.
set -euo pipefail
[[ $EUID != 0 ]] || { echo 'Run the VM test as a regular user.' >&2; exit 1; }
arch=${1:-amd64}
suite=${2:-trixie}
case "$suite" in trixie|bookworm) ;; *) exit 2 ;; esac
case $arch in
    amd64) qemu='qemu-system-x86_64'; machine=pc; console=ttyS0 ;;
    arm64) qemu='qemu-system-aarch64'; machine=virt; console=ttyAMA0 ;;
    *) echo 'Choose amd64 or arm64.' >&2; exit 2 ;;
esac
for cmd in "$qemu" cpio dpkg-deb curl sqv go xzcat python3; do command -v "$cmd" >/dev/null; done
cd "$(dirname "$0")/../.."
repo=$PWD
scratch=$(mktemp -d)
pid=
cleanup() {
    if [[ -n $pid ]]; then kill "$pid" 2>/dev/null || true; wait "$pid" || true; fi
    rm -rf -- "$scratch"
}
trap cleanup EXIT
umask 077
cd "$scratch"
base=https://deb.debian.org/debian/dists/$suite
curl -fsSL "$base/InRelease" -o InRelease
sqv --keyring /usr/share/keyrings/debian-archive-keyring.gpg --cleartext --output Release InRelease
curl -fsSL "$base/main/binary-$arch/Packages.xz" -o Packages.xz
awk -v path="main/binary-$arch/Packages.xz" 'length($1)==64 && $3==path {print $1"  Packages.xz"}' Release | sha256sum -c -
python3 "$repo/tests/vm/packages.py" "$arch" "$suite"
mkdir -p build/internal
cp "$repo"/go.{mod,sum} build/
cp -R "$repo"/internal/{setup,monitor,sshcheck,secret,tempfiles} build/internal/
cp "$repo/tests/vm/probe.go.in" build/main.go
(cd build && CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -buildvcs=false -mod=readonly -o ../guest/check .)
# Run the fixture and the normal installed build separately in the same offline guest.
(cd "$repo" && export CGO_ENABLED=0 GOOS=linux GOARCH="$arch" &&
    go build -buildvcs=false -mod=readonly -o "$scratch/guest/usr/bin/poweracorn" ./cmd/poweracorn &&
    go test -c -buildvcs=false -mod=readonly -tags guesttest -o "$scratch/guest/devices-test" ./internal/live)
(cd "$repo" && CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -buildvcs=false -mod=readonly -tags qualification -o "$scratch/guest/lab" ./tests/vm/qualification)
cd guest
cp "$repo"/tests/vm/guest/* .
for d in bin sbin lib lib64; do
    if [[ -d "$d" && ! -L "$d" ]]; then
        mkdir -p "usr/$d"
        cp -a "$d/." "usr/$d/"
        mv "$d" "../old-$d"
    fi
    ln -sfn "usr/$d" "$d"
done
for cmd in awk cut egrep tr wc sort md5sum dirname basename cmp timeout which tail head date rm xargs find uniq readlink realpath sh grep sed mount mkdir cat ip chmod chown ln sleep tar touch insmod sync id; do ln -sfn busybox "usr/bin/$cmd"; done
mkdir -p proc sys dev mnt tmp var/lib/poweracorn-setup/before-usb-cedar-river-12345678 run root var/log \
    etc/systemd/system/{multi-user.target.wants,nut-monitor.service.d}
touch etc/machine-id
echo 'NAME=Debian' >etc/os-release
printf 'root:x:0:0::/root:/bin/sh\nnut:x:110:110::/var/lib/nut:/bin/false\nnobody:x:65534:65534::/:/bin/false\n' >etc/passwd
printf 'root:x:0:\nnut:x:110:\nnogroup:x:65534:\n' >etc/group
cat >>etc/passwd <<'ACCOUNTS'
poweracorn-automation:x:4101:4200::/:/bin/false
poweracorn-web:x:4102:4204::/:/bin/false
device:x:4104:4201::/:/bin/false
ACCOUNTS
cat >>etc/group <<'GROUPS'
poweracorn-ipc:x:4200:poweracorn-web,poweracorn-automation
recorder:x:4201:
poweracorn-secrets:x:4202:
poweracorn-outbound:x:4203:
poweracorn-web:x:4204:
GROUPS
chmod 644 etc/passwd etc/group
chmod 755 . usr usr/bin etc var var/lib lab usr/bin/poweracorn
cp "$repo"/packaging/systemd/poweracorn-{web,automation}.service etc/systemd/system/
for role in device web; do
    case "$role" in
        device) account=device; group=recorder ;;
        web) account=poweracorn-web; group=poweracorn-ipc ;;
    esac
    {
        printf '[Service]\nExecStart=/lab %s\nUser=%s\nGroup=%s\n' "$role" "$account" "$group"
        printf 'NoNewPrivileges=yes\nProtectSystem=strict\nPrivateDevices=yes\nCapabilityBoundingSet=\n'
        if [[ $role == web ]]; then
            printf 'Type=oneshot\n'
        else
            printf 'RuntimeDirectory=%s\nRuntimeDirectoryMode=0750\n' "$account"
        fi
    } >"etc/systemd/system/fixture-$role.service"
done
printf '127.0.0.1 localhost\n::1 localhost\n' >etc/hosts
printf 'maxretry = 3\n' >etc/nut/ups.conf
printf 'MODE=none\n' >etc/nut/nut.conf
cp etc/nut/{nut,ups}.conf var/lib/poweracorn-setup/before-usb-cedar-river-12345678/
printf 'MODE=netserver\n' >etc/nut/nut.conf
printf '\n[cedar-river-12345678]\n    driver = usbhid-ups\n    port = auto\n    vendorid = 0764\n    productid = 0601\n' >>etc/nut/ups.conf
if [[ $suite == bookworm ]]; then
    cp ../linux/lib/modules/*/kernel/drivers/block/virtio_blk.ko .
    cp ../linux/lib/modules/*/kernel/drivers/virtio/{virtio,virtio_ring,virtio_pci_modern_dev,virtio_pci_legacy_dev,virtio_pci}.ko .
else
    xzcat ../linux/usr/lib/modules/*/kernel/drivers/block/virtio_blk.ko.xz >virtio_blk.ko
fi
# A missing UPS can leave a generated driver waiting to restart.
mkdir -p etc/systemd/system/nut-driver@missing.service.d
cat >etc/systemd/system/nut-driver@missing.service.d/missing.conf <<'UNIT'
[Service]
ExecStart=
ExecStart=/bin/sh -c 'exit 1'
Restart=always
RestartSec=15
UNIT
chmod 644 etc/systemd/system/nut-driver@missing.service.d/missing.conf
cat >etc/systemd/system/nut-driver@.service <<'UNIT'
[Unit]
Before=nut-server.service
[Service]
Environment=NUT_CONFPATH=/run/dummy
ExecStart=/lib/nut/dummy-ups -F -a %i
[Install]
WantedBy=nut-driver.target
UNIT
printf '[Service]\nExecStart=\nExecStart=/recorder-only\n' >etc/systemd/system/nut-monitor.service.d/recorder.conf
printf '[Unit]\nAfter=nut.target\n[Service]\nExecStart=/verify\n' >etc/systemd/system/verify.service
ln -s ../verify.service etc/systemd/system/multi-user.target.wants/verify.service
sed -e 's|^ExecStart=.*|ExecStart=/check\nType=oneshot|' -e '/^Restart=/d' -e '/^\[Install\]/,$d' \
    "$repo/packaging/systemd/poweracorn-setup.service" >etc/systemd/system/fixture-setup.service
chmod 644 etc/systemd/system/*.service etc/systemd/system/nut-monitor.service.d/recorder.conf
# This initramfs has no login sessions, getty or system bus. Avoid repeated
# logind restarts and serial device timeouts competing with the service probe.
ln -s /dev/null etc/systemd/system/systemd-logind.service
chmod 755 init recorder-only verify devices-test
find . -print0 | cpio --owner=0:0 --null -o -H newc --quiet >../initrd
cd ..
truncate -s 4M disk
for stage in FIRST SECOND; do
    touch "$stage.log"
    "$qemu" -machine "$machine,accel=tcg" -cpu max -m 1024 -display none -serial stdio -monitor none \
        -nic none -no-reboot -nodefaults -kernel linux/boot/vmlinuz* \
        -initrd initrd -append "console=$console poweracorn.fixture=1 quiet systemd.getty_auto=no systemd.firstboot=no panic=1 loglevel=3 rdinit=/init systemd.unit=multi-user.target systemd.journald.forward_to_console=1 systemd.log_target=console" \
        -drive if=virtio,file=disk,format=raw >"$stage.log" 2>&1 &
    pid=$!
    for ((i=0;i<440;i++)); do
        if grep -Eq ": ${stage}_OK|verify.service: Failed|Kernel panic" "$stage.log" || ! kill -0 "$pid" 2>/dev/null; then break; fi
        sleep 1
    done
    grep -q ": ${stage}_OK" "$stage.log" || { grep -E 'Qualification |check\[|lab\[|poweracorn\[|verify\[' "$stage.log" | tail -30 || true; tail -40 "$stage.log"; exit 1; }
    if [[ $stage == FIRST ]]; then
        grep -q ': RESTART_STOP_OK' "$stage.log"
        echo 'Verified stop of a driver waiting to auto-restart'
    fi
    if [[ $stage == SECOND ]]; then
        grep -q ': INSTALLED_OK' "$stage.log"
        echo 'Verified device switch, restart on battery, threshold, single delivery and persistent Off'
        echo 'Verified HTTPS, two SSH devices, lost reply, next outage and restart'
    fi
    echo "$stage boot passed"
    kill "$pid"
    wait "$pid" || true
    pid=
done
