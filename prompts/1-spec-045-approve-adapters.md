---
spec: ["045-factory-op-layer-through-vault-api"]
status: draft
created: "2026-12-13T19:00:00Z"
---

# Approve adapters over `vaultapi.Writer`, preserving approver/owner separation

<summary>
- The board's three approve verbs (task, goal, topic) are vault-ui implementations over `vaultapi.Writer` instead of vault-cli operations that write the vault file in-process.
- Approving a task records the caller's approver on the row and additionally writes the owner it resolved, because vault-api's approve route records only the approver.
- An unowned task that resolves no owner is refused before anything is written.
- Goals and topics approve without any owner write — they have no owner contract.
- The behaviour is locked by a `vaultapi.Writer` double that asserts the exact calls each verb makes.
- Everything else in the op set is untouched.
</summary>

<objective>
Ensure the three approve constructors are vault-ui implementations (`pkg/factory/approve_adapter.go`) of the same vault-cli interfaces (`ops.TaskApproveOperation`, `ops.GoalApproveOperation`, `ops.TopicApproveOperation`) that drive `vaultapi.Writer`, so an approval reaches vault-api instead of writing the vault file in this process, and confirm the double tests that pin approver/owner separation. The implementation already exists in the current tree; this prompt verifies it against the requirements below and fixes any drift. Do NOT rewrite working code.
</objective>

<context>
Read these before making changes.

- `pkg/vaultapi/write.go` — the `Writer` interface. The methods this prompt uses (verbatim):
  - `ApproveTask(ctx context.Context, vault, id, approvedBy string) error`
  - `ApproveGoal(ctx context.Context, vault, id, approvedBy string) error`
  - `ApproveTopic(ctx context.Context, vault, id, approvedBy string) error`
  - `PatchTask(ctx context.Context, vault, id string, fields map[string]any) error` (the follow-up owner write)
  - `WriteError{Code int; Body string}` is the non-2xx answer; `func (e WriteError) Error() string` uses a value receiver, so a caller classifies it with `stderrors.As`.
- `pkg/factory/approve_adapter.go` — the current implementation. It defines `taskApproveAdapter{store storage.TaskStorage; writer vaultapi.Writer; vault string}`, `goalApproveAdapter{store storage.GoalStorage; ...}`, `topicApproveAdapter{store storage.TopicStorage; ...}`, the helper `resolveTaskOwner`, `writeID`, `identifierOf`. Read it fully.
- vault-cli (`github.com/bborbe/vault-cli@v0.211.0`) interfaces the adapters must satisfy (copied verbatim from the working tree):
  - `ops.TaskApproveOperation.Execute(ctx context.Context, vaultPath, taskName, vaultName, approvedBy, assignee, currentUser string) (ops.MutationResult, error)`
  - `ops.GoalApproveOperation.Execute(ctx context.Context, vaultPath, goalName, vaultName, approvedBy string) (ops.MutationResult, error)`
  - `ops.TopicApproveOperation.Execute(ctx context.Context, vaultPath, topicName, vaultName, approvedBy string) (ops.MutationResult, error)`
  - `ops.MutationResult{Success bool; Error string; Name string; Vault string}`.
- Storage read methods (a read, so it stays local): `storage.TaskStorage.FindTaskByName(ctx, vaultPath, name string) (*domain.Task, error)`; `storage.GoalStorage.FindGoalByName(...) (*domain.Goal, error)`; `storage.TopicStorage.FindTopicByName(...) (*domain.Topic, error)`. On `*domain.Task`: `TaskIdentifier() string`, `Name string`, `Assignee() string`. On `*domain.Goal` / `*domain.Topic`: `RawMap() map[string]any`, `Name string`.
- `pkg/factory/adapter_internal_test.go` — the double tests and their scaffolding already exist: the `recordWriter` double (records `approveTask`, `approveGoal`, `approveTopic`, `patchTask`, `patchGoal`, `patchTopic`, `deletedGoal`, `deletedTopic`; `WriteDailyNote` returns `vaultapi.DailyNoteUnchanged, nil`), `adapterVault(t, files) *config.Vault`, `adapterStorages(vault) (storage.TaskStorage, storage.GoalStorage, storage.TopicStorage)`, and the `inboxTask` fixture. Read it fully; reuse these helpers. Do not duplicate them.
- `pkg/factory/factory.go` — `CreateOpSet` already wires `Approve`/`GoalApprove`/`TopicApprove` to these adapters. Do NOT edit `factory.go` in this prompt (that is prompt 4).
</context>

<requirements>
1. Confirm `pkg/factory/approve_adapter.go` (package `factory`) exists with the three unexported types and their `Execute` methods. Each `Execute` must have exactly the signature listed in `<context>` so it satisfies the vault-cli interface it replaces. If the file is missing, create it with the behaviour below; if it exists and matches, leave it.

2. `taskApproveAdapter.Execute` behaviour, in order:
   a. If `approvedBy == ""`, return `ops.MutationResult{Success:false, Error: err.Error()}, err` from an `errors.Errorf` refusal **before** any read or write.
   b. `task, err := a.store.FindTaskByName(ctx, vaultPath, taskName)`; on error return `ops.MutationResult{Success:false, Error: err.Error()}, errors.Wrap(ctx, err, "find task")` with no write.
   c. Resolve the owner by precedence `assignee` → `task.Assignee()` → `currentUser` (helper `resolveTaskOwner`). If none names an owner, return an `errors.Errorf` refusal with **no** `ApproveTask` call.
   d. `id := writeID(task.TaskIdentifier(), task.Name)` (identifier when non-empty, else name).
   e. `a.writer.ApproveTask(ctx, a.vault, id, approvedBy)`; on error return the wrapped error.
   f. Only when the resolved owner differs from `task.Assignee()`, call `a.writer.PatchTask(ctx, a.vault, id, map[string]any{"assignee": owner})`; on error return the wrapped error. (An existing assignee that neither the flag nor `currentUser` matches is preserved untouched.)
   g. Return `ops.MutationResult{Success: true, Name: task.Name, Vault: vaultName}`.

3. `goalApproveAdapter.Execute` and `topicApproveAdapter.Execute` behaviour:
   a. Refuse a blank `approvedBy` before any read/write (same as task).
   b. Find the goal/topic by name; on error return wrapped, no write.
   c. `id := writeID(identifierOf(row.RawMap(), "goal_identifier"), row.Name)` — and `"topic_identifier"` for topics. `identifierOf(raw map[string]any, key string) string` returns the string value or `""`.
   d. Call `ApproveGoal` / `ApproveTopic` with `approvedBy`. **No owner write** — goals and topics have no owner contract.
   e. Return `ops.MutationResult{Success: true, Name: row.Name, Vault: vaultName}`.

4. Use `github.com/bborbe/errors` for every wrap/refusal (`errors.Wrap`, `errors.Wrapf`, `errors.Errorf`). Never `fmt.Errorf`. Do not pass `context.Background()` in production code; thread the `ctx` argument.

5. Confirm the four double tests in `pkg/factory/adapter_internal_test.go` (package `factory`, plain `testing`) exist and pass. If they are missing, add them using the existing `recordWriter`/`adapterVault`/`adapterStorages`/`inboxTask` scaffolding:
   - `TestApproveSendsApproverAndOwner` — an inbox task with no assignee, `assignee=""`, `currentUser="bborbe"`: `ApproveTask` receives `"operator"`; one `PatchTask` carries `assignee: "bborbe"`.
   - `TestApproveRefusesUnownedTask` — a task with no assignee, `assignee=""`, `currentUser=""`: `Execute` returns an error and `len(w.approveTask) == 0` and `len(w.patchTask) == 0`.
   - `TestApproveKeepsAnExistingOwner` — a task already carrying `assignee: alice`, `assignee=""`, `currentUser="bborbe"`: `ApproveTask` receives `"operator"`, and **no** `PatchTask` is recorded.
   - `TestGoalAndTopicApproveTakeNoOwner` — a goal and a topic: `ApproveGoal`/`ApproveTopic` each receive `"operator"`, and no `patchGoal`/`patchTopic`/owner write is recorded.
</requirements>

<constraints>
- Only the three approve verbs move to vault-api in this prompt. The nine daily-note operations, `Answer`, the three Show operations, and the set/clear verbs (prompt 2) keep their current construction — do not touch them.
- Do NOT edit `pkg/ops.go`, `pkg/vaultapi`, or `pkg/mutations` in this prompt.
- Do NOT create a new package — these adapters live in `pkg/factory`.
- Do NOT add a new vault-api endpoint; `vaultapi.Writer` already carries `ApproveTask`/`ApproveGoal`/`ApproveTopic`/`PatchTask`.
- The read stays local (the storage `Find*ByName` delegates to disk through the vault-api storage wrapper); only the write is vault-api's.
- `.dark-factory.yaml` sets `hideGit: true` — never run a `git` command.
- Do NOT commit — dark-factory handles git.
</constraints>

<verification>
Run `go test ./pkg/factory/... -run 'TestApproveSendsApproverAndOwner|TestApproveRefusesUnownedTask|TestApproveKeepsAnExistingOwner|TestGoalAndTopicApproveTakeNoOwner' -v` — must exit 0 and print all four test names as PASS.
Run `go build ./...` — must succeed.
Run `grep -n 'func (a \*taskApproveAdapter) Execute\|func (a \*goalApproveAdapter) Execute\|func (a \*topicApproveAdapter) Execute' pkg/factory/approve_adapter.go` — must print three lines.
</verification>
