---
status: completed
summary: Replaced per-row row-state lookups with a batch-refreshed board cache, added stale marking, session_state_stale fields, and the direct running read-back route with tests and docs.
execution_id: vault-ui-row-state-fixes-exec-227-row-state-batch-cache
dark-factory-version: v0.201.6
created: "2026-12-22T18:20:00Z"
queued: "2026-12-22T17:36:06Z"
started: "2026-12-22T17:48:48Z"
completed: "2026-12-22T18:04:35Z"
branch: feat/row-state-fixes
task: a02406c2-8aec-4569-9c19-59ba2f4aa997
---

# Read row states from a batch cache refreshed off the request path

<summary>
- The board reads every card's session state from one batch call to claude-wrapper, never one call per row
- The batch is refreshed on a short timer off the request path, with one overall time limit
- A failed refresh keeps the last answer and marks it stale instead of turning it into "not live"
- A state change broadcasts one board event; an unchanged refresh broadcasts nothing
- vault-ui no longer answers "no session" or "unknown" itself for any row
- The click read-back reads the row directly instead of the slow list rebuild
</summary>

<objective>
Replace the per-row, on-request row-state lookup with a board-owned cache refreshed
off the request path through claude-wrapper's batch endpoint
`POST /api/1.0/row-states`, so a rebuild is fast, a hanging wrapper cannot hold a
request, a stale answer is kept and marked old, and every state shown is
claude-wrapper's answer. Add the direct running read-back route so a click waits
on the row, not on the list rebuild.
</objective>

<context>
Read `pkg/board/rowstate.go` — the current per-row `resolveRowState` (gate, timeout, semaphore, literal `no session`/`unknown`).
Read `pkg/board/board.go` (`Deps`, `RowStateSource`, `New`), `pkg/board/tasks.go` (`ListTasks`, `buildTaskRows`, `deriveTaskRow`, `refreshTaskRows`, `abortedTaskRows`, `taskResponse`, `taskSnapshotSignals`), `pkg/board/goals.go` (`goalResponse`), `pkg/board/topics.go` (`ListTopics`), `pkg/board/snapshot.go` (`taskSnapshotStore`).
Read `pkg/wrapperapi/client.go` (`RowState`, `Client` interface) — add the batch call beside it.
Read `pkg/factory/api.go` (`CreateAPIHandler`, `CreateSourceChangeBroadcaster`), `main.go` (the run group), `pkg/handler/router.go`, `pkg/handler/api_common.go` (`writeBoardError`), `pkg/handler/api_mutations.go` (`requireVault`).
Read `pkg/openable/holds.go` and `pkg/flaggedstate/states.go` for the timer-`Run` shape the board already uses, and `pkg/vaultapi/eventstream.go` for the readiness-timer shape.
Read `docs/pane-resolution.md` and `docs/task-list-rebuild-cost.md` — existing project docs on this topic.
Read `docs/dod.md` (validationPrompt) and `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`, `go-concurrency-patterns.md`, `go-context-cancellation-in-loops.md`.
claude-wrapper's batch contract: `POST /api/1.0/row-states`, request `{"rows":[{"vault","kind","name"},...]}`, response `{"rows":[{"vault","kind","name","session_id","state","session_type","pane","detail"},...]}` in request order, same five states as the single-row endpoint; a malformed request is 400, per-row failures are 200 with `state: unknown` + `detail`.
</context>

<requirements>
1. In `pkg/wrapperapi/client.go`, add `RowStateQuery` (`Vault`, `Kind`, `Name` string fields with json tags `vault`,`kind`,`name`) and `RowStates(ctx context.Context, rows []RowStateQuery) ([]RowState, error)` on `Client` and `httpClient`: `POST /api/1.0/row-states` with body `{"rows": [...]}`, decoding `{"rows": [...]}` in order; non-2xx or transport errors wrapped with `github.com/bborbe/errors`. Add a Ginkgo/httptest test in `pkg/wrapperapi/client_test.go` asserting the method, path, request body and decoded rows, plus a non-2xx error case. Update the `Client` test doubles that implement the interface: `pkg/factory/wrapper_stub_test.go` (and any test client that embeds it). The board's per-row fakes (`pkg/board/board_test.go`, `pkg/board/refresh_internal_test.go`, `pkg/board/rowstate_internal_test.go`) implement `board.RowStateSource`, not `wrapperapi.Client`, and are replaced by the cache tests in requirement 6.
2. Add `pkg/board/rowstate_cache.go` with a `RowStateCache` (thread-safe), and move `rowStateFields` here; delete `pkg/board/rowstate.go` (its gate, timeout, semaphore and `sessionStatePtr` go with it).
   - `Observe(vault, kind string, keys []RowStateKey)` replaces only that `(vault, kind)` observed set with the complete rows of the latest per-vault build/list of that kind: only rows with a non-empty `claude_session_id` are observed (a row with no session id has null session fields and costs no wrapper work); rows of that vault and kind no longer present are pruned, and another vault's or another kind's observed set is never touched. `RowStateKey` is `{Vault, Kind, Name string}` with `Vault` the vault-cli name (`vault.VaultName`, the value the current `resolveRowState` sends).
   - `Lookup(vault, kind, name string) (rowStateFields, bool)` returns the last answer for the row (state, session type, pane verbatim) and a `stale` flag; `false` when the wrapper has never answered for it. `rowStateFields` carries `sessionState`, `sessionType`, `jumpPane` (`*string`) and `stale bool`.
   - `Update(ctx context.Context) error` takes one snapshot of the observed rows, splits them into batches of at most `rowStateMaxBatchRows = 2000` (matching claude-wrapper's `MaxRowStateBatchRows = 2000`), and calls the batch source once per batch under ONE overall timeout (`rowStateBatchTimeout = 10 * time.Second`); answers are paired with the request by index and a response whose length differs from its request is treated as an error for that batch; on success it stores each answer, clears `stale`, and increments `generation` only when any row's state, session type, pane or stale flag changed (a row moving from absent to answered, or an observed-set change that removes a row, also counts as a change); on error it keeps the previous answers and sets `stale = true` on the observed rows (also counting a stale-flag change), never turning an answer into `unknown` or "not live" (a row with no prior answer stays absent). When `generation` changed it calls `OnPublish` once (the board's existing broadcast callback) — no call when nothing changed.
   - `Run(ctx context.Context) error` calls `Update` immediately and then on a ticker every `rowStateRefreshInterval = 3 * time.Second`, returning `nil` only on `ctx.Done()` — a refresh error is logged by `Run` and marks stale, never exits the process.
   - `Generation() uint64` exposes the counter so the task body cache can key on it.
   - A constructor `board.NewRowStateCache(source RowStateBatchSource, onPublish func()) *RowStateCache` (`RowStateBatchSource { RowStates(ctx, []wrapperapi.RowStateQuery) ([]wrapperapi.RowState, error) }`) builds it; `source` may be nil (tests).
3. Rewire the board (`pkg/board/board.go`, `tasks.go`, `goals.go`, `topics.go`):
   - Replace `Deps.RowStates RowStateSource` with `Deps.RowStates *RowStateCache` (a nil cache leaves every row's session fields null, tests only) and read from it via `Observe`/`Lookup`. `board.New` uses the injected cache and never constructs a second one. Remove `rowStateSlots`, `rowStateTimeout`, `rowStateConcurrency`, `resolveRowState` and delete the now-unused `RowStateSource` interface.
   - Every per-vault task/goal/topic build or list collects the complete row set for that vault and kind with a non-empty `claude_session_id` and calls `Observe(vault.VaultName, kind, keys)` with that set: the task set is the vault's snapshot rows plus any aborted rows fetched for the request (never the aborted-only subset), goals from the vault's unfiltered goal list (`ops.List` items, before status/assignee/Done-window/defer filters and before `SessionLive`), topics from the vault's unfiltered topic list (`ops.List` items, before the Done-window/defer filters and before `SessionLive`); `refreshTaskRows` does not call `Observe` (its snapshot-only set would prune aborted observations). A single-vault or filtered request must never prune another vault's observations. Each row's session fields come from `Lookup` — no wrapper call, no timeout, no decision on the request path; a row with no cached answer yet has null session fields.
   - `ListTasks` overlays the cache's `sessionState`, `sessionType`, `jumpPane` and `stale` on every response row at request time (before the `SessionLive` filter runs), so a cache update shows on the next list read without a snapshot rebuild. `ListGoals`/`ListTopics` do the same through their response construction (`goalResponse`, and the topic response literal in `ListTopics`), also before their `SessionLive` filters. Add `SessionStateStale *bool` / json `session_state_stale` to `api.TaskResponse`, `api.GoalResponse`, `api.TopicResponse` (true when the cache entry is stale, false when fresh, null when absent; regenerate `frontend/src/types.ts` with `make types`, never hand-edit it).
   - Include the cache generation in `taskSnapshotSignals` so the task body cache does not serve bytes computed before a row-state change.
   - Keep the `SessionLive` filter comparing `session_state == "live"` (closing is handled in the frontend prompt).
4. Wire the cache and its timer with ONE owner: in `pkg/factory/api.go` add `CreateRowStateCache(client wrapperapi.Client, onPublish func()) *board.RowStateCache` delegating to `board.NewRowStateCache`; in `main.go` build it with `onPublish = factory.CreateSourceChangeBroadcaster(manager)`, pass it to `CreateAPIHandler` as a new parameter (update every caller in `main.go`, `pkg/factory/pane_test.go`, `pkg/factory/api_test.go`; tests may pass nil), and add `rowStates.Run` to the `run.CancelOnFirstErrorWait` group in `main.go`.
5. Add the click read-back route independent of the list/row-state read: `GET /api/{tasks,goals,topics}/{id}/running?vault=<vault>` returning `{"running":bool,"running_set":bool,"mode":string}` read from the vault-api `Source` row for that vault — no `ListTasks`/`ListTasksBody`/`ListGoals`/`ListTopics`, no snapshot/body cache, no row-state cache. Board method `RunningRead(ctx, vault, kind, id string) (api.RunningReadResponse, error)` on `board.Board`; `api.RunningReadResponse` in `pkg/api/api.go` (`mode` is `""` when the row has no mode); new handler `NewRunningReadHandler` in `pkg/handler/api_running.go` (the existing PATCH `NewRunningHandler` stays); route in `pkg/handler/router.go` with `requireVault` (missing `vault` → 422), `writeBoardError` (unknown vault → 404; add `board.RowNotFoundError` and map it to 404), missing row → 404. `RunningRead` resolves the vault through the existing `findVault`/`UnknownVaultError` path, reads the `Source` row by `vault.VaultName` and matches `id` against the row's `ID` (falling back to `Title` as the list rows do). Add the method to the handler test's `fakeBoard` (`pkg/handler/api_test.go`) and a handler test driving the route through `handler.CreateHTTPRouter` asserting the 200 body shape, missing `vault` → 422, unknown vault → 404 and missing row → 404.
6. Tests (Ginkgo/Gomega; `pkg/board/rowstate_internal_test.go` stays package `board`, external `_test` packages elsewhere): rewrite `pkg/board/rowstate_internal_test.go` for the cache — one batch call for many rows, batches bounded by `rowStateMaxBatchRows`, overall timeout, short response treated as an error, error keeps the last answer and sets stale without becoming unknown, a row with no prior answer stays absent, `OnPublish` fires once on change and not on an unchanged refresh, only non-empty session-id rows are observed and the set is pruned per `(vault, kind)` (a goal/topic `Observe` does not prune task observations, a single-vault or filtered request does not prune another vault's observations, and an aborted-status task request does not prune open task rows), cold `Lookup` is false, no literal `no session`/`unknown` is produced by vault-ui. Add a test that a row-state cache generation change invalidates a held `ListTasksBody` body, and a board test for `RunningRead` over a `Source` with task/goal/topic rows (ID match, Title fallback, `mode` absent/present, unknown vault, missing row → `board.RowNotFoundError`). Update `pkg/board/board_test.go`, `pkg/board/refresh_internal_test.go` and `pkg/factory/*_test.go` to seed the cache instead of a per-row fake. Add `session_state_stale` to the pinned field lists in `pkg/board/parity_test.go` and `pkg/board/board_test.go`'s topic field-list test, and assert a stale cache entry renders `session_state_stale: true` and a fresh one `false` for task, goal and topic. Add the client `RowStates` test and the running-route handler test.
7. Update the docs that describe the old per-row behaviour: `README.md` (`session_state` paragraphs for tasks/goals/topics + the topic JSON example, add `session_state_stale` and the `GET /api/{tasks,goals,topics}/{id}/running` route), `docs/pane-resolution.md` (the intro's "no background pane work of any interval" paragraph, § "When a pane is resolved", § "Session state freshness"), `docs/page-index.md` (both the page-patch "Session-derived fields" bullet at lines 65-70 and the line-168 session-derived-fields bullet — no longer claim session state is read from published rows), `docs/frontend-card-render.md` (`session_type`/`session_state_stale`). Add a `## Unreleased` CHANGELOG bullet (e.g. `fix:`) describing the batch cache, stale marking and running read-back.
8. Before finishing, re-run `<verification>` and walk each acceptance criterion above against the change.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git
- Existing tests must still pass (update the ones whose behaviour changed as specified)
- Use `github.com/bborbe/errors` in production code; no `fmt.Errorf` there
- Keep JSON field names `session_state`, `session_type`, `jump_pane` unchanged; add `session_state_stale`
- Do not hand-edit `frontend/src/types.ts` — run `make types`
- Do not add any `no session` / `unknown` literal decision in vault-ui; the state is claude-wrapper's answer or null
- No new config knob for the refresh interval or timeout; the constants are fixed in `pkg/board/rowstate_cache.go`
</constraints>

<verification>
Run `ROOTDIR=/workspace make dist`, then `GOFLAGS=-buildvcs=false go test ./pkg/...` and `cd frontend && npm ci && npm test` — both must pass. Also run `ROOTDIR=/workspace make precommit` — must pass in the container (the ownership guard skips its clean-tree specs when git is masked).
Self-check: `! grep -qE 'rowStateNoSession|rowStateUnknown|rowStateConcurrency' pkg/board/*.go` exits 0; `grep -n 'row-states' pkg/wrapperapi/client.go` shows the batch call; `grep -n 'NewRunningReadHandler' pkg/handler/router.go` shows the GET running route wired (the existing `/running` matches are the PATCH routes, so a `/running` grep passes without the new route); `grep -n 'SessionStateStale' pkg/api/api.go pkg/board/tasks.go` shows the stale field wired; `! grep -qE '"no session"|"unknown"' pkg/board/rowstate_cache.go` exits 0.
</verification>
