#!/bin/bash
# Exercise the public and private release helpers with disposable keys and no live services.
set -euo pipefail
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.."
scratch=$(mktemp -d)
trap 'rm -rf -- "$scratch"' EXIT
export HOME="$scratch/home" TMPDIR="$scratch/tmp" PATH="$scratch/bin:$PATH"
mkdir -p "$HOME/.config/poweracorn" "$TMPDIR" "$scratch/bin"
file=$HOME/.config/poweracorn/github-token
printf 'test_only\n' >"$file"
chmod 600 "$file"

cat >"$scratch/bin/uname" <<'EOF'
#!/bin/bash
[[ $1 == -m ]] && echo "${TEST_MACHINE:-$TEST_ARCH}"
EOF
cat >"$scratch/bin/curl" <<'EOF'
#!/bin/bash
set -eu
[[ "$*" != *test_only* && ! -v PAT && "$1" == -q ]]
if [[ ${PUBLIC_TEST:-} == yes ]]; then
    [[ "$*" != *Authorization* && "$*" != *'@-'* && "$*" == *'--proto =https --proto-redir =https'* ]]
else
    [[ $(cat) == 'Authorization: Bearer test_only' ]]
fi
while [[ $1 != --output ]]; do shift; done
base='https://api.github.com/repos/JustASquirrelinAround/PowerAcorn/releases'
case "$3" in
    "$base?per_page=100&page=1") name=list ;;
    "$base?per_page=100&page=2") name=next ;;
    "$base/assets/201") name=SHA256SUMS ;;
    "$base/assets/202") name=SHA256SUMS.sig ;;
    "$base/assets/203") name=install-bundle.sh ;;
    "$base/assets/204") name=poweracorn-linux-amd64.tar.gz ;;
    "$base/assets/205") name=poweracorn-linux-arm64.tar.gz ;;
    *) exit 1 ;;
esac
cp "$HOME/$name" "$2"
EOF
chmod +x "$scratch/bin/"*
cat >"$HOME/install-bundle.sh" <<'EOF'
#!/bin/bash
set -eu
[[ ! -v PAT && -s "$(dirname "$0")/poweracorn-linux-$TEST_ARCH.tar.gz" ]]
if [[ $# == 0 ]]; then
    [[ ${PUBLIC_TEST:-} == yes ]]
    echo 'Default install or update'
elif [[ "$1" == --password-stdin ]]; then
    [[ $(cat) == stdin_fixture ]]
else
    [[ "$1" == --verify-only ]]
fi
echo 'Test installer called'
EOF

# Substitute only the test signer. A release cannot replace the trusted key.
sed -n '/^-----BEGIN PUBLIC KEY-----$/,/^-----END PUBLIC KEY-----$/p' install-preview.sh |
    cmp - packaging/preview/public.pem
openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out "$scratch/key" 2>/dev/null
openssl pkey -in "$scratch/key" -pubout -out "$scratch/public.pem"
sed -e "/^-----BEGIN PUBLIC KEY-----$/r $scratch/public.pem" \
    -e '/^-----BEGIN PUBLIC KEY-----$/,/^-----END PUBLIC KEY-----$/d' install-preview.sh >"$scratch/helper"
sign_fixture() (
    cd "$HOME"
    echo "$1 fixture" >release
    for arch in amd64 arm64; do
        echo "$arch" >architecture
        tar -cf payload.tar release architecture
        tar -czf "poweracorn-linux-$arch.tar.gz" payload.tar
    done
    sha256sum install-bundle.sh poweracorn-linux-*.tar.gz >SHA256SUMS
    openssl dgst -sha256 -sign "$scratch/key" -out SHA256SUMS.sig SHA256SUMS
)
sign_fixture 6
(
    cd "$HOME"
    python3 -IS - <<'PY'
import json
from pathlib import Path

names = ['SHA256SUMS', 'SHA256SUMS.sig', 'install-bundle.sh', 'poweracorn-linux-amd64.tar.gz',
         'poweracorn-linux-arm64.tar.gz']
assets = [dict(name=n, id=i, state='uploaded', url='https://example.invalid') for i,n in enumerate(names,201)]
draft = dict(id=25, tag_name='v4', draft=True, prerelease=True,
             author=dict(id=9999, name='test'), reactions={'+1': 2},
             body='A "quoted" title, braces }], and a fake asset 🔋\n' + json.dumps(assets[0]), created_at='2026-03-01T12:00:00Z',
             published_at=None, assets=[dict(a, uploader=dict(id=1000)) for a in assets[::-1]])
old = dict(draft, id=20, tag_name='v3', draft=False, prerelease=False,
           published_at='2026-01-01T00:00:00Z', assets=[])
stable = dict(old, id=26, tag_name='v5', published_at='2026-04-01T00:00:00Z', assets=assets)
beta = dict(stable, tag_name='v0.1.0-preview.26', prerelease=True)
later = dict(beta, tag_name='v0.1.0-preview.27', published_at='2026-05-01T00:00:00Z')
public = dict(old, tag_name='v1.0.0', assets=assets)
hidden = dict(draft, tag_name='v2.0.0', created_at='2026-06-01T00:00:00Z')
for name, rows in {
    'beta': [hidden, beta, dict(old,tag_name='v0.1.0-preview.25',prerelease=True)],
    'public': [later, public, hidden],
    'only-draft': [hidden], 'mismatch': [later],
    'incomplete': [beta, dict(later,assets=[])],
    'first': [old, draft], 'stable': [stable, dict(draft,assets=[])],
    'pages': [dict(old,id=i) for i in range(1,101)], 'next': [dict(stable,prerelease=True)],
    'same-time': [dict(stable, id=24, published_at=draft['created_at'], assets=[]), draft],
    'empty': [], 'missing': [dict(draft, assets=assets[:3]), old],
    'duplicate': [dict(draft, assets=assets+assets)],
    'bad-id': [dict(draft, assets=[dict(assets[0], id='../../outside'), *assets[1:]])],
    'pending': [dict(draft, assets=[dict(assets[0], state='new'), *assets[1:]])],
}.items():
    Path(name).write_text(json.dumps(rows, indent=2 if name == 'first' else None))
Path('truncated').write_text(json.dumps([draft])[:-1])
Path('trailing').write_text(json.dumps([draft]) + ' extra')
Path('nested').write_text('[' * 60 + ']' * 60)
Path('bad-tag').write_text(json.dumps([dict(draft, tag_name='bad\nvalue')]))
PY
)
# The target host needs no JSON tools. Only the fixture generator above uses Python.
for tool in bash getconf awk sort wc sha256sum openssl mktemp stat cat cp rm dirname tar gzip; do
    ln -s "$(command -v "$tool")" "$scratch/bin/$tool"
done
helper=$scratch/helper
expect_success() {
    PATH="$scratch/bin" TEST_ARCH=$1 bash "$helper" "${3:---verify-only}" >"$scratch/result"
    grep -Fq "$2" "$scratch/result"
    grep -q 'Test installer called' "$scratch/result"
    [[ -z $(ls -A "$TMPDIR") ]]
}
expect_failure() {
    if PATH="$scratch/bin" TEST_ARCH=amd64 bash "$helper" --verify-only >"$scratch/result" 2>&1; then exit 1; fi
    grep -q "$1" "$scratch/result"
    ! grep -qE 'Test installer called|test_only' "$scratch/result" || exit 1
    [[ -z $(ls -A "$TMPDIR") ]]
}
cp "$HOME/first" "$HOME/list"
expect_success amd64 'v4 (draft)'
expect_success arm64 'v4 (draft)'
cp "$HOME/same-time" "$HOME/list"
expect_success amd64 'v4 (draft)'
cp "$HOME/stable" "$HOME/list"
expect_success amd64 'v5 (release)'
cp "$HOME/pages" "$HOME/list"
expect_success arm64 'v5 (prerelease)'
for input in truncated trailing nested bad-tag; do
    cp "$HOME/$input" "$HOME/list"
    expect_failure 'invalid release information'
done
for input in missing duplicate pending; do
    cp "$HOME/$input" "$HOME/list"
    expect_failure 'exactly one completed'
done
cp "$HOME/bad-id" "$HOME/list"
expect_failure 'asset ID'
cp "$HOME/empty" "$HOME/list"
expect_failure 'No PowerAcorn releases'
cp "$HOME/first" "$HOME/list"
chmod 644 "$file"
expect_failure 'chmod 600'
chmod 600 "$file"
printf 'extra line\n' >>"$file"
expect_failure 'extra lines'
# An inline PAT takes precedence. The password stream remains available.
sed "s/^PAT=''$/PAT='test_only'/" "$helper" >"$scratch/inline"
helper=$scratch/inline
chmod 755 "$helper"
expect_failure 'chmod 700'
chmod 700 "$helper"
expect_success amd64 'v4 (draft)' --password-stdin <<<stdin_fixture
(
    cd "$HOME"
    echo "5 fixture" >release
    tar -cf payload.tar release
    tar -czf poweracorn-linux-amd64.tar.gz payload.tar
    sha256sum install-bundle.sh poweracorn-linux-*.tar.gz >SHA256SUMS
    openssl dgst -sha256 -sign "$scratch/key" -out SHA256SUMS.sig SHA256SUMS
)
expect_failure 'release is too old'
echo corrupt >>"$HOME/poweracorn-linux-amd64.tar.gz"
expect_failure 'Verification failed for poweracorn-linux-amd64'
echo '# changed' >>"$HOME/install-bundle.sh"
expect_failure 'Verification failed for install-bundle'
echo changed >>"$HOME/SHA256SUMS"
expect_failure 'Untrusted PowerAcorn release signature'

# The piped public installer must ignore local credentials and never use a
# draft, an incomplete newer release, or an archive from another preview.
(
    export PUBLIC_TEST=yes
    packaging/public-installer.sh >"$scratch/public"
    bash -n "$scratch/public"
    if grep -Eq 'PAT|github-token|Authorization' "$scratch/public"; then exit 1; fi
    sed -n '/^-----BEGIN PUBLIC KEY-----$/,/^-----END PUBLIC KEY-----$/p' "$scratch/public" |
        cmp - packaging/preview/public.pem
    helper="$scratch/public-test"
    sed -e "/^-----BEGIN PUBLIC KEY-----$/r $scratch/public.pem" \
        -e '/^-----BEGIN PUBLIC KEY-----$/,/^-----END PUBLIC KEY-----$/d' "$scratch/public" >"$helper"
    cp "$HOME/beta" "$HOME/list"
    sign_fixture 25
    expect_failure 'release is too old'
    sign_fixture 26
    TEST_MACHINE=x86_64 expect_success amd64 'v0.1.0-preview.26 (prerelease)'
    TEST_MACHINE=aarch64 expect_success arm64 'v0.1.0-preview.26 (prerelease)'
    PATH="$scratch/bin" TEST_ARCH=amd64 bash <"$helper" >"$scratch/result"
    grep -q 'Default install or update' "$scratch/result"
    cp "$HOME/public" "$HOME/list"
    expect_success amd64 'v1.0.0 (release)'
    cp "$HOME/only-draft" "$HOME/list"
    expect_failure 'No public PowerAcorn release'
    cp "$HOME/incomplete" "$HOME/list"
    expect_failure 'exactly one completed'
    cp "$HOME/mismatch" "$HOME/list"
    expect_failure 'does not match the selected release'
    cp "$HOME/beta" "$HOME/list"
    echo corrupt >>"$HOME/poweracorn-linux-amd64.tar.gz"
    expect_failure 'Verification failed for poweracorn-linux-amd64'
    echo corrupt >>"$HOME/install-bundle.sh"
    expect_failure 'Verification failed for install-bundle'
    echo corrupt >>"$HOME/SHA256SUMS"
    expect_failure 'Untrusted PowerAcorn release signature'
)

# Repeat the real handoff, replacing only the network and the trust anchor.
if [[ $# == 2 ]]; then
    echo test_only >"$file"
    cp "$1"/poweracorn-linux-*.tar.gz "$HOME/"
    if packaging/release-installer.sh v99.99.99 "$1" >/dev/null 2>&1; then exit 1; fi
    packaging/release-installer.sh "v$(packaging/version.sh)" "$1" >"$HOME/install-bundle.sh"
    cp "$HOME/stable" "$HOME/list"
    key=$(realpath "$2")
    (
        cd "$HOME"
        sha256sum install-bundle.sh poweracorn-linux-*.tar.gz > SHA256SUMS
        openssl dgst -sha256 -sign "$key" -out SHA256SUMS.sig SHA256SUMS
    )
    sed -e "/^-----BEGIN PUBLIC KEY-----$/r $1/signatures/public.pem" \
        -e '/^-----BEGIN PUBLIC KEY-----$/,/^-----END PUBLIC KEY-----$/d' install-preview.sh >"$scratch/real-helper"
    for arch in amd64 arm64; do
        TEST_ARCH=$arch bash "$scratch/real-helper" --verify-only >"$scratch/result"
        grep -F "PowerAcorn build $(cat packaging/sequence) ($(git rev-parse HEAD))" "$scratch/result"
    done
fi
