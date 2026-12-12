# Manage plugins

## Add a plugin

1. Review the repository before you add it. Plugin code runs with Rex's permissions.
2. Run `bxtr entry OWNER/REPO` with the GitHub owner and repository name.
3. Insert the printed table into `plugins.lua` in the order you want Rex to load the modules.
4. Replace `REPLACE_WITH_TAG` with a release tag. Set `module` to the path of the Lua file in the repository.
5. If the plugin needs an executable, add [`tools` and `setup`](plugins.md#tools). For Leaf, use the [Leaf entry](index.md#2-declare-leaf).
6. If you add Leaf and its managed block already exists, run `leaf rex uninstall`.
7. If you declared tools, run `bxtr tools install OWNER/REPO`.
8. Run `bxtr sync --reload`.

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
| Move to another release or commit | Edit `tag` or `commit` in `plugins.lua`. If the executable changes, update `tools` and run `bxtr tools install OWNER/REPO`. Run `bxtr sync`. |
| Refresh a branch or a moved tag | Run `bxtr update OWNER/REPO`. |
| Refresh all moving references | Run `bxtr update`. |

The update takes effect on disk immediately. To apply the changes to a running server, run `bxtr sync --reload`.
Commit `plugins.lua` and `plugins.lock.json` together.

## Remove a plugin

1. Delete the entry from `plugins.lua`. If you remove the last entry, leave `return {}`.
2. Run `bxtr sync --reload` to remove the registrations from Rex.
3. Run `bxtr clean` to remove unused checkouts and generations.
