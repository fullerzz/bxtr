# Troubleshoot an installation

Start with [`bxtr doctor`](commands.md#bxtr-doctor). It checks the configuration, the installed files, and the running server.
Follow the advice below each `fail` or `warn` line. If your build lacks `doctor`, use the sections below.

## Baxter cannot resolve a tool

1. Check the tool name and version in [`tools`](plugins.md#tools).
2. For `"active"`, check the mise selection in the directory that contains `plugins.lua`.
3. Run `bxtr tools install OWNER/REPO` for the affected entry.
4. If the command reports an attestation error, [check the release workflow](attestations.md). Otherwise, retry `bxtr sync` after the tool installation succeeds.

## Rex cannot validate the configuration

1. Run `bxtr init` to print the expected loader line and configuration path.
2. If the path differs from the file you edited, check `REX_CONFIG`.
3. Put the printed line on its own line exactly once. Check that the line executes when Rex loads the file.
4. Fix any Lua errors that Rex reports.
5. Retry `bxtr sync`.

## Reload

If the error starts with `files activated on disk`, [disk activation succeeded](activation.md).
If you ran `bxtr add`, `bxtr remove`, or `bxtr update --latest`, Baxter has already saved any edits to `plugins.lua`.
Check the server before you change the list again.

1. Check which server your Rex CLI targets.
2. Compare the server's `--config` path with the path from `bxtr init`.
3. Check that the server and Baxter use the same [data directory](files.md#machine-specific-files).
4. Correct any differences in the server or shell settings.
5. Run `bxtr sync --reload` again.

Look for `Confirmed the new Baxter generation in the running Rex server.`

## Baxter cannot edit the plugin list

`the plugin list needs a manual edit` means that `plugins.lua` does not end with a literal `return { ... }` table, or that the entry computes a value.

1. Make the change that the message names in `plugins.lua`.
2. Run `bxtr sync`.

See [Lists that Baxter cannot edit](commands.md#lists-that-baxter-cannot-edit).

## Baxter cannot update itself

| Message | Action |
| --- | --- |
| `no published release that is visible without credentials` | Set `GH_TOKEN` or `GITHUB_TOKEN` to a token that can read the repository. With the GitHub CLI, run `GH_TOKEN=$(gh auth token) bxtr self-update`. |
| `failed provenance verification` | Do not install the release. [Verify it by hand](download.md) or report it. |
| `cannot replace` | Baxter cannot write to the directory of the executable. Run the command as a user who can, or [install the release by hand](download.md). |

## No active script

1. Check the repository name and the key in `scripts`. Use the key as the script name in `bxtr run`.
2. Run `bxtr sync` to refresh the active script index.
3. [Run the script again](manage.md#run-a-one-shot-script).

## Leaf already has a registration

1. Run `leaf rex uninstall` to remove Leaf's managed block.
2. Keep the Baxter loader line in the Rex configuration.
3. Run `bxtr sync` again.
