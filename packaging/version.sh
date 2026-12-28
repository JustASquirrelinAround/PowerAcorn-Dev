#!/bin/bash
# The installation generation always increases, even on a stable release.
set -euo pipefail
cd -- "$(dirname -- "${BASH_SOURCE[0]}")"
version=$(cat version)
generation=$(cat sequence)
[[ $generation =~ ^[1-9][0-9]{0,8}$ ]] || exit 1
[[ $version =~ ^(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]{0,4})(-preview)?$ ]] ||
    { echo 'Use a version such as 1.0.0 or 1.0.1-preview in packaging/version.' >&2; exit 1; }
if [[ $version == *-preview ]]; then
    version+=".$generation"
fi
printf '%s\n' "$version"
