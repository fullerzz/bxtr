# ![Baxter](assets/baxter-banner.png)

`bxtr` installs Lua modules and one-shot scripts for Rex from public GitHub repositories on macOS and Linux.
Baxter records the Git commits in `plugins.lock.json` so you can restore them on another machine.

## Get started

Follow [Install Leaf with Baxter](docs/index.md) to build `bxtr`, connect Rex, and verify the installation.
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

| Goal | Guide |
| --- | --- |
| Add, update, or remove a plugin | [Manage plugins](docs/manage.md) |
| Require a signed release | [Verify a release binary](docs/attestations.md) |
| Set up a second machine | [Restore plugins](docs/restore.md) |
| Fix an installation error | [Troubleshoot an installation](docs/troubleshooting.md) |
| Look up a setting or command | [Plugin declarations](docs/plugins.md), [commands](docs/commands.md), and [files](docs/files.md) |
| Understand what changes on reload | [How activation works](docs/activation.md) |

## Development

Run `mise install` to install the pinned development tools.

| Command | Result |
| --- | --- |
| `mise exec -- just check` | Checks formatting, runs the linter and race tests, and builds `bin/bxtr`. |
| `just fmt` | Formats the Go source files. |
| `just acceptance` | Tests Leaf on a disposable server. Requires Rex on `PATH`. |
| `mise exec -- prek install` | Enables the Git hooks. |
| `mise exec -- prek run --all-files` | Runs the hooks on all files. |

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
