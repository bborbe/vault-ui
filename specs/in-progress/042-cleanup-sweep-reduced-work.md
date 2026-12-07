---
status: draft
branch: docs/cleanup-reduced-work-spec
---

## Summary

- The cleanup sweep has never completed a pass on this machine, and three separate attempts to make it finish have failed.
- All three tried to make a full scan of every vault file survive a deadline. The scan is the cost; the deadline was never the problem.
- This spec proposes a sweep that does not enumerate every file at all, and records what was measured so the next attempt does not repeat the same three failures.

## Problem

`vault-ui`'s cleanup sweep walks every configured vault every five minutes to clear stale `claude_session_id` markers, repair display names, and re-bind empty session ids.

On 2026-11-29 the four vaults held **55 230** `.md` files (`private-agent/tasks` 31 003, `private-personal/25 Tasks` 14 254, `seibert-agent/tasks` 9 090, `seibert-brogrammers/25 Tasks` 1 770). Every pass logged `Exception processing vault … context deadline exceeded`; the log carried **11 188** such lines and the process peaked at **115 % CPU** for roughly 35 seconds per cycle.

## Three attempts, all failed

| Attempt | Change | Result |
|---|---|---|
| 1 | Raise the per-pass bound from 2 min to 10 min (`vault-cli v0.203.1`) | **110.5 % CPU sustained for 2 h 05**, `files read` still 0 |
| 2 | Move the parse into `pkg/index` behind `ListPages` (PR #277, `v0.125.0`) | burst, then silence; no `files read` |
| 3 | Chunk the build (spec 025) | audited infeasible — a key is one folder and vault-cli exposes no partial-folder build |

**What the measurements actually say.** The index build is not being cut off by a deadline — it is prohibitively slow. At 23:11 on 2026-12-01 the process sat at 19.7 % CPU and was writing page warnings, i.e. actively parsing, two hours after it started. 55 230 files at that rate is hours of work, and it repeats from scratch on every restart.

The service has since cycled through pids 5205 → 7671 → 19231 → 1665 → 61279 without producing a single `files read` line.

## Results

**AC0 satisfied 2026-12-07 20:53** — `kill -QUIT` on the live pid produced a full dump (3 416 lines, saved at `/tmp/vault-ui-goroutine-dump.txt`). What it shows:

- **The loop is not wedged.** Both cleanup goroutines are in `[select]`: `RunLoop` at `cleanup.go:192` (the inter-pass timer) and `pageIndex.Rescan` at `index.go:628` (`WaiterDuration.Wait`). A wedged pass would show them inside the build. They are between passes, which is normal.
- **A second, different error is present:** `ERROR page index rebuild failed vault=/Users/bborbe/Documents/Assistant/Data pagesDir="24 Tasks" error="open …: operation not permitted"`. That is a **macOS TCC permission denial**, not a timeout, and it comes from `directoryLister.ListFiles` (`index.go` build path). Whatever else is true, that vault cannot be indexed at all.
- The big vaults still show `context deadline exceeded`, so both failures coexist: a permission denial on one vault and a too-slow build on the others.

**Consequence for the designs below.** The permission denial is a configuration problem, not a design problem, and it must be fixed first — it will keep producing errors no matter how cheap the sweep becomes. The slow build remains the design problem.



A goroutine dump was attempted on the live pid (`kill -QUIT`) but **captured nothing** — no stacks reached the log, and launchd restarted the process. So it is not yet established whether the build is merely slow or is also blocked somewhere. Any design below must be preceded by a successful dump, taken with the process attached and its stderr captured.

## Desired Behavior

1. A cleanup pass completes within its 5-minute interval and logs `[Cleanup] Pass complete`.
2. A pass reads a bounded, small number of vault files — it does not enumerate the vault.
3. Stale markers are still cleared, display names still repaired, empty ids still re-bound.
4. A restart does not restart the cost from zero.

## Candidate designs

**A. Registry-driven sweep.** The sweep already knows which sessions this instance launched (`launchregistry`). Work outward from that set: for each launched session, resolve its task and check only that file. Cost scales with sessions, not files. Weakness: it cannot find markers written by a previous process, so those would only be cleared by a periodic full pass.

**B. Persisted index.** Keep vault-cli's `pkg/index` but back it with a bolt store so a restart hydrates instead of rebuilding. Weakness: the *first* build is what fails, and a store can only hydrate from a build that already published.

**C. Narrow the population.** Only sweep vaults with recent activity (mtime within the window), or only task files whose frontmatter carries a session marker — found via a cheap grep rather than a full parse.

These are not exclusive. A plausible answer is A for the steady state plus B for the recovery pass.

## Acceptance Criteria

- **AC0** — A goroutine dump is captured from a live, actively-building process and recorded in this spec's Results. No design is approved before this.
- **AC1** — ≥6 `[Cleanup] Pass complete` lines carrying the `cleanup.go:` prefix in a 40-minute window on the deployed pid, and zero `Exception processing vault` lines.
- **AC2** — Every pass logs the number of vault files it **read**; that number is under 10 % of 55 230, including the first pass after a restart.
- **AC3** — A task with a non-UUID `claude_session_id` still gets a repaired display name; a task with an empty id whose session this instance launched is still re-bound.
- **AC4** — A second process start reaches a working sweep in under a quarter of the first start's time.

## Constraints

- `pkg/mutations` keeps reading disk directly; only the cleanup's list source changes.
- The clearing rules in `docs/cleanup-retention-invariant.md` still govern what may be cleared.
- No new configuration knobs.

## Non-goals

- Optimising vault-cli's parser.
- Changing the board's list reads (`pkg/vaultapi.Source`).

## Failure Modes

| Trigger | Expected behavior | Detection |
|---|---|---|
| Registry is empty at startup | Fall back to one full pass, then registry-driven | a `fallback full pass` log line |
| A session's task file was deleted | Skip it; do not error | — |
| Persisted store is corrupt | Discard and rebuild | a `store discarded` line |
| The sweep still cannot complete | Stop cycling and log once, rather than retrying every 5 min | `sweep disabled` line |
