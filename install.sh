#!/bin/bash
set -euo pipefail

if [[ $# != 0 || $EUID == 0 ]]; then
    echo 'Run ./install.sh from a trusted PowerAcorn checkout as a regular user with sudo access.' >&2
    exit 1
fi
cd -- "$(dirname -- "${BASH_SOURCE[0]}")"
if [[ ! -d /run/systemd/system ]]; then
    echo 'PowerAcorn requires a running systemd host.' >&2
    exit 1
fi
if ! command -v go >/dev/null || ! command -v sudo >/dev/null; then
    echo 'Install Go 1.27.5 or newer and sudo before running the source installer.' >&2
    exit 1
fi
packaging/check-isolation.sh
build_dir=$(mktemp -d)
trap 'rm -rf -- "$build_dir"' EXIT
GOTOOLCHAIN=local CGO_ENABLED=0 go build -mod=readonly -trimpath -o "$build_dir/poweracorn" ./cmd/poweracorn
sudo /bin/bash packaging/install-root.sh "$build_dir/poweracorn"
