---
status: completed
execution_id: vault-ui-fields-projection-exec-216-fields-projection
dark-factory-version: v0.201.3
created: "2026-12-14T21:45:00Z"
queued: "2026-12-14T20:54:10Z"
started: "2026-12-14T20:57:18Z"
completed: "2026-12-14T21:46:09Z"
branch: dark-factory/216-fields-projection
task: 94f87362-1f6b-4868-b164-90a6ec709d23
---

# Request only the fields each vault-api task caller reads

<summary>
- Every vault-api task list request now asks for only the fields its caller actually reads
- The board's task-list loads stop downloading fields the board never renders, cutting the open-status load payload by about a fifth
- The cleanup sweep asks for only the four fields it builds its items from
- No caller loses data: the field set is the exact set the rendering path reads, and no central default is added to the client
- Live row events stay consistent with the projected polled rows, so a session-only update still takes the cheap session refresh
- Tests pin the projected query at every call site and the event-row normalization
- The request-shape doc and the changelog record the projection and the measured before/after sizes
</summary>

<objective>
Adopt vault-api's `fields=` projection at every task-list call site in vault-ui, so the board's task-list loads and the cleanup sweep stop paying for the task fields they never read while every rendered field still arrives.
</objective>

<context>
Read `docs/dod.md`, `docs/filtered-task-fetch.md` (the durable record of the two poll queries and their baselines) and `docs/event-stream.md` (the row-event contract requirement 4 normalizes) before writing code. The relevant coding guides are in the container at `/home/node/.claude/plugins/marketplaces/coding/docs/`: `go-error-wrapping-guide.md`, `go-testing-guide.md` and `changelog-guide.md`.

vault-api's `GET /api/v1/tasks` accepts a `fields` query parameter — a comma-separated list of JSON field names from vault-api's `TaskItem` (`pkg/model.go` in vault-api). It is a projection, never a filter: the row set is untouched. An unknown field name answers `400 unknown_field`; an empty `fields=` answers `400 invalid_filter`.

The four `ListTasks` / `ListTaskEnvelope` call sites:

- `pkg/vaultapi/source.go` — `Source.poll`:
  - the open-status query: `reqURL := url.Values{"status": slices.Clone(polledOpenStatuses)}` (near the `glog.Infof("vault-api poll tasks: ...")` line).
  - the completed query: `completedURL := url.Values{"status": {"completed"}, "updated_since": {...}}`.
- `pkg/vaultapi/source.go` — `Source.TasksForStatus`: the `aborted` on-demand query `url.Values{"status": {status}, "vault": {vaultName}}`.
- `pkg/factory/cleanup.go` — `cleanupVaultOps.ListTasks`: `o.client.ListTasks(ctx, url.Values{"vault": []string{o.apiName}})`.

What the `Source` cache serves (the rendering path for the three `pkg/vaultapi/source.go` call sites):

- `pkg/vaultapi/listop.go` `TaskListItem` reads: `Title`, `Status`, `Assignee`, `Priority`, `Vault`, `DeferDate`, `PlannedDate`, `DueDate`, `ClaudeSessionID`, `Phase`, `UpdatedAt`, `CompletedDate`, `Goals`, `Flag`, `FlagSetBy`, `FlagSetAt`, `Stopped`, `StopDate`, `BlockedBy`.
- `pkg/board/tasks.go` `taskPageFieldsFromSource` reads: `Title`, `OpenQuestions`, `Jira`, `Mode`, `Role`.
- `pkg/board/tasks.go` `taskStatuses` reads `Title`, `Status`; `pkg/board/topics.go` `sourceTaskNames` reads `Title`.
- `pkg/vaultapi/source.go` `TaskVolatile` reads: `Title`, `UpdatedAt`, `ClaudeSessionID` (and the pending overlay reads `Flag`, `Assignee`, `Phase`, `Status`).
- `pkg/vaultapi/storage.go` `taskStorage` reads: `Title`, `ID`, `Path` (its vault is the constructor field, not the row).
- `pkg/vaultapiread/task.go` `taskShow` reads: `Title`, `Status`, `Phase`, `Assignee`, `ClaudeSessionID`, `Vault`.
- `pkg/vaultapi/source.go` `hashVaults` hashes the whole `Task` (page hash masks `UpdatedAt` and `ClaudeSessionID`; session hash carries `Title`, `UpdatedAt`, `ClaudeSessionID`).
- `task_type`, `stage` and `cluster` are on the `Task` struct but no vault-ui code reads them (`pkg/vaultapi/client.go` is the only place the names appear) — they are deliberately excluded.

`pkg/factory/cleanup.go` `cleanupVaultOps.ListTasks` builds each `cleanup.Item` from `task.Title` (as `ID` and `Title`), `task.Status`, `task.Assignee`, `task.ClaudeSessionID` only.

Event-stream consistency: `Source.ApplyRowChange` (`pkg/vaultapi/source.go`) unmarshals a full vault-api `TaskItem` into `Task`; `taskPageChanged` compares the cached and incoming `Task` with `reflect.DeepEqual` after masking `UpdatedAt` and `ClaudeSessionID`. A projected polled row has zero `TaskType`/`Stage`/`Cluster`, while a full event row carries their values, so every event would read as a page change and rebuild the vault snapshot. The event row must be normalized to the same projection before it is cached/compared.
</context>

<requirements>
1. **Define the poll projection in `pkg/vaultapi/source.go`.** Add a package-level constant string `pollTaskFields` holding exactly these 25 JSON names, comma-joined with no spaces:
   `id,title,path,status,phase,assignee,goals,flag,vault,updated_at,blocked_by,claude_session_id,due_date,planned_date,defer_date,completed_date,priority,jira,mode,role,open_questions,stopped,stop_date,flag_set_by,flag_set_at`
   Add a comment listing the consumers above and stating that `task_type`, `stage` and `cluster` are excluded because nothing in vault-ui reads them.

2. **Set `fields` on the two poll queries.** In `Source.poll`, set the projection on both `reqURL` and `completedURL` with `Set("fields", pollTaskFields)` (or the `"fields": {pollTaskFields}` literal entry). The existing `glog.Infof` lines encode the query, so the log line will carry `fields=`.

3. **Set `fields` on the `aborted` query.** In `Source.TasksForStatus`, add the same `pollTaskFields` projection to the `url.Values` passed to `ListTaskEnvelope`.

4. **Normalize event rows to the projection.** In `Source.ApplyRowChange` (the `KindTask` branch, after `json.Unmarshal`), clear `TaskType`, `Stage` and `Cluster` on the decoded `Task` so an event-cached row equals a projected polled row. Add a comment tying this to `taskPageChanged`'s `reflect.DeepEqual`. Do not change the `Task` struct or its JSON tags.

5. **Project the cleanup query.** In `pkg/factory/cleanup.go`, `cleanupVaultOps.ListTasks` sets `fields` to `title,status,assignee,claude_session_id` on the `url.Values` it passes to `o.client.ListTasks` (a local constant or inline literal — the exact set `cleanup.Item` reads).

6. **No central default in the client.** `pkg/vaultapi/client.go` must not set or inject `fields`; `grep -nE 'Set\("fields"|"fields":' pkg/vaultapi/client.go` must return nothing. Each call site owns its set.

7. **Tests** (Ginkgo/Gomega; `httptest` is the only network allowed):
   - `pkg/vaultapi/source_filter_internal_test.go` — the "issues exactly two filtered task queries" spec: assert both recorded queries carry `fields` equal to `pollTaskFields` (and keep the existing status/`updated_since` assertions). The same spec also exists in `pkg/vaultapi/source_internal_test.go` (~line 165, `Describe("Source filtered poll")`) — update it identically (or delete the duplicate).
   - `pkg/vaultapi/source_internal_test.go` — the `Source.TasksForStatus` "fetches aborted on demand" spec: assert `r.URL.Query().Get("fields")` equals `pollTaskFields`.
   - `pkg/vaultapi/client_internal_test.go` — add a spec that `ListTaskEnvelope` forwards a `fields` query parameter verbatim to the server (wire shape).
   - `pkg/factory/cleanup_internal_test.go` — assert `client.taskQry[0].Get("fields")` equals the cleanup field set.
   - `pkg/vaultapi/apply_internal_test.go` — add a spec proving an event row carrying `task_type`, `stage` and `cluster` does not bump the page revision on a session-only change (page revision unchanged, session revision +1), and that the cached row has those three fields zeroed. Seed the cached row from a projected/zeroed row (or keep the zeroed-fields assertion) so the page-revision assertion fails if normalization is removed.
   - Add a small unit spec (e.g. in `pkg/vaultapi`) asserting `pollTaskFields` splits into the exact expected 25-name set (a table of the names), contains no spaces, and does not contain `task_type`, `stage` or `cluster`. Because vault-api answers `400 unknown_field` for any name not on its `TaskItem`, also make the e2e stub reject an unknown `fields` name against the full vault-api `TaskItem` field list (not the stub's reduced `stubItem` struct, which models only 10 fields) and accept both the 25-name poll set and the 4-name cleanup set; a misspelled name must not pass the suite. Note `make e2e` is not part of `make precommit`.
   - In the same unit spec, reflect over `Task`'s `json` struct tags and assert `pollTaskFields` equals the tag set minus `task_type`, `stage` and `cluster` (so a renamed JSON tag cannot silently diverge from vault-api's `TaskItem`), and assert the excluded set is exactly those three names.

8. **Docs and changelog.** Update `docs/filtered-task-fetch.md`: record that both poll queries and the `aborted` query now carry `fields=` with the 25-name projection (requires a vault-api release that serves `fields=`, v0.69.0+; an older server answers `400 unknown_filter`), add the per-caller field mapping (the reader list from `<context>`), add the measured 2026-12-14 baseline (open-status query unprojected **3,775,028 B** / 4,616 rows → projected **3,007,195 B**; `fields=id,title` probe 588,310 B), and note the event-row normalization. Add a `CHANGELOG.md` bullet under `## Unreleased` starting with `perf:` and ending with `Task: 94f87362-1f6b-4868-b164-90a6ec709d23`, with a `Change set: <paths>` listing the changed files.

9. **Self-check.** Before finishing, re-run `<verification>` and confirm it passes; walk requirements 1–8 against the change and confirm every listed call site sets `fields` and every listed test asserts it.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git
- Existing tests must still pass
- No central `fields` default in `pkg/vaultapi/client.go`
- Do not change the `Task` struct fields or JSON tags
- No new dependency
- Follow bborbe conventions: errors wrapped with github.com/bborbe/errors, Ginkgo/Gomega tests, repo-relative paths only
- Every call site must set the parameter in a form matching `grep -nE 'Set\("fields"|"fields":' pkg/vaultapi/source.go pkg/factory/cleanup.go` finds it
</constraints>

<verification>
Run `ROOTDIR=/workspace make precommit` -- must pass.
</verification>
