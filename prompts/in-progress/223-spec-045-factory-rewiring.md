---
status: approved
spec: [045-factory-op-layer-through-vault-api]
created: "2026-12-12T13:10:00Z"
queued: "2026-12-12T12:32:23Z"
branch: dark-factory/factory-op-layer-through-vault-api
task: ced153c4-2f95-5874-a2f9-1b1aa9752cfd
---

# Wire the write adapters into CreateOpSet and prove the op layer is reduced

<summary>
- The board's op set now builds its seven routed write verbs from the vault-ui adapters instead of vault-cli's operations.
- The op set's builder gains a vault-api reader so the approve adapters can resolve a row's name to its id.
- The reader is built once from the environment, like the existing write client.
- Only the nine daily-note operations, the answer operation, and the three show operations still come from vault-cli.
- No new disk store is constructed; the four existing stores stay where they are.
- The existing op-set tests keep passing, with only the mechanical builder call-site updates plus a stub reader and one approve-through-the-op-set integration spec.
- A changelog entry records the change under Unreleased.
- The full suite and the project's precommit gate are green.
- The reduced op layer is proven by the spec's three repository-wide greps.
</summary>

<objective>
Rewire `factory.CreateOpSet` to construct the approve, goal/topic set and goal/topic clear operations from the vault-ui adapters (built in the earlier prompts), add the vault-api reader the approve adapters need, update the three `CreateOpSet` call expressions, and land the changelog and evidence that the local vault-cli write-operation layer is reduced to the nine daily-note operations, `Answer` and the three Show operations.
</objective>

<context>
Read `docs/dod.md` for the project's definition of done.

Read these before writing anything:
- `pkg/factory/factory.go` — `CreateOpSet` currently builds `Approve`, `GoalApprove`, `TopicApprove`, `GoalSet`, `TopicSet`, `GoalClear`, `TopicClear` from `ops.New*Operation`. `vaultAPIName` is the vault-api identity a write names. `goalStore`/`topicStore`/`taskStore` are the `vaultapi.New*Storage` wrappers already built here; `currentDateTime` is a parameter. The nine daily-note operations (`WorkOn`, `GoalWorkOn`, `TopicWorkOn`, `Defer`, `GoalDefer`, `TopicDefer`, `Complete`, `GoalComplete`, `TopicComplete`), `Answer`, and `Show`/`GoalShow`/`TopicShow` stay exactly as they are.
- `pkg/factory/mutations.go` — `vaultOpsFactory` calls `CreateOpSet(...)` and already builds the writer once via `var defaultWriter = sync.OnceValue(func() vaultapi.Writer { return vaultapi.NewWriter(vaultapi.ConfigFromEnv()) })`. Add the reader beside it.
- `pkg/factory/cleanup.go` — `cleanupOpsFor` calls `vaultOpsFactory(vault)`, so it reaches `CreateOpSet` through `mutations.go`; no separate change is needed there.
- `pkg/factory/ops_test.go` — `createOpSet(vaultDir string)` (the helper at ~line 95) and the inline `factory.CreateOpSet(...)` call (~line 362) are the two test call expressions to update. The file's `diskWriter`/`newDiskWriter` is the existing writer double. Its existing specs drive `Show`/`TopicShow`, the list op, `WorkOn`/`Defer`/`Complete`, and the goal/topic set and clear ops — they do NOT drive the approve adapters.
- `pkg/factory/approve.go` (created by prompt 1) — the exported `OpReader` interface and the constructors `NewApproveOperation`, `NewGoalApproveOperation`, `NewTopicApproveOperation`.
- `pkg/factory/entitywrite.go` (created by prompt 2) — the constructors `NewGoalSetOperation`, `NewTopicSetOperation`, `NewGoalClearOperation`, `NewTopicClearOperation`.
- `pkg/vaultapi/client.go` — `New(cfg Config) Client`; `vaultapi.Client` has `ListTasks(ctx, url.Values)`, `ListGoals(ctx)`, `ListTopics(ctx)` and satisfies `OpReader`. `vaultapi.ConfigFromEnv()` builds the config.
- `pkg/ops.go` — the `OpSet` field types are unchanged; you swap the constructors only.

The spec's target state (acceptance criteria 1–3):
- `grep -rnE 'ops\.New[A-Za-z]*Operation\(' pkg/ --include='*.go' | grep -v '_test.go'` returns exactly thirteen lines, all in `pkg/factory/factory.go`: the nine daily-note constructors, `NewTaskAnswerOperation`, `NewShowOperation`, `NewGoalShowOperation`, `NewTopicShowOperation`.
- `grep -rnE 'ops\.New(TaskApprove|GoalApprove|TopicApprove|GoalSet|TopicSet|GoalClear|TopicClear)Operation' pkg/ --include='*.go' | grep -v '_test.go'` returns 0 lines.
- `grep -rnE 'storage\.New[A-Za-z]*Storage\(' pkg/ --include='*.go' | grep -v '_test.go'` returns exactly four lines, all in `pkg/factory/factory.go`.

Write-path context:
- `docs/optimistic-writes.md`
- `docs/page-index.md`

Coding-plugin docs to follow (in-container paths):
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-factory-pattern.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/changelog-guide.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`
</context>

<requirements>
1. In `pkg/factory/factory.go`, add a `reader OpReader` parameter to `CreateOpSet`, placed beside the existing `writer vaultapi.Writer` (last two parameters, `writer` then `reader`). The type is the exported `OpReader` interface declared in `approve.go`. `vaultapi.Client` must satisfy it.

2. Replace the seven routed constructors in `CreateOpSet` with the adapters:
   - `Approve: NewApproveOperation(writer, reader, vaultAPIName)`
   - `GoalApprove: NewGoalApproveOperation(writer, reader, vaultAPIName)`
   - `TopicApprove: NewTopicApproveOperation(writer, reader, vaultAPIName)`
   - `GoalSet: NewGoalSetOperation(goalStore, currentDateTime)`
   - `TopicSet: NewTopicSetOperation(topicStore, currentDateTime)`
   - `GoalClear: NewGoalClearOperation(goalStore)`
   - `TopicClear: NewTopicClearOperation(topicStore)`
   Do NOT change the remaining fields: `Show`, `SetField`, `ClearField`, `WorkOn`, `Answer`, `Defer`, `Complete`, `GoalShow`, `GoalWorkOn`, `GoalDefer`, `GoalComplete`, `TopicShow`, `TopicWorkOn`, `TopicDefer`, `TopicComplete` keep their current construction (the nine daily-note ops, `Answer`, the three Show ops, and the two `fieldwrite` task ops).

3. In `pkg/factory/mutations.go`, add the reader built once from the environment, mirroring `defaultWriter`:
   ```go
   var defaultReader = sync.OnceValue(func() OpReader {
       return vaultapi.New(vaultapi.ConfigFromEnv())
   })
   ```
   Pass `defaultReader()` as the new last argument to the `CreateOpSet(...)` call in `vaultOpsFactory`, keeping the existing `defaultWriter()` argument. (`cleanupOpsFor` in `cleanup.go` reaches the same call through `vaultOpsFactory`; no change there.)

4. Update the two test call expressions in `pkg/factory/ops_test.go`:
   - In `createOpSet(vaultDir string)`, pass `stubReader{}` as the new last argument to `factory.CreateOpSet(...)`.
   - At the inline `factory.CreateOpSet(...)` call (~line 362), pass `stubReader{}` as the new last argument.
   - Add a `stubReader` test double in `ops_test.go` implementing the three `OpReader` methods and returning empty slices:
     ```go
     type stubReader struct{}
     func (stubReader) ListTasks(context.Context, url.Values) ([]vaultapi.Task, error) { return nil, nil }
     func (stubReader) ListGoals(context.Context) ([]vaultapi.Goal, error)          { return nil, nil }
     func (stubReader) ListTopics(context.Context) ([]vaultapi.Topic, error)        { return nil, nil }
     ```
     Add `net/url` and `"github.com/bborbe/vault-ui/pkg/vaultapi"` to the imports. Add a one-line comment above the type: the reader is consumed only by the approve adapters; the shared specs do not drive them.
   Do not change any existing assertion.

5. Add one integration spec in `pkg/factory/ops_test.go` that drives the approve path through the wired op set, so a wrong-but-compiling wiring (e.g. passing `vault.Name` instead of `vaultAPIName`, both `string`) cannot pass:
   - Define a `fixtureReader` (or make `stubReader` return a fixture row) whose `ListTasks` returns one `vaultapi.Task{ID: "Task A", Title: "Task A", Assignee: "alice"}` (Vault may be left empty — `sameVault` matches an empty row vault), and whose `ListGoals`/`ListTopics` return nil.
   - Build an op set with `factory.CreateOpSet(vault, "private-personal", libtime.NewCurrentDateTime(), publisher, starter, resumer, counter, uuid.NewString, launcherFactory, newDiskWriter(vault), fixtureReader{})` over the `tempVault()` fixture (which carries `Tasks/Task A.md`).
   - Call `set.Approve.Execute(ctx, vaultDir, "Task A", "test", "operator", "", "")`; assert it succeeds and `frontmatterValue(vaultDir, taskFile, "approved_by")` equals `"operator"`. This proves the approve verb reaches the writer through the wired op set with the reader wired in.

6. Add a `## Unreleased` entry to `CHANGELOG.md` (the section already exists) in the project's existing style: one `refactor:` bullet stating that the board's approve, goal/topic set and goal/topic clear operations are now vault-ui implementations over the vault-api write/storage layer, so the local vault-cli operation layer is reduced to the nine daily-note operations, `Answer` and the three Show operations; name the change set (`pkg/factory/`, `pkg/ops.go` unchanged, their tests, `CHANGELOG.md`) and the Task id `ced153c4-2f95-5874-a2f9-1b1aa9752cfd`.

7. Run the three acceptance greps and confirm the target state (thirteen / zero / four). If any count is off, fix the construction so the invariant holds — do not weaken the grep.

8. Run `make test` and `make precommit`; both must exit 0. The whole suite (including `pkg/mutations`, `pkg/factory`, and `pkg/board`) must stay green.
</requirements>

<constraints>
- Copy from spec: the local vault-cli operation layer is reduced to the nine daily-note operations (`WorkOn`, `GoalWorkOn`, `TopicWorkOn`, `Defer`, `GoalDefer`, `TopicDefer`, `Complete`, `GoalComplete`, `TopicComplete`), `Answer`, and the three Show operations (`Show`, `GoalShow`, `TopicShow`). Everything else that vault-api can serve is a vault-ui implementation.
- Copy from spec: no new disk store is constructed — `storage.New[A-Za-z]*Storage(` returns exactly four lines, all in `pkg/factory/factory.go` (`NewTaskStorage`, `NewGoalStorage`, `NewTopicStorage`, `NewDailyNoteStorage`). Do not move a store construction into another file.
- Copy from spec: `vaultui.OpSet`'s field types do not change; `pkg/mutations` and `pkg/factory/cleanup.go` consume them. Implement the existing interfaces; do not edit `pkg/ops.go`.
- Copy from spec: no new dependency and no new package outside `pkg/factory` unless a type must be shared with `pkg/mutations`.
- Copy from spec: the only semantic test edits are mechanical `createOpSet` call-site updates and the new double/integration tests; no existing assertion about operation semantics is removed. List every test file you edit in the PR body with its one-line reason.
- Sibling entry-point coverage: the only `CreateOpSet` call expressions are `pkg/factory/mutations.go` (also reached by `cleanupOpsFor` via `vaultOpsFactory`), `pkg/factory/ops_test.go` (`createOpSet`), and `pkg/factory/ops_test.go` (the inline launcher spec call). `pkg/mutations/service_test.go`'s inline `opsFactory` does NOT call `CreateOpSet` and is out of scope; leave it unchanged. `main.go` does not call `CreateOpSet`.
- The two intended semantic changes (`approved_at` from vault-api's clock; a vault-api refusal answering its own status) are already in the earlier prompts. Introduce no other behaviour change.
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.
</constraints>

<verification>
Run `make test` — must pass.
Run `make precommit` — must pass.

Then confirm the reduced op layer (these are the spec's container-rung evidence commands):
- `grep -rnE 'ops\.New[A-Za-z]*Operation\(' pkg/ --include='*.go' | grep -v '_test.go' | wc -l` must print `13`, and every matching line must be in `pkg/factory/factory.go`.
- `! grep -rnE 'ops\.New(TaskApprove|GoalApprove|TopicApprove|GoalSet|TopicSet|GoalClear|TopicClear)Operation' pkg/ --include='*.go' | grep -v '_test.go'` must succeed (zero non-test matches).
- `grep -rnE 'storage\.New[A-Za-z]*Storage\(' pkg/ --include='*.go' | grep -v '_test.go' | wc -l` must print `4`, all in `pkg/factory/factory.go`.

Before finishing, re-run the two make targets and confirm they pass; walk acceptance criteria 1, 2, 3, 7, 8, 9 and 10 against the greps, the test output, and the new approve-through-the-op-set integration spec.
</verification>
