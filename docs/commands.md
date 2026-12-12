# Commands

`bxtr --help`, `bxtr -h`, `bxtr help`, and `bxtr` print the command list.
`bxtr --version` prints the version, such as `bxtr 0.1.0` for a [release build](download.md).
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
bxtr update [OWNER/REPO] [--reload]
```

Resolves branches and tags again. A fixed commit stays at the specified hash.
`OWNER/REPO` limits the refresh to one repository. Baxter still validates the entire configuration.

Both `update` and `sync` print new pins and changes to existing pins.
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

- `bxtr update` suggests repositories declared in `plugins.lua`. `bxtr tools install` suggests those with tools.
- `bxtr run` suggests repositories with active scripts, then script names for the selected repository.
  Type names that require quoting or contain a colon manually. Baxter stops suggesting arguments after the script name.

Completion reads local files only. If the declarations are missing, invalid, or slow to evaluate, you can still complete commands and flags.
