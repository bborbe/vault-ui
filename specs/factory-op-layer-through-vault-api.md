---
status: draft
---

## Summary

- The board still builds its operations from a local library that reads and writes vault files inside its own process.
- This spec moves ten of those operations onto the vault-api client; nine daily-note operations and `Answer` stay local.
- Behaviour must not change, apart from one clock provenance.
- Parity is locked by double tests, one per operation class.

## Problem

`pkg/factory` builds a `vaultui.OpSet` by calling `ops.New*Operation(...)` from vault-cli. That layer reads and writes vault files through vault-cli's storage package inside vault-ui's own process, which is the capability the parent goal forbids. vault-api is already the single writer for the routes it exposes, and `pkg/vaultapi` already carries the client for them — but the operation layer above is still vault-cli's.

## Goal

Every operation in `pkg/factory` that vault-api can serve is constructed from a vault-ui implementation over the vault-api client. The local vault-cli operation layer is reduced to the nine daily-note operations plus `Answer`.

## Non-goals

- The nine daily-note operations (`WorkOn`, `GoalWorkOn`, `TopicWorkOn`, `Defer`, `GoalDefer`, `TopicDefer`, `Complete`, `GoalComplete`, `TopicComplete`) — they keep their current construction and `storage.NewDailyNoteStorage`.
- **`Answer` stays on the local layer.** Its read-modify-write parses the Open Questions section with `storage.ParseOpenQuestions` / `storage.AnswerDelimiter`, and re-homing that parser is a `storage` dependency move this task excludes. `PATCH /api/v1/tasks/{id}` accepts a `body` key, but sending an answer as a bare body would replace the whole task body. A separate task may port the parser.
- `storage.NewTaskStorage` / `NewGoalStorage` / `NewTopicStorage` and their `vaultapi.New*Storage` wrappers — the read side of those stores is out of scope.
- **`TopicShow` stays on the local layer.** `pkg/mutations/topics.go:141` and `pkg/factory/cleanup.go:320` read `Fields["claude_session_started"]`, which `vaultapi.Topic` does not carry and `Client.Page` cannot supply (it returns the body only). An empty marker routes an in-flight launch down the resume branch, so supplying it from a lossy endpoint would silently change session lifecycle.
- `pkg/board`, `pkg/fieldwrite`, `pkg/vaultapi`, `pkg/websocket`, `pkg/standdown`, `pkg/ops.go` — handled outside this spec.
- Adding any vault-api endpoint.
- Any change to what the board renders or to write semantics, other than the `approved_at` clock provenance named in Constraints.

## Acceptance Criteria

- [ ] `grep -rnE 'ops\.New[A-Za-z]*Operation\(' pkg/ --include='*.go' | grep -v '_test.go'` returns **exactly eleven** lines, all in `pkg/factory/factory.go`: the nine daily-note constructors, `NewTaskAnswerOperation`, and `NewTopicShowOperation`. Repo-wide, so moving a constructor into a new file does not pass. Evidence: the command's stdout pasted into the PR body.
- [ ] `grep -rnE 'ops\.New(TaskApprove|GoalApprove|TopicApprove|GoalSet|TopicSet|GoalClear|TopicClear|Show|GoalShow)Operation' pkg/ --include='*.go' | grep -v '_test.go'` returns **0 lines** repo-wide. Evidence: the command's stdout.
- [ ] No new disk store is constructed: `grep -rnE 'storage\.New[A-Za-z]*Storage\(' pkg/ --include='*.go' | grep -v '_test.go'` returns **exactly four** lines — `NewTaskStorage`, `NewGoalStorage`, `NewTopicStorage`, `NewDailyNoteStorage`, all in `pkg/factory/factory.go`. A routed adapter may not wrap a disk store. Evidence: the command's stdout.
- [ ] **Approve class — approver and owner are separate.** A `vaultapi.Writer` double test drives `Approve`: `ApproveTask` receives the caller's `approvedBy` (which `pkg/mutations` passes as `"operator"`); a task whose `assignee` is empty additionally gets `PatchTask` carrying the owner resolved by precedence (`assignee` → the row's existing assignee → `currentUser`); when none resolves, the operation returns an error with **no** `ApproveTask` call recorded. `GoalApprove` and `TopicApprove` take no `assignee` and no `currentUser` — their tests assert `ApproveGoal` / `ApproveTopic` receive `approvedBy` and that no owner write is made. Evidence: the asserted call records and the zero-call assertion.
- [ ] **Set/clear class — the real parity behaviours.** A `vaultapi.Writer` double test asserts:
  - a terminal `GoalSet` delivers `aborted_reason`, `gate_successor` and `phase` to `PatchGoal`; a terminal `TopicSet` delivers only the caller's field and **no** close-out keys;
  - a `claude_session_id` set appends the displaced owner to `metrics_sessions`;
  - a `flag` set writes `flag_set_by` and `flag_set_at` and promotes status;
  - the three refusals (a `blocked_by` set, a direct flag-provenance write, a `todo`→`planning` write) each return an error with **nothing written**;
  - `GoalClear` / `TopicClear` call `DeleteGoalField` / `DeleteTopicField` with the expected key.
  Evidence: the asserted field maps, the zero-write assertions, and the delete keys.
- [ ] **Show class — split by return type.** A `vaultapi.Client` double returning one row drives `Show` and the returned `TaskDetail` carries `Name`, `Status`, `Phase`, `Assignee` and `ClaudeSessionID` — the fields `pkg/mutations` reads. The same double drives `GoalShow`; its `EntityShowResult` carries `Name`, `Vault`, and `Fields["status"|"phase"|"assignee"|"claude_session_id"]`. A row the client reports missing returns "not found, no error", so `clearFailure` still answers 404 rather than 500. Evidence: the asserted struct fields and the not-found case.
- [ ] **Error mapping** — a `vaultapi.Writer` double returning `vaultapi.WriteError{Code: 404}` makes the mutation route answer **404, not 500**. Evidence: the handler test's status assertion.
- [ ] `make test` exits 0 and its summary line is quoted in the PR body. Evidence: the `ok`/`FAIL` summary, not "CI passed".
- [ ] `make precommit` exits 0 and its final line is quoted in the PR body.
- [ ] `grep -n '^## Unreleased' CHANGELOG.md` returns ≥ 1 line and the change's entry is under it.
- [ ] The only **semantic** test edits are the `Show` tests swapping a disk read for a `vaultapi.Client` double; mechanical `createOpSet` call-site updates and the new double tests are expected. Every test file edit is listed in the PR body with its one-line reason. Evidence: the file list plus the PR-body list, produced on the host.
- [ ] **Post-Deploy (Rung-2):** on the released build an **approve** runs through vault-api and lands — evidence: after approving one inbox task, `grep -E '^(approved_by|approved_at|phase):' "<vault>/25 Tasks/<name>.md"` shows `approved_by`, a non-empty `approved_at`, and a `phase` that is no longer the inbox value.
  - `deploy_check:` `vault-ui --version 2>/dev/null || /opt/homebrew/bin/vault-ui --version`
  - `deploy_target:` the tag this PR's release produces (literal, written at PR time — not `git describe`, which resolves to the *previous* tag pre-release)

## Verification

### Container-executable (runs inside the YOLO container at prompt time)

- `make test`
- `make precommit`
- `grep -rnE 'ops\.New[A-Za-z]*Operation\(' pkg/ --include='*.go' | grep -v '_test.go'`
- `grep -rnE 'ops\.New(TaskApprove|GoalApprove|TopicApprove|GoalSet|TopicSet|GoalClear|TopicClear|Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go'`

`.dark-factory.yaml` sets `hideGit: true`, which masks `/workspace/.git` — no `git` command can run in this rung. Every check above is a plain worktree grep.

### Operator-executable (runs on the host after PR merge)

- `make e2e` — `docs/release-process.md` § The scenario gate requires it before a PR merges; this change rewires the mutation path.
- `brew upgrade --cask vault-ui`, restart the service (`docs/launchd-service.md`), then the Post-Deploy AC.

## Desired Behavior

1. `pkg/factory/factory.go` builds each routed operation as a vault-ui implementation of the existing `ops.*Operation` interface, over the vault-api client.
2. `Approve`, `GoalApprove`, `TopicApprove` reach `POST /api/v1/{tasks,goals,topics}/{id}/approve` with the approver resolved by precedence, and refuse when none resolves.
3. `GoalSet`, `TopicSet`, `GoalClear`, `TopicClear` reach `PATCH /api/v1/{goals,topics}/{id}` and `DELETE …/fields/{key}` with the field map the local operation computed, including the close-out fields on a terminal **goal** and the `metrics_sessions` append on a displaced session owner.
4. `Show`, `GoalShow`, `TopicShow` read through `vaultapi.Client` and return the shapes `pkg/mutations` consumes.
5. A vault-api refusal surfaces as an `*HTTPError` whose status matches today's mapping.
6. The nine daily-note operations and `Answer` construct exactly as they do now.

## Constraints

### Semantic parity — the load-bearing assumption, stated

vault-api does not import vault-cli's operations. `vault-api/pkg/rules/rules.go` reproduces vault-cli's approve guards deliberately — "the same three conditions and the same refusal wording" — with its own typed `RefusalError`, because the originals return untyped errors the handler cannot map onto a status. Parity is explicit design intent; the class double tests are what lock it.

The set operations' real guards, measured against vault-cli `v0.211.0` (the version pinned in `go.mod`), are what the adapter must reproduce:

- **Goal close-out.** A terminal `GoalSet` writes `aborted_reason`, `gate_successor` and `phase: done` (`frontmatter_entity.go:246-270`). **Topics have no close-out path** — `TopicSet` writes only the caller's field.
- **No `start_date`.** Neither set operation writes `start_date`; it is reachable only through an explicit `SetField("start_date", …)` and no caller passes it. Do not invent it.
- **Session displacement.** Setting `claude_session_id` appends the displaced owner to `metrics_sessions`.
- **Flag provenance.** A `key == "flag"` set writes `flag_set_by` and `flag_set_at` and promotes status.
- **Three refusals.** `blocked_by` set, direct flag-provenance write, and `todo`→`planning` are each refused with nothing written.

The adapters therefore need `libtime.CurrentDateTime` for the timestamps they stamp.

### The two intended semantic changes

1. `approved_at` now comes from **vault-api's clock**, not the injected `currentDateTime`. The approve endpoint takes only an approver and stamps its own time.
2. **A vault-api refusal answers its own status.** Today an approve failure is hardcoded 500 (`pkg/mutations/tasks.go:606`) and a clear failure maps `storage.ErrNotFound` → 404 else 500 (`tasks.go:33`). After the rewiring a `vaultapi.WriteError` carries vault-api's status, so a 404 surfaces as 404 rather than 500. This is intended; DB5's "matches today's mapping" means the *caller-visible class*, not the literal status.

### Endpoint inventory (verbatim, measured 2026-12-12 at `v0.151.1` / `49d1950`)

Do not re-derive this. The guard conditions live at `vault-api/pkg/rules/rules.go:203-245` (`ValidateApprove`); re-reading that repo is host-side.

| Construction in `pkg/factory` | vault-api route |
|---|---|
| `ops.NewTaskApproveOperation` | `POST /api/v1/tasks/{id}/approve` |
| `ops.NewGoalApproveOperation` | `POST /api/v1/goals/{id}/approve` |
| `ops.NewTopicApproveOperation` | `POST /api/v1/topics/{id}/approve` |
| `ops.NewGoalSetOperation` | `PATCH /api/v1/goals/{id}` |
| `ops.NewTopicSetOperation` | `PATCH /api/v1/topics/{id}` |
| `ops.NewGoalClearOperation` | `DELETE /api/v1/goals/{id}/fields/{key}` |
| `ops.NewTopicClearOperation` | `DELETE /api/v1/topics/{id}/fields/{key}` |
| `ops.NewShowOperation` | `GET /api/v1/tasks` + `Client.Page` for `Content` |
| `ops.NewGoalShowOperation` | `GET /api/v1/goals` |
| `ops.NewTopicShowOperation` | `GET /api/v1/topics` |
| `ops.NewSessionLocker` | not vault I/O — local mutex; **keep as-is** |
| `ops.NewClaudeSessionStarter` / `ops.NewClaudeResumer` | not vault I/O — spawns via `vault.ClaudeScript` |
| `ops.NewEscalationPublisher` | not vault I/O — Kafka |
| `ops.NewInteractionCounter` | not vault I/O — metrics |
| `storage.NewConfigFromVault` | not vault I/O — plain struct |
| `ops.NewTaskAnswerOperation` + the nine daily-note constructors | **no endpoint / excluded** — keep |

`vaultapi.Writer` (`pkg/vaultapi/write.go`) carries the nine write methods. It has **no list method** — the three Show ops read through `vaultapi.Client`'s `ListTasks`/`ListGoals`/`ListTopics`, and `ops.TaskDetail.Content` comes from `Client.Page`.

### Plumbing

- `CreateOpSet` currently takes only `writer vaultapi.Writer` (`pkg/factory/factory.go:63`). It gains a reader parameter. **Two files, three call expressions**: `pkg/factory/mutations.go:84`, `ops_test.go:105`, `ops_test.go:362`.
- Every routed `Execute` takes a **name**; every `Writer` method takes an **id**. The adapter resolves name→id through the reader before writing.
- `vaultui.OpSet`'s field types do not change — `pkg/mutations` and `pkg/factory/cleanup.go` consume them. Implement the existing interfaces; do not edit `pkg/ops.go`.
- No new dependency and no new package outside `pkg/factory` unless a type must be shared with `pkg/mutations`.
- Rung mapping: for this project Rung-2 is the homebrew cask on the host, not a dev cluster.
- Write-path context lives in `docs/optimistic-writes.md` and `docs/page-index.md`.

## Failure Modes

| Trigger | Expected behavior | Recovery |
|---|---|---|
| vault-api returns non-2xx on a routed write | `vaultapi.WriteError` carrying vault-api's body; `pkg/mutations` maps it to an `*HTTPError` with the matching status | `grep 'refused:'` the response body |
| vault-api is unreachable | wrapped transport error → 500 | `curl -sf $VAULT_API_URL/api/v1/health` exits 0, then retry |
| vault-api's guard refuses where the local op allowed, or the reverse | the class double test or `make e2e` fails | stop; report the divergence, do not adjust the test |
| a set that should close out a goal sends only the caller's map | the set/clear class test fails | stop; fix the adapter |
| a route is renamed in a newer vault-api | 404 surfaces as 404 carrying vault-api's body — the route is wrong, not the row | re-check against vault-api's current table; the inventory is pinned to `v0.151.1` |
| `approved_at` provenance differs from the old build | intended (Constraints) | none — this is the one accepted delta |
| a construction is missed | AC 1 lists it | add it to the routed set |

## Security / Abuse Cases

No new input surface. Every `Writer` method names the vault on its path, so a write cannot land in another vault holding the same id.

## Suggested Decomposition

| # | Prompt focus | Covers DBs | Covers ACs | Depends on |
|---|---|---|---|---|
| 1 | approve adapters, preserving owner precedence and the refusal | 1, 2, 5 | 1, 2, 3, 4, 8, 9, 10, 11 | — |
| 2 | set/clear adapters, preserving goal close-out, session displacement, flag provenance and the three refusals | 1, 3, 5 | 1, 2, 3, 5, 8, 9, 10, 11 | — |
| 3 | show adapters over `Client.List*` + `Client.Page`, with name→id resolution | 1, 4, 5 | 1, 2, 3, 6, 8, 9, 10, 11 | — |
| 4 | error mapping `WriteError` → `*HTTPError` | 5 | 7, 8, 9, 10 | — |
| 5 | factory rewiring, `CreateOpSet` reader parameter, three call expressions | 1-6 | 1, 2, 3, 8, 9, 10, 11 | 1, 2, 3, 4 |
| 6 | full-suite green + parity evidence | 5 | 8, 9 | 5 |

Rationale: prompts 1–4 are independent adapter sets, each with its own double test. Prompt 5 wires them and is where a missed construction surfaces. Prompt 6 is the evidence pass. AC 12 (Post-Deploy) is operator-rung and outside these rows.

## Do-Nothing Option

The board keeps a code path that writes vault files in its own process, so the parent goal's SC1 stays open. That is the whole reason the goal exists.
