#!/bin/bash
set -euo pipefail
umask 077

reassemble=false
if [[ ${1:-} == --reassemble ]]; then
    reassemble=true
    shift
fi
if [[ $# != 2 ]]; then
    echo 'Usage: packaging/build-bundles.sh SIGNING_KEY NEW_OUTPUT_DIRECTORY' >&2
    exit 2
fi
key=$(realpath -e -- "$1")
destination=$(realpath -m -- "$2")
if [[ -e "$2" || -L "$2" || -e "$destination" ]]; then
    echo 'Choose a new output directory.' >&2
    exit 1
fi
stage=$(mktemp -d "$(dirname -- "$destination")/.poweracorn-bundles.XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
packaging/check-isolation.sh
sequence=$(cat packaging/sequence)
version=$(packaging/version.sh)
[[ $sequence =~ ^[1-9][0-9]{0,8}$ ]] || exit 1
revision=$(git rev-parse --verify HEAD)
mkdir "$stage/payload" "$stage/bundles" "$stage/signed"
install -m 0644 packaging/install-root.sh packaging/deploy.sh "$stage/payload/"
mkdir "$stage/payload/"{systemd,sysusers.d}
install -m 0644 packaging/systemd/poweracorn-{automation,web,setup,certificate,mail}.service packaging/systemd/poweracorn-certificate.timer "$stage/payload/systemd/"
install -m 0644 packaging/sysusers.d/poweracorn.conf "$stage/payload/sysusers.d/"

mkdir "$stage/bundles/signatures"
printf '%s\n' "$revision" >"$stage/bundles/signatures/source"
GOTOOLCHAIN=local go build -mod=readonly -o "$stage/sbom" ./cmd/sbom
for arch in amd64 arm64; do
    GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=linux GOARCH=$arch \
        go build -mod=readonly -trimpath -buildvcs=auto -ldflags="-s -w -X poweracorn/internal/buildinfo.baseVersion=$version" -o "$stage/payload/poweracorn" ./cmd/poweracorn
    printf '%s\n' "$arch" >"$stage/payload/architecture"
    "$stage/sbom" "$stage/payload/poweracorn" "$version" "$revision" >"$stage/$arch.cdx.json"
    digest=$(sha256sum "$stage/payload/poweracorn")
    printf '%s %s %s\n' "$sequence" "$revision" "${digest%% *}" >"$stage/payload/release"
    bundle="$stage/bundles/poweracorn-linux-$arch.tar.gz"
    tar --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner \
        -C "$stage/payload" -cf "$stage/signed/payload.tar" architecture release install-root.sh deploy.sh poweracorn \
        systemd/poweracorn-{automation,web,setup,certificate,mail}.service systemd/poweracorn-certificate.timer sysusers.d/poweracorn.conf
    if $reassemble; then
        cmp "$key/source" "$stage/bundles/signatures/source"
        cp "$key/$arch.sig" "$stage/signed/payload.sig"
        openssl dgst -sha256 -verify "$key/public.pem" -signature "$stage/signed/payload.sig" "$stage/signed/payload.tar"
    else
        openssl dgst -sha256 -sign "$key" -out "$stage/signed/payload.sig" "$stage/signed/payload.tar"
    fi
    chmod 0600 "$stage/signed/payload.sig"
    cp "$stage/signed/payload.sig" "$stage/bundles/signatures/$arch.sig"
    tar --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner \
        -C "$stage/signed" -cf - payload.tar payload.sig | gzip -n >"$bundle"
done

(
    cmp "$stage/amd64.cdx.json" "$stage/arm64.cdx.json"
    cp "$stage/amd64.cdx.json" "$stage/bundles/poweracorn.cdx.json"
    cd "$stage/bundles"
    sha256sum poweracorn-linux-{amd64,arm64}.tar.gz poweracorn.cdx.json >SHA256SUMS
    if $reassemble; then
        cp "$key/"{public.pem,SHA256SUMS.sig} signatures/
        cp signatures/SHA256SUMS.sig .
        openssl dgst -sha256 -verify signatures/public.pem -signature SHA256SUMS.sig SHA256SUMS
    else
        openssl pkey -in "$key" -pubout -out signatures/public.pem
        openssl dgst -sha256 -sign "$key" -out SHA256SUMS.sig SHA256SUMS
        cp SHA256SUMS.sig signatures/
    fi
)

mv -T --no-clobber -- "$stage/bundles" "$destination"
if [[ -d "$stage/bundles" ]]; then
    echo 'The output directory was created by another process.' >&2
    exit 1
fi
printf 'Signed bundles written to %s\n' "$destination"
