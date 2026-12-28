# Build signed Linux install bundles

For a local demo, follow the [development guide](../README.md#run-the-demo). For an installation, use the [signed files attached to a release](https://github.com/JustASquirrelinAround/PowerAcorn/releases). The instructions below are for maintainers preparing those files.

Build from a trusted checkout on Linux with Go 1.27.5 or newer, OpenSSL and GNU tar. The checked-in web assets are embedded in each binary.

Use the project’s release private key. For a private test build, generate a dedicated signing key outside the checkout:

```sh
openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:3072 -aes-256-cbc -out /secure/poweracorn-signing.pem
openssl pkey -in /secure/poweracorn-signing.pem -pubout -out poweracorn-signing.pub.pem
packaging/build-bundles.sh /secure/poweracorn-signing.pem ../poweracorn-bundles
```

Build from a clean Git checkout with Git available and choose an output directory outside the checkout. Run `packaging/version.sh` to see the release version. It reads `packaging/version` and appends the build number from `packaging/sequence` only for versions ending in `-preview`. Local source builds default to `0.1.0-dev`. When Git metadata is available, the dashboard, `poweracorn version` and **Settings → About** show the first 12 characters of the source commit, followed by `.dirty` if Go reports local changes. Builds without metadata show the base version. The source commit precedes the archive and installer commits. Use the executable SHA-256 for byte-for-byte identification. A revision label provides no proof of authenticity.

The output directory must be new. It contains `poweracorn-linux-amd64.tar.gz`, `poweracorn-linux-arm64.tar.gz` with the signature included in each archive. Keep the private key with the signer. Distribute the public key and the standalone installer through a trusted channel. See [installation](INSTALL.md) for the target-device steps.

The build also emits `SHA256SUMS` and its detached signature `SHA256SUMS.sig`. In the output directory, verify both archives with a public key supplied over a trusted channel.

```sh
openssl dgst -sha256 -verify /trusted/poweracorn-signing.pub.pem -signature SHA256SUMS.sig SHA256SUMS &&
  sha256sum --check --strict SHA256SUMS
```

## Upgrade and signing policy

The installer checks the payload signature before using the signed release manifest. The manifest contains a positive generation from `packaging/sequence`, the source commit and the binary SHA-256. The preview installer also pins each outer archive before unpacking. Under the installation lock, root rejects lower generations and different builds at the same generation. A successful deployment atomically replaces `/etc/poweracorn-generation`. Keep this file when restoring application settings. This check applies to signed upgrades through this installer. Root can still run a source build or an old installer that lacks this check.

Use the same private signing key for successive previews and advance the generation before committing a new build source. Keep the key outside Git, build agents and published artifacts. The development public key’s DER SHA-256 is `868e9811e710b4439ba059f3edc80a8186803afe836869bce68797a65274c8e3`. Confirm the key over a trusted channel. An installer and checksum fetched from a compromised repository cannot establish trust. Production requires an owner-controlled signer, rotation procedure and authorized release.

## Publish a preview without committing archives

1. Start with a clean committed source tree. Run the signing command above outside CI. Verify the resulting signatures with an independently trusted key.
2. Copy the small contents of the resulting `signatures/` directory to `packaging/preview/`. Commit these files. The Signed preview workflow checks out the exact source revision, reassembles both payloads and verifies both signatures and the combined checksum list. A mismatch fails the build. CI needs no signing secret.
3. Obtain the ZIP from that Actions run within 90 days. Extract it in a new directory. With your own trusted copy of the installer and trusted public key, run `bash install-bundle.sh --verify-only . /trusted/preview.pem`. Remove `--verify-only` to install. Do not use a key from the download itself as the trust anchor.

Build archives stay outside the source tree. The source copy of `install-bundle.sh` is a template with a Preview 7 default. Generate a matching installer for every release. It prefers the matching archive beside the script. The private helper verifies the signed checksums for both files, checks for generation 6 or higher before invoking the installer and keeps the token out of that process. Older saved helpers lack this floor. Replace the helper from a trusted checkout to get the check.

For a new release, set the tag to match the signed source generation and render the installer from that checkout. For example, after building both archives, run the following before signing the final release checksum list.

```sh
dir=../poweracorn-bundles
packaging/release-installer.sh "v$(packaging/version.sh)" "$dir" >"$dir/install-bundle.sh"
bash "$dir/install-bundle.sh" --verify-only
```

The generator verifies the build checksums using the build output key. Confirm that key independently before signing anything. It embeds the hashes, key and minimum generation. No old Git revisions are rewritten.

Before signing, check `go version -m` on both Linux executables against [the third-party notices](../THIRD-PARTY-NOTICES.txt). Check the dashboard’s bundled JavaScript, CSS, icons and generated helpers as well. The npm lockfile also lists packages that never reach the browser. Keep those separate from the shipped components. Update versions and upstream license texts together, then include `LICENSE` and `THIRD-PARTY-NOTICES.txt` in the release.

## Test persistent remote shutdown

Upgrades from Build 11 onward preserve active switches. Turn them off before upgrading if the test environment must never send a shutdown request. Use the **Signed preview** Actions artifact for the matching source commit. The release helper continues to fetch published builds. On the test server, extract the ZIP to an empty directory and keep the installer and archives together. Verify the installer against a trusted copy, then run these commands from the extracted directory.

```sh
bash install-bundle.sh --verify-only
bash install-bundle.sh
```

The rendered installer pins the archive hashes and key. Upgrading from Build 10 or earlier leaves device shutdown off. Review [device shutdown](INSTALL.md#remote-device-shutdown) before enabling a device. The installer build number still prevents an accidental downgrade.

## Public installer

The release repository serves a standalone `install.sh` from its main branch. Generate it from a reviewed Dev checkout when the download logic or signing key changes. From the Dev root, with the PowerAcorn checkout next to it, run

```sh
packaging/public-installer.sh > ../PowerAcorn/install.sh
bash -n ../PowerAcorn/install.sh
tests/packaging/preview.sh
```

Review and commit the generated file in PowerAcorn. The generator shares release parsing and signed download verification with `install-preview.sh`. It omits token handling and never selects drafts. The GitHub releases list includes prereleases, which the GitHub latest-release endpoint skips. The installer prefers published stable releases, otherwise it chooses a published preview. This is the bootstrap installer. For installed systems use `poweracorn -up` to honor the choice in **Settings → About**.

## Stable release checklist

1. Rehearse with `tests/packaging/stable.sh`. It builds from the local commit in an isolated copy using disposable keys. It never publishes or changes the working version.
2. For an approved stable candidate set `packaging/version` to `1.0.0` and increment `packaging/sequence`. Commit both files. Check that `packaging/version.sh` prints exactly `1.0.0`. Both binaries, the component inventory and the installer use this version.
3. Run the [release checks](ROADMAP.md#release-gates) and the [signing and provenance steps](#build-32-and-later). Verify that the installer points to `v1.0.0`. Dev tags still use the signed build number.
4. With owner approval, publish the matching public tag as a stable release with the prerelease flag cleared. Verify the public installer and a beta-to-stable upgrade. Check that **Include beta versions** turns off and can be enabled again.

For later betas, use the next target version, for example `v1.0.1-preview.45` after `v1.0.0`, so the update sorts after the installed version. Publication time and then release ID determine the newest within each group.

The installer pins the signing key, verifies the checksum list and both selected files, and requires Build 26 or newer. A preview tag’s build number must match its signed generation. The existing signed installer verifies the payload and enforces the installed generation during deployment. Publishing a new version needs no change to the public command. After publication, run the [verification-only command](https://github.com/JustASquirrelinAround/PowerAcorn/blob/main/INSTALL.md#install-or-update-with-one-command) without credentials.

## Private GitHub release testing

Keep source and packaging tools in PowerAcorn-Dev. The draft targets a documentation commit in PowerAcorn. Only the installer, signed Linux archives, preview public key, notices and signed checksum files belong in the release. The script attached to the release uses the adjacent pinned archive first. It requires no private source checkout. The signed checksum list covers the installer and notices in addition to both unchanged archives and the public key.

After uploading a candidate, compare each release download with its original. The private helper in Dev resolves the latest visible release at runtime. Each release needs completed assets named `SHA256SUMS`, `SHA256SUMS.sig`, `install-bundle.sh` and `poweracorn-linux-{amd64,arm64}.tar.gz`. Sign the checksum file covering the installer and archives with the same trusted preview signer. No per-release edits to the helper are needed. A signer change requires a separately trusted helper update. Keep application source in Dev and publish only after owner approval.

## Build 32 and later

1. Run `make ui` after dependency changes. Review and commit both the embedded dashboard and `internal/buildinfo/dashboard.json`. Check the notices against the linked Go modules and the generated list. Commit the new sequence and source before signing.
2. Build and sign as above. Each architecture generates a CycloneDX 1.6 document. Packaging refuses to share one SBOM if they differ. Include `poweracorn.cdx.json` in the signed build list and in the final signed release checksums with both archives, installer, public key, license and notices. Use the exact file from the build output.
3. Push the signature commit to `work`. Confirm that `packaging/preview/source` identifies the clean signed source. Create the Dev tag on that source, before signing another release.

```sh
git tag "build-$(cat packaging/sequence)" "$(cat packaging/preview/source)"
git push origin "refs/tags/build-$(cat packaging/sequence)"
```

4. The Build provenance workflow rebuilds both archives, checks the signatures from `work` and attests the archives, shared SBOM and rendered installer. Wait for the checks. Verify the downloads with [the public instructions](https://github.com/JustASquirrelinAround/PowerAcorn/blob/main/INSTALL.md#verify-build-provenance). Keep the Dev tag separate from the public release tag.
5. Keep Dev's default branch current with tested release commits. Dependabot reads its file and opens security fixes against the default branch. Weekly version updates target `work`. Review security fixes on both branches before cutting the next release.
