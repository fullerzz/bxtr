# Baxter for Rex

Baxter (`bxtr`) manages Rex plugins from public GitHub repositories.
Connect Rex to Baxter once, then use the CLI or edit a Lua file to choose what Rex loads.
Baxter records the exact commits so you can reproduce your setup on another machine.

[Get started with Baxter](getting-started.md) · [Browse commands](commands.md) · [Troubleshoot an installation](troubleshooting.md)

## What does Rex load?

A module loads with your Rex configuration. A script runs only when you call it.
This example uses two fictional repositories to show how both fit in `plugins.lua`.

```lua
return {
	{ source = "example/rex-tabs", tag = "v1.2.0", module = "init.lua" },
	{ source = "example/rex-layouts", branch = "main", scripts = { work = "work.lua" } },
}
```

Rex loads `init.lua` from the tabs release on startup and reload.
To run the layout script on demand, use `bxtr run example/rex-layouts work`.

You can also [pass options to a module](plugins.md#modules-and-scripts), [give it an executable from mise](leaf.md), or [require a specific workflow to sign the executable](attestations.md).

## When do versions change?

The first sync resolves each tag or branch to a Git commit in `plugins.lock.json`.
Here, `bxtr list` shows the declared tag for the module and the locked commit for the script.

```console
$ bxtr list
example/rex-tabs v1.2.0
example/rex-layouts 11addb1
```

If someone pushes to `main` tomorrow, `bxtr sync` still installs `11addb1`.
You decide when to take the change.

| Goal | Command |
| --- | --- |
| Preview available commits and releases | `bxtr update --check` |
| Take the new commit on `main` | `bxtr update example/rex-layouts` |
| Advance the tabs plugin to the latest stable release | `bxtr update --latest example/rex-tabs` |
| [Restore the locked commits on another machine](restore.md) | `bxtr sync` |

## What is running now?

Baxter asks Rex to validate a proposed configuration before it replaces the active loader on disk.
If validation fails, the previous loader stays in place.

Use `bxtr sync --reload` to apply the configuration and confirm that the running server picked it up.
If the server still uses an older configuration, `bxtr doctor` checks the loader, lockfile, local files, and server.

Read [How activation works](activation.md) for the difference between a successful install and a confirmed reload.
