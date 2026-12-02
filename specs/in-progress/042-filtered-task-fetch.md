---
status: verifying
approved: "2026-12-02T14:55:21Z"
generating: "2026-12-02T14:56:19Z"
prompted: "2026-12-02T15:52:30Z"
verifying: "2026-12-02T16:11:17Z"
branch: dark-factory/filtered-task-fetch
---

## Summary

- The board stops downloading every task from vault-api; the poll fetches only the rows the default view shows.
- The default statuses (`todo`, `next`, `in_progress`, `hold`, `backlog`) are fetched in one query; the Done column fetches completed rows within the existing 8-hour lookback.
- `aborted` is fetched per request when the operator selects it — it is 4.37 MB, so it cannot sit in the default poll.
- A blocker absent from the polled set is treated as resolved, so a blocker completed long ago renders no badge; with `backlog` in the poll, the only absent statuses are terminal.
- The assignee dropdown reads the vault-scoped vault-api `GET /api/v1/assignees`, merged with optimistic pending writes.
- Evidence is bytes transferred and idle CPU, before and after — not the absence of a timeout.

## Problem

The board's poll downloads every task in every served vault every 10 s and re-parses the 35 MB payload each tick. Measured 2026-12-02: `GET /api/v1/tasks` unfiltered returns 35,175,349 B; vault-ui sits at ~144 % of one CPU core while idle; at load average ~97 the fetch crosses the 5 s client timeout and the board shows "vault-api unavailable". The timeout is load-induced, not permanent — at load ~31 the same request returns in 0.29–0.74 s — but the 35 MB payload is what creates that load. The default view needs a fraction of those rows: 93 % of the corpus is terminal, and `aborted` alone is 4.37 MB of it.

The assignee change is a consequence, not a second feature: `ListAssignees` (`pkg/board/vaults.go`) walks the same snapshot this change shrinks, so a name that appears only on completed or aborted rows would vanish from the dropdown unless it reads vault-api directly.

## Goal

At 56,552 indexed tasks across the served vaults (the five private vaults carry the bulk), the default poll transfers under 5 MB per fetch, the board averages under 10 % of one CPU core over a 5-minute idle window, and every status view renders the same rows it renders today — including `backlog` and `aborted` when selected.

## Non-goals

- The `updated_since` **delta** fetch (own follow-up task: [[Add updated_since Delta Fetch to the vault-ui Poll]]). The completed query uses `updated_since` as a *window bound*, not as a delta.
- Any vault-api code change: PR #91 (vault + multi-value status/phase) and PR #92 (vault-scoped assignees) are prerequisites, merged before this change.
- The cleanup sweep: it reads the page index and vault-cli, never the vault-api `Source` cache.
- Rendering, layout or interaction changes.
- `private-trading` and `private-gaming` — not registered in this instance.

## Alternatives Considered

- **Filtered snapshot poll + per-request `aborted` (chosen).** One default-status query, one recent-completed query, and a per-request fetch for `aborted`. Removes the 35 MB payload while keeping every view.
- **All-statuses poll.** Rejected: the active union including `aborted` measures 6,594,274 B — over the 5 MB target — because `aborted` alone is 4,373,982 B.
- **Per-view on-demand queries.** Every view request queries vault-api. Removes the cache but makes every render depend on a live round trip and loses the revision/refresh machinery.
- **Delta fetch only.** Deferred: needs delete and transition handling; the filtered snapshot already meets the target.

## Do-Nothing Option

Do nothing and the board stays load-bound: the 35 MB re-parse keeps a core busy, and any busy moment pushes the poll past the 5 s timeout, bringing back the "vault-api unavailable" banner. The board is the fleet's supervision surface, so that is a recurring operational cost, not a one-off.

## Assumptions

- vault-api's filtered queries are fast: the default-status union plus the recent-completed set measured 2,427,001 B total and well under 1 s; `aborted` (4,373,982 B) is only fetched on request.
- `LookbackHours = 8` (`pkg/board/board.go`) is the Done column's window; the completed query uses `status=completed&updated_since=<now-8h>`.
- The five private vaults carry the 56,497 rows the parent goal names; the other served vaults are additive and included in the poll (total 56,552).
- PR #91 and PR #92 are merged and released before deploy.

## Desired Behavior

1. The poll fetches the default statuses (`todo`, `next`, `in_progress`, `hold`, `backlog`) in one query and recent `completed` within `LookbackHours` in a second, merges and dedupes by vault+id; goals and topics keep their full fetch.
2. Selecting `aborted` issues a per-request fetch for that status, independent of the poll cache, so a poll tick cannot empty the view.
3. The per-vault page/session revision counters advance on a content change and not on a no-op poll, computed over the merged lists.
4. A blocker absent from the polled set is treated as resolved; with every open status in the poll, an absent blocker is terminal, so a blocker completed long ago renders no badge without a per-blocker lookup.
5. The assignee dropdown reads vault-api's vault-scoped `/api/v1/assignees`, unioned with pending-overlay assignee values.
6. The poll logs each task request URL at Info, so AC1 and AC3 have a producer.

## Constraints

- The per-vault page/session revision counters must keep advancing on a content change and not on a no-op poll, computed over the merged lists.
- The pending-write overlay must keep working: a board write (including an optimistic assignee change) is visible on the next read before the poll reflects it. See `docs/optimistic-writes.md`.
- `LookbackHours = 8` is the Done column's window; the completed fetch uses the same value.
- `backlog` is in the default poll; `aborted` is reachable through a per-request fetch, so neither view is ever silently empty.
- The cleanup sweep must not be modified.
- The poll keeps the last-good cache on an error; a partial fetch must not serve a half-swapped set.
- vault-api's `status` is a union only after PR #91; without it, `query.Get("status")` narrows to the first value and the board loses rows.

## Failure Modes

| Trigger | Expected behavior | Recovery |
|---|---|---|
| Default query succeeds, completed query fails | Keep the last-good cache for both; set unavailable; do not swap a half set. | Restart vault-ui after vault-api recovers; the next poll swaps. |
| A task transitions between the two non-atomic queries | Dedupe the merged set by vault+id; the newer row wins. | None needed; the next poll reconciles. |
| PR #91 absent: `status` is single-valued | The multi-value query silently narrows to the first value (`todo`), returning 0 rows. | Block deploy: the pre-deploy version check refuses. |
| `aborted` per-request fetch fails | The view shows its last-good rows and an error; the poll is unaffected. | Retry on the next selection or refresh. |
| A blocker is absent from the polled set | Treat it as resolved (no badge); every open status is in the poll, so an absent blocker is terminal. | None; documented trade-off for a deleted blocker. |
| vault-ui clock skew at the 8 h boundary | Completed rows outside the window are dropped or duplicated. | Compare the Done count to 306; widen the window if it differs. |
| Assignees endpoint rejects `vault` | Fall back to the unfiltered set and log. | The vault-scoped AC catches it before deploy. |

## Security / Abuse Cases

- The per-request `aborted` query and the assignees query build no URL path from user input beyond the fixed status/vault vocabulary.
- The poll and per-request fetches must not follow redirects to arbitrary hosts; the client stays bound to the configured vault-api base URL.
- No credential or secret is added to a request or a log line.

## Acceptance Criteria

- [ ] **AC1: the default poll transfers under 5 MB and completes in under 1 s warm.** Evidence: a recording fake `Client` drives `Source.poll` and asserts exactly two filtered `/api/v1/tasks` requests (default-status union + recent completed, no unfiltered call); `curl -s -o /dev/null -w '%{size_download} %{time_total}'` on the same URLs totals under 5 MB and each completes in under 1 s. Measured baseline: 2,427,001 B (goals/topics excluded; they are < 14 KB each). Unfiltered was 35,175,349 B.
- [ ] **AC2: the board is light when idle.** With one browser tab on the board and no interaction, vault-ui averages under 10 % of one CPU core over a 5-minute window (`top -l` / `pidstat`, process restarted first), down from ~144 %.
- [ ] **AC3: the poll is filtered and its cadence is observable.** The poll logs each task request URL at Info; the log shows ≥12 `/api/v1/tasks` URL lines per minute (two queries × six ticks), every task line carries a filter, and the recording fake client sees no unfiltered `/api/v1/tasks`.
- [ ] **AC4: every status still renders (the anti-laziness criterion).** With the default-status union selected, the `/api/tasks` response's per-status counts equal the baseline — `todo` 0, `next` 2268, `in_progress` 941, `hold` 173, `backlog` 397 — and selecting `aborted` renders 7421 rows, still present after two consecutive poll ticks (≥20 s). A fetch that drops any status fails.
- [ ] **AC5: the Done column still shows recent completions.** The Done column renders 306 cards (completed within 8 h at baseline), and the completed fetch uses the 8 h `LookbackHours` window.
- [ ] **AC6: the blocked-by badge is still correct.** A task whose blocker completed before 2026-11-01 renders **no** blocked-by badge (asserted on the row's DOM subtree); a task blocked by a `backlog` task, and a task blocked by an `in_progress` task, each render the badge.
- [ ] **AC7: the assignee dropdown is unchanged, global, vault-scoped and overlay-aware.** `/api/assignees` returns 45 named (baseline) including a name that appears only on a completed row; `/api/assignees?vault=<one>` narrows to that vault's names; after an optimistic assignee write, the new name appears before the next poll.
- [ ] **AC8: nothing regresses.** `make precommit` green; `go vet -tags e2e ./e2e/` and `go vet -tags parity_selftest_body_diverge ./pkg/handler/` green; the cleanup sweep's existing tests pass unchanged.

## Verification

### Container-executable

```
export PATH=/usr/local/go/bin:$PATH
ROOTDIR=/workspace make precommit
go vet -tags e2e ./e2e/
go vet -tags parity_selftest_body_diverge ./pkg/handler/
test -z "$(gofmt -l e2e/)" || { gofmt -l e2e/; exit 1; }
```

### Operator-executable

- Pre-deploy: confirm the running vault-api carries PR #91 (a multi-value `status` query returns the union, not the first value).
- Deploy locally (`make -C ~/Documents/workspaces/vault-ui build`, `launchctl kickstart -k gui/$(id -u)/com.github.bborbe.vault-ui`).
- `TS=$(date -u -v-8H +%Y-%m-%dT%H:%M:%SZ); curl -s -o /dev/null -w '%{size_download} %{time_total}\n' 'http://127.0.0.1:9091/api/v1/tasks?status=todo&status=next&status=in_progress&status=hold&status=backlog' "http://127.0.0.1:9091/api/v1/tasks?status=completed&updated_since=$TS"` — total under 5 MB.
- Sample vault-ui CPU over 5 minutes idle — under 10 %.
- Open the board; compare the default counts, the Done column, the `backlog` and `aborted` views, blocked-by badges and the assignee dropdown (global and vault-scoped) against the baselines above.

## Suggested Decomposition

| # | Prompt focus | Covers behavior | Covers ACs | Depends on |
|---|---|---|---|---|
| 1 | Default-status + recent-completed poll, per-request `aborted`, merge/dedupe, revision, request-URL logging | 1, 2, 3, 4, 6 | AC1, AC2, AC3, AC4, AC5, AC6 | vault-api #91 |
| 2 | Assignee dropdown reads vault-api `/api/v1/assignees` (vault-scoped, overlay-merged) | 5 | AC7 | vault-api #92 |
| 3 | Evidence and regression pass: per-status counts, e2e harness, cleanup unchanged | — | AC4, AC8 | 1, 2 |
