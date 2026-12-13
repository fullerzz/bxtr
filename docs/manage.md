# Manage plugins

## Add a plugin

Review the repository before you add it. Plugin code runs with Rex's permissions.

```sh
bxtr add OWNER/REPO --reload
```

Baxter declares the newest release tag and the repository's `init.lua` or `lua/*/init.lua`, then installs the plugin.
Use the [flags of `bxtr add`](commands.md#bxtr-add) to select another revision, module, script, or tool.

If the module needs options, add a [`setup` function](plugins.md#modules-and-scripts) to the new entry in `plugins.lua` and run `bxtr sync --reload`.
For Leaf, use the [Leaf entry](index.md#2-declare-leaf). If Leaf's managed block already exists, run `leaf rex uninstall` first.

### Add an entry by hand

Use these steps to choose the load order, or when Baxter [cannot edit your list](commands.md#lists-that-baxter-cannot-edit).

1. Run `bxtr entry OWNER/REPO` with the GitHub owner and repository name.
2. Insert the printed table into `plugins.lua` in the order you want Rex to load the modules.
3. Replace `REPLACE_WITH_TAG` with a release tag. Set `module` to the path of the Lua file in the repository.
4. If the plugin needs an executable, add [`tools` and `setup`](plugins.md#tools).
5. If you declared tools, run `bxtr tools install OWNER/REPO`.
6. Run `bxtr sync --reload`.

## Run a one-shot script

For a repository that contains `scripts/layout.lua`, the following field exposes the script as `layout`.

```lua
scripts = { layout = "scripts/layout.lua" },
```

1. Add the `scripts` field to the repository's entry. Adjust the path to match the file in your repository.
2. For a script-only entry, omit `module` and `setup`.
3. Run `bxtr sync`.
4. Run the command below with your repository name and script arguments.

```sh
bxtr run OWNER/REPO layout -- branch=main
```

## Update a plugin

Review the upstream changes before you update. Baxter validates the configuration before you reload Rex. Validation runs plugin code.

| Goal | Action |
| --- | --- |
| See what changed upstream | Run `bxtr update --check`. |
| Move to the newest release | Run `bxtr update --latest OWNER/REPO`. Baxter rewrites `tag` and the plugin's own `github:` tool version. |
| Move to another release or commit | Edit `tag` or `commit` in `plugins.lua`. If the executable changes, update `tools` and run `bxtr tools install OWNER/REPO`. Run `bxtr sync`. |
| Refresh a branch or a moved tag | Run `bxtr update OWNER/REPO`. |
| Refresh all moving references | Run `bxtr update`. |

The update takes effect on disk immediately. To apply the changes to a running server, run `bxtr sync --reload`.
Commit `plugins.lua` and `plugins.lock.json` together.

## Remove a plugin

```sh
bxtr remove OWNER/REPO --reload
```

Baxter deletes the entry from `plugins.lua`, removes the registrations from Rex, and removes the unused checkouts.

To remove an entry by hand, delete it from `plugins.lua`. If you remove the last entry, leave `return {}`.
Then run `bxtr sync --reload` and `bxtr clean`.
