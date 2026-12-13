# Download a Baxter release

Each [GitHub release](https://github.com/fullerzz/bxtr/releases) attaches a `bxtr_<version>_<os>_<arch>.tar.gz` archive for Linux and macOS on `amd64` and `arm64`.
Each archive holds `bin/bxtr`, `README.md`, and `LICENSE`. `checksums.txt` lists the SHA-256 digest of every archive.

The Release workflow builds the archives in GitHub Actions and records signed build provenance for each archive and for the `bin/bxtr` inside it.
GitHub records provenance only while the repository is public, so a release from a private repository has checksums but no provenance and no bundle.
The workflow never changes a published release, so only a new tag gets a signed one.

Each release's notes print the install commands that fit it. The sections below explain them.
A release is signed if it attaches `bxtr_<version>.sigstore.json`.

The examples use the [GitHub CLI](https://cli.github.com/) and install the macOS Apple silicon build at `~/.local/bin/bxtr`.
Set the release and the archive first:

```sh
version=X.Y.Z
archive="bxtr_${version}_darwin_arm64"
```

## Install a signed release

```sh
signer=fullerzz/bxtr/.github/workflows/release.yml
gh release download "v${version}" --repo fullerzz/bxtr \
  --pattern "${archive}.tar.gz" &&
  gh attestation verify "${archive}.tar.gz" --repo fullerzz/bxtr \
    --signer-workflow "$signer" --source-ref "refs/tags/v${version}" &&
  tar -xzf "${archive}.tar.gz" &&
  gh attestation verify "${archive}/bin/bxtr" --repo fullerzz/bxtr \
    --signer-workflow "$signer" --source-ref "refs/tags/v${version}" &&
  mkdir -p "$HOME/.local/bin" &&
  install -m 755 "${archive}/bin/bxtr" "$HOME/.local/bin/bxtr"
```

Each command runs only if the one before it succeeds, so an archive that fails verification is never extracted.
`--signer-workflow` accepts only provenance signed by the Release workflow, not by another workflow in the repository.
`--source-ref` accepts only provenance from the tag you downloaded, not from another release.

## Install a checksum-only release

A release made while the repository was private has no attestation, so `gh attestation verify` fails for it.
Check its archive against `checksums.txt` instead:

```sh
gh release download "v${version}" --repo fullerzz/bxtr \
  --pattern "${archive}.tar.gz" --pattern checksums.txt &&
  shasum -a 256 --check --ignore-missing checksums.txt &&
  tar -xzf "${archive}.tar.gz" &&
  mkdir -p "$HOME/.local/bin" &&
  install -m 755 "${archive}/bin/bxtr" "$HOME/.local/bin/bxtr"
```

A matching checksum shows that the archive downloaded intact. It doesn't show which workflow built it.

## After installing

If a browser downloaded the archive on macOS, clear the quarantine flag with `xattr -d com.apple.quarantine ~/.local/bin/bxtr`.
Put `~/.local/bin` on your `PATH`, and keep it there for future sessions:

```sh
export PATH="$HOME/.local/bin:$PATH"
bxtr --version
```

`bxtr --version` prints the release you installed.
Then continue with [Install Leaf with Baxter](index.md#2-declare-leaf).

## Update an installed release

```sh
bxtr self-update
```

[`bxtr self-update`](commands.md#bxtr-self-update) downloads the latest release for your OS and CPU and replaces the running executable.
It makes the same checks as the commands above: the archive against `checksums.txt`, and the executable against the Release workflow's provenance at the release tag.
Run `bxtr self-update --check` to see whether a newer release exists.

For a checksum-only release, which attaches no bundle, Baxter prints a warning and installs on the checksum. For a private repository, set `GH_TOKEN` or `GITHUB_TOKEN` first.

## Verify with the attestation bundle

Each release also attaches `bxtr_<version>.sigstore.json`, the signed attestation bundle.
Pass it with `--bundle` to verify a signed release without fetching attestations from GitHub.

```sh
gh release download "v${version}" --repo fullerzz/bxtr \
  --pattern "bxtr_${version}.sigstore.json" &&
  gh attestation verify "${archive}.tar.gz" --repo fullerzz/bxtr \
    --signer-workflow "$signer" --source-ref "refs/tags/v${version}" \
    --bundle "bxtr_${version}.sigstore.json"
```

`gh` still fetches Sigstore's trusted root.
To verify on a machine with no network, save the root while online with `gh attestation trusted-root > trusted_root.jsonl`.
Copy it over with the archive and the bundle, then add `--custom-trusted-root trusted_root.jsonl`.
