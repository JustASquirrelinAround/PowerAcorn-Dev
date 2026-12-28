#!/bin/bash
# Network-dependent preparation only. Keep every installer assertion outside the retry.
set -euo pipefail
[[ $GITHUB_ACTIONS == true && $RUNNER_ENVIRONMENT == github-hosted && $EUID != 0 ]]
sudo apt-get update -qq
sudo apt-get install -y --no-install-recommends systemd-container
docker create --name "$2" "$1" /bin/bash /fixture/prepare.sh
docker cp tests/distributions "$2:/fixture"
docker cp packaging/deploy.sh "$2:/fixture/"
docker start -a "$2"
[[ $(docker inspect -f '{{.State.ExitCode}}' "$2") == 0 ]]
