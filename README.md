# ![Baxter](assets/baxter-banner.png)

Baxter (`bxtr`) manages Lua plugins and one-shot scripts for Rex on macOS and Linux.
Add a public GitHub repository once. Baxter records the exact Git commit, builds a loader, and asks Rex to validate the configuration before switching to it.

[Get started](docs/getting-started.md) · [Documentation](docs/index.md) · [Commands](docs/commands.md) · [Releases](https://github.com/fullerzz/bxtr/releases)

## Preview an update

Suppose you pin a tabs plugin to a release and follow the `main` branch of a layout script.
Here's what Baxter reports for two example repositories.

```console
$ bxtr list
example/rex-tabs v1.2.0
example/rex-layouts 11addb1

$ bxtr update --check
example/rex-tabs: v1.3.0 is available (declared: v1.2.0)
example/rex-layouts: up to date
Run bxtr update --latest to move to 1 newer release(s).
```

After reviewing the release, you can update just the tabs plugin with `bxtr update --latest example/rex-tabs --reload`.
Baxter checks that the running Rex server loaded the new configuration.
The layout script stays at `11addb1`.

Commit `plugins.lua` and `plugins.lock.json` together in your dotfiles.
On [another machine](docs/restore.md), `bxtr sync` restores those commits even if `main` has moved.

## Install Baxter

With [mise](https://mise.jdx.dev/) active, run these commands.

```sh
mise use -g github:fullerzz/bxtr
bxtr init
```

Paste the line that `bxtr init` prints into the Rex configuration file it names.
[Add your first plugin](docs/getting-started.md#add-your-first-plugin) before you reload Rex.
You can also [install a release by hand](docs/download.md#install-by-hand) or [build from source](docs/download.md#build-from-source).

## Working with Baxter

| Task | Command |
| --- | --- |
| [Add a plugin](docs/manage.md#add-a-plugin) | `bxtr add OWNER/REPO` |
| [Apply edits and confirm the reload](docs/activation.md) | `bxtr sync --reload` |
| [Run a script on demand](docs/manage.md#run-a-one-shot-script) | `bxtr run OWNER/REPO SCRIPT` |
| [Install declared tools and check configured signers](docs/attestations.md) | `bxtr tools install` |
| [Diagnose a configuration or server mismatch](docs/troubleshooting.md) | `bxtr doctor` |
| [Remove a plugin](docs/manage.md#remove-a-plugin) | `bxtr remove OWNER/REPO --reload` |

See the [plugin declaration reference](docs/plugins.md) for Lua options, [shell completion](docs/commands.md#bxtr-completion) for interactive use, and [upgrade instructions](docs/download.md#update-an-installed-release) for Baxter itself.

## Development

Run `mise install` to install the pinned development tools.

| Command | Result |
| --- | --- |
| `mise exec -- just check` | Checks formatting, runs golangci-lint and jactionlint, race tests, and release workflow test, and builds `bin/bxtr`. |
| `just fmt` | Formats the Go source files. |
| `just acceptance` | Tests Leaf on a disposable server. Requires Rex on `PATH`. |
| `mise exec -- prek install` | Enables the Git hooks. |
| `mise exec -- prek run --all-files` | Runs the hooks on all files. |

### Releases

To cut a release from a clean, up-to-date `main`, set `GITHUB_TOKEN` and run `just release vX.Y.Z`.
Preview its changelog first with `just preview-changelog vX.Y.Z`.
The recipe runs `just check`, tags `main`, and writes [git-cliff](https://git-cliff.org/)'s changelog for the tag to `CHANGELOG.md`.
It commits that changelog after the tag, and pushes `main` and the tag together.
[`cliff.toml`](cliff.toml) groups the Conventional Commit subjects and adds pull request links and authors from GitHub.
If you push a tag yourself, the Changelog workflow commits the updated `CHANGELOG.md` to `main`.

A `vMAJOR.MINOR.PATCH` tag on a `main` commit, optionally with a `-PRERELEASE` suffix, starts the Release workflow.
To rerun it for a tag that has no release yet, start it on the tag: `gh workflow run release.yml --ref vX.Y.Z`.
The workflow refuses a tag that isn't on `main`, and it never changes a release that already exists.
It tests the tag and builds `bxtr_VERSION_OS_ARCH.tar.gz` for Linux and macOS on amd64 and arm64, with `checksums.txt`.
In a public repository, it attests each archive and the `bin/bxtr` inside it and attaches the signed bundle, `bxtr_VERSION.sigstore.json`.
A release cut while the repository was private stays unsigned. Tag a new version to get a signed one.
It then publishes the GitHub release, with the tag's changelog after the install instructions.
See [Download a Baxter release](docs/download.md) to verify the assets.
`just test-release-ref` checks the workflow and runs the install commands that its release notes print.

### Documentation site

The PNG images use Git LFS. If you cloned without Git LFS, install it and run `git lfs install` and `git lfs pull` before building the site.

Run `just serve-docs` to [preview the site locally](http://localhost:8000/bxtr/).
Use `just build-docs` for a clean, strict build in `site/`. Both recipes use the locked Zensical environment.

The Docs workflow builds pull requests and pushes to `main`. Publishing is off by default.
To publish from `main`, a maintainer must first confirm that the repository's plan supports Pages
and that the site's visibility is appropriate. A private repository can have a public site.

1. In **Settings → Pages**, select **GitHub Actions** as the source.
2. In **Settings → Secrets and variables → Actions → Variables**, set the repository variable `PUBLISH_DOCS` to `true`.
3. Run the **Docs** workflow on `main` or push to `main`, then check the [published site](https://fullerzz.github.io/bxtr/).
