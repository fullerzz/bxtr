# Get started with Baxter

You'll connect Rex to Baxter, install a plugin, and check which revision Rex uses.
Start with Git and Rex on macOS or Linux. This guide assumes a running Rex server.
If Rex is stopped, omit `--reload` and start the server after installation.

## Install Baxter

With [mise active in your shell](https://mise.jdx.dev/getting-started.html#activate-mise), install Baxter and check the command list.

```sh
mise use -g github:fullerzz/bxtr
bxtr --help
```

You should see commands such as `add`, `list`, and `sync`.
You can also [install a release by hand](download.md#install-by-hand) or [build from source](download.md#build-from-source).
Plugins that declare external tools need mise.

## Connect Rex

```sh
bxtr init
```

Baxter prints a `dofile(...)` line and the path to your [Rex configuration](files.md).
Paste the line once, on its own line, where you want Rex to load your plugins.
Wait to reload Rex until Baxter creates the loader in the next step.

## Add your first plugin

Review the repository first. Rex runs plugin code with your permissions, even during validation.

For a complete example with a companion executable, follow [Configure Leaf](leaf.md) or [Verify the Sesh executable](attestations.md).
Then skip to [Check your installation](#check-your-installation).

For a Lua module that needs no setup, replace `OWNER/REPO` with its public GitHub repository.

```sh
bxtr add OWNER/REPO --reload
```

Baxter picks the highest stable release tag, or the default branch if there are no stable releases.
It looks for a single `init.lua` or `lua/*/init.lua`. If the path is ambiguous, [specify the module](commands.md#bxtr-add) with `--module PATH`.

After validation, look for two files in [Baxter's configuration directory](files.md#configuration-files).

- `plugins.lua` contains the new entry. Edit this file to [configure the module](plugins.md).
- `plugins.lock.json` records the exact commit. Baxter maintains this file.

With `--reload`, a successful reload includes this message.

```text
Confirmed the new Baxter generation in the running Rex server.
```

If the files changed on disk but the reload failed, [check the server](troubleshooting.md#reload) before you retry.

## Check your installation

```sh
bxtr list
bxtr doctor
bxtr update --check
```

Find your repository and revision in `list`. Check `doctor` for warnings or failures, including a mismatch with the running server.
The last command previews [available updates](manage.md#update-a-plugin) without installing them.

After you edit `plugins.lua`, run `bxtr sync --reload` to apply your changes.
Keep both files in your dotfiles to [restore this setup](restore.md).
