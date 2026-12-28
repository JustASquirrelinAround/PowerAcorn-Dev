#!/bin/bash
# Only on an ephemeral CI runner. Docker fetches packages. The systemd
# guest boots without access to the network, host services or UPS hardware.
set -euo pipefail
[[ $GITHUB_ACTIONS == true && $RUNNER_ENVIRONMENT == github-hosted && $EUID != 0 ]]
scratch=$(mktemp -d)
root=$scratch/guest
mkdir "$root"
container="poweracorn-${scratch##*/}"
cleanup() {
    docker rm -f "$container" >/dev/null 2>&1 || true
}
trap cleanup EXIT
if ! timeout --kill-after=10s 3m bash tests/distributions/bootstrap.sh "$1" "$container"; then
    echo "::warning::Guest setup for $1 failed or timed out. Retrying once in a fresh container."
    cleanup
    container+=-retry
    timeout --kill-after=10s 3m bash tests/distributions/bootstrap.sh "$1" "$container"
fi
docker export "$container" | sudo tar -xpf - -C "$root"
openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out "$scratch/key" 2>/dev/null
packaging/build-bundles.sh "$scratch/key" "$scratch/packages"
# All downloads and package operations finish before guest boot.
tag=v$(packaging/version.sh)
packaging/release-installer.sh "$tag" "$scratch/packages" >"$scratch/packages/install-bundle.sh"
(
    cd "$scratch/packages"
    sha256sum install-bundle.sh >>SHA256SUMS
    openssl dgst -sha256 -sign "$scratch/key" -out SHA256SUMS.sig SHA256SUMS
)
echo "$tag" >"$scratch/tag"
# Exercise published packages on three distributions. The other guests
# retain the offline CLI test with a disposable key and loopback mirror.
case "$1" in
    debian:*|ubuntu:*) previous=39 ;;
    fedora:*) previous=41 ;;
    *) previous='' ;;
esac
if [[ -n $previous ]]; then
    tests/distributions/previous.sh "$previous" "$scratch/previous"
else
    git worktree add --detach "$scratch/prior" HEAD
    (
        cd "$scratch/prior"
        echo "$(( $(cat packaging/sequence) - 1 ))" >packaging/sequence
        # Always start the synthetic upgrade from an earlier preview.
        echo 0.1.0-preview >packaging/version
        cp "$scratch/packages/signatures/public.pem" packaging/preview/public.pem
        sed -i -e 's|https://api.github.com/|https://127.0.0.1:8443/|' \
            -e 's|https://github.com/JustASquirrelinAround/|https://127.0.0.1:8443/JustASquirrelinAround/|' internal/updates/{releases,download}.go
        packaging/build-bundles.sh "$scratch/key" "$scratch/previous"
    )
fi
packaging/public-installer.sh | sed -e 's|https://api.github.com/|https://127.0.0.1:8443/|' \
    -e "/^-----BEGIN PUBLIC KEY-----$/r $scratch/packages/signatures/public.pem" \
    -e '/^-----BEGIN PUBLIC KEY-----$/,/^-----END PUBLIC KEY-----$/d' >"$scratch/public.sh"
CGO_ENABLED=0 go build -tags distrofixture -o "$scratch/mirror" ./tests/distributions
sudo cp -r "$scratch"/{previous,mirror,tag,public.sh} "$root/fixture/"
CGO_ENABLED=0 go test -c -o "$scratch/probe" ./internal/setup
sudo cp -r "$scratch/packages" "$scratch/probe" install-bundle.sh "$root/fixture/"
sudo cp tests/distributions/check.service "$root/etc/systemd/system/"
sudo timeout 150 systemd-nspawn --quiet --settings=no --register=no --private-network \
    --capability=CAP_NET_ADMIN --pipe --boot -D "$root" -- systemd.unit=check.service || :
sudo cat "$root/fixture/results"
sudo test -f "$root/fixture/passed"
