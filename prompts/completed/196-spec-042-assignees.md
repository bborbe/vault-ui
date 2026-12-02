---
status: completed
spec: [042-filtered-task-fetch]
summary: Assignee dropdown reads vault-api's vault-scoped GET /api/v1/assignees (with 4xx unfiltered fallback and pending-write overlay union) instead of the task snapshot; tests, docs and changelog updated and make precommit passes
execution_id: vault-ui-exec-196-spec-042-assignees
dark-factory-version: v0.199.11
created: "2026-12-02T15:07:20Z"
queued: "2026-12-02T16:40:33Z"
started: "2026-12-02T18:00:00Z"
completed: "2026-12-02T18:02:51Z"
branch: dark-factory/196-spec-042-assignees
---

# Build the assignee dropdown from the vault-api endpoint

<summary>
- The assignee dropdown no longer walks the board's task snapshot.
- It reads vault-api's vault-scoped assignee list.
- A name that appears only on a completed or aborted row still appears.
- An optimistic assignee write still shows before the poll catches up.
- The dropdown's counts and ordering are unchanged.
</summary>

<objective>
Read the assignee dropdown from vault-api's `GET /api/v1/assignees` (vault-scoped) instead of the shrinking task snapshot, so an assignee who appears only on a completed or aborted row is not silently dropped.
</objective>

<context>
Read `CLAUDE.md` (gitignored, mounted) and `docs/optimistic-writes.md`. Read these coding guides in the container:
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md` — Ginkgo v2 / Gomega.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md`.

Read the code this change extends:
- `pkg/board/vaults.go` — `ListAssignees` walks `b.snapshot.List(ctx, vault)` and collects each row's `Assignee`; `selectVaults` returns `[]Vault`; `assigneeSortKey` / `compareAssigneeKeys` do the case-insensitive sort.
- `pkg/board/board.go` — `Vault.Name` is the display label; `Vault.VaultName` is the vault-cli name vault-api keys on.
- `pkg/vaultapi/client.go` — the `Client` interface and the `c.get` pattern.
- `pkg/vaultapi/overlay.go` — the pending-write overlay (`Apply`, `Version`); it records per `(vault, kind, id)` the fields a board write set, including `Assignee`.
- `pkg/vaultapi/source.go` — `Source.pending` is unexported, so the overlay union must happen inside `Source`.
- `pkg/api/api.go` — `AssigneesResponse` (`Named []string`, `HasUnassigned bool`).
- `pkg/board/board_test.go:1712` — five `ListAssignees` specs that assert the snapshot walk.

Why: vault-api PR #92 serves `GET /api/v1/assignees` returning `{"named": [...], "has_unassigned": bool}`, narrowed by a repeated or CSV `vault` parameter. The index it reads includes completed and aborted rows, which the filtered poll no longer holds.
</context>

<requirements>
1. **Client method.** Add `ListAssignees(ctx context.Context, vaults []string) (AssigneeList, error)` to `pkg/vaultapi/client.go`'s `Client` interface and its implementation (unqualified — the code is inside `package vaultapi`). Define `AssigneeList` holding `Named []string \`json:"named"\`` and `HasUnassigned bool \`json:"has_unassigned"\``. Build the path as `"/api/v1/assignees?" + url.Values{"vault": vaults}.Encode()`, since `c.get` takes a path. `c.get` collapses every non-200 into a plain error today, so add an exported `StatusError{Code int}` (with `Error() string`) and return it from `c.get` for a non-200 other than 404, so a caller can tell a 4xx rejection from a timeout or 5xx.

2. **Source method.** Add `Source.Assignees(ctx context.Context, vaults []string) ([]string, bool, error)` that calls `client.ListAssignees(ctx, vaults)` and returns the names and the unassigned flag. On a 4xx `StatusError` (the endpoint rejecting `vault`), log at `glog.Warningf`, call the client once more with `nil` vaults, and return that unfiltered set — the pending union below still uses the `vaults` passed in. Add `Overlay.PendingAssignees(vaults []string) ([]string, bool)`: under `o.mu`, purge expired entries exactly as `Overlay.Version` does, and return the union of non-blank pending `Assignee` values for those vaults plus `true` when a blank pending value (a clear records `""`) was seen. Merge that union into the returned names and flag. `Source.pending` is unexported, so this is the only place it can happen.

3. **Board read.** In `pkg/board/vaults.go`, change `ListAssignees` to:
   - resolve the requested vaults with `selectVaults` as today;
   - call `b.source.Assignees(ctx, names)` for the base set, where `names[i] = selected[i].VaultName` — vault-api keys on `VaultName`; `Vault.Name` is the display label, so sending it returns an empty list;
   - rely on `Source.Assignees` for the 4xx fallback (requirement 2): only the source knows the vault list the pending union needs, so the retry cannot live here;
   - return the endpoint's `HasUnassigned`;
   - when `b.source == nil` (the test harness path), return an empty `api.AssigneesResponse{}` instead of dereferencing it.
   Do not walk `b.snapshot.List` for the base set any more.

4. **Ordering.** Keep the existing case-insensitive sort (`assigneeSortKey` / `compareAssigneeKeys`) so the dropdown order is unchanged.

5. **Existing tests.** The five `ListAssignees` specs in `pkg/board/board_test.go` (~line 1712) assert the snapshot walk and its list-walk counter; rewrite them to the API-backed path (keep the sort and unassigned assertions, drop the counter assertions). No other existing test may change, except the two `Client` fakes in `pkg/vaultapi/source_internal_test.go` (`fakeClient`, `failingClient`), which gain a `ListAssignees` stub so the package still compiles.

6. **Tests.** In `pkg/board/board_test.go` (there is no `vaults_test.go`), back the source with the real client against a stub server: `srv := httptest.NewServer(...)` serving `GET /api/v1/assignees`, then `h.source = vaultapi.NewSource(vaultapi.New(vaultapi.Config{BaseURL: srv.URL}))` and `h.build()`. A hand-written fake `Client` is impossible outside `package vaultapi` because `Client.ListTaskEnvelope` returns the unexported `taskList`. Cover: a name only the endpoint returns appears even though no snapshot row carries it; a name present only on a completed row and one only on an aborted row appear; ordering is case-insensitive; a vault-scoped request sends that vault's `VaultName`; an optimistic write (`h.source.RecordPending(vault.VaultName, vaultapi.KindTask, "A", vaultapi.PendingFields{Assignee: &name})`) appears before any poll.

7. **Client contract test.** In `pkg/vaultapi/client_internal_test.go`, add an `httptest` case for `client.ListAssignees`: assert the path is `/api/v1/assignees`, that `r.URL.Query()["vault"]` equals the slice passed in (repeated `vault` params, never one CSV value), and that `{"named":["alice","bob"],"has_unassigned":true}` decodes into `AssigneeList`.

8. **Fallback test.** Add an `httptest` server that answers 400 to the first request (with `vault`) and 200 to the second (without), asserting the fallback returns the unfiltered set and logs.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- The five existing `ListAssignees` specs may be rewritten, and `fakeClient` / `failingClient` in `pkg/vaultapi/source_internal_test.go` may gain a `ListAssignees` stub (they implement `Client`); no other existing test may change.
- `b.source` is nil in `newHarness`; `ListAssignees` must handle it.
- The pending-write overlay must keep working; see `docs/optimistic-writes.md`.
- The `assignees` endpoint's vault filter is repeated or CSV; the client sends repeated `vault` parameters.
- The client must not follow a cross-host redirect: set `http.Client.CheckRedirect` to refuse a target whose host differs from the configured base URL, per the spec's Security section.
- No new endpoint, query parameter, CLI flag, env var, dependency, or JS library.
- Add a `CHANGELOG.md` entry under `## Unreleased` per `docs/dod.md`; the file has no `## Unreleased` heading today, so add it above the topmost version.
- Update `docs/page-index.md`: `GET /api/assignees` no longer serves the task-list snapshot. Fix the "Task-list snapshot" section and the "What it does not change" bullet.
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

All four must exit 0. `make precommit` runs `go fmt`, `go vet`, `go test -race ./...` and `test-frontend`. Before finishing, re-run `<verification>` and confirm it passes; walk each acceptance criterion against the change.
</verification>
