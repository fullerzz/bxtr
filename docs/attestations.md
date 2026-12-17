# Verify a release binary

Use `signers` to require a GitHub Actions workflow to attest the executable that Rex runs.
The example uses Sesh. Review the Lua module separately. The attestation covers only the executable.

[Install Baxter and connect Rex](getting-started.md) first. This example requires mise.
Create the [configuration directory](files.md#configuration-files) if it doesn't exist.

```sh
mkdir -p "${XDG_CONFIG_HOME:-$HOME/.config}/bxtr"
```

## Declare the workflow

1. Check that the release workflow attests the extracted executable. An attestation for the archive alone is insufficient.
2. Set the tool version in `tools` to match the release.
3. Use the same key in `signers` for the workflow path.

For a new list, save the complete example as `plugins.lua` in that directory. For an existing list, copy only the Sesh entry.

```lua
return {
	{
		source = "fullerzz/rex-plugin-sesh",
		tag = "v0.2.0",
		module = "lua/rex-sesh/init.lua",
		tools = { ["rex-sesh"] = "github:fullerzz/rex-plugin-sesh@0.2.0" },
		signers = { ["rex-sesh"] = "fullerzz/rex-plugin-sesh/.github/workflows/release.yml" },
		setup = function(plugin, ctx)
			plugin.setup({
				bin = ctx.tools["rex-sesh"],
				-- rex_bin = "/absolute/path/to/rex",
			})
		end,
	},
}
```

**Sesh: Last Session** runs with the Rex server's `PATH`, which can differ from your terminal's.
If the action reports `exec: "rex": executable file not found in $PATH`, run `command -v rex` in a Rex terminal.
Uncomment `rex_bin` and replace the example path with the absolute path it prints.
Keep `bin` pointed at `rex-sesh`. If you already activated Sesh, run `bxtr sync --reload` to apply the change.

## Check the executable before activation

1. Run `bxtr tools install fullerzz/rex-plugin-sesh`.
2. Check the `attested by` message for `fullerzz/rex-plugin-sesh/.github/workflows/release.yml`.
3. Run `bxtr sync --reload` to load Sesh.

If verification fails, compare the release with the [signer requirements](plugins.md#signers).
If GitHub limits your requests, set `GH_TOKEN` or `GITHUB_TOKEN` before you retry.
