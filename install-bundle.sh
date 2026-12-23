#!/bin/bash
set -euo pipefail
umask 077

fail() { printf '%s\n' "$*" >&2; exit 1; }

install_options=()
if [[ ${1:-} == --password-stdin ]]; then
    (( EUID == 0 )) || fail 'Use --password-stdin in a root shell with a protected input stream.'
    [[ ! -t 0 ]] || fail 'Redirect a protected password file or pipe a secret into standard input.'
    install_options=(--password-stdin)
    shift
fi

verify_only=false
if [[ ${1:-} == --verify-only ]]; then
    (( ${#install_options[@]} == 0 )) || fail 'Verification does not take a password.'
    verify_only=true
    shift
fi
directory=
preview=false
if [[ $# == 0 ]]; then
    preview=true
    directory=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
    set -- https://github.com/JustASquirrelinAround/PowerAcorn/releases/download/v0.1.0-preview.7
elif [[ ${1:-} == --preview ]]; then
    preview=true
    shift
    [[ $# == 1 && $1 == https://* ]] || fail 'After --preview, enter the HTTPS address of the directory containing the PowerAcorn bundles.'
elif [[ $# != 2 ]]; then
    fail 'Enter the local or HTTPS bundle directory, followed by the path to its trusted public key.'
fi
command -v dpkg >/dev/null || fail 'Use Debian, Ubuntu, or Raspberry Pi OS.'
arch=$(dpkg --print-architecture)
case "$arch" in
    amd64|arm64) ;;
    *) fail "This host reports $arch. Use a 64-bit x86 (amd64) or ARM (arm64) Linux host." ;;
esac
if [[ "$verify_only" == false && ! -d /run/systemd/system ]]; then
    fail 'PowerAcorn requires a running systemd host.'
fi
command -v openssl >/dev/null || fail 'Install OpenSSL from your distribution before verifying a PowerAcorn bundle.'

name="poweracorn-linux-$arch.tar.gz"
stage=$(mktemp -d)
trap 'rm -rf -- "$stage"' EXIT
if [[ "$preview" == true ]]; then
    if [[ -n ${directory:-} && -f "$directory/$name" ]]; then
        set -- "$directory"
    fi
    # The preview signer is pinned independently of the downloaded archive.
    cat >"$stage/preview-key.pem" <<'KEY'
-----BEGIN PUBLIC KEY-----
MIIBojANBgkqhkiG9w0BAQEFAAOCAY8AMIIBigKCAYEAq4MeWeqMMOSouGvvAc6j
tTDaY5PYDBCdSOGVLZF7PFQBaQCEQfegbF1sNbzzRnkeW30wJw13CCKZATmLJHQ6
AjhlpiQtX/R8zIx75UnTaINdsA7Bj45zfwNWZGpdOKVzSa8+mTcBGhtRRnEuMxSl
olsxnBu8emFdTsz73rZm8gKU1kb1Mgv9dKqdqbxVJfstS26Kl0TB7doGAIrhUSwD
sGT/HQLgqoJuV5JVP5OqYnHY8IOKnmqCFEYT5o6eh7Bbh5Yte/URIBfVgMxNbaBf
vRgOjCbvqZvzWuPuIHp/Hkoi7Qwb0PYj+sdIZhwrIAzLtZ09kCKoNRvdQg9vS+A+
rtj4WMAjeF0pQn0Vwj5IDkK7OXqrinHwfPB6hcsZ7rK1sKIT+sSc7tTfPqLHCPw0
YuwqG6KVVIeKJU06brR4u+af7AW1VfVxFS3Haw4cXCoNWxippkkbvdakJ6ynMeK9
pBh/E1s6+lxonL88zW+SQd0+3mICktceSx18u1pj51JjAgMBAAE=
-----END PUBLIC KEY-----
KEY
    public_key="$stage/preview-key.pem"
else
    public_key=$2
fi
# Capture the archive in private staging so verification and extraction use the same bytes.
case "$1" in
    https://*)
        printf 'Downloading PowerAcorn…\n'
        curl --disable --proto '=https' --proto-redir '=https' --fail --silent --show-error \
        --location --max-time 120 --output "$stage/archive.tar.gz" "${1%/}/$name" ||
            fail 'Could not download the PowerAcorn bundle. Check the archive address and your access to the repository.' ;;
    *) cp -- "$1/$name" "$stage/archive.tar.gz" ;;
esac
# Pin the archive before tar processes network input. Custom distributions
# verify the signed release manifest and payload with their own key below.
if [[ "$preview" == true ]]; then
    case "$arch" in
        amd64) expected=20076836b02ca844c30e1039a930a6b940766f5e7420cb0c7bdb77f7abdce3a6 ;;
        arm64) expected=df52c1d31edea363bc221bdb8aa39a1de76849d0e467f85fbe292e648e72b9c6 ;;
    esac
    printf '%s  %s\n' "$expected" "$stage/archive.tar.gz" | sha256sum --check --status ||
        fail 'Archive differs from the pinned preview. Download the matching installer and build.'
fi
printf 'Verifying the bundle signature…\n'
tar -xOzf "$stage/archive.tar.gz" --occurrence=1 -- payload.tar >"$stage/payload.tar"
tar -xOzf "$stage/archive.tar.gz" --occurrence=1 -- payload.sig >"$stage/payload.sig"
openssl dgst -sha256 -verify "$public_key" -signature "$stage/payload.sig" "$stage/payload.tar" >/dev/null ||
    fail 'The bundle signature does not match the trusted key. Download the bundle and installer again from your trusted source.'

files=(architecture release install-root.sh deploy.sh poweracorn systemd/poweracorn-automation.service
       systemd/poweracorn-web.service systemd/poweracorn-setup.service systemd/poweracorn-mail.service
       systemd/poweracorn-certificate.{service,timer} sysusers.d/poweracorn.conf)
mkdir -p "$stage/systemd" "$stage/sysusers.d"
for file in "${files[@]}"; do
    # Stream each named member to a fixed destination and ignore archive paths and modes.
    tar -xOf "$stage/payload.tar" --occurrence=1 -- "$file" >"$stage/$file"
    [[ -s "$stage/$file" ]] || fail "Empty or invalid bundle member: $file"
done
[[ $(cat "$stage/architecture") == "$arch" ]] || fail 'Bundle architecture does not match this host.'

read -r sequence source binary_hash extra <"$stage/release"
[[ $sequence =~ ^[1-9][0-9]{0,8}$ && $source =~ ^[a-f0-9]{40}$ && $binary_hash =~ ^[a-f0-9]{64}$ && -z $extra ]] ||
    fail 'Invalid signed release manifest.'
printf '%s  %s\n' "$binary_hash" "$stage/poweracorn" | sha256sum --check --status ||
    fail 'The binary does not match its signed release manifest.'
(( sequence >= 7 )) || fail 'This signed build is too old. Download a current PowerAcorn release.'
printf 'PowerAcorn build %s (%s)\n' "$sequence" "$source"
if [[ "$verify_only" == true ]]; then
    printf 'Verified %s\n' "$name"
    exit 0
fi

chmod 0700 "$stage/poweracorn"
if (( EUID == 0 )); then
    /bin/bash "$stage/install-root.sh" "$stage/poweracorn" "${install_options[@]}"
else
    command -v sudo >/dev/null || fail 'Install sudo or run the signed installer from a root shell.'
    sudo /bin/bash "$stage/install-root.sh" "$stage/poweracorn"
fi
