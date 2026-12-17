# Download a Baxter release

Each [GitHub release](https://github.com/fullerzz/bxtr/releases) attaches a `bxtr_<version>_<os>_<arch>.tar.gz` archive for Linux and macOS on `amd64` and `arm64`.
Each archive holds `bin/bxtr`, `README.md`, and `LICENSE`. `checksums.txt` lists the SHA-256 digest of every archive.

The Release workflow builds the archives in GitHub Actions and records signed build provenance for each archive and for the `bin/bxtr` inside it.
A release is signed if it attaches `bxtr_<version>.sigstore.json`.
v0.1.0 and v0.2.0 were published while the repository was private, where GitHub records no provenance. They have checksums but no provenance and no bundle.
The workflow never changes a published release, so they stay unsigned.

## Install with mise

[mise](https://mise.jdx.dev/) installs the latest release for your OS and CPU and puts `bxtr` on your `PATH`:

```sh
mise use -g github:fullerzz/bxtr
bxtr --version
```

To install one release, name it: `mise use -g github:fullerzz/bxtr@X.Y.Z`.
For a signed release, mise verifies the archive's GitHub attestation before it installs it.
To require the Release workflow as the signer and the release tag as the source, install by hand as the next sections describe.

## Install by hand

Each release's notes print the install commands that fit it. The sections below explain them.
The examples use the [GitHub CLI](https://cli.github.com/) and install the macOS Apple silicon build at `~/.local/bin/bxtr`.
Set the release and the archive first:

```sh
version=X.Y.Z
archive="bxtr_${version}_darwin_arm64"
```

### Install a signed release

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

### Install a checksum-only release

v0.1.0 and v0.2.0 have no attestation, so `gh attestation verify` fails for them.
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

### After installing

If a browser downloaded the archive on macOS, clear the quarantine flag with `xattr -d com.apple.quarantine ~/.local/bin/bxtr`.
Put `~/.local/bin` on your `PATH`, and keep it there for future sessions:

```sh
export PATH="$HOME/.local/bin:$PATH"
bxtr --version
```

`bxtr --version` prints the release you installed.
Then continue with [Install Leaf with Baxter](index.md#2-declare-leaf).

## Update an installed release

Run `bxtr --version` to check your installed version.
If mise installed Baxter, update it with mise:

```sh
mise upgrade --bump github:fullerzz/bxtr
```

`--bump` also moves a release you selected with `@X.Y.Z` to the newest one.
From v0.3.0, `bxtr self-update` leaves an executable that mise installed alone and prints this command.
Earlier versions replace it, and mise then reports the wrong version.

If you use v0.1.0, [install a published release](#install-by-hand) of v0.2.0 or later, or [build from source](#build-from-source).
The `self-update` command requires v0.2.0 or later.

Run `bxtr self-update --check` to check for a newer release without installing it.
To install the update, run the following command.

```sh
bxtr self-update
```

[`bxtr self-update`](commands.md#bxtr-self-update) downloads the latest release for your OS and CPU and replaces the running executable.
It checks the archive against `checksums.txt` and verifies the executable's provenance against the Release workflow at the release tag.

If the release lacks both a bundle and an attestation for the executable, Baxter warns you and accepts the checksum alone.

## Verify with the attestation bundle

Each signed release includes `bxtr_<version>.sigstore.json`, the attestation bundle.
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

## Build from source

You need Git and Go 1.27 or later.

```sh
git clone https://github.com/fullerzz/bxtr.git
cd bxtr
mkdir -p "$HOME/.local/bin"
go build -o "$HOME/.local/bin/bxtr" .
```

Put `~/.local/bin` on your `PATH`, and keep it there for future sessions.
`bxtr --version` prints the version Go derives from the Git checkout, or `dev`.
