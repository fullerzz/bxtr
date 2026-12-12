# How activation works

A successful sync and a successful reload answer different questions. Sync establishes what Rex will load next. Reload checks what the running server actually loaded.

## A commit identifies the source

A branch can move between installations. The lockfile records the commit that Baxter resolved, so another machine can restore the same source with `bxtr sync`.
Executable versions come from [tool declarations](plugins.md#tools) or local mise settings. A shared Git commit alone cannot guarantee the same executable.

Baxter checks cached files against the pinned Git tree. It preserves the committed bytes, even when Git attributes specify filters, line ending conversions, or identifier expansion.
For example, a Git LFS pointer remains a pointer.

## A generation connects the source to Rex

A generation groups a snapshot of the plugin list with a loader and a script index.
The loader refers to local checkout and executable paths. Each machine builds its own generation from the portable declarations and lockfile.

Rex needs to validate the proposed configuration while the previous generation remains active.
Baxter substitutes the candidate loader at the exact line that `bxtr init` prints.
That line determines where the plugins load relative to your other registrations.

If validation fails, the active generation stays in place.
If validation succeeds, Baxter switches the `active` link. The next Rex configuration load now uses the new generation.

## The server can still use an older generation

A running server can use a different configuration file or data directory.
Even a successful Rex reload can therefore load a different generation from the one Baxter just activated.

With `--reload`, Baxter checks the server's `bxtr_generation` action for the expected generation and configuration path.
If either differs, Baxter [reports the mismatch](troubleshooting.md#reload).
The new generation stays active on disk. Cleanup preserves the last confirmed generation because the server may still use it.
