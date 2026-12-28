#!/bin/bash
# Rehearse the stable release in a local copy using only disposable keys.
set -euo pipefail
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.."
scratch=$(mktemp -d)
trap 'rm -rf -- "$scratch"' EXIT
git clone --quiet --local --no-hardlinks . "$scratch/source"
cd "$scratch/source"
for invalid in 1.0 01.0.0 1.0.0-beta 1.0.1-preview.8; do
    echo "$invalid" > packaging/version
    if packaging/version.sh >/dev/null 2>&1; then exit 1; fi
done
echo 1.0.1-preview > packaging/version
[[ $(packaging/version.sh) == "1.0.1-preview.$(cat packaging/sequence)" ]]
echo 1.0.0 > packaging/version
[[ $(packaging/version.sh) == 1.0.0 ]]
tests/packaging/bundles.sh
