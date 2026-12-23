#!/bin/bash
# Only the installed device service may link delivery. No browser, simulator,
# helper or shared IPC package can depend on it. Exclude the VM attachment.
set -euo pipefail
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
if ! GOTOOLCHAIN=local go list -mod=readonly -m >/dev/null; then
    echo 'Use Go 1.27.5 or newer on PATH before building PowerAcorn.' >&2
    exit 1
fi
for arch in amd64 arm64; do
    export GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=linux GOARCH="$arch"
    isolated=$(go list -mod=readonly -deps ./internal/{web,monitor,history,setup,ipc,protection,sshcheck})
    installed=$(go list -mod=readonly -deps ./cmd/poweracorn)
    files=$(go list -mod=readonly -f '{{join .GoFiles " "}}' ./cmd/poweracorn)
    if [[ $installed == *poweracorn/internal/dispatch* || $isolated == *poweracorn/internal/dispatch* || $isolated == *poweracorn/internal/live* || $files == *qualification_linux.go* ]]; then
        echo "Refusing $arch build with the isolated dispatch engine linked." >&2
        exit 1
    fi
    if [[ $installed != *poweracorn/cmd/poweracorn* || $installed != *poweracorn/internal/live* ]]; then
        echo "Refusing $arch build without the installed device service." >&2
        exit 1
    fi
done
