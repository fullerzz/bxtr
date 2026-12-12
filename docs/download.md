# Download a Baxter release

Each [GitHub release](https://github.com/fullerzz/bxtr/releases) attaches a `bxtr_<version>_<os>_<arch>.tar.gz` archive for Linux and macOS on `amd64` and `arm64`.
Each archive holds `bin/bxtr`, `README.md`, and `LICENSE`. `checksums.txt` lists the SHA-256 digest of every archive.

The Release workflow builds the archives in GitHub Actions and records signed build provenance for each archive and for the `bin/bxtr` inside it.
GitHub records provenance only while the repository is public, so a release from a private repository has checksums but no provenance and no bundle.
The workflow never changes a published release, so only a new tag gets a signed one.

## Verify and install an archive

Use the [GitHub CLI](https://cli.github.com/). This example installs the macOS Apple silicon build at `~/.local/bin/bxtr`.

```sh
version=X.Y.Z
archive="bxtr_${version}_darwin_arm64"
signer=fullerzz/bxtr/.github/workflows/release.yml
gh release download "v${version}" --repo fullerzz/bxtr \
  --pattern "${archive}.tar.gz" &&
  gh attestation verify "${archive}.tar.gz" --repo fullerzz/bxtr \
    --signer-workflow "$signer" &&
  tar -xzf "${archive}.tar.gz" &&
  gh attestation verify "${archive}/bin/bxtr" --repo fullerzz/bxtr \
    --signer-workflow "$signer" &&
  mkdir -p "$HOME/.local/bin" &&
  install -m 755 "${archive}/bin/bxtr" "$HOME/.local/bin/bxtr"
```

Each command runs only if the one before it succeeds, so an archive that fails verification is never extracted.
`--signer-workflow` accepts only provenance signed by the Release workflow, not by another workflow in the repository.

If a browser downloaded the archive on macOS, clear the quarantine flag with `xattr -d com.apple.quarantine ~/.local/bin/bxtr`.
Run `bxtr --version` to confirm the release you installed.
Then continue with [Install Leaf with Baxter](index.md#2-declare-leaf).

## Verify with the attestation bundle

Each release also attaches `bxtr_<version>.sigstore.json`, the signed attestation bundle.
Pass it with `--bundle` to verify without fetching attestations from GitHub.

```sh
gh release download "v${version}" --repo fullerzz/bxtr \
  --pattern "bxtr_${version}.sigstore.json" &&
  gh attestation verify "${archive}.tar.gz" --repo fullerzz/bxtr \
    --signer-workflow "$signer" --bundle "bxtr_${version}.sigstore.json"
```

`gh` still fetches Sigstore's trusted root.
To verify on a machine with no network, save the root while online with `gh attestation trusted-root > trusted_root.jsonl`.
Copy it over with the archive and the bundle, then add `--custom-trusted-root trusted_root.jsonl`.
