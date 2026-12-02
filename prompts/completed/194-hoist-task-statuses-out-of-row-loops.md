---
status: completed
summary: Hoisted the per-row task-status map build out of the Goals and Topics row loops and added a TotalAlloc regression spec proving the 200-row run allocates under 2x the 10-row run
execution_id: vault-ui-hoist-statuses-exec-194-hoist-task-statuses-out-of-row-loops
dark-factory-version: v0.198.17
created: "2026-12-02T12:48:10Z"
queued: "2026-12-02T12:48:10Z"
started: "2026-12-02T12:48:57Z"
completed: "2026-12-02T12:52:48Z"
---

# Hoist the per-row task-status lookup out of the Goals and Topics row loops

<summary>
- The Goals view stops rebuilding the whole task-status map once per goal row.
- The Topics view stops doing the same once per topic row.
- Both build the map once per request (once per vault for Topics).
- Blocker resolution and the response payloads stay byte-identical.
- A test proves the allocation no longer scales with the number of goal rows.
- `make precommit` passes.
</summary>

<objective>
Hoist `b.taskStatuses(vault.VaultName)` out of the per-row loops in the Goals and Topics views so each request builds the map once instead of once per row. With 428 goals over 56,497 cached tasks the current shape performs 428 × 56,497 iterations, allocates about 13.5 MB per row, and spends 79% of its allocation profile inside `filterTasks`; the wall time is garbage collection, not compute.
</objective>

<context>
Read `docs/dod.md` for the project's Definition of Done and bborbe Go conventions, and `docs/task-list-rebuild-cost.md` for the existing allocation-measurement method and benchmark precedent.

- `pkg/board/goals.go` — `goalsForVault` builds `rows`, then loops calling `b.goalResponse(...)` (the `responses := make([]api.GoalResponse, 0, len(rows))` block). `goalResponse` calls `b.uncompletedBlockers(b.taskStatuses(vault.VaultName), item.BlockedBy)` — this is the per-row call. Goal rows come from `b.ops.List(vault).Execute(...)`, not from `vaultapi.Source`; the source only feeds `goalPageFieldsByGoal`.
- `pkg/board/tasks.go` — `buildTaskRows` already hoists `statuses := b.taskStatuses(vault.VaultName)` once before its row loop and passes it to `deriveTaskRow`. That is the precedent this prompt follows.
- `pkg/board/topics.go` — the outer loop iterates `selected` vaults; the inner loop iterates `items`. Inside the inner loop: `blockers := b.uncompletedBlockers(b.taskStatuses(vault.VaultName), item.BlockedBy)`.
- `pkg/board/tasks.go` — `taskStatuses(vaultName)` builds a `map[string]string` from `b.source.Tasks(vaultName)` and already handles a nil `b.source`; `uncompletedBlockers(statuses, blockedBy)` consumes that map.
- `pkg/vaultapi/source.go` — `Tasks(vaultName)` calls `filterTasks`, which allocates a `len(all)` slice and scans the whole cached task list. This is the allocation the hoist removes from the row loop.
- `pkg/vaultapi/source.go` — `NewSourceFromData(tasks, goals, topics, vaults)` is the test seam: it primes a `*Source` with fixed data, no client and no poller.
</context>

<requirements>
1. In `pkg/board/goals.go`, compute `statuses := b.taskStatuses(vault.VaultName)` once in `goalsForVault` before the `responses` loop. Pass the map into `goalResponse` as a new parameter and use it there instead of calling `b.taskStatuses`.
2. In `pkg/board/topics.go`, compute `statuses := b.taskStatuses(vault.VaultName)` once per vault, before the inner `for _, item := range items` loop, and use it inside that loop. Do not hoist it outside the vault loop — the map is keyed by vault name.
3. Keep behaviour identical: same map contents, same `uncompletedBlockers` semantics, same response fields and ordering.
4. Add a regression test in the existing `board_test` package that proves per-request allocation no longer scales with the number of goal rows. Goal rows come from the ops list, not from `vaultapi.Source`: seed the fake list's `"23 Goals"` entry with 10 items in one harness and 200 items in a second (`h.list.items["23 Goals"] = []ops.TaskListItem{...}`, as the existing `ListGoals` specs do), and keep the `*vaultapi.Source` identical across both runs — a fixed task set built with `NewSourceFromData` whose tasks carry `Vault: vault.VaultName`, and the same goal set in both. `goalPageFieldsByGoal` walks every source goal on each request, so varying the source goal count would move the measurement for a reason unrelated to the row loop. Use a task set large enough that the hoisted fixed cost dominates per-row response bytes (a few thousand tasks; `filterTasks` allocates `make([]Task, 0, len(all))`, ~1.2 MB at 5,000). Measure bytes, not allocation count: `testing.AllocsPerRun` returns the average number of allocations, and `goalResponse` allocates several pointers per row, so the count ratio stays ~20× at 200 vs 10 rows both before and after the hoist. Measure `runtime.ReadMemStats(...).TotalAlloc` deltas around `ListGoals` and assert the 200-row run allocates less than 2× the 10-row run. A `BenchmarkListGoals` reporting `B/op` under `-benchmem` (matching `BenchmarkBuildTaskRows`) may be added for the record, but it does not replace the assertion: `make precommit` runs `go test` without `-bench`, so a benchmark alone would never execute. Add the same case for the topics path, seeding `h.list.items["23 Topics"]`. The test must fail against the pre-change shape, where the per-row `taskStatuses`/`filterTasks` cost makes the 200-row run allocate ~20× the 10-row run.
5. Add a `perf:` bullet under `## Unreleased` in `CHANGELOG.md`; create the section at the top if absent.
</requirements>

<constraints>
- Use `errors.Wrap` / `errors.Errorf` from `github.com/bborbe/errors`; never `fmt.Errorf`.
- Tests use Ginkgo v2 / Gomega in the existing board test package; follow the style already there.
- Do NOT change the response payload shape or any other board behaviour.
- Do NOT change `pkg/vaultapi/source.go` — the `filterTasks` allocation itself is out of scope for this prompt.
- Do NOT change the task snapshot path (`pkg/board/tasks.go` `buildTaskRows` / `recomputeDependentBlockers`); `buildTaskRows` already hoists `statuses` once (and is the pattern requirement 1 follows), while `recomputeDependentBlockers`' per-changed-row call is out of scope for this prompt.
- Do NOT change the `blockers` sub-benchmark in `pkg/board/bench_internal_test.go`; it attributes the task path, not the Goals/Topics row loops.
- Do NOT commit — dark-factory handles git.
- Preserve the nil-`b.source` behaviour that `taskStatuses` already has.
</constraints>

<verification>
- `make precommit` passes.
- `grep -c 'b.taskStatuses(vault.VaultName)' pkg/board/goals.go pkg/board/topics.go` returns `1` for each file.
- `go test -race ./pkg/board -count=1` passes, and the new allocation spec asserts the 200-row run's `TotalAlloc` delta is below 2× the 10-row run's in the same run — a ratio the pre-change shape's ~20× cannot satisfy.
</verification>
