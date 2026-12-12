# Troubleshoot an installation

## Leaf already has a registration

1. Run `leaf rex uninstall` to remove Leaf's managed block.
2. Keep the Baxter loader line in the Rex configuration.
3. Run `bxtr sync` again.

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
Check the server before you change the plugin list.

1. Check which server your Rex CLI targets.
2. Compare the server's `--config` path with the path from `bxtr init`.
3. Check that the server and Baxter use the same [data directory](files.md#machine-specific-files).
4. Correct any differences in the server or shell settings.
5. Run `bxtr sync --reload` again.

Look for `Confirmed the new Baxter generation in the running Rex server.`

## No active script

1. Check the repository name and the key in `scripts`. Use the key as the script name in `bxtr run`.
2. Run `bxtr sync` to refresh the active script index.
3. [Run the script again](manage.md#run-a-one-shot-script).
