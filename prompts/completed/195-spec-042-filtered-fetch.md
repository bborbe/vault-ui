---
status: completed
spec: [042-filtered-task-fetch]
summary: Replaced the 35 MB full-corpus poll with a default-status query plus a recent-completed query, added on-demand aborted fetching, shared task-item mapping, and treated absent blockers as resolved; make precommit exits 0
execution_id: vault-ui-exec-195-spec-042-filtered-fetch
dark-factory-version: v0.199.11
created: "2026-12-02T15:07:20Z"
queued: "2026-12-02T15:32:58Z"
started: "2026-12-02T16:04:23Z"
completed: "2026-12-02T16:11:17Z"
branch: dark-factory/195-spec-042-filtered-fetch
---

# Fetch only the rows the board's default view shows

<summary>
- The board's poll stops downloading every task in every served vault.
- It fetches the default statuses in one query and recently completed rows in a second.
- Selecting Aborted fetches that status on demand, so the view is never silently empty.
- The poll logs the request URLs it issues, so the fetch is observable.
- The Done column, the blocked-by badge and the per-status row counts are unchanged.
</summary>

<objective>
Replace the 35 MB full-corpus poll with a default-status fetch plus a recent-completed fetch, and fetch `aborted` on demand, so the board transfers under 5 MB per poll and stays at the same rows while idle CPU drops from ~144 % to under 10 %.
</objective>

<context>
`CLAUDE.md` exists in the mounted checkout (gitignored) and carries the dark-factory, build/test and test conventions; read it. Also read `docs/release-process.md`, `docs/optimistic-writes.md`, and these coding guides in the container:
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md` — Ginkgo v2 / Gomega, external test package, `<pkg>_suite_test.go` entry point.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md` — `github.com/bborbe/errors`, `ctx` first, never `fmt.Errorf`.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-time-injection.md` — `libtime.CurrentDateTimeGetter`, never `time.Now()` in a service.
- `/home/node/.claude/plugins/marketplaces/coding/docs/changelog-guide.md`.

Read the code this change extends:
- `pkg/vaultapi/source.go` — `Source.poll` fetches every task via `ListTaskEnvelope`, hashes the lists per vault (`hashVaults`), and advances the page/session revisions. `Source.Tasks(vaultName)` filters the cache by vault through `filterTasks`/`matchesVault` (case-insensitive).
- `pkg/vaultapi/client.go` — the `Client` interface and `ListTaskEnvelope` (it calls `c.get(ctx, "/api/v1/tasks", &body)` with no query string).
- `pkg/vaultapi/listop.go` — `NewListOperation` maps cached tasks onto `ops.TaskListItem`.
- `pkg/board/tasks.go` — `ListTasks` is wired as the body cache's `Project`; `buildTaskRows` builds the snapshot; `deriveTaskRow` maps an `ops.TaskListItem` to a `taskSnapshotRow`; `taskStatuses` and `uncompletedBlockers` read the cache; `taskSnapshotStore.List` returns a slice shared with every reader and documented read-only.
- `pkg/board/board.go` — `LookbackHours = 8`.
- `frontend/src/model.ts` — `ALL_STATUSES` includes `aborted`.

Why: vault-api PR #91 makes `status` a union (`?status=a&status=b`) and adds `vault`; the live vault-api measured 35,175,349 B unfiltered, 2,427,001 B for the default-status union plus completed-8h, and 4,373,982 B for `aborted` alone. The default poll must stay under 5 MB, so `aborted` is fetched on demand.
</context>

<requirements>
1. **Filtered client call.** Change `Client.ListTaskEnvelope` to `ListTaskEnvelope(ctx context.Context, query url.Values) (taskList, error)`, building the path as `"/api/v1/tasks?" + query.Encode()`. Update `ListTasks` to accept the same `query` and update the in-package fakes in `pkg/vaultapi/source_internal_test.go` (`fakeClient`, `failingClient`). Add a `client_internal_test.go` case using the existing `httptest.NewServer` pattern asserting the real client emits repeated `status` parameters and an RFC3339-parseable `updated_since` — the fakes prove the `url.Values` shape, not what vault-api receives. Also add a recording-client assertion that `Source.poll` issues exactly two filtered task queries and no unfiltered call — the AC1 proof; prompt 3 extends it.

2. **Two queries in `poll`.** In `Source.poll`, replace the single `ListTaskEnvelope` call with:
   - `url.Values{"status": {"todo", "next", "in_progress", "hold", "backlog"}}`
   - `url.Values{"status": {"completed"}, "updated_since": {now.Add(-s.completedLookback).UTC().Format(time.RFC3339)}}`
   where `now := s.clock.Now().UTC().Time()` and `clock` is a `libtime.CurrentDateTimeGetter` injected through `NewSource` (default `libtime.NewCurrentDateTime()`) and set on `NewSourceFromData` too; update the constructor call sites (`main.go` and the test files). Add `completedLookback time.Duration` to `Source`, set to `8 * time.Hour` in both constructors (and default it in `poll` when zero), with a comment that it mirrors `board.LookbackHours`.

3. **Failure and merge.** If either query fails, return before the cache swap so the last-good tasks stay served and `setUnavailable(true)` — never swap a half set. Merge the two item slices (default-status first, completed second), deduping by `Vault + "\x00" + ID` (fall back to `Vault + "\x00" + Title` when `ID` is empty); the row with the newer `updated_at` wins when both carry the same key (a reopened task must not render as completed). Feed the merged slice to `hashVaults`/the revision logic unchanged, and take `s.vaults` from the default-status envelope (the completed envelope must not narrow coverage). Add a unit test: the same `vault+id` in both slices yields one row carrying the completed values, and an empty `ID` falls back to the title.

4. **Log the request URLs.** Before each task fetch, `glog.Infof("vault-api poll tasks: GET /api/v1/tasks?%s", reqURL.Encode())` where `reqURL` is the `url.Values` (name it `reqURL`, not `url`, so it does not shadow the `net/url` package). `%s` on a `url.Values` prints `map[...]`, not the query, and omits the path AC3 matches on.

5. **Lazy `aborted`.** Add `Source.TasksForStatus(ctx context.Context, vaultName, status string) ([]Task, error)`: when `status == "aborted"`, call `client.ListTaskEnvelope(ctx, url.Values{"status": {"aborted"}, "vault": {vaultName}})` and filter the rows with the existing `filterTasks`/`matchesVault` (case-insensitive — a raw `==` drops rows); otherwise return `s.Tasks(vaultName), nil`. Do not add a second cache: the body cache keys on the whole query and dedupes a burst. On a fetch error, log it and return the error; the handler returns an error and the frontend keeps its last-good rows; the poll is unaffected.

6. **Board request path.** In `pkg/vaultapi`, extract the per-task item construction from `listOperation.tasks` into `func TaskListItem(source *Source, vaultName string, t Task) ops.TaskListItem` (applying `source.pending.Apply` exactly as `tasks` does), so the poll's list path and the aborted path share one mapping. In `board.ListTasks` (`pkg/board/tasks.go` — the function wired as the body cache's `Project`, so `ListTasksBody` inherits it), when the effective status set includes `aborted`, call `source.TasksForStatus(ctx, vault.VaultName, "aborted")`; for each returned `vaultapi.Task`, build `item := vaultapi.TaskListItem(b.source, vault.VaultName, t)` and derive its page fields from the task itself (`taskPageFields{openQuestions: convertOpenQuestions(t.OpenQuestions), jira: t.Jira, mode: t.Mode, role: t.Role}` — the filtered cache's `b.taskPageFields(vault)` no longer carries aborted rows), then map it through `b.deriveTaskRow(ctx, vault, item, fields, b.taskStatuses(vault.VaultName), b.taskRowSignals(ctx, vault))`. Skip the fetch when `b.source == nil` (tests). Append the derived rows to a clone of the snapshot rows (`rows = slices.Clone(rows)`) before the status and visibility filters. `taskSnapshotStore.List` returns a slice shared with every reader and documented read-only; appending in place is a data race and leaks aborted rows into other views.

7. **Blocked-by rule.** `uncompletedBlockers` must treat a blocker absent from the polled set as resolved (no badge): change `statuses[name] != "completed"` to skip a name absent from the map as well. Every open status is in the poll, so an absent blocker is terminal. Add board tests for the absent case (a blocker completed before the 8 h window yields an empty `Blockers` and `Blocked == false`), the `backlog`-blocker case and the `in_progress`-blocker case. The absent case is the changed path AC6 names.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass; the poll's revision semantics (page/session counters) must not change.
- The pending-write overlay must keep working; see `docs/optimistic-writes.md`.
- `LookbackHours = 8` is the Done window; do not change it.
- The cleanup sweep is untouched.
- No new endpoint, query parameter, CLI flag, env var, dependency, or JS library.
- The client must not follow a cross-host redirect: set `http.Client.CheckRedirect` to refuse a target whose host differs from the configured base URL, per the spec's Security section.
- `aborted` must not be added to the default poll: it is 4.37 MB.
- The poll keeps the last-good cache on an error; a partial fetch must not serve a half-swapped set.
- vault-api's `status` is a union only after PR #91; without it the query narrows to the first value and the board loses rows.
- Add a `CHANGELOG.md` entry under `## Unreleased` per `docs/dod.md` (the file has no `## Unreleased` heading today; add it above the topmost version).
- Test coverage injection goes through a constructor parameter, never a package-level `var` + `Set*` pair.
</constraints>

<verification>

```
export PATH=/usr/local/go/bin:$PATH
ROOTDIR=/workspace make precommit
go vet -tags e2e ./e2e/
go vet -tags parity_selftest_body_diverge ./pkg/handler/
test -z "$(gofmt -l e2e/)" || { gofmt -l e2e/; exit 1; }
```

All four must exit 0. `make precommit` runs `go fmt`, `go vet`, `go test -race ./...` and `test-frontend` (`npm ci && npm test`), so the container needs node/npm and registry access. The two tagged `go vet` lines prove the build-tagged files compile; `gofmt` is required because `go fmt ./...` skips build-tagged files.

Before finishing, re-run `<verification>` and confirm it passes; walk each acceptance criterion against the change.
</verification>
