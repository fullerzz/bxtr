# Plugin declarations

`plugins.lua` returns an ordered array of Lua tables. Each table describes one repository.
The array order determines the module load order. Baxter rejects gaps in the array and duplicate sources, regardless of case.

## Source and revision

Each entry requires `source` and exactly one of `tag`, `branch`, or `commit`.

| Field | Value |
| --- | --- |
| `source` | Public GitHub repository in `OWNER/REPO` form |
| `tag` | Git tag such as `v0.21.0` |
| `branch` | Git branch such as `main` |
| `commit` | Full Git commit hash of 40 hexadecimal digits |

## Modules and scripts

Each entry requires a `module`, at least one script in `scripts`, or both.

| Field | Value |
| --- | --- |
| `module` | Lua file path relative to the repository root |
| `scripts` | Table that maps each [`bxtr run`](commands.md#bxtr-run) script name to a file path relative to the repository root |
| `setup` | Optional function `setup(plugin, ctx)`. Requires `module`. The `plugin` argument holds the module's return value. |

## Tools

`tools` maps executable names to mise specifications. The setup callback receives absolute paths in `ctx.tools`.

| Declaration | Source of the executable |
| --- | --- |
| `tools = { leaf = "github:DeepanshuMishraa/leaf@0.21.0" }` | The specified GitHub release |
| `tools = { leaf = "active" }` | The version mise selects from the directory that contains `plugins.lua` |
| No `tools` field | The callback can supply its own executable path. |

## Signers

`signers` maps a declared tool name to `OWNER/REPO/.github/workflows/FILE.yml`.
A tool with a signer requires a `github:OWNER/REPO@VERSION` specification.

Both `bxtr tools install` and `bxtr sync` check the executable against these requirements.

- The GitHub artifact attestation must pass Sigstore verification.
- The SLSA provenance must identify the digest of the extracted executable.
- The named workflow must run at the release tag, either `VERSION` or `vVERSION`.
- The certificate must identify that tag in the tool repository as the source.

A failed check stops activation. Rex runs Baxter's read-only copy of the verified file.
Baxter can recheck the cached digest without another request to GitHub.

See [Verify a release binary](attestations.md) for a complete Sesh declaration.

## Lua runtime

Baxter reads metadata with a subset of the Lua 5.1 base, table, string, and math libraries.
Top-level declarations must produce the same entries in the same order when Rex loads the snapshot.
Setup callbacks can access the filesystem and Rex APIs.

During module loading and setup, `require` searches these locations in order.

1. The module directory.
2. The repository's `lua/` directory.
3. The repository root.
4. The usual Rex search paths.

Rex shares its module cache across plugins. Package-qualified names reduce name conflicts.
Baxter restores `package.path` after setup. Later callbacks can use local variables that hold modules imported during setup.
