# Install Leaf with Baxter

You'll install Baxter, install the Leaf plugin, and confirm that your running Rex server loaded it.

Use macOS or Linux with Git, mise, and a running Rex server.
This tutorial assumes you have no `plugins.lua` yet. If you already use Baxter, [add Leaf to your list](manage.md#add-a-plugin).

## 1. Install Baxter

```sh
mise use -g github:fullerzz/bxtr
bxtr --help
```

mise downloads the latest [release](download.md) for your OS and CPU and puts `bxtr` on your `PATH`.
The command list starts with `init` and `entry`. You can also [enable Tab completion](commands.md#bxtr-completion).

If your shell can't find `bxtr`, [activate mise](https://mise.jdx.dev/getting-started.html#activate-mise) in it.
To install without mise, [download a release](download.md#install-a-signed-release) or [build from source](download.md#build-from-source).

## 2. Declare Leaf

Plugin code runs with Rex's permissions. Review [Leaf](https://github.com/DeepanshuMishraa/leaf/tree/v0.21.0) before you install it.

Create the configuration directory and print the path to your plugin list.

```sh
mkdir -p "${XDG_CONFIG_HOME:-$HOME/.config}/bxtr"
echo "${XDG_CONFIG_HOME:-$HOME/.config}/bxtr/plugins.lua"
```

Save this Lua code at the printed path.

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

## 3. Install the Leaf executable

```sh
bxtr tools install
```

Look for `DeepanshuMishraa/leaf: leaf ready`.

## 4. Connect Rex to Baxter

If Leaf already manages a block in your Rex configuration, run `leaf rex uninstall` first.

```sh
bxtr init
```

Baxter prints a `dofile(...)` line and the path to your Rex configuration.
Paste the line once into that file. Place it where you want Rex to load the plugins.

Wait until the next step to reload Rex. The loader file does not exist yet.

## 5. Confirm that Rex loaded Leaf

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
