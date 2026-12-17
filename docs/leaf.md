# Configure Leaf with Baxter

Leaf pairs a Lua module with an executable. Use Baxter to pin both versions and pass the executable path to the module.

[Install Baxter and connect Rex](getting-started.md) first. You also need mise and a running Rex server.
If Leaf already manages a block in your Rex configuration, run `leaf rex uninstall` before you continue.

## Declare Leaf

Plugin code runs with Rex's permissions. Review [Leaf](https://github.com/DeepanshuMishraa/leaf/tree/v0.21.0) before you install it.

Create the configuration directory and print the path to your plugin list.

```sh
mkdir -p "${XDG_CONFIG_HOME:-$HOME/.config}/bxtr"
echo "${XDG_CONFIG_HOME:-$HOME/.config}/bxtr/plugins.lua"
```

For a new list, save this code at the printed path. If you already have a list, insert only the Leaf entry into the existing table.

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

Your list now selects the Lua module at tag `v0.21.0` and the Leaf executable at version `0.21.0`.

## Install the Leaf executable

```sh
bxtr tools install DeepanshuMishraa/leaf
```

Look for `DeepanshuMishraa/leaf: leaf ready`.

## Confirm that Rex loaded Leaf

```sh
bxtr sync --reload
```

Baxter prints the Git commit for Leaf and creates `plugins.lock.json` beside `plugins.lua`.
Look for this final message.

```text
Confirmed the new Baxter generation in the running Rex server.
```

If you see only a disk installation message followed by an error, [check the running server](troubleshooting.md#reload).

You can now [restore the same commit on another machine](restore.md) or [update Leaf](manage.md#update-a-plugin).
