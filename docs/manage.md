# Manage plugins

## Add a plugin

Review the repository before you add it. Plugin code runs with Rex's permissions.
If this is your first plugin, [connect Rex to Baxter](getting-started.md#connect-rex) first.
If Rex is stopped, omit `--reload`.

```sh
bxtr add OWNER/REPO --reload
```

Baxter selects the highest stable release tag. If none exists, Baxter tracks the default branch.
For automatic module detection, the repository must have exactly one match for `init.lua` or `lua/*/init.lua`.
Use the [flags of `bxtr add`](commands.md#bxtr-add) to select another revision, module, script, or tool.

If the module needs options, add a [`setup` function](plugins.md#modules-and-scripts) to the new entry in `plugins.lua` and run `bxtr sync --reload`.
For complete examples with executables, see [Configure Leaf](leaf.md) and [Verify the Sesh executable](attestations.md).

### Add an entry by hand

Use these steps to choose the load order, or when Baxter [cannot edit your list](commands.md#lists-that-baxter-cannot-edit).

1. Run `bxtr entry OWNER/REPO` with the GitHub owner and repository name.
2. Insert the printed table into `plugins.lua` in the order you want Rex to load the modules.
3. Replace `REPLACE_WITH_TAG` with a release tag. Set `module` to the path of the Lua file in the repository.
4. If the plugin needs an executable, add [`tools` and `setup`](plugins.md#tools).
5. If you declared tools, run `bxtr tools install OWNER/REPO`.
6. Run `bxtr sync --reload`.

## Check what Rex loaded

Run `bxtr list` to see the declarations in load order. A branch with no matching lock entry appears as `unlocked`.
Run `bxtr sync` to resolve it.

Use `bxtr doctor` to compare the declarations with the installed files and the running server.
If the server still uses an older configuration, [check the reload](troubleshooting.md#reload).

## Run a one-shot script

For a new repository, register the script and run it by name.

```sh
bxtr add OWNER/REPO --script layout=scripts/layout.lua
bxtr run OWNER/REPO layout -- branch=main
```

To load a module from the same repository, include `--module PATH` in the `add` command.
For a repository already in `plugins.lua`, add the script to its entry instead.

```lua
scripts = { layout = "scripts/layout.lua" },
```

If the entry already has a `scripts` table, add `layout` to that table.
Run `bxtr sync`, then use the `bxtr run` command above.

## Update a plugin

Review the upstream changes before you update. Baxter validates the configuration before you reload Rex. Validation runs plugin code.

| Goal | Action |
| --- | --- |
| See what changed upstream | Run `bxtr update --check`. |
| Advance a release tag | Run `bxtr update --latest OWNER/REPO`. Baxter also updates the repository's own `github:` tools if their versions match the old tag. |
| Move to another release or commit | Edit `tag` or `commit` in `plugins.lua`. If the executable changes, update `tools` and run `bxtr tools install OWNER/REPO`. Run `bxtr sync`. |
| Refresh a branch or a moved tag | Run `bxtr update OWNER/REPO`. |
| Refresh all moving references | Run `bxtr update`. |

To reload a running server in the same step, append `--reload` to the update command. Omit `--reload` with `--check`.
If you already installed the update on disk, run `bxtr sync --reload`.
Commit `plugins.lua` and `plugins.lock.json` together.

## Remove a plugin

```sh
bxtr remove OWNER/REPO --reload
```

Baxter deletes the entry from `plugins.lua` and reloads Rex without the plugin. Tools installed by mise stay installed.
If a running script prevents cleanup, run [`bxtr clean`](commands.md#bxtr-clean) after the script exits.

To remove an entry by hand, delete it from `plugins.lua`. If you remove the last entry, leave `return {}`.
Then run `bxtr sync --reload` and `bxtr clean`.
