# Baxter

`bxtr` installs Rex Lua modules and one-shot scripts from public GitHub repositories on macOS and Linux. Commit your Lua plugin list and its generated lockfile to reproduce an installation.

## Get started

Build with Go 1.27 or newer using `go build -o bxtr .`. Put the binary on your PATH. Baxter uses Git for downloads, Rex for config validation and execution, and mise for plugins that declare managed executables.

1. Create `~/.config/bxtr/plugins.lua` (under `$XDG_CONFIG_HOME` when set). Start with the Leaf example below, or use `bxtr entry OWNER/REPO` to print an entry to edit.
2. Run `bxtr init` and place the printed line in your Rex `init.lua`. Place it before or after your own registrations according to the load order you want. The config check uses `REX_CONFIG` when set.
3. Run `bxtr tools install` if you need the declared mise tools, then `bxtr sync --reload` to install and activate. Plain `bxtr sync` prepares the configuration for the next Rex load.
4. Keep `plugins.lock.json` alongside `plugins.lua` in dotfiles. The lock records repository commits. Keep the adjacent `.bxtr-lock` and transient `.bxtr-transaction` sidecars local to the machine. Machine-local paths and generated files live under `$XDG_DATA_HOME/bxtr` (default `~/.local/share/bxtr`).

### Leaf

If your config already has the block managed by Leaf, run `leaf rex uninstall` before activating Baxter's copy. The Leaf executable is a separate dependency.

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

For a tool selected by your mise config, use `tools = { leaf = "active" }`. Baxter resolves it from the plugin list's directory during sync. You can also omit `tools` and supply your existing executable path in the setup callback.

### Attested release binaries

mise checks a GitHub release's artifact attestation when one exists, but installs an asset without one. To require one, name the workflow that must have signed the tool in `signers`:

```lua
return {
  {
    source = "fullerzz/rex-plugin-sesh",
    tag = "v0.2.0",
    module = "lua/rex-sesh/init.lua",
    tools = { ["rex-sesh"] = "github:fullerzz/rex-plugin-sesh@0.2.0" },
    signers = { ["rex-sesh"] = "fullerzz/rex-plugin-sesh/.github/workflows/release.yml" },
    setup = function(plugin, ctx)
      plugin.setup({ bin = ctx.tools["rex-sesh"] })
    end,
  },
}
```

A signed tool needs a `github:OWNER/REPO@VERSION` spec. `bxtr tools install` and `bxtr sync` hash the executable that mise resolves and fetch its attestation from the GitHub API. They check it with Sigstore. The SLSA provenance must name that digest. The signer workflow must run at the release tag (`VERSION` or `vVERSION`), and the certificate must name that tag of `OWNER/REPO` as its source. Otherwise the command stops before activation. The release must attest the extracted executable, not only its archive. Rex runs Baxter's read-only copy of the verified bytes, not mise's file. Baxter keeps the copies and the verified digests under `$XDG_DATA_HOME/bxtr/attestations`, so later syncs rehash the file without a network request. Set `GH_TOKEN` or `GITHUB_TOKEN` to raise the GitHub API rate limit.

### Declarations and updates

Declare exactly one of `tag`, `branch`, or `commit` per repository. Use a full Git hash for a commit. The returned Lua array determines load order. Keep top-level declarations deterministic and use setup callbacks for Rex operations. A module may register actions when loaded, or return a value for its setup callback. Plugin Lua executes with Rex's capabilities. Choose repositories you trust.

Expose one-shot scripts with a repository-relative path, for example `scripts = { layout = "scripts/layout.lua" }`. A repository can supply scripts, a config module, or both. Run a script with `bxtr run OWNER/REPO layout -- branch=main`. Rex receives the original arguments and targeting environment.

- `bxtr sync` restores existing pins and resolves new declarations. Checkouts hold the committed bytes. Baxter ignores the repository's Git attributes for filters, line endings, and ident expansion, so Git LFS files remain pointers. Sync checks cached files against the pinned Git tree. Changed files stop activation just as a missing tool or invalid config would.
- `bxtr update [OWNER/REPO] [--reload]` resolves moving refs again and prints changed commits.
- To remove a plugin, delete its entry and sync. Reload Rex to remove its registrations from the live server.
- `bxtr clean` prunes unused checkouts and generations. The active installation and the last generation confirmed by Baxter are retained. A reload verifies the generation and config path through the server’s `bxtr_generation` action. If the server loads a different config, Baxter reports the disk installation separately and keeps the recovery generation.

## Runtime and verification

Baxter reads declaration metadata with Lua 5.1 base, table, string, and math functions. Keep filesystem access and Rex operations inside callbacks. During module load and setup, imports search the module directory, the repository's `lua/` directory, and the repository root before Rex's usual paths. Use package-qualified module names because Rex shares its Lua module cache. Import helpers during setup for use in later action callbacks.

Run `go test ./...` for the package tests. With Git, mise, and Rex on PATH, run `go build -o bxtr .` followed by `tests/acceptance.sh ./bxtr` for the end-to-end check. It downloads Leaf, starts a disposable local Rex server, opens a test document, and verifies restoration, updates, failure handling, and cleanup.

## Development

Run `mise install` to provision the pinned development tools. Use `mise exec -- just check` to check formatting, lint, run the race-enabled tests, and build `bin/bxtr`. Use `just fmt` to apply gofmt and goimports. With Rex on PATH, `just acceptance` exercises the disposable Leaf installation.

Run `mise exec -- prek install` to enable the repository’s commit hooks, or `mise exec -- prek run --all-files` to run them directly.
