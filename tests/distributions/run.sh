#!/bin/bash
# Only on an ephemeral CI runner. Docker fetches packages. The systemd
# guest boots without access to the network, host services or UPS hardware.
set -euo pipefail
[[ $GITHUB_ACTIONS == true && $RUNNER_ENVIRONMENT == github-hosted && $EUID != 0 ]]
scratch=$(mktemp -d)
root=$scratch/guest
mkdir "$root"
container=$(docker create "$1" /bin/bash /fixture/prepare.sh)
trap 'docker rm -f "$container" >/dev/null' EXIT
docker cp tests/distributions "$container:/fixture"
docker cp packaging/deploy.sh "$container:/fixture/"
docker start -a "$container"
[[ $(docker inspect -f '{{.State.ExitCode}}' "$container") == 0 ]]
docker export "$container" | sudo tar -xpf - -C "$root"
openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out "$scratch/key" 2>/dev/null
packaging/build-bundles.sh "$scratch/key" "$scratch/packages"
CGO_ENABLED=0 go test -c -o "$scratch/probe" ./internal/setup
sudo cp -r "$scratch/packages" "$scratch/probe" install-bundle.sh "$root/fixture/"
sudo cp tests/distributions/check.service "$root/etc/systemd/system/"
sudo timeout 150 systemd-nspawn --quiet --settings=no --register=no --private-network \
    --capability=CAP_NET_ADMIN --pipe --boot -D "$root" -- systemd.unit=check.service || :
sudo cat "$root/fixture/results"
sudo test -f "$root/fixture/passed"
