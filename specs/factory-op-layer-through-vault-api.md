---
status: draft
---

## Summary

- vault-ui's `pkg/factory` still constructs vault-cli's local operation layer for operations vault-api already serves.
- This spec replaces those constructions with vault-ui-local implementations of the existing `ops.*Operation` interfaces, over `vaultapi.Writer` (writes) and `vaultapi.Client` (reads).
- Ten routed operations move; the nine daily-note operations **and `Answer`** stay on the local layer.
- Semantic parity is not assumed: vault-api reproduces vault-cli's guards in its own `pkg/rules`, and this spec locks that parity with double tests.

## Problem

`pkg/factory` builds a `vaultui.OpSet` by calling `ops.New*Operation(...)` from vault-cli. That layer reads and writes vault files through vault-cli's storage package inside vault-ui's own process, which is the capability the parent goal forbids. vault-api is already the single writer for the routes it exposes, and `pkg/vaultapi` already carries the client for them — but the operation layer above is still vault-cli's.

## Goal

Every operation in `pkg/factory` that vault-api can serve is constructed from a vault-ui implementation over the vault-api client. The local vault-cli operation layer is reduced to the nine daily-note operations plus `Answer`.

## Non-goals

- The nine daily-note operations (`WorkOn`, `GoalWorkOn`, `TopicWorkOn`, `Defer`, `GoalDefer`, `TopicDefer`, `Complete`, `GoalComplete`, `TopicComplete`) — they keep `ops.New*Operation` and `storage.NewDailyNoteStorage`.
- **`Answer` (`ops.NewTaskAnswerOperation`) — stays on the local layer.** Its read-modify-write parses the Open Questions section with `storage.ParseOpenQuestions` / `storage.AnswerDelimiter`, and re-homing the parser is a `storage` dependency move this task excludes. `PATCH /api/v1/tasks/{id}` accepts a `body` key, but sending an answer as a bare body would replace the whole task body. A separate task may port the parser.
- `storage.NewTaskStorage` / `NewGoalStorage` / `NewTopicStorage` and their `vaultapi.New*Storage` wrappers — the read side of those stores is out of scope.
- `pkg/board`, `pkg/fieldwrite`, `pkg/vaultapi`, `pkg/websocket`, `pkg/standdown`, `pkg/ops.go` — handled outside this spec.
- Adding any vault-api endpoint.
- Any change to what the board renders or to write semantics, other than the `approved_at` clock provenance named in Constraints.

## Acceptance Criteria

- [ ] `grep -nE 'ops\.New[A-Za-z]*Operation\(' pkg/factory/factory.go` returns **exactly ten** constructors: the nine daily-note ones plus `NewTaskAnswerOperation`. Evidence: the command's stdout pasted into the PR body.
- [ ] `grep -nE 'ops\.New(TaskApprove|GoalApprove|TopicApprove|GoalSet|TopicSet|GoalClear|TopicClear|Show|GoalShow|TopicShow)Operation' pkg/factory/factory.go` returns **0 lines**. Evidence: the command's stdout.
- [ ] The nine daily-note constructors still receive `dailyStore`: `grep -c 'dailyStore' pkg/factory/factory.go` returns ≥ 9.
- [ ] **Approve class** — a `vaultapi.Writer` double test drives `Approve`, `GoalApprove` and `TopicApprove`; each asserts `ApproveTask` / `ApproveGoal` / `ApproveTopic` was called with the id and the approver the operation resolved. Evidence: three asserted call records.
- [ ] **Set/clear class** — a `vaultapi.Writer` double test drives `GoalSet` and `TopicSet` with a terminal status and asserts `PatchGoal` / `PatchTopic` received `start_date` and the close-out fields; drives `GoalClear` / `TopicClear` and asserts `DeleteGoalField` / `DeleteTopicField` received the expected key. Evidence: the asserted field maps and keys.
- [ ] **Show class** — a `vaultapi.Client` double returning one row drives `Show`, `GoalShow` and `TopicShow`; the returned detail carries that row's `Name`, `Status`, `Phase`, `Assignee` and `ClaudeSessionID` — the fields `pkg/mutations` reads to decide approve-and-queue and the session-conflict check. Evidence: the asserted struct fields.
- [ ] **Error mapping** — a `vaultapi.Writer` double returning `vaultapi.WriteError{Code: 404}` makes the mutation route answer **404, not 500**. Evidence: the handler test's status assertion.
- [ ] `make test` exits 0 and its summary line is quoted in the PR body. Evidence: the `ok`/`FAIL` summary, not "CI passed".
- [ ] `make precommit` exits 0 and its final line is quoted in the PR body.
- [ ] `grep -n '^## Unreleased' CHANGELOG.md` returns ≥ 1 line and the change's entry is under it. Evidence: the grep output.
- [ ] The only **semantic** test edits are the `Show` tests swapping a disk read for a `vaultapi.Client` double; mechanical `createOpSet` call-site updates and the new double tests are expected. Every test file edit is listed in the PR body with its one-line reason. Evidence: the file list plus the PR-body list, produced on the host (the container cannot run `git diff`).
- [ ] **Post-Deploy (Rung-2):** on the released build an **approve** runs through vault-api and lands — evidence: after approving one inbox task, `GET /api/v1/tasks/{id}` shows `approved_by` and a non-empty `approved_at`, and `phase` is no longer the inbox value.
  - `deploy_check:` `vault-ui --version 2>/dev/null || /opt/homebrew/bin/vault-ui --version`
  - `deploy_target:` the tag this PR's release produces (literal, written at PR time — not `git describe`, which resolves to the *previous* tag pre-release)

## Verification

### Container-executable (runs inside the YOLO container at prompt time)

- `make test`
- `make precommit`
- `grep -nE 'ops\.New[A-Za-z]*Operation\(' pkg/factory/factory.go`
- `grep -nE 'ops\.New(TaskApprove|GoalApprove|TopicApprove|GoalSet|TopicSet|GoalClear|TopicClear|Show|GoalShow|TopicShow)Operation' pkg/factory/factory.go`
- `grep -c 'dailyStore' pkg/factory/factory.go`

`.dark-factory.yaml` sets `hideGit: true`, which masks `/workspace/.git` — no `git` command can run in this rung. Every check above is a plain worktree grep.

### Operator-executable (runs on the host after PR merge)

- `make e2e` — `docs/release-process.md` § The scenario gate requires it before a PR merges; this change rewires the mutation path.
- `brew upgrade --cask vault-ui`, restart the service (`docs/launchd-service.md`), then the Post-Deploy AC above.

## Desired Behavior

1. `pkg/factory/factory.go` builds each routed operation as a vault-ui implementation of the existing `ops.*Operation` interface, over the vault-api client.
2. `Approve`, `GoalApprove`, `TopicApprove` reach `POST /api/v1/{tasks,goals,topics}/{id}/approve` with the approver the operation resolved.
3. `GoalSet`, `TopicSet`, `GoalClear`, `TopicClear` reach `PATCH /api/v1/{goals,topics}/{id}` and `DELETE …/fields/{key}` with the field map the local operation computed — including `start_date` and the close-out fields on a terminal status.
4. `Show`, `GoalShow`, `TopicShow` read through `vaultapi.Client`'s list methods and return the row shape `pkg/mutations` consumes.
5. A vault-api refusal surfaces as an `*HTTPError` whose status matches today's mapping.
6. The nine daily-note operations and `Answer` construct exactly as they do now.

## Constraints

### Semantic parity — the load-bearing assumption, stated

vault-api does **not** import vault-cli's operations. `vault-api/pkg/rules/rules.go` reproduces vault-cli's approve guards deliberately — "the same three conditions and the same refusal wording" — carrying its own typed `RefusalError` because the original guards return untyped errors the handler cannot map onto a status. Parity is explicit design intent; the approve-class double test is what locks it.

Two consequences the adapter must respect:

- **Owner resolution.** vault-cli's approve resolves the owner by precedence `assignee` → existing assignee → `currentUser`, and refuses when none names one. The adapter passes the approver the operation resolved; it must not invent one.
- **Close-out mutation.** `NewGoalSetOperation` stamps `start_date` and, on a terminal status, writes the close-out fields and `phase: done` in the same mutation. A PATCH adapter sending only the caller's field map silently drops both.

### The one intended semantic change

`approved_at` now comes from **vault-api's clock**, not the injected `currentDateTime`. The approve endpoint takes only an approver and stamps its own time. This is intended and is the only semantic delta the rewiring makes.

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

`vaultapi.Writer` (`pkg/vaultapi/write.go`) carries the nine write methods. It has **no list method** — the three Show ops read through `vaultapi.Client`'s `ListTasks`/`ListGoals`/`ListTopics`, and `ops.TaskDetail.Content` is populated from `Client.Page` (`pkg/vaultapi/client.go`).

### Plumbing

- `CreateOpSet` currently takes only `writer vaultapi.Writer` (`pkg/factory/factory.go:63`). It gains a reader parameter. There are **two files, three call expressions**: `pkg/factory/mutations.go:84`, `ops_test.go:105`, `ops_test.go:362`.
- Every routed `Execute` takes a **name**; every `Writer` method takes an **id**. The adapter resolves name→id through the reader before writing.
- `vaultui.OpSet`'s field types do not change — `pkg/mutations` and `pkg/factory/cleanup.go` consume them. Implement the existing interfaces; do not edit `pkg/ops.go`.
- No new dependency and no new package outside `pkg/factory` unless a type must be shared with `pkg/mutations`.
- Rung mapping: for this project Rung-2 is the homebrew cask on the host, not a dev cluster.

## Failure Modes

| Trigger | Expected behavior | Recovery |
|---|---|---|
| vault-api returns non-2xx on a routed write | `vaultapi.WriteError` carrying vault-api's body; `pkg/mutations` maps it to an `*HTTPError` | `grep 'refused:'` the response body |
| vault-api is unreachable | wrapped transport error → 500 | `curl -sf $VAULT_API_URL/api/v1/health` exits 0, then retry |
| vault-api's guard refuses where the local op allowed, or the reverse | the class double test or `make e2e` fails | stop; report the divergence, do not adjust the test |
| a set that should stamp `start_date` sends only the caller's map | the set/clear class test fails | stop; fix the adapter |
| vault-api version drift renames a route | 404 mapped to 500 | re-check the route against `vault-api`'s current table; the inventory is pinned to `v0.151.1` |
| `approved_at` provenance differs from the old build | intended (Constraints) | none — this is the one accepted delta |
| a construction is missed | AC 1 or AC 2 lists it | add it to the routed set |

## Security / Abuse Cases

No new input surface. Every `Writer` method names the vault on its path, so a write cannot land in another vault holding the same id.

## Suggested Decomposition

| # | Prompt focus | Covers DBs | Covers ACs | Depends on |
|---|---|---|---|---|
| 1 | approve adapters (task/goal/topic), preserving owner resolution | 1, 2, 5 | 1, 2, 4, 8, 9, 10, 11 | — |
| 2 | set/clear adapters (goal/topic), preserving `start_date` + close-out fields | 1, 3, 5 | 1, 2, 5, 8, 9, 10, 11 | — |
| 3 | show adapters over `Client.List*` + `Client.Page`, with name→id resolution | 1, 4, 5 | 1, 2, 6, 8, 9, 10, 11 | — |
| 4 | error mapping `WriteError` → `*HTTPError` | 5 | 7, 8, 9, 10 | — |
| 5 | factory rewiring, `CreateOpSet` reader parameter, three call expressions | 1-6 | 1, 2, 3, 8, 9, 10, 11 | 1, 2, 3, 4 |
| 6 | full-suite green + parity evidence | 5 | 8, 9 | 5 |

Rationale: prompts 1–4 are independent adapter sets, each with its own double test. Prompt 5 wires them and is where a missed construction surfaces. Prompt 6 is the evidence pass. AC 12 (Post-Deploy) is operator-rung and outside these rows.

## Do-Nothing Option

vault-ui keeps vault-cli's local operation layer for every routed operation, so the parent goal's SC1 stays open and vault-ui retains a code path that writes vault files in its own process. That is the whole reason the goal exists.
