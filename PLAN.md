# Baxter v1 implementation plan

Baxter (`bxtr`) is a Go CLI for installing Rex configuration modules and explicitly invoked Lua scripts from public GitHub repositories on local macOS and Linux hosts. Its first release should let a Leaf user replace a manual Rex integration, reproduce it on another machine, and remove it cleanly.

## What the user maintains

Keep an ordered Lua list and its generated revision lock in dotfiles. Place one loader line, printed by bxtr, in the Rex `init.lua` at the point where plugin registrations should run. The user controls the order relative to their other actions and bindings. A starter command prints a Lua entry to stdout for editing. The user specifies the repository layout and setup call, so an existing project can work without adopting a Baxter manifest.

A proposed entry for Leaf, using the release tested with mise:

```lua
return {
  {
    source = "DeepanshuMishraa/leaf",
    tag = "v0.21.0",
    module = "lua/leaf/init.lua",
    tools = {
      leaf = "github:DeepanshuMishraa/leaf@0.21.0",
    },
    setup = function(plugin, ctx)
      plugin.setup({ bin = { ctx.tools.leaf } })
    end,
  },
}
```

Each entry declares exactly one tag, branch, or full commit. The repository slug identifies it. A config entry can load a Lua file for its top-level registrations or pass its returned value to a setup callback. A script entry maps user-chosen names to repository-relative files, e.g. `scripts = { layout = "scripts/layout.lua" }`. An entry may expose both. Validate duplicate sources, ambiguous revision fields, and paths that escape the checkout, including through symlinks.

The Go CLI handles Git, files, locking, subprocesses, and diagnostics. Rex executes the Lua module and the user's setup callback. Calling the documented Rex CLI gives bxtr the same targeting and argument conventions users already have. Event subscriptions require a running script process, so v1 leaves starting and stopping such processes to the caller. [Rex configuration](https://www.superlogical.com/rex/docs/customize/config) · [Lua scripts](https://www.superlogical.com/rex/docs/automate/lua-scripts) · [Lua events](https://www.superlogical.com/rex/docs/automate/lua-events) · [Shell scripting](https://www.superlogical.com/rex/docs/automate/shell-scripting) · [Server API](https://www.superlogical.com/rex/docs/automate/server-api)

## Command behavior

Command spellings and storage layout below are implementation proposals.

| Command | Expected result |
| --- | --- |
| `bxtr entry OWNER/REPO` | Print an editable starter entry with a visible revision placeholder. |
| `bxtr init` | Print the loader line and where to place it. Respect the selected Rex config, including XDG and explicit config paths. |
| `bxtr sync [--reload]` | Resolve new or deliberately changed declarations. Restore matching locked commits. Validate a candidate installation, then make it available for Rex's next config load. Reload the selected local Rex server only with the flag. |
| `bxtr update [OWNER/REPO] [--reload]` | Explicitly resolve selected branch or tag declarations again, show old and new commits, and apply the same validation as sync. A full commit stays pinned. |
| `bxtr tools install [OWNER/REPO]` | Install declared missing executables through mise on explicit request. Report each result, including the tool spec that failed on partial success. |
| `bxtr run OWNER/REPO SCRIPT [-- REX_ARGS...]` | Resolve a named script in the active checkout. Invoke `rex do` with its absolute path, preserve argument boundaries, session context, streams, and exit status. |
| `bxtr clean` | Delete checkouts unreferenced by the active installation or recovery state. Removing an entry and syncing drops it from the loader and script index immediately on disk. An already-running Rex config picks up the removal on reload. |

**Executable ownership.** Accept an exact mise spec as shown above, or a reference to a tool already selected by the user's mise configuration. For the latter, resolve consistently from a documented config context (proposed default: the plugin list's directory). Require an identifiable configured provider for installation. An unconfigured tool name should give an actionable error. Plugins can also supply an ordinary executable path in their Lua setup. During sync, resolve declared tools to machine-local absolute paths. If one is missing, report the affected plugin and how to install it, retaining the last valid installation. Sync must never install tools implicitly. Only exact specs promise a particular executable version across hosts.

The isolated macOS probe installed Leaf using `mise install github:DeepanshuMishraa/leaf@0.21.0` and resolved its executable with `mise which leaf --tool=github:DeepanshuMishraa/leaf@0.21.0`. Include Linux and active-tool lookup in implementation tests. [Leaf release](https://github.com/DeepanshuMishraa/leaf/releases/tag/v0.21.0) · [mise GitHub backend](https://mise.jdx.dev/dev-tools/backends/github.html) · [mise which](https://mise.jdx.dev/cli/which.html)

## Implementation sequence

1. **Prove the Lua loading contract.** Start with an isolated Rex config, a tiny fixture module, and the Leaf entry above. Evaluate the user's list in Go with a compatible embedded Lua interpreter to read metadata. Keep top-level declarations deterministic and reserve Rex calls for setup callbacks. Stage a snapshot of the list so a subsequent edit cannot change the active configuration before sync. In Rex, load that same snapshot, preserve callback closures, and supply the pinned module and resolved tool paths. Verify relative imports and error locations with a multi-file fixture. Confirm the loader works when the real config is symlinked or selected through `REX_CONFIG`. This spike determines the supported Lua subset and loader implementation.
2. **Implement resolution and restoration.** Fetch public GitHub sources over HTTPS. Key immutable checkouts by repository and full commit. Store the original ref kind, ref value, and resolved commit in a versioned lockfile alongside the Lua list. Store checkouts, machine-local paths, and generated loader state outside dotfiles. Sync uses the cached or fetched locked commit even when a branch moved. An unavailable locked commit produces a diagnostic. Verify two fresh installs resolve the same bytes and a second sync leaves the lock untouched.
3. **Activate a validated installation.** Build an immutable candidate containing the list snapshot, ordered module paths, resolved tool paths, and script index. Stage a Rex config that exercises the actual loader in the user's config context. Verify the staging method preserves relative imports and reports Rex errors before committing the candidate. Serialize sync, update, and cleanup. Atomically switch the active pointer and use a recoverable transaction for the separate dotfiles lock update. Test interrupted writes and retries. Report on-disk activation and optional live reload separately. If reload fails, retain a recoverable previous installation and report what Rex actually loaded.
4. **Add CLI workflows and mise.** Implement the commands above, including active and exact tool lookup, missing-tool guidance, and script argument forwarding. Test names and paths with spaces, JSON arguments to Rex, and a script returning a failure. Preserve the order of entries during setup. Report errors with the plugin, revision, and offending path or tool.
5. **Exercise migration and release acceptance.** Use Leaf as a documented example of user-supplied setup. Detect the legacy block marked by `leaf rex install` before enabling the bxtr-managed Leaf module, report its location, and direct the user to `leaf rex uninstall` before retrying. Treat legacy markers as evidence of a specific conflict. Arbitrary user Lua cannot be exhaustively inspected for duplicate registrations. [Leaf integration](https://github.com/DeepanshuMishraa/leaf/blob/main/lua/leaf/init.lua)

## Release acceptance

Run the following in isolated local Rex configurations on macOS and Linux. Use a test document and a disposable session for invocation.

- With a simulated existing Leaf registration, sync identifies the conflict before activation. Follow the documented migration, sync, reload explicitly, and invoke a Leaf action that opens the document. Verify an unrelated user action still works.
- Start without the declared Leaf executable. Sync identifies the dependency. The explicit install command provisions it through mise. Repeat with an already active mise tool and check that Rex receives the intended executable even with a different shell PATH.
- Restore from just the Lua list and lock on a fresh installation. Verify the original commit after a fixture branch advances, then explicitly update and verify the new commit. Confirm a bad update leaves the previous loader, lock, and script usable.
- Run a script-only entry by name with Rex arguments and verify the result and exit status in the selected session. Exercise config-only and combined entries.
- Remove Leaf from the list and sync. Confirm its actions disappear after reload, its checkout survives until cleanup, and cleanup preserves active plugins and the independently managed executable.

The design review verified Leaf's installed registration on macOS, the public upstream module, and exact-spec mise installation and lookup on Apple Silicon. The loader prototype, transactional recovery, live action invocation, and Linux checks are implementation milestones.
