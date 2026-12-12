---
status: draft
---

## Summary

- vault-ui's `pkg/factory` still constructs vault-cli's local operation layer for operations vault-api already serves.
- This spec replaces those constructions with vault-ui-local adapters over `vaultapi.Writer` (writes) and `vaultapi.Client` (reads).
- The nine daily-note operations stay on the local layer until a daily-note write endpoint ships.
- Semantic parity is not assumed: vault-api reproduces vault-cli's guards in its own `pkg/rules`, and this spec locks that parity with tests.

## Problem

`pkg/factory` builds a `vaultui.OpSet` by calling `ops.New*Operation(...)` from vault-cli. That layer reads and writes vault files through vault-cli's storage package inside vault-ui's own process, which is the capability the parent goal forbids. vault-api is already the single writer for the routes it exposes, and vault-ui's `pkg/vaultapi` already carries the client for them — but the operation layer above is still vault-cli's.

## Goal

Every operation in `pkg/factory` that vault-api can serve is constructed from a vault-ui-local adapter over the vault-api client. The local vault-cli operation layer is reduced to exactly the nine daily-note operations.

## Non-goals

- The nine daily-note operations (`WorkOn`, `GoalWorkOn`, `TopicWorkOn`, `Defer`, `GoalDefer`, `TopicDefer`, `Complete`, `GoalComplete`, `TopicComplete`) — they keep `ops.New*Operation` and `storage.NewDailyNoteStorage` unchanged.
- `storage.NewTaskStorage` / `NewGoalStorage` / `NewTopicStorage` and their `vaultapi.New*Storage` wrappers — the read side of those stores is out of scope.
- `pkg/board`, `pkg/fieldwrite`, `pkg/vaultapi`, `pkg/websocket`, `pkg/standdown`, `pkg/ops.go` — handled outside this spec.
- Adding any vault-api endpoint.
- Any change to what the board renders or to write semantics.

## Acceptance Criteria

- [ ] `grep -nE 'ops\.New[A-Za-z]*Operation\(' pkg/factory/factory.go` returns **only** the nine daily-note constructors: `NewWorkOnOperation`, `NewGoalWorkOnOperation`, `NewTopicWorkOnOperation`, `NewDeferOperation`, `NewGoalDeferOperation`, `NewTopicDeferOperation`, `NewCompleteOperation`, `NewGoalCompleteOperation`, `NewTopicCompleteOperation`. Evidence: the command's stdout pasted into the PR body.
- [ ] `grep -nE 'ops\.New(TaskApprove|GoalApprove|TopicApprove|GoalSet|TopicSet|GoalClear|TopicClear|Show|GoalShow|TopicShow|TaskAnswer)Operation' pkg/factory/factory.go` returns **0 lines**. Evidence: the command's stdout.
- [ ] `grep -c 'storage.NewDailyNoteStorage' pkg/factory/factory.go` returns ≥ 1. Evidence: the printed count.
- [ ] A `vaultapi.Writer` double test drives `OpSet.Approve.Execute` and asserts `ApproveTask` was called with the expected id and approver. Evidence: the test's failure on the pre-change tree and pass after.
- [ ] A `vaultapi.Writer` double test drives `OpSet.GoalSet.Execute` with a terminal status and asserts `PatchGoal` received the `start_date` and `phase` fields the local operation stamped. Evidence: the asserted field map in the test output.
- [ ] A `vaultapi.Writer` double test drives `OpSet.Answer.Execute` and asserts `PatchTask` received a `body` key. Evidence: the asserted field map in the test output.
- [ ] `make test` exits 0 and its summary line is quoted in the PR body. Evidence: the `ok`/`FAIL` summary, not "CI passed".
- [ ] `make precommit` exits 0 and its final line is quoted in the PR body.
- [ ] `grep -n '^## Unreleased' CHANGELOG.md` returns ≥ 1 line and the change's entry is under it. Evidence: the grep output.
- [ ] The only test edits are the `Show` tests swapping a disk read for a `vaultapi.Client` double; no assertion about operation semantics is removed. Every test file edit is listed in the PR body with its one-line reason. Evidence: the file list plus the diff.
- [ ] **Post-Deploy (Rung-2):** the running build is the released one and a flag toggle lands through vault-api — evidence: the binary's version equals the released tag, and the toggled task's `flag_set_at` is read back via `GET /api/v1/tasks/{id}`.
  - `deploy_check:` `vault-ui --version 2>/dev/null || /opt/homebrew/bin/vault-ui --version`
  - `deploy_target:` `$(git describe --tags --abbrev=0)`

## Verification

### Container-executable (runs inside the YOLO container at prompt time)

- `make test`
- `make precommit`
- `grep -nE 'ops\.New[A-Za-z]*Operation\(' pkg/factory/factory.go`
- `grep -nE 'ops\.New(TaskApprove|GoalApprove|TopicApprove|GoalSet|TopicSet|GoalClear|TopicClear|Show|GoalShow|TopicShow|TaskAnswer)Operation' pkg/factory/factory.go`

`.dark-factory.yaml` sets `hideGit: true`, which masks `/workspace/.git` — so no `git` command can run in this rung. Every check above is a plain worktree grep.

### Operator-executable (runs on the host after PR merge)

- `make e2e` — `docs/release-process.md` § The scenario gate requires it before a PR merges; this change rewires the mutation path, exactly the class that gate covers.
- `brew upgrade --cask vault-ui`, restart the service (`docs/launchd-service.md`), then `GET /api/v1/tasks/{id}` for the toggled row.

## Desired Behavior

1. `pkg/factory/factory.go` builds each routed operation from a vault-ui type over the vault-api client, not from `ops.New*Operation`.
2. `Approve`, `GoalApprove`, `TopicApprove` reach `POST /api/v1/{tasks,goals,topics}/{id}/approve` with the same approver the local operation recorded.
3. `GoalSet`, `TopicSet`, `GoalClear`, `TopicClear` reach `PATCH /api/v1/{goals,topics}/{id}` and `DELETE …/fields/{key}` with the same field map the local operation computed — including `start_date` and the close-out fields on a terminal status.
4. `Show`, `GoalShow`, `TopicShow` read through `vaultapi.Client`'s list methods and return the same row shape the board renders today.
5. `Answer` reaches `PATCH /api/v1/tasks/{id}` with the task body.
6. A vault-api refusal surfaces as an `*HTTPError` whose status matches today's mapping, so `pkg/mutations`' 404/500 contract is unchanged in status (the message becomes vault-api's).
7. The nine daily-note operations construct exactly as they do now.

## Constraints

### Semantic parity — the load-bearing assumption, stated

vault-api does **not** import vault-cli's operations. `vault-api/pkg/rules/rules.go` reproduces vault-cli's approve guards deliberately — "the same three conditions and the same refusal wording" — carrying its own typed `RefusalError` because the original guards return untyped errors the handler cannot map onto a status. Parity is therefore an explicit design intent, not an incidental match, and it is what the three Writer-double ACs above exist to lock.

Two consequences the adapter must respect:

- **Owner resolution and clock.** vault-cli's approve resolves the owner by precedence `assignee` → existing assignee → `currentUser`, refuses when none names one, refuses a zero clock, and stamps `approved_at` from the injected `currentDateTime`. The adapter must not invent an approver; it passes what the operation resolved.
- **Close-out mutation.** `NewGoalSetOperation` stamps `start_date` and, on a terminal status, writes the close-out fields and `phase: done` in the same mutation. A PATCH adapter that sends only the caller's field map silently drops both.

### Endpoint inventory (verbatim, measured 2026-12-12 at `v0.151.1` / `49d1950`)

Do not re-derive this. A construction with no row here is a daily-note op and stays.

| Construction in `pkg/factory` | vault-api route |
|---|---|
| `ops.NewTaskApproveOperation` | `POST /api/v1/tasks/{id}/approve` |
| `ops.NewGoalApproveOperation` | `POST /api/v1/goals/{id}/approve` |
| `ops.NewTopicApproveOperation` | `POST /api/v1/topics/{id}/approve` |
| `ops.NewGoalSetOperation` | `PATCH /api/v1/goals/{id}` |
| `ops.NewTopicSetOperation` | `PATCH /api/v1/topics/{id}` |
| `ops.NewGoalClearOperation` | `DELETE /api/v1/goals/{id}/fields/{key}` |
| `ops.NewTopicClearOperation` | `DELETE /api/v1/topics/{id}/fields/{key}` |
| `ops.NewShowOperation` | `GET /api/v1/tasks` (via `vaultapi.Client`) |
| `ops.NewGoalShowOperation` | `GET /api/v1/goals` (via `vaultapi.Client`) |
| `ops.NewTopicShowOperation` | `GET /api/v1/topics` (via `vaultapi.Client`) |
| `ops.NewTaskAnswerOperation` | `PATCH /api/v1/tasks/{id}` with the `body` key |
| `ops.NewSessionLocker` | not vault I/O — local mutex; **keep as-is** |
| `ops.NewClaudeSessionStarter` / `ops.NewClaudeResumer` | not vault I/O — spawns via `vault.ClaudeScript`; `factory.CreateWrapperClient` already exists |
| `ops.NewEscalationPublisher` | not vault I/O — Kafka |
| `ops.NewInteractionCounter` | not vault I/O — metrics |
| `storage.NewConfigFromVault` | not vault I/O — plain struct |
| the nine daily-note constructors | **no endpoint** — keep; they write the daily note via `storage.NewDailyNoteStorage` |

`vaultapi.Writer` (`pkg/vaultapi/write.go`) carries `PatchTask`, `ApproveTask`, `DeleteTaskField`, `PatchGoal`, `ApproveGoal`, `DeleteGoalField`, `PatchTopic`, `ApproveTopic`, `DeleteTopicField`. It has **no list method** — the three Show ops read through `vaultapi.Client`'s `ListTasks`/`ListGoals`/`ListTopics` (`pkg/vaultapi/client.go`).

### Plumbing

- `CreateOpSet` currently takes only `writer vaultapi.Writer` (`pkg/factory/factory.go:63`). It gains a reader parameter. Its two call sites — `pkg/factory/mutations.go:84` and the `ops_test.go` builders — must be updated.
- Every routed `Execute` takes a **name**; every `Writer` method takes an **id**. The adapter resolves name→id through the reader before writing.
- `vaultui.OpSet`'s field types do not change — `pkg/mutations` and `pkg/factory/cleanup.go` consume them.
- The nine daily-note constructors keep their exact argument lists.
- No new dependency and no new package outside `pkg/factory` unless a type must be shared with `pkg/mutations`.
- Rung mapping: for this project Rung-2 is the homebrew cask on the host, not a dev cluster.

## Failure Modes

| Trigger | Expected behavior | Recovery |
|---|---|---|
| vault-api returns non-2xx on a routed write | the operation returns `vaultapi.WriteError` carrying vault-api's own body; `pkg/mutations` maps it to an `*HTTPError` | operator reads the body; no partial local write |
| vault-api is unreachable | the operation returns a wrapped transport error → 500 | retry after vault-api is ready |
| vault-api's guard refuses where the local op allowed (or the reverse) | the Writer-double AC or `make e2e` fails | stop; do not adjust the test — report the divergence |
| a set that should stamp `start_date` sends only the caller's map | the `GoalSet` field-map AC fails | stop; fix the adapter |
| a construction is missed | AC 1 or AC 2 lists it | add it to the routed set |
| vault-api 404 becomes a 500 | status class differs from today | map `WriteError.Code` through `newHTTPError` |

## Security / Abuse Cases

No new input surface. Every `Writer` method names the vault on its path, so a write cannot land in another vault holding the same id.

## Suggested Decomposition

| # | Prompt focus | Covers DBs | Covers ACs | Depends on |
|---|---|---|---|---|
| 1 | approve adapters (task/goal/topic) over `Writer.Approve*`, preserving owner + clock | 1, 2, 6 | 1, 2, 4, 7, 8 | — |
| 2 | set/clear adapters (goal/topic), preserving `start_date` + close-out fields | 1, 3, 6 | 1, 2, 5, 7, 8 | — |
| 3 | show adapters over `Client.List*` + name→id resolution | 1, 4, 6 | 1, 2, 7, 8 | — |
| 4 | answer adapter over `Writer.PatchTask` body key | 1, 5 | 1, 2, 6, 7, 8 | — |
| 5 | factory rewiring, `CreateOpSet` reader parameter, call sites | 1, 2, 3, 4, 5, 7 | 1, 2, 3, 9, 10 | 1, 2, 3, 4 |
| 6 | full-suite green + parity evidence | 6 | 7, 8 | 5 |

Rationale: prompts 1–4 are independent adapter sets, each with its own double test. Prompt 5 wires them and is where a missed construction surfaces. Prompt 6 is the evidence pass. The nine daily-note constructors are untouched by all six.

## Do-Nothing Option

vault-ui keeps vault-cli's local operation layer for every routed operation, so the parent goal's SC1 stays open and vault-ui retains a code path that writes vault files in its own process. That is the whole reason the goal exists.
