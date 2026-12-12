# Restore plugins on another machine

## On the original machine

1. Run `bxtr sync` to record the current plugin revisions.
2. Commit `plugins.lua` and `plugins.lock.json` together in your dotfiles.
3. Keep [machine-specific files](files.md) out of the commit.

## On the new machine

1. Install Baxter, Git, and Rex. If you use managed tools, install mise.
2. Restore both files to the [Baxter configuration directory](files.md).
3. Run `bxtr init`. Check that the indicated Rex configuration contains the printed line exactly once.
4. If you declared tools, run `bxtr tools install`. For `"active"` tools, check the mise version selection in the configuration directory first.
5. Run `bxtr sync` to restore the locked commits. If Rex is running, use `bxtr sync --reload` instead.

Check the commits against the original `plugins.lock.json`. [`bxtr update`](commands.md#bxtr-update) can change those commits.
