---
status: completed
spec: [024-serve-list-reads-from-page-index]
summary: Served the cleanup sweep's task/goal/topic lists from one process-wide vault-cli page index built in main (CreatePageIndex + PageIndexMetrics), gave CreateOpSet an explicit listStore (mutation path keeps a disk-backed storage.NewPageStorage, cleanupOpsFor passes the index), added index.Rescan to the run group plus a per-pass `[Cleanup] files read=N` log, updated the four callers (mutations.go, ops_test.go:103/:239, cleanup_internal_test.go:28) and added tests; the index serves empty Content and neither ops.TaskListItem nor cleanup.Item has a Content field, so list semantics are unchanged; docs/page-index.md is stale (describes the deleted pkg/pageindex) and still needs a follow-up correction.
execution_id: vault-ui-page-index-cleanup-exec-192-spec-024-cleanup-reads-from-index
dark-factory-version: v0.198.17
created: "2026-11-30T00:55:00Z"
queued: "2026-11-29T23:24:58Z"
started: "2026-11-29T23:25:36Z"
completed: "2026-11-29T23:33:14Z"
branch: dark-factory/192-spec-024-cleanup-reads-from-index
---

# Serve the cleanup sweep's page lists from the page index

<summary>
- The background cleanup sweep stops re-parsing every vault file on every pass.
- Its task, goal and topic lists are served from vault-cli's page index instead of re-parsing the vault.
- A warm pass opens no vault file; a file is re-read only after the index marks its folder stale.
- The index is built once for the process, not per pass and not per request.
- The mutation path keeps reading disk; only the cleanup ops read through the index.
- The number of files actually read between two cleanup passes is logged, so the reduction is measurable.
- The existing cleanup tests pass unchanged.
</summary>

<objective>
Point the cleanup sweep's list reads at the process-wide page index. Today `CreateOpSet` builds a fresh `storage.NewPageStorage` and the sweep's `listTasks` walks every `.md` file of every vault on every five-minute pass — 55 230 files across four vaults, inside a 10 s per-vault bound it never meets (11 188 `context deadline exceeded` lines, peak 115 % CPU). The index already implements `storage.PageStorage`, so the list semantics are unchanged; only where the pages come from changes.
</objective>

<context>
**No new package is needed.** vault-cli's `pkg/index` is the engine and already implements `storage.PageStorage`. Read it before starting:

- `$(go env GOMODCACHE)/github.com/bborbe/vault-cli@v0.200.7/pkg/index/` — `PageIndex` (embeds `storage.PageStorage`, so it has both `ListPages` and `ReadPage`), `NewPageIndex(reader, lister, clock, waiter, metrics)`, `NewPageReader(pageStorage)`, `NewDirectoryLister()`, `NewKey(vaultPath, pagesDir)`, `Refresh(ctx, key)`, and `Rescan(ctx)` which stat-diffs every known key once per `RescanInterval` (50 s) until the context is cancelled. The 5-arg `NewPageIndex` signature and the `index.Metrics` interface (`FileRead`, `ChangedPagesUnbounded`) are verified against v0.200.7.
- vault-cli's own `docs/page-index.md` — the full contract.
- **`docs/page-index.md` in this repo is stale**: it describes a `pkg/pageindex` adapter that was deleted in `bf58dfd` (its engine moved upstream in `20fe418`). Do not follow it. Note in the summary that it needs a follow-up correction; do not rewrite it in this prompt.
- `specs/in-progress/024-serve-list-reads-from-page-index.md` — Desired Behaviors 1, 3, 6, 7 and the amended Constraint permitting `pkg/cleanup` to read through the index.

Then read these in this order:

- `pkg/factory/factory.go` — `CreateOpSet` (`:52-92`), especially `:62-73`: `storage.NewPageStorage(storageConfig)` and `List: ops.NewListOperation(pageStore)`. `pageStore` is used for the list operation only.
- `pkg/factory/cleanup.go` — `CreateCleanupSweep` (`:37`), `cleanupSweepParams` (`:58-104`), `cleanupOpsFor` (`:107`). **`OpsFor` is a closure called per vault on every pass**, which is why the index must be built outside it.
- `pkg/factory/mutations.go` — `mutationOpsFactory` (`:52`), which calls `CreateOpSet`. It is the only production caller.
- `pkg/cleanup/cleanup.go` — `runVault` (`:195-202`, the `Exception processing vault` log), `bounded` / `listTasks` (`:752-767`), `RunLoop` (`:170-189`).
- `pkg/factory/api.go` — `:300-315` for the `libtime.NewWaiterDuration()` and run-group pattern.
- `main.go` — the run group that starts the cleanup loop.
- `docs/dod.md` — the repo's self-check.

Coding guides (in-container paths):
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-time-injection.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-concurrency-patterns.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/changelog-guide.md`
</context>

<requirements>
1. **Build the index ONCE, in `main.go`'s composition.** Add `CreatePageIndex(...)` to `pkg/factory` returning a vault-cli `index.PageIndex`, and call it exactly once from `main.go`'s `execute`, next to `apiHandler`; pass the instance into `CreateCleanupSweep`. Use `index.NewPageReader(<the existing storage.NewPageStorage>)`, `index.NewDirectoryLister()`, the injected clock, `libtime.NewWaiterDuration()` and a metrics adapter (see requirement 4). Do **not** build it in `CreateOpSet` (it runs once per vault per cleanup pass and several times per mutation request), and do **not** build it inside `CreateCleanupSweep`'s returned `run.Func` — the config, and therefore the vault/folder list, is only loaded there (`pkg/factory/cleanup.go:45`), and `main.go` could then neither start the rescan nor share the instance.

2. **Give `CreateOpSet` an explicit list store.** Replace its internal `storage.NewPageStorage(storageConfig)` with a `listStore storage.PageStorage` parameter and keep `List: ops.NewListOperation(listStore)`. `mutationOpsFactory` (`pkg/factory/mutations.go:52`) passes `storage.NewPageStorage(storage.NewConfigFromVault(vaultCLIConfig(vault)))` — `NewPageStorage` takes a `*storage.Config`, `vaultCLIConfig` returns a `*config.Vault` — so the mutation path keeps reading disk — spec constraint: *`pkg/mutations` reads keep reading disk directly*. `cleanupOpsFor` passes the index. Update every caller — `pkg/factory/mutations.go:64`, `pkg/factory/ops_test.go:103` and `:239`, `pkg/factory/cleanup_internal_test.go:28` — and say in the summary which you changed. `CreateOpSet` returns an `OpSet` and must not start goroutines.

3. **Start the index's background loop.** Add its rescan/refresh entry point to the run group in `main.go` that already starts the cleanup loop, following `pkg/factory/api.go:300-315`. Do not use a bare `go func()` with no error path.

4. **Make the reduction measurable.** Implement vault-cli's `index.Metrics` interface (`FileRead(reason string)`, `ChangedPagesUnbounded(reason string)`) as a thread-safe counter and pass it to `NewPageIndex`. Add a test that builds a real index over a one-file fixture with this adapter and asserts `FileRead` increments on the cold build and does not on a warm second list — the adapter is handed to vault-cli's index, so only a call through `NewPageIndex` proves it is wired. Then log, once per cleanup pass via `glog`, the number of `FileRead` calls since the previous pass — e.g. `[Cleanup] files read=%d`. Do not reference a host-specific log path. Without this the change cannot be shown to have worked.

5. **Preserve list semantics.** The index serves pages with an empty `Content`; `ops.NewListOperation` and `cleanup.Item` carry no `Content` field, so this is safe — confirm it in the summary. Every other field of the op set keeps its current storage.

6. **Do not change `pkg/cleanup`'s behaviour.** Passes, markers, timeouts and clearing logic are out of scope; only where the lists come from changes, plus the new log line.

7. **Add a CHANGELOG bullet** under `## Unreleased` with a `feat:` prefix. Create the `## Unreleased` section at the top if absent.

8. **Add tests**:
   - `CreateOpSet`'s list operation serves the same items as before for a fixture vault (same names, order, statuses, `claude_session_id` values);
   - a second list call after a file's mtime is advanced with `os.Chtimes` reflects the change once the index has refreshed;
   - two consecutive list calls through the cleanup's op set with the same index list each folder exactly once and read no page file on the second: inject a counting fake `index.DirectoryLister` (exactly one `ListFiles` per folder across both calls) and a counting fake `storage.PageStorage` via `index.NewPageReader` (zero additional `ReadPage` calls on the warm call). The index never calls `ListPages` on its reader, so a `ListPages` count would always be zero;
   - the existing cleanup suite passes unchanged.
</requirements>

<constraints>
- Use `errors.Wrap` / `errors.Errorf` from `github.com/bborbe/errors`; never `fmt.Errorf`.
- Tests use Ginkgo v2 / Gomega in external test packages.
- Inject `libtime.CurrentDateTime` / `libtime.WaiterDuration`; never call `time.Now()` in business logic.
- Do NOT change `pkg/cleanup`'s clearing logic or `storage.NewPageStorage`.
- Do NOT hand-edit any `mocks/`; vault-cli's fakes live in `github.com/bborbe/vault-cli/mocks`.
- Do NOT run `go mod vendor`.
- `CreateOpSet` has one production call site (`mutationOpsFactory`, reached from both the mutation service and `cleanupOpsFor`) — a signature change is acceptable and preferred over constructing the index inside it.
- One process-wide index instance covers every vault's folders. Only the cleanup ops read through it; `pkg/mutations` keeps reading disk directly (spec constraint).
- `pkg/factory/api.go:83` builds the board's list reads on `vaultapi.NewListOperation` over `vaultapi.Source`, an HTTP polling cache. Leave them alone — this prompt touches only the `CreateOpSet` path (mutations + cleanup).
</constraints>

<verification>
- `make precommit` passes.
- `make test` passes, including the untouched cleanup suite.
- `go build ./...` succeeds and every `CreateOpSet` caller is updated.
- The new tests fail against a build where the list operation still uses `storage.NewPageStorage` directly (revert only that line, run, restore).
- `grep -n 'ops.NewListOperation' pkg/factory/factory.go` shows the `listStore` parameter, not a locally built page store.
- `grep -n 'NewPageStorage' pkg/factory/mutations.go` shows the mutation path still builds its own page store; `grep -n 'NewPageStorage' pkg/factory/cleanup.go` has no hit.
</verification>
