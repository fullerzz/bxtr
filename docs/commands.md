# Commands

This reference covers Baxter v0.2.0. If you use v0.1.0, see the [v0.1.0 command reference](https://github.com/fullerzz/bxtr/blob/v0.1.0/docs/commands.md).

`bxtr --help`, `bxtr -h`, `bxtr help`, and `bxtr` print the command list.
`bxtr --version` prints the version, such as `bxtr 0.2.0` for a [release build](download.md).
A build from source prints the version Go derives from the Git checkout, or `dev`.
Brackets mark optional arguments. `OWNER/REPO` identifies a public GitHub repository.

## bxtr init

```text
bxtr init
```

Prints the loader line to standard output and the [Rex configuration path](files.md) to standard error. Leaves the file unchanged.

## bxtr entry

```text
bxtr entry OWNER/REPO
```

Prints a Lua table with the given `source`, the tag `REPLACE_WITH_TAG`, and the module path `init.lua`. Leaves `plugins.lua` unchanged.

## bxtr add

```text
bxtr add OWNER/REPO [--tag TAG | --branch BRANCH | --commit HASH] [--module PATH]
         [--script NAME=PATH]... [--tool NAME=SPEC]... [--signer NAME=WORKFLOW]... [--reload]
```

Appends a declaration to `plugins.lua` and installs it. Baxter creates the file if it is missing.

| Flag | Declared field | Without the flag |
| --- | --- | --- |
| `--tag`, `--branch`, `--commit` | The [revision](plugins.md#source-and-revision) | The newest release tag, or the default branch of a repository that has no release tag |
| `--module` | The [module](plugins.md#modules-and-scripts) path | The repository's `init.lua` or `lua/*/init.lua`, unless you pass `--script` |
| `--script` | One [script](plugins.md#modules-and-scripts) | No scripts |
| `--tool` | One [tool](plugins.md#tools). Baxter installs it through mise. | No tools |
| `--signer` | The [signer](plugins.md#signers) of a tool | No attestation check |

A release tag has the form `MAJOR.MINOR.PATCH`, with or without a `v` prefix. Baxter ignores prereleases when it selects one.
If the repository has several modules, or none in those places, pass `--module` or `--script`.

Baxter validates the Rex configuration with the new entry before it writes `plugins.lua`.
If validation fails, Baxter leaves the plugin list, lockfile, and active generation unchanged. Tools that mise already installed stay installed.
If Baxter detects an edit to `plugins.lua` before writing, it keeps your version and stops.
With `--reload`, Baxter activates the files on disk before it asks Rex to reload. A [reload error](troubleshooting.md#reload) leaves the new entry in place.

Flags cannot carry Lua code. To pass options to the module, add a [`setup` function](plugins.md#modules-and-scripts) to the entry and run `bxtr sync`.

## bxtr list

`bxtr list` is available in source builds after v0.2.0.

Prints each plugin and its revision in [declaration order](plugins.md).
Tags appear as declared. Commits show the first seven characters of the SHA.
For a branch, Baxter reads the commit from `plugins.lock.json` and prints `unlocked` if the source and branch have no matching entry.

```text
DeepanshuMishraa/leaf v0.21.0
fullerzz/rex-plugin-sesh 489e9e3
```

A missing `plugins.lua` or an empty list produces no output. Use [`bxtr doctor`](#bxtr-doctor) to check the installation.

## bxtr remove

```text
bxtr remove OWNER/REPO [--reload]
```

Deletes the declaration from `plugins.lua`, activates a generation without the plugin, and removes unused checkouts and generations.
Baxter keeps a checkout while a plugin script runs, or while the last generation it confirmed with Rex uses it. Run [`bxtr clean`](#bxtr-clean) later to remove it.
Executables that mise installed stay installed.

### Lists that Baxter cannot edit

`bxtr add`, `bxtr remove`, and `bxtr update --latest` change the text of a `plugins.lua` that ends with a literal `return { ... }` table.
They keep your comments, indentation, and `setup` functions.
After each edit, Baxter evaluates the file again and requires exactly the intended declarations.

If the file builds the list in another way, such as in a loop or from a variable, the command stops with `the plugin list needs a manual edit`.
Make the change in the file, then run `bxtr sync`.

## bxtr sync

```text
bxtr sync [--reload]
```

Reuses matching locked commits and resolves new or changed declarations. Checks the cached files, resolves declared tools, and validates the Rex configuration.
A successful sync activates the [new generation](activation.md) on disk.

`--reload` also requests a Rex reload and checks the generation and configuration path on the server.
A reload error leaves the new generation active on disk.

## bxtr update

```text
bxtr update [OWNER/REPO] [--latest] [--reload]
bxtr update [OWNER/REPO] --check
```

Resolves branches and tags again. A fixed commit stays at the specified hash.
`OWNER/REPO` limits the refresh to one repository. Unless you pass `--check`, Baxter validates the entire configuration.

By default, Baxter keeps the declared tag and reports the highest newer release version.
Only prerelease tags qualify for newer prereleases. Tags such as `v1` can move to another commit but never advance to another tag.

| Flag | Effect |
| --- | --- |
| `--check` | Reports available updates without installing them. Baxter rejects `--check` with `--latest` or `--reload`. |
| `--latest` | Also rewrites each selected `tag` to the newest release tag. |

With `--latest`, a `github:OWNER/REPO@VERSION` tool of the same repository at the old version moves to the new version, and Baxter installs it through mise.
Other tools keep their versions. Baxter writes `plugins.lua` only after Rex accepts the new configuration.

`add`, `remove`, `sync`, and `update` print new pins, changes to existing pins, and removed pins.
The `--reload` flag has the same effect as in [`bxtr sync`](#bxtr-sync).

## bxtr tools install

```text
bxtr tools install [OWNER/REPO]
```

Installs declared executables through mise and checks any [signer requirements](plugins.md#signers).
Without `OWNER/REPO`, the command processes all entries.

## bxtr run

```text
bxtr run OWNER/REPO SCRIPT [-- REX_ARGS...]
```

Looks up `SCRIPT` in the active script index. Runs `rex do` with the script path, the arguments after `--`, and the current Rex targeting environment.

## bxtr clean

```text
bxtr clean
```

Removes unused checkouts and generations. Keeps the active generation and the last generation Baxter confirmed with Rex.

## bxtr doctor

```text
bxtr doctor
```

Reports each result as `ok`, `warn`, or `fail` and suggests how to address each warning or failure.
The command exits with status 1 if any check fails. Warnings alone return status 0. Baxter makes no repairs.

| Check | Fails or warns when |
| --- | --- |
| Programs | `git` or `rex` is missing from `PATH`, or `mise` is missing while a plugin declares tools |
| Plugin list | `plugins.lua` is missing or invalid |
| Rex configuration | The file lacks the loader line, or contains it more than once |
| Lock and checkouts | The lockfile and declarations disagree, or a checkout is missing or differs from its commit |
| Tools | mise cannot resolve a declared executable |
| Active generation | No generation is active, or `plugins.lua` or the lockfile changed after the last sync |
| Rex validation | Rex rejects the configuration with the active generation. This check runs plugin code. Baxter skips it if the declarations, lockfile, checkouts, or generation disagree. |
| Running server | No server answers, or the server loaded another generation or configuration |

Baxter itself contacts neither GitHub nor the plugin repositories, so it does not check [signers](plugins.md#signers) again.

## bxtr self-update

```text
bxtr self-update [--check]
```

Replaces the running `bxtr` with the latest [release build](download.md) for your OS and CPU. Prereleases are not installed.
If your version is the latest release or newer, the command changes nothing.
A build from source with no version counts as older than every release.

Before it replaces the file, Baxter checks three things.

1. The archive matches its SHA-256 digest in the release's `checksums.txt`.
2. The executable carries build provenance that the Release workflow signed at the release tag.
3. The new executable runs and reports the release version.

If the release has neither an attestation for the executable nor a `bxtr_<version>.sigstore.json` bundle, Baxter skips the provenance requirement and prints a warning.
A matching checksum shows that the archive downloaded intact. It doesn't show which workflow built it.
Baxter stops if verification fails or if the release includes a bundle but the executable lacks provenance.

`--check` prints whether a newer release exists and changes nothing.
Set `GH_TOKEN` or `GITHUB_TOKEN` to raise the GitHub rate limit.
If you installed Baxter with a package manager, update it there instead.
Baxter doesn't replace an executable that [mise installed](download.md#install-with-mise). It prints the `mise upgrade --bump` command to run instead.

## bxtr completion

```text
bxtr completion bash|zsh|fish|pwsh
```

Prints a completion script for your shell. Run the matching command to try it in the current session.
To enable completion in new terminals, add the same command to the indicated startup file. Keep `bxtr` on your `PATH`.

- **Bash** (`~/.bashrc`) — `eval "$(bxtr completion bash)"`
- **Zsh** (`~/.zshrc`, after `compinit`) — `source <(bxtr completion zsh)`
- **Fish** (`~/.config/fish/config.fish`) — `bxtr completion fish | source`
- **PowerShell** (`$PROFILE`) — `Invoke-Expression (bxtr completion pwsh | Out-String)`

If Zsh reports that `compdef` is missing, run `autoload -Uz compinit && compinit` before sourcing the script.

Try typing `bxtr sync --re` and pressing Tab to complete `--reload`.

- `bxtr update` and `bxtr remove` suggest repositories declared in `plugins.lua`. `bxtr tools install` suggests those with tools.
- `bxtr run` suggests repositories with active scripts, then script names for the selected repository.
  Type names that require quoting or contain a colon manually. Baxter stops suggesting arguments after the script name.

Completion reads local files only. If the declarations are missing, invalid, or slow to evaluate, you can still complete commands and flags.
