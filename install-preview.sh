#!/bin/bash
set +x +v +a
set -euo pipefail
umask 077

# Optional. Paste a PAT between the quotes in your PRIVATE copy only.
# Run chmod 700 install-preview.sh before adding it. Never commit that copy.
unset PAT
PAT=''

fail() { printf '%s\n' "$*" >&2; exit 1; }
if (( $# > 1 )) || [[ $# == 1 && $1 != --verify-only && $1 != --password-stdin ]]; then
    fail 'Use bash install-preview.sh [--verify-only | --password-stdin]'
fi
for tool in curl uname getconf openssl sha256sum awk sort wc tar gzip; do
    command -v "$tool" >/dev/null || fail "Install $tool before running this script."
done
# BEGIN shared architecture
[[ $(getconf LONG_BIT) == 64 ]] || fail 'PowerAcorn needs a 64-bit Linux installation.'
case "$(uname -m)" in
    x86_64|amd64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) fail 'PowerAcorn requires 64-bit x86 or ARM Linux.' ;;
esac
# END shared architecture

# Never send credentials in URLs, command arguments or the installer environment.
token_file=${HOME:-}/.config/poweracorn/github-token
if [[ -n "$PAT" ]]; then
    script=${BASH_SOURCE[0]}
    [[ -f "$script" && ! -L "$script" && -O "$script" && $(stat -c %a -- "$script") =~ ^[4567]00$ ]] ||
        fail 'Keep your copy private. Run chmod 700 install-preview.sh as its owner.'
elif [[ -n ${HOME:-} && ( -e "$token_file" || -L "$token_file" ) ]]; then
    [[ -f "$token_file" && ! -L "$token_file" && -O "$token_file" ]] ||
        fail "Use a regular token file owned by your user at $token_file."
    [[ $(stat -c %a -- "$token_file") =~ ^[46]00$ ]] || fail "Run chmod 600 '$token_file' first."
    PAT=$(<"$token_file")
elif [[ ${1:-} == --password-stdin || ! -t 0 ]]; then
    fail 'Set PAT in your private script, use a private token file or run interactively.'
else
    read -rsp 'GitHub token for PowerAcorn: ' PAT
    printf '\n'
fi
[[ "$PAT" =~ ^[a-zA-Z0-9_]+$ ]] || fail 'Check the token for spaces or extra lines.'

stage=$(mktemp -d)
trap 'rm -rf -- "$stage"' EXIT
api=https://api.github.com/repos/JustASquirrelinAround/PowerAcorn/releases
download() {
    printf 'Authorization: Bearer %s\n' "$PAT" |
        curl -q --fail --silent --show-error --proto '=https' --proto-redir '=https' \
            --location --max-time 180 --header @- --header "Accept: $3" \
            --output "$stage/$2" "$api$1" ||
        fail "Could not fetch $2. Check your GitHub token and access to the PowerAcorn release."
}

# BEGIN shared discovery
# The GitHub latest endpoint excludes drafts. Parse each page structurally so
# nested author IDs, escaped quotes and release notes cannot supply asset IDs.
bundle="poweracorn-linux-$arch.tar.gz"
release_rows() {
    LC_ALL=C awk -v bundle="$bundle" '
    function invalid() {
        print "GitHub returned invalid release information." > "/dev/stderr"
        exit 1
    }
    # Keep JSON strings quoted. Only simple ASCII values leave the parser.
    function token(    start,c,s,rc) {
        for (;;) {
            if (pos > length(line)) {
                rc = (getline line)
                if (rc < 0) invalid()
                if (!rc) return ""
                pos = 1
                continue
            }
            if (substr(line,pos,1) !~ /[ \t\r]/) break
            pos++
        }
        start = pos
        c = substr(line,pos++,1)
        if (c ~ /[][{}:,]/) return c
        if (c == "\"") {
            while (pos <= length(line)) {
                c = substr(line,pos++,1)
                if (c == "\"") return substr(line,start,pos-start)
                if (c ~ /[[:cntrl:]]/) invalid()
                if (c == "\\") {
                    c = substr(line,pos++,1)
                    if (c == "u") {
                        s = substr(line,pos,4)
                        if (length(s) != 4 || s ~ /[^a-fA-F0-9]/) invalid()
                        pos += 4
                    } else if (c !~ /^["\\\/bfnrt]$/) invalid()
                }
            }
            invalid()
        }
        while (substr(line,pos,1) ~ /[a-z0-9.+E-]/) pos++
        s = substr(line,start,pos-start)
        if (s !~ /^(true|false|null|-?(0|[1-9][0-9]*)(\.[0-9]+)?([Ee][+-]?[0-9]+)?)$/) invalid()
        return s
    }
    function asset(    name) {
        name = item["\"name\""]
        if (!(name in wanted)) return
        if (++seen[name] != 1 || item["\"state\""] != "\"uploaded\"") ids[name] = "missing"
        else if (item["\"id\""] !~ /^[1-9][0-9]*$/) ids[name] = "invalid"
        else ids[name] = item["\"id\""]
    }
    function row(    tag,draft,pre,stamp,id,i) {
        tag = rel["\"tag_name\""]
        draft = rel["\"draft\""]
        pre = rel["\"prerelease\""]
        stamp = rel[draft == "true" ? "\"created_at\"" : "\"published_at\""]
        id = rel["\"id\""]
        if (tag !~ /^"[A-Za-z0-9._+-]+"$/ || length(tag) > 130 ||
            draft !~ /^(true|false)$/ || pre !~ /^(true|false)$/ ||
            stamp !~ /^"[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]T[0-9][0-9]:[0-9][0-9]:[0-9][0-9]Z"$/ ||
            id !~ /^[1-9][0-9]*$/) invalid()
        printf "%s %s %s %s", stamp, id, substr(tag,2,length(tag)-2),
            (draft == "true" ? "draft" : pre == "true" ? "prerelease" : "release")
        for (i=1; i<=4; i++) printf " %s", (names[i] in ids ? ids[names[i]] : "missing")
        print ""
    }
    # Ignore unrelated fields while still validating balanced objects and arrays.
    function value(scope,t,depth,    obj,end,key,child) {
        if (depth > 48 || t == "" || t ~ /^[]}:,]$/) invalid()
        if ((scope == "page" || scope == "assets") && t != "[") invalid()
        if ((scope == "release" || scope == "asset") && t != "{") invalid()
        if (t != "[" && t != "{") return
        obj = (t == "{")
        end = obj ? "}" : "]"
        if (scope == "release") { delete rel; delete ids; delete seen }
        if (scope == "asset") delete item
        t = token()
        if (t != end) {
            for (;;) {
                if (obj) {
                    if (substr(t,1,1) != "\"" || token() != ":") invalid()
                    key = t
                    t = token()
                    if (scope == "release") {
                        if (key in rel) invalid()
                        rel[key] = t
                    } else if (scope == "asset") {
                        if (key in item) invalid()
                        item[key] = t
                    }
                }
                child = ""
                if (scope == "page") child = "release"
                if (scope == "release" && key == "\"assets\"") child = "assets"
                if (scope == "assets") child = "asset"
                value(child,t,depth+1)
                t = token()
                if (t == end) break
                if (t != ",") invalid()
                t = token()
            }
        }
        if (scope == "asset") asset()
        if (scope == "release") row()
    }
    BEGIN {
        pos = 1
        split("SHA256SUMS SHA256SUMS.sig install-bundle.sh " bundle, names, " ")
        for (i=1; i<=4; i++) {
            names[i] = "\"" names[i] "\""
            wanted[names[i]] = 1
        }
        value("page",token(),0)
        if (token() != "") invalid()
    }' "$1"
}

printf 'Checking PowerAcorn releases…\n'
for ((page=1; ; page++)); do
    download "?per_page=100&page=$page" page.json application/vnd.github+json
    release_rows "$stage/page.json" >"$stage/rows"
    cat "$stage/rows" >>"$stage/releases"
    (( $(wc -l <"$stage/rows") == 100 )) || break
done
# END shared discovery
[[ -s "$stage/releases" ]] || fail 'No PowerAcorn releases are visible. Check whether your account can access drafts.'
LC_ALL=C sort -k1,1r -k2,2nr "$stage/releases" >"$stage/sorted"
minimum_build=6
# BEGIN shared verification
read -r _ _ tag kind sums signature installer archive <"$stage/sorted"
for id in "$sums" "$signature" "$installer" "$archive"; do
    [[ "$id" != missing ]] || fail "$tag needs exactly one completed upload of each required file. Try again later."
    [[ "$id" =~ ^[1-9][0-9]*$ ]] || fail 'Invalid GitHub release asset ID.'
done
printf 'Downloading PowerAcorn %s (%s) for %s…\n' "$tag" "$kind" "$arch"

# Trust the same preview signer across builds. Never take the trust anchor
# from the GitHub response or run a script before checking its signed digest.
cat >"$stage/trusted.pem" <<'KEY'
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
download "/assets/$sums" SHA256SUMS application/octet-stream
download "/assets/$signature" SHA256SUMS.sig application/octet-stream
openssl dgst -sha256 -verify "$stage/trusted.pem" -signature "$stage/SHA256SUMS.sig" "$stage/SHA256SUMS" >/dev/null ||
    fail 'Untrusted PowerAcorn release signature. Nothing was installed.'

verified_download() {
    local expected
    expected=$(awk -v name="$2" '$2 == name { print $1 }' "$stage/SHA256SUMS")
    [[ "$expected" =~ ^[a-f0-9]{64}$ ]] || fail "Missing or ambiguous signed checksum for $2."
    download "/assets/$1" "$2" application/octet-stream
    printf '%s  %s\n' "$expected" "$stage/$2" | sha256sum --check --status ||
        fail "Verification failed for $2. Nothing was installed."
}
verified_download "$installer" install-bundle.sh
verified_download "$archive" "$bundle"
# Enforce the floor before executing even a correctly signed older installer.
tar -xOzf "$stage/$bundle" --occurrence=1 -- payload.tar >"$stage/checked.tar"
tar -xOf "$stage/checked.tar" --occurrence=1 -- release >"$stage/release"
rm -f "$stage/checked.tar"
read -r generation _ <"$stage/release"
if [[ ! $generation =~ ^[1-9][0-9]{0,8}$ ]] || (( generation < minimum_build )); then
    fail 'This release is too old. Nothing was installed.'
fi
# END shared verification
unset PAT
bash "$stage/install-bundle.sh" "$@"
