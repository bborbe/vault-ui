---
status: draft
branch: feat/cleanup-page-index-chunked
---

## Summary

- The cleanup sweep still never completes a pass: it parses every vault file inside a bound it cannot meet, and the shipped page-index fix failed for the same reason one layer down.
- The page index's build is capped at a 2-minute compile-time constant inside vault-cli, and the four configured vaults take longer than that to parse.
- This spec makes the build finish by doing less per tick and remembering what it did, instead of trying to finish in one bound.
- It first answers an open question the previous attempt raised and never explained: a deployed pass that never returned at all.
- The sweep's list reads then cost no parse, which is what the original task's SC1–SC3 measure.

## Problem

`vault-ui`'s cleanup sweep lists every vault every five minutes. On 2026-11-29 the four vaults held **55 230** `.md` files (14 072 / 30 298 / 9 090 / 1 770), of which **12 569** carried a `claude_session_id`. Parsing all of them exceeded `DefaultSetFieldTimeout` (10 s, `pkg/cleanup/cleanup.go:55`), so every pass logged `Exception processing vault … context deadline exceeded` — 11 188 lines, peak **115.0 %** CPU per pass measured over two cycles.

PR #277 (merged, released as `v0.125.0`) moved the parse into vault-cli's `pkg/index` and wired it into the sweep. It did not work:

```
E1201 16:27:35 … 20483 cleanup.go:211] [Cleanup] Exception processing vault private-agent:
    list tasks: list pages: page index build: context deadline exceeded
```

The index is correctly wired — the failure moved from `list pages:` to `page index build:`, proving the call reaches the index. But the build itself is bounded too: `pageIndex.execute` wraps every build in `context.WithTimeout(context.WithoutCancel(ctx), rebuildTimeout)` (`vault-cli@v0.200.7/pkg/index/index_build.go:201`), and `rebuildTimeout` is `2 * time.Minute` (`index.go:35`). A caller cannot warm outside it, and the vaults need longer.

The service was rolled back to `v0.124.1` on 2026-12-01 17:50.

## Open question this spec must answer first

After `v0.125.0` was deployed, the process burned **~200 % CPU for ~25 minutes**, then went silent: no `Pass complete`, no `files read`, no exception, and the log stayed untouched for 27+ minutes while the process idled at 1.8 %.

A 2-minute build bound does not explain a pass that never returns. Every design in this spec rebuilds on that same code path, so the first acceptance criterion is diagnostic, not constructive: **establish why the pass did not return** (blocked goroutine, unbounded retry, lock held across the timeout) before changing the build.

If the cause is a bug independent of the bound, it is fixed on its own merits and the rest of this spec is re-scoped.

## Desired Behavior

1. The sweep completes a pass for all four vaults within its own `CleanupInterval` (5 min), logging `[Cleanup] Pass complete` with the Go glog prefix.
2. Each pass logs `[Cleanup] files read=N`, a process-wide delta, and N is under 10 % of the indexed population once the index is fully built.
3. The index build never runs inside a bound it cannot meet: it either finishes within vault-cli's `rebuildTimeout` or is chunked so that each unit of work does.
4. A partially built index serves nothing wrong: a folder not yet indexed is reported as not-yet-indexed, never as empty.
5. Build progress survives a restart — a second start does not re-parse everything.
6. The cleanup's list semantics are unchanged: same markers cleared, same display names repaired, same tasks/goals/topics listed.

## Acceptance Criteria

- **AC1** — `grep '\[Cleanup\] Pass complete' ~/Library/Logs/vault-ui.log` returns ≥6 Go-prefixed lines in a 30-minute window on the deployed pid, and `grep 'Exception processing vault'` returns zero for the four vaults in the same window.
- **AC2** — Every sweep pass after the index is fully built logs `files read=N` with N < 5 500.
- **AC3** — The startup build logs, per folder, a completion line carrying the page count and duration; the sum of the page counts equals the population the sweep would otherwise parse (≥55 230 at the 2026-11-29 measurement).
- **AC4** — Restarting the process a second time reaches a fully built index in under a quarter of the first start's duration, evidenced by the two durations in the log.
- **AC5** — A task file written after the index is fully built is visible to the next pass (write a scratch task, wait one pass, confirm its marker is reconciled).
- **AC6** — The open question above is answered in this spec's Results with the evidence that settled it.

## Constraints

- One repo: `bborbe/vault-ui`. `vault-cli` stays pinned at `v0.200.7`; do not raise `rebuildTimeout` and do not vendor a fork.
- `pkg/mutations` keeps reading disk directly — only the cleanup's list store is the index.
- The sweep's clearing behaviour is unchanged; `docs/cleanup-retention-invariant.md` still governs what may be cleared.
- No new configuration knobs: the chunk size and the persistence path are constants or derived, not settings.
- bborbe Go conventions per `docs/dod.md`.

## Failure Modes

| Trigger | Expected behavior | Recovery | Detection |
|---|---|---|---|
| A folder's build still exceeds the chunk bound | That folder stays not-yet-indexed; the sweep skips it and logs which | Next tick continues from the persisted offset | `files read` absent for that vault; a `not indexed` log line |
| Persisted state is corrupt or from an older schema | Discard it and rebuild from zero | Automatic on the next start | A `store discarded` log line |
| A file changes while its folder is being chunked | The chunk's stat-diff picks it up on the next chunk | Next chunk | — |
| The process is killed mid-build | The persisted offset is whatever was last committed; a restart resumes | Automatic | AC4's second-start duration |
| The pass still never returns (the open question) | Diagnosed and fixed before the build change lands | — | AC6 |

## Non-goals

- Changing `vault-cli`'s index internals.
- Any change to the board's list reads (`pkg/vaultapi.Source`).
- Speeding up the build itself; this spec bounds it, it does not optimise parsing.
