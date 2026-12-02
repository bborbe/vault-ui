---
status: completed
summary: Added a 100,000-task board list speed guard that fails make test when any list path's -race median exceeds 1 s, with exact status-filtered set assertion and measured baselines recorded in docs and CHANGELOG
execution_id: vault-ui-guard-exec-196-board-speed-guard
dark-factory-version: v0.199.11
created: "2026-12-02T16:46:58Z"
queued: "2026-12-02T16:46:58Z"
started: "2026-12-02T16:56:03Z"
completed: "2026-12-02T17:02:07Z"
---

# Guard board list speed at 100,000 tasks

<summary>
- The board's test suite gains a 100,000-task guard that fails when a list request exceeds 1 s.
- The guard builds an in-memory corpus of 100,000 in_progress tasks and 5,000 recently completed tasks.
- The status-filtered task list must return exactly the 100,000 in_progress rows, not all 105,000.
- Goals and topics are timed on the same corpus.
- The guard runs under make test, so a speed regression fails the build.
- No production code changes.
</summary>

<objective>
Add a regression guard so a board list request that exceeds 1 s at 100,000 tasks fails `make test`, making the next speed regression visible in the build instead of being found by hand months later.

<context>
Read `CLAUDE.md` (gitignored) for the dark-factory, build and test conventions.
Read the exemplars before writing:
- `pkg/board/allocation_test.go` — Ginkgo v2 external test package, `allocationSource()`, `goalItems`, `topicItems`, `measureAlloc`.
- `pkg/board/board_test.go` — `newHarness`, `h.list.items`, `h.source`, `h.build()`, `baseTime`.
- `pkg/board/tasks.go` — `ListTasks` renders the task-snapshot store; `buildTaskRows` fills it from `b.ops.List(vault).Execute(...)`; `visibleRow` drops a completed row whose `CompletedDate`/`ModifiedDate` is older than the 8-hour `LookbackHours`; `taskStatuses` reads `b.source`.
- `pkg/board/board.go` — `TaskQuery`, `GoalQuery`, `TopicQuery`, the `Board` interface.
- `pkg/board/board_suite_test.go` — `suiteConfig.Timeout = 60 * time.Second`.
- `pkg/vaultapi/listop.go` — `NewListOperation`, `statusFilters`, `matchesFilters`.
Container coding guides:
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md` — Ginkgo v2 / Gomega, external test package.
- `docs/task-list-rebuild-cost.md` — the project's measurement record. Its pre-registered decision rule covers rebuild causes and a `/api/tasks`-to-`/api/vaults` p50 ratio (≤ 5×), not a wall-clock bound; the 1 s bound in this prompt is the operator's, so record the measured median in this doc when the guard lands.
</context>

<requirements>
1. Add `pkg/board/speed_guard_test.go` in the external `board_test` package, following the Ginkgo v2 / Gomega structure of `allocation_test.go`.
2. Add `guardItems() []ops.TaskListItem`: 100,000 entries with `Name: "GuardTask<i>"`, `Status: "in_progress"`, and 5,000 entries with `Name: "GuardDone<i>"`, `Status: "completed"`, each carrying `CompletedDate: baseTime.Add(-time.Hour).Format(time.RFC3339)` so `visibleRow` keeps it inside the 8-hour `LookbackHours` window. Seed the fake list with `h.list.items["24 Tasks"] = guardItems()` — `ListTasks` renders the snapshot built from `b.ops.List`, not from `h.source`.
3. Add `guardSource() *vaultapi.Source` via `vaultapi.NewSourceFromData`: 105,000 `vaultapi.Task` entries (`Title: "GuardTask<i>"`/`"GuardDone<i>"`, `Vault: vault.VaultName`, `Status: "in_progress"`/`"completed"`) so `taskStatuses` scans all 105,000 titles — a missing `Vault` field makes `Tasks("Personal")` return nothing and silently skips the scan — plus 200 `vaultapi.Goal` and 200 `vaultapi.Topic` entries with `Vault: vault.VaultName`. Seed `h.list.items["23 Goals"] = goalItems(200)` and `h.list.items["23 Topics"] = topicItems(200)`.
4. Build the harness: `h := newHarness()`, then set `h.list.items["24 Tasks"]`, `h.list.items["23 Goals"]`, `h.list.items["23 Topics"]`, and `h.source = guardSource()`, then `h.build()`.
5. Warm each path once, then time each of these 5 times and take the median, calling `runtime.GC()` between runs so the previous response set does not inflate the next sample: `ListTasks(ctx, board.TaskQuery{Statuses: []string{"in_progress"}})`, `ListGoals(ctx, board.GoalQuery{UpcomingHours: 8})`, `ListTopics(ctx, board.TopicQuery{UpcomingHours: 8})`. Each median must be under 1 s. Also time the served task entry point: call `ListTasksBody(ctx, board.TaskQuery{Statuses: []string{"in_progress"}})` once to build the body, then time 5 warm hits and require a median under 1 s. `GET /api/tasks` is served by `pkg/handler/api_tasks.go` → `ListTasksBody`; `ListTasks` is only its `Project` seam, so timing `ListTasks` alone leaves the served wrapper (cache lookup, signal comparison, encode) unguarded.
6. Assert the `ListTasks` result set equals exactly the 100,000 in_progress names (compare a set, not a count). A dropped status filter returns 105,000 rows and must fail.
7. Give the guard spec an explicit `SpecTimeout` and raise `board_suite_test.go`'s `suiteConfig.Timeout` if the 100,000-row fixture needs it; the current 60 s budget is too tight under `-race`.
8. The 1 s bound applies under `go test -race`, because `make test` runs `go test -race ./...`. Do not spawn a subprocess — the repo's test conventions forbid it. If the measured median exceeds 1 s, do not weaken the bound and do not commit a looser threshold; stop and report the measured median so the operator can decide.
9. Do not change production code. Test files only (including `board_suite_test.go` if the suite timeout needs raising).
10. Add a `CHANGELOG.md` entry under `## Unreleased` per `docs/dod.md` (the file has no `## Unreleased` heading today; add it above the topmost version). Also record the measured median and the 1 s bound in `docs/task-list-rebuild-cost.md`, which currently pre-registers only the p50 ratio criterion — the guard's baseline has no other home.
11. Before finishing, re-run `<verification>` and confirm it passes; walk each requirement above against the change.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.
- No production code change; no new dependency.
- Test data is built in memory; never read the vault or call `vault-cli` or any network.
- No subprocess in tests (`CLAUDE.md` § Test conventions).
- Repo-relative paths in requirements; container paths only for the mounted repo (`/workspace`) and the claude dir (`/home/node/.claude`).
</constraints>

<verification>
export PATH=/usr/local/go/bin:$PATH
ROOTDIR=/workspace make precommit
</verification>
