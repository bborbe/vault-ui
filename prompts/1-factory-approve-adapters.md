---
status: draft
spec: [045-factory-op-layer-through-vault-api]
created: "2026-12-13T19:10:00Z"
branch: dark-factory/factory-op-layer-through-vault-api
---

# Build the three approve adapters over `vaultapi.Writer`

<summary>
- The board's task, goal and topic approve verbs stop being built from vault-cli's in-process operations.
- They become vault-ui implementations of the existing vault-cli approve interfaces, writing only through `vaultapi.Writer`.
- A task approve records the caller's approver and, when the row had no owner, patches the owner resolved by precedence.
- An approve with no resolvable owner is refused before anything is written.
- Goal and topic approve record the approver and never assign an owner.
- A `vaultapi.Writer` double test pins the approver/owner split and the zero-write refusal.
- Behaviour is unchanged apart from the two deltas the spec declares.

NOTE FOR HUMAN REVIEWER (repo-state open question): the base commit of this spec's branch may already contain `pkg/factory/approve_adapter.go` and a combined `pkg/factory/adapter_internal_test.go` that defines a `recordWriter` double and approve tests. If so, do NOT create duplicate files or duplicate types — read the existing files, verify them against the requirements below, and add only what is missing. The auditor must reconcile the working tree before this prompt is approved or executed.
</summary>

<objective>
Create `pkg/factory/approve_adapter.go` with three vault-ui types — `taskApproveAdapter`, `goalApproveAdapter`, `topicApproveAdapter` — that implement `ops.TaskApproveOperation`, `ops.GoalApproveOperation` and `ops.TopicApproveOperation` over `vaultapi.Writer`, and a double test that locks the approver/owner separation. Do not wire them into `pkg/factory/factory.go` here; prompt 4 does the wiring.
</objective>

<context>
Read these before making changes.

- `pkg/vaultapi/write.go` — the `vaultapi.Writer` interface this prompt implements against. The relevant methods are:
  - `ApproveTask(ctx context.Context, vault, id, approvedBy string) error`
  - `PatchTask(ctx context.Context, vault, id string, fields map[string]any) error`
  - `ApproveGoal(ctx context.Context, vault, id, approvedBy string) error`
  - `ApproveTopic(ctx context.Context, vault, id, approvedBy string) error`
  - and the rest of the nine-method `Writer` interface (the double must satisfy all of it).
- `pkg/vaultapi/storage.go` — `NewTaskStorage(disk storage.TaskStorage, w Writer, vaultPath, vault string) storage.TaskStorage`, `NewGoalStorage(disk storage.GoalStorage, w Writer, vaultPath, goalsDir, vault string) storage.GoalStorage`, `NewTopicStorage(disk storage.TopicStorage, w Writer, vaultPath, topicsDir, vault string) storage.TopicStorage`. The double test builds a real disk storage wrapped in these so the adapter's read is real and only the write is the double.
- `pkg/ops.go` — `vaultui.OpSet` fields `Approve ops.TaskApproveOperation`, `GoalApprove ops.GoalApproveOperation`, `TopicApprove ops.TopicApproveOperation`. These field types do not change.
- `pkg/factory/factory.go` — currently builds `Approve`, `GoalApprove`, `TopicApprove` from `ops.NewTaskApproveOperation` / `ops.NewGoalApproveOperation` / `ops.NewTopicApproveOperation`. Prompt 4 replaces those; this prompt only creates the adapters.
- `pkg/factory/adapter_internal_test.go` (if present) — the existing combined double-test file. Reuse its `recordWriter` and `adapterVault`/`adapterStorages` helpers if you extend it; otherwise create a focused test file that does not redeclare those names.
- `github.com/bborbe/errors` — the error idiom: `errors.Errorf(ctx, ...)` and `errors.Wrap(ctx, err, "message")`. Never `fmt.Errorf`.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-patterns.md` — interface → constructor → struct, error wrapping.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md` — external test packages, counterfeiter/stub doubles, coverage.
</context>

<requirements>
1. Create `pkg/factory/approve_adapter.go`, package `factory`. It defines three unexported structs and their `Execute` methods.

2. `taskApproveAdapter`:
   ```go
   type taskApproveAdapter struct {
       store  storage.TaskStorage
       writer vaultapi.Writer
       vault  string
   }
   ```
   `Execute` implements `ops.TaskApproveOperation` with this exact signature (verify against the interface in the vault-cli module before writing):
   ```go
   func (a *taskApproveAdapter) Execute(
       ctx context.Context,
       vaultPath string,
       taskName string,
       vaultName string,
       approvedBy string,
       assignee string,
       currentUser string,
   ) (ops.MutationResult, error)
   ```
   Behaviour, in this order:
   - If `approvedBy == ""`, return `ops.MutationResult{Success: false, Error: err.Error()}` and a non-nil error from `errors.Errorf(ctx, "approved_by must not be empty: ...")`, BEFORE any read or write.
   - `task, err := a.store.FindTaskByName(ctx, vaultPath, taskName)`; on error return a wrapped error (`errors.Wrap(ctx, err, "find task")`).
   - Resolve the owner by precedence: `assignee`, else `task.Assignee()`, else `currentUser`. If all are empty, return an error and write nothing.
   - `id := writeID(task.TaskIdentifier(), task.Name)`.
   - `if err := a.writer.ApproveTask(ctx, a.vault, id, approvedBy); err != nil` return a wrapped error (`"approve task"`).
   - If the resolved owner differs from `task.Assignee()`, `a.writer.PatchTask(ctx, a.vault, id, map[string]any{"assignee": owner})`; on error return a wrapped error (`"write task owner"`).
   - Return `ops.MutationResult{Success: true, Name: task.Name, Vault: vaultName}`.

3. `goalApproveAdapter` implements `ops.GoalApproveOperation`:
   ```go
   func (a *goalApproveAdapter) Execute(
       ctx context.Context,
       vaultPath string,
       goalName string,
       vaultName string,
       approvedBy string,
   ) (ops.MutationResult, error)
   ```
   - Refuse a blank `approvedBy` before the read, as above.
   - `goal, err := a.store.FindGoalByName(ctx, vaultPath, goalName)`; wrap on error.
   - `id := writeID(identifierOf(goal.RawMap(), "goal_identifier"), goal.Name)`.
   - `a.writer.ApproveGoal(ctx, a.vault, id, approvedBy)`; wrap on error.
   - Return `ops.MutationResult{Success: true, Name: goal.Name, Vault: vaultName}`. No owner write.

4. `topicApproveAdapter` implements `ops.TopicApproveOperation` with the same shape as the goal adapter, using `FindTopicByName`, `identifierOf(topic.RawMap(), "topic_identifier")`, and `ApproveTopic`.

5. Add three helpers in the same file:
   ```go
   func resolveTaskOwner(ctx context.Context, taskName, existing, assignee, currentUser string) (string, error)
   func writeID(identifier, name string) string // identifier when non-empty, else name
   func identifierOf(raw map[string]any, key string) string // raw[key] asserted to string, "" when absent
   ```

6. Add a double test in package `factory` (internal test, e.g. `pkg/factory/approve_adapter_internal_test.go`; do not redeclare `recordWriter`/`adapterVault`/`adapterStorages` if they already exist in another `_test.go` in this package). The double implements all nine `vaultapi.Writer` methods and records each call. Use a `t.TempDir()` vault with a `Tasks/`, `Goals/`, `Topics/` subdirectory and real disk storages wrapped with `vaultapi.NewTaskStorage` / `NewGoalStorage` / `NewTopicStorage`, so the adapter's `Find*ByName` reads real files. Cover, at minimum:
   - An inbox task (`phase: todo`, no `assignee`) approved with `approvedBy="operator"`, `currentUser="bborbe"` records exactly one `ApproveTask("operator")` and one `PatchTask({"assignee":"bborbe"})`.
   - The same task approved with `assignee=""`, `currentUser=""` returns an error and records NO `ApproveTask` and NO `PatchTask`.
   - A task that already carries `assignee: alice` approved with `currentUser="bborbe"` records `ApproveTask("operator")` and NO `PatchTask`.
   - A goal and a topic approve each record exactly one `ApproveGoal("operator")` / `ApproveTopic("operator")` and no owner write.
   These are boundary tests: they traverse the real `Execute` → `Find*ByName` → `Writer` path.

7. Do not edit `pkg/ops.go`, `pkg/vaultapi/write.go`, or `pkg/factory/factory.go` in this prompt.
</requirements>

<constraints>
- Semantic parity is load-bearing: the adapters must reproduce vault-cli's approve behaviour (approver recorded; owner resolved by `--assignee` → existing assignee → current user; refusal when none resolves). vault-api's own approve route writes only the approver, so the owner is resolved here and patched afterwards. Do not move owner resolution into vault-api.
- The two declared deltas stand: `approved_at` now comes from vault-api's clock; a vault-api refusal answers its own status (the status mapping is prompt 3's job, not this one).
- Error idiom is `github.com/bborbe/errors` (`errors.Errorf`, `errors.Wrap`); never `fmt.Errorf` and never `context.Background()` in `pkg/`.
- Every exported identifier needs a GoDoc comment starting with its name; these types are unexported, so comment them for readers.
- Do NOT commit — dark-factory handles git. `.dark-factory.yaml` sets `hideGit: true`; run no `git` command.
- Do NOT add a `## Unreleased` CHANGELOG entry; the parity prompt owns the changelog.
</constraints>

<verification>
Run `make test` — must exit 0 (the new double test plus existing package tests).
Run `make precommit` — must exit 0.
Run `grep -n 'func (a \*taskApproveAdapter) Execute\|func (a \*goalApproveAdapter) Execute\|func (a \*topicApproveAdapter) Execute' pkg/factory/approve_adapter.go` — must print three lines.
</verification>
