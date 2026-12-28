#!/bin/bash
# Pin the published archive before unpacking. The guest checks the original
# payload signature again against our checked-in release key before installing.
set -euo pipefail
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.."
case "$1" in
    39) digest=a9f43d5d420746269c20c8d55fcf1bd15a06374c3851a69e861743d7217a79c3 ;;
    41) digest=bef314e3727bc941372dda5c67c300b64c0a42fb8bfd126dd3f95ec561e82bc9 ;;
    *) exit 1 ;;
esac
version=0.1.0-preview.$1
file=poweracorn-linux-amd64.tar.gz
mkdir -p "$2/signatures"
curl -qfsSL --retry 2 --max-time 60 --proto '=https' --proto-redir '=https' \
    "https://github.com/JustASquirrelinAround/PowerAcorn/releases/download/v$version/$file" -o "$2/$file"
printf '%s  %s\n' "$digest" "$2/$file" | sha256sum --check
cp packaging/preview/public.pem "$2/signatures/"
./install-bundle.sh --verify-only "$2" "$2/signatures/public.pem"
echo "$version" > "$2/version"
