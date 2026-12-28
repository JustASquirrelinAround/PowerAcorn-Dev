#!/bin/bash
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.."
tests/packaging/preflight.sh
tests/packaging/rollback.sh
scratch=$(mktemp -d)
trap 'rm -rf -- "$scratch"' EXIT

# A transitive import on just one release architecture must veto packaging.
mkdir "$scratch/isolation"
cat >"$scratch/isolation/go" <<'STUB'
#!/bin/bash
echo poweracorn/cmd/poweracorn
if [[ "$*" == *cmd/poweracorn* ]]; then echo poweracorn/internal/live; fi
if [[ $GOARCH == "$BLOCKED_ARCH" ]]; then echo poweracorn/internal/dispatch; fi
STUB
chmod +x "$scratch/isolation/go"
for arch in amd64 arm64; do
    if BLOCKED_ARCH="$arch" PATH="$scratch/isolation:$PATH" packaging/check-isolation.sh 2>"$scratch/blocked"; then
        echo "Isolation guard accepted dispatch in $arch build" >&2
        exit 1
    fi
    grep -Fq "Refusing $arch build" "$scratch/blocked"
done

openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out "$scratch/signing.pem" 2>/dev/null
openssl pkey -in "$scratch/signing.pem" -pubout -out "$scratch/trusted.pem"
packaging/build-bundles.sh "$scratch/signing.pem" "$scratch/release"
tests/packaging/preview.sh "$scratch/release" "$scratch/signing.pem"

(
    cd "$scratch/release"
    openssl dgst -sha256 -verify "$scratch/trusted.pem" -signature SHA256SUMS.sig SHA256SUMS
    sha256sum --check --strict SHA256SUMS
    sed '1s/./X/' SHA256SUMS >tampered
    if openssl dgst -sha256 -verify "$scratch/trusted.pem" -signature SHA256SUMS.sig tampered >/dev/null 2>&1; then
        echo 'Modified manifest accepted' >&2
        exit 1
    fi
)
packaging/build-bundles.sh --reassemble "$scratch/release/signatures" "$scratch/rebuilt"
cmp "$scratch/release/SHA256SUMS" "$scratch/rebuilt/SHA256SUMS"
cmp "$scratch/release/poweracorn.cdx.json" "$scratch/rebuilt/poweracorn.cdx.json"
version=$(packaging/version.sh)
python3 - "$scratch/release" "$version" <<"PY"
import json, pathlib, sys
root = pathlib.Path(sys.argv[1])
name = "poweracorn.cdx.json"
assert name in (root / "SHA256SUMS").read_text()
doc = json.loads((root / name).read_text())
assert doc["bomFormat"] == "CycloneDX" and doc["specVersion"] == "1.6"
app = doc["metadata"]["component"]
assert app["version"] == sys.argv[2]
assert app["externalReferences"][0]["url"].endswith((root / "signatures/source").read_text().strip())
refs = {part["purl"] for part in doc["components"]}
assert len(refs) == len(doc["components"])
for prefix in ["pkg:npm/react@", "pkg:npm/%40radix-ui/themes@", "pkg:golang/golang.org/x/crypto@", "pkg:generic/sqlite@"]:
    assert any(ref.startswith(prefix) for ref in refs), prefix
assert all("playwright" not in ref for ref in refs)
PY
# shellcheck source=packaging/deploy.sh
source packaging/deploy.sh
printf '2 %040d %064d\n' 1 1 >"$scratch/floor"
check_generation "$scratch/floor" "$scratch/floor"
for value in 1 2 bad; do
    printf '%s %040d %064d\n' "$value" 2 2 >"$scratch/version"
    if check_generation "$scratch/version" "$scratch/floor"; then exit 1; fi
done
printf '3 %040d %064d\n' 2 2 >"$scratch/version"
check_generation "$scratch/version" "$scratch/floor"
mkdir "$scratch/bin"
cat >"$scratch/bin/uname" <<'STUB'
#!/bin/bash
[[ -n ${TEST_ARCH:-} ]] || exec /usr/bin/uname "$@"
[[ "$*" == -m ]] || exit 1
printf '%s\n' "$TEST_ARCH"
STUB
cat >"$scratch/bin/sudo" <<'STUB'
#!/bin/bash
touch "$TEST_SUDO_MARKER"
[[ "$1" == "${TEST_INSTALL_ENTRY:-}" ]] || exit 1
exec "$@"
STUB
chmod +x "$scratch/bin/"{sudo,uname}
export PATH="$scratch/bin:$PATH"
export TEST_SUDO_MARKER="$scratch/sudo-called"

for arch in amd64 arm64; do
    TEST_ARCH=$arch ./install-bundle.sh --verify-only "$scratch/release" "$scratch/trusted.pem"
    tar -xOzf "$scratch/release/poweracorn-linux-$arch.tar.gz" payload.tar |
        tar -xOf - poweracorn >"$scratch/binary"
    # The version supplied to the linker must be present on both architectures.
    grep -aFq -- "$version" "$scratch/binary"
    case "$arch" in
        amd64) expected='x86-64' ;;
        arm64) expected='ARM aarch64' ;;
    esac
    file -b "$scratch/binary" | grep -F "$expected" >/dev/null
    case "$(uname -m):$arch" in
        x86_64:amd64|aarch64:arm64)
            chmod +x "$scratch/binary"
            report=$("$scratch/binary" version)
            grep -F "$version" <<<"$report" >/dev/null
            if revision=$(git rev-parse --verify HEAD 2>/dev/null); then
                grep -F "+${revision:0:12}" <<<"$report" >/dev/null
            fi
            digest=$(sha256sum "$scratch/binary")
            grep -F "linux/$arch" <<<"$report" >/dev/null
            grep -F "${digest%% *}" <<<"$report" >/dev/null
            ;;
    esac
done

# Exercise sysusers with the definition shipped inside the archive and an empty account database.
mkdir -p "$scratch/sysusers-root/etc"
tar -xOzf "$scratch/release/poweracorn-linux-amd64.tar.gz" payload.tar |
    tar -xOf - sysusers.d/poweracorn.conf >"$scratch/service-accounts.conf"
systemd-sysusers --dry-run --root="$scratch/sysusers-root" - <"$scratch/service-accounts.conf" >"$scratch/sysusers-log" 2>&1
grep -F "Creating user 'poweracorn-web'" "$scratch/sysusers-log" >/dev/null
grep -F "Creating user 'poweracorn-automation'" "$scratch/sysusers-log" >/dev/null
grep -F "Creating group 'poweracorn-ipc'" "$scratch/sysusers-log" >/dev/null

grep -F "Creating user 'poweracorn-mail'" "$scratch/sysusers-log" >/dev/null
grep -F "Creating group 'poweracorn-outbound'" "$scratch/sysusers-log" >/dev/null

expect_failure() {
    local expected=$1
    shift
    if "$@" >"$scratch/result" 2>&1; then
        echo "Unexpected success: $*" >&2
        exit 1
    fi
    grep -F "$expected" "$scratch/result" >/dev/null
}

export TEST_ARCH=amd64
bundle=poweracorn-linux-amd64.tar.gz
mkdir "$scratch/modified"
mkdir "$scratch/unpacked"
tar -xzf "$scratch/release/$bundle" -C "$scratch/unpacked"
printf 'tampered' >>"$scratch/unpacked/payload.tar"
tar -czf "$scratch/modified/$bundle" -C "$scratch/unpacked" payload.tar payload.sig
expect_failure 'The bundle signature does not match the trusted key' ./install-bundle.sh --verify-only "$scratch/modified" "$scratch/trusted.pem"

cp "$scratch/release/poweracorn-linux-arm64.tar.gz" "$scratch/modified/$bundle"
expect_failure 'Bundle architecture does not match' ./install-bundle.sh --verify-only "$scratch/modified" "$scratch/trusted.pem"

openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out "$scratch/untrusted-private.pem" 2>/dev/null
openssl pkey -in "$scratch/untrusted-private.pem" -pubout -out "$scratch/untrusted.pem"
expect_failure 'The bundle signature does not match the trusted key' ./install-bundle.sh --verify-only "$scratch/release" "$scratch/untrusted.pem"

TEST_ARCH=armhf expect_failure 'PowerAcorn requires 64-bit x86 or ARM Linux' ./install-bundle.sh --verify-only "$scratch/release" "$scratch/trusted.pem"
[[ ! -e "$TEST_SUDO_MARKER" ]]

# Simulate the host and effective UID, and replace only the service installation entry point.
export TEST_SYSTEMD_DIR="$scratch/systemd"
export TEST_INSTALL_ENTRY="$scratch/bin/install-entry"
export TEST_INSTALL_MARKER="$scratch/install-called"
mkdir "$TEST_SYSTEMD_DIR"
cat >"$TEST_INSTALL_ENTRY" <<'STUB'
#!/bin/bash
[[ -s "$1" && -x "$2" ]] || exit 1
if [[ $# == 3 && $3 == --password-stdin ]]; then
    source "$(dirname -- "$1")/deploy.sh"
    read_initial_password || exit 1
    [[ "$password" == '  fixture\value  ' ]] || exit 1
elif [[ $# != 2 ]]; then
    exit 1
fi
touch "$TEST_INSTALL_MARKER"
STUB
chmod +x "$TEST_INSTALL_ENTRY"
# Expand the test variables when the generated fixture runs.
# shellcheck disable=SC2016
sed -e 's|/run/systemd/system|"$TEST_SYSTEMD_DIR"|' \
    -e 's/\<EUID\>/TEST_EUID/g' \
    -e 's|/bin/bash "$stage/install-root.sh"|"$TEST_INSTALL_ENTRY" "$stage/install-root.sh"|' \
    install-bundle.sh >"$scratch/installer"

TEST_EUID=0 bash "$scratch/installer" --verify-only "$scratch/release" "$scratch/trusted.pem"
[[ ! -e "$TEST_INSTALL_MARKER" && ! -e "$TEST_SUDO_MARKER" ]]
TEST_EUID=0 expect_failure 'The bundle signature does not match the trusted key' \
    bash "$scratch/installer" "$scratch/release" "$scratch/untrusted.pem"
[[ ! -e "$TEST_INSTALL_MARKER" && ! -e "$TEST_SUDO_MARKER" ]]
TEST_EUID=1000 expect_failure 'Use --password-stdin in a root shell' \
    bash "$scratch/installer" --password-stdin "$scratch/release" "$scratch/trusted.pem" </dev/null
TEST_EUID=0 expect_failure 'Verification does not take a password' \
    bash "$scratch/installer" --password-stdin --verify-only "$scratch/release" "$scratch/trusted.pem" </dev/null
[[ ! -e "$TEST_INSTALL_MARKER" && ! -e "$TEST_SUDO_MARKER" ]]
TEST_EUID=0 bash "$scratch/installer" --password-stdin "$scratch/release" "$scratch/trusted.pem" \
    <<<'  fixture\value  ' >"$scratch/output" 2>&1
[[ -e "$TEST_INSTALL_MARKER" && ! -e "$TEST_SUDO_MARKER" ]]
if grep -Fq 'fixture' "$scratch/output"; then exit 1; fi
rm -- "$TEST_INSTALL_MARKER"
TEST_EUID=0 bash "$scratch/installer" "$scratch/release" "$scratch/trusted.pem"
[[ -e "$TEST_INSTALL_MARKER" && ! -e "$TEST_SUDO_MARKER" ]]
rm -- "$TEST_INSTALL_MARKER"
TEST_EUID=1000 bash "$scratch/installer" "$scratch/release" "$scratch/trusted.pem"
[[ -e "$TEST_INSTALL_MARKER" && -e "$TEST_SUDO_MARKER" ]]
