#!/bin/bash
# Render a standalone release installer from the checked-in pinned installer.
set -euo pipefail
[[ $# == 2 && $1 =~ ^v[0-9][a-zA-Z0-9.-]*$ ]] || { echo 'Usage: release-installer.sh TAG BUNDLE_DIRECTORY' >&2; exit 2; }
dir=$(realpath -e "$2")
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
key="$dir/signatures/public.pem"
sequence=$(cat packaging/sequence)
[[ $1 == "v$(packaging/version.sh)" ]] || { echo 'Release tag does not match packaging/version and sequence.' >&2; exit 1; }
[[ $sequence =~ ^[1-9][0-9]{0,8}$ ]]
(
    cd "$dir"
    openssl dgst -sha256 -verify "$key" -signature SHA256SUMS.sig SHA256SUMS >/dev/null
    sha256sum --check --strict --status SHA256SUMS
)
amd=$(sha256sum "$dir/poweracorn-linux-amd64.tar.gz")
arm=$(sha256sum "$dir/poweracorn-linux-arm64.tar.gz")
sed -e "s|/releases/download/v.*|/releases/download/$1|" \
    -e "s/amd64) expected=[a-f0-9]*/amd64) expected=${amd%% *}/" \
    -e "s/arm64) expected=[a-f0-9]*/arm64) expected=${arm%% *}/" \
    -e "s/sequence >= [0-9]*/sequence >= $sequence/" \
    -e "/^-----BEGIN PUBLIC KEY-----$/r $key" \
    -e '/^-----BEGIN PUBLIC KEY-----$/,/^-----END PUBLIC KEY-----$/d' install-bundle.sh
