# Activation and recovery

Run `go test -v ./internal/store -run TestActivationFaults` to replay each failure from an empty installation and a confirmed one. Run `go test ./internal/store -run '^$' -fuzz FuzzActivationSequence -fuzztime 30s -parallel 2` to vary the order of failures and confirmations.

```mermaid
stateDiagram-v2
    [*] --> Ready
    Ready --> Validating: sync, add, update or remove
    Validating --> Ready: rejected, keep installation
    Validating --> Publishing: candidate accepted
    Publishing --> Ready: failure before active rename, restore old lock
    Publishing --> Active: active link switched
    Active --> Active: sync or journal cleanup failed, recover new lock
    Active --> Active: reload failed or unconfirmed, keep last live
    Active --> Confirmed: Rex reports expected generation and config
    Confirmed --> Ready: retain new live generation
    Active --> Ready: next command without confirmation
```

The rename determines which lock recovery restores. A later error can leave the new generation active on disk even when the command exits unsuccessfully. The journal covers the lock and active link. After a process interruption, a saved `plugins.lua` may still need `bxtr sync`.

| Failure point | Active after recovery | Live after recovery |
| --- | --- | --- |
| Journal write, lock write, active rename | Original or absent | Last confirmed or absent |
| Directory sync after rename, journal removal | New | Last confirmed or absent |

`just verify revisions` exercises the built CLI with local Git and a Rex stand-in. Inspect `artifacts/revisions/` for the transcript, pins, and generation targets. Use `just acceptance` for actual server confirmation and reload mismatches.
