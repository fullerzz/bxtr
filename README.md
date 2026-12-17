# ![Baxter](assets/baxter-banner.png)

`bxtr` installs Lua modules and one-shot scripts for Rex from public GitHub repositories on macOS and Linux.
Baxter records the Git commits in `plugins.lock.json` so you can restore them on another machine.

## Get started

Follow [Install Leaf with Baxter](docs/index.md) to install `bxtr`, connect Rex, and verify the installation.
The tutorial uses this `plugins.lua` file.

```lua
return {
	{
		source = "DeepanshuMishraa/leaf",
		tag = "v0.21.0",
		module = "lua/leaf/init.lua",
		tools = { leaf = "github:DeepanshuMishraa/leaf@0.21.0" },
		setup = function(plugin, ctx)
			plugin.setup({ bin = { ctx.tools.leaf } })
		end,
	},
}
```

## Documentation

Baxter v0.2.0 adds shell completion, `add`, `remove`, `doctor`, and `self-update`. The `update` command gains `--check` and `--latest`.
If you use v0.1.0, [upgrade Baxter manually](docs/download.md#update-an-installed-release).

| Goal | Guide |
| --- | --- |
| Add, update, or remove a plugin | [Manage plugins](docs/manage.md) |
| Check an installation | [`bxtr doctor`](docs/commands.md#bxtr-doctor) |
| Update Baxter | [`bxtr self-update`](docs/commands.md#bxtr-self-update) |
| Enable Tab completion | [Set up shell completions](docs/commands.md#bxtr-completion) |
| Install a signed Baxter build | [Download a Baxter release](docs/download.md) |
| Require a signed release | [Verify a release binary](docs/attestations.md) |
| Set up a second machine | [Restore plugins](docs/restore.md) |
| Fix an installation error | [Troubleshoot an installation](docs/troubleshooting.md) |
| Look up a setting or command | [Plugin declarations](docs/plugins.md), [commands](docs/commands.md), and [files](docs/files.md) |
| Understand what changes on reload | [How activation works](docs/activation.md) |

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
