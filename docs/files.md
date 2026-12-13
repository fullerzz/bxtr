# Files and environment variables

## Configuration files

`XDG_CONFIG_HOME` defaults to `~/.config`.

| Default path | Contents |
| --- | --- |
| `~/.config/bxtr/plugins.lua` | [Plugin declarations](plugins.md) |
| `~/.config/bxtr/plugins.lock.json` | Git commits for the declared repositories |
| `~/.config/rex/init.lua` | Rex configuration with the loader line from `bxtr init` |

`REX_CONFIG` overrides the Rex configuration path.
The plugin list and lockfile are [portable across machines](restore.md).

## Machine-specific files

Baxter uses the suffixes `.bxtr-lock` and `.bxtr-transaction` for local files beside the resolved lockfile.
The transaction file exists only during a transaction or pending recovery.

`XDG_DATA_HOME` defaults to `~/.local/share`.
Baxter stores checkouts and generated files under `$XDG_DATA_HOME/bxtr/`.

| Path relative to the data directory | Contents |
| --- | --- |
| `active/loader.lua` | Loader for the active generation |
| `active/scripts.json` | Script names and paths for `bxtr run` |
| `attestations/` | Verified executable copies and digests |

## GitHub access

`GH_TOKEN` and `GITHUB_TOKEN` supply credentials for GitHub API requests during attestation checks and [`bxtr self-update`](commands.md#bxtr-self-update).
Authenticated requests have a higher rate limit. Baxter fetches plugin repositories without credentials.
