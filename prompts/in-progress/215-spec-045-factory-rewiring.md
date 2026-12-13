---
status: approved
spec: [045-factory-op-layer-through-vault-api]
created: "2026-12-12T11:45:00Z"
queued: "2026-12-12T11:07:14Z"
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
- The existing op-set tests keep passing with only the mechanical call-site updates.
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
- `pkg/factory/ops_test.go` — `createOpSet(vaultDir string)` (the helper at ~line 105) and the inline `factory.CreateOpSet(...)` call (~line 362) are the two test call expressions to update. Keep the helper's external signature; build its reader inside the helper.
- `pkg/vaultapi/client.go` — `New(cfg Config) Client`; `vaultapi.Client` has `ListTasks(ctx, url.Values)`, `ListGoals(ctx)`, `ListTopics(ctx)` and satisfies the reader interface the approve adapters expect.
- The approve adapters and the set/clear adapters created by the earlier prompts, and the reader interface they take (declared with the approve adapters, or `cleanupLister` from `pkg/factory/cleanup.go` if reused).
- `pkg/ops.go` — the `OpSet` field types are unchanged; you are swapping the constructors only.

The spec's target state (acceptance criteria 1–3):
- `grep -rnE 'ops\.New[A-Za-z]*Operation\(' pkg/ --include='*.go' | grep -v '_test.go'` returns exactly thirteen lines, all in `pkg/factory/factory.go`: the nine daily-note constructors, `NewTaskAnswerOperation`, `NewShowOperation`, `NewGoalShowOperation`, `NewTopicShowOperation`.
- `grep -rnE 'ops\.New(TaskApprove|GoalApprove|TopicApprove|GoalSet|TopicSet|GoalClear|TopicClear)Operation' pkg/ --include='*.go' | grep -v '_test.go'` returns 0 lines.
- `grep -rnE 'storage\.New[A-Za-z]*Storage\(' pkg/ --include='*.go' | grep -v '_test.go'` returns exactly four lines, all in `pkg/factory/factory.go`.
</context>

<requirements>
1. In `pkg/factory/factory.go`, add a `reader` parameter to `CreateOpSet` (place it beside the existing `writer vaultapi.Writer`). Its type is the reader interface the approve adapters take — either the interface declared with them or the identical `cleanupLister`. `vaultapi.Client` must satisfy it.

2. Replace the seven routed constructors in `CreateOpSet` with the adapters:
   - `Approve: NewApproveOperation(writer, reader, vaultAPIName)` (or the constructor name chosen in the approve prompt).
   - `GoalApprove: NewGoalApproveOperation(writer, reader, vaultAPIName)`.
   - `TopicApprove: NewTopicApproveOperation(writer, reader, vaultAPIName)`.
   - `GoalSet: NewGoalSetOperation(goalStore, currentDateTime)`.
   - `TopicSet: NewTopicSetOperation(topicStore, currentDateTime)`.
   - `GoalClear: NewGoalClearOperation(goalStore)`.
   - `TopicClear: NewTopicClearOperation(topicStore)`.
   Do NOT change the remaining fields: `Show`, `SetField`, `ClearField`, `WorkOn`, `Answer`, `Defer`, `Complete`, `GoalShow`, `GoalWorkOn`, `GoalDefer`, `GoalComplete`, `TopicShow`, `TopicWorkOn`, `TopicDefer`, `TopicComplete` keep their current construction (the nine daily-note ops, `Answer`, the three Show ops, and the two `fieldwrite` task ops).

3. In `pkg/factory/mutations.go`, add the reader built once from the environment, mirroring `defaultWriter`:
   ```go
   var defaultReader = sync.OnceValue(func() OpReader {
       return vaultapi.New(vaultapi.ConfigFromEnv())
   })
   ```
   (use the reader interface type name chosen in step 1). Pass `defaultReader()` to the `CreateOpSet(...)` call in `vaultOpsFactory`. Keep the existing `defaultWriter()` argument.

4. Update the two test call expressions in `pkg/factory/ops_test.go`:
   - In `createOpSet(vaultDir string)`, build a stub reader and pass it to `factory.CreateOpSet(...)`. The write tests in that file exercise set/clear (which read through the storage wrapper) and never call the approve adapters, so a stub reader whose `ListTasks`/`ListGoals`/`ListTopics` return empty slices is sufficient; add a one-line comment saying the reader is consumed only by the approve adapters, which these specs do not drive.
   - At the inline `factory.CreateOpSet(...)` call, pass the same kind of stub reader.
   Do not change the existing write-op assertions; if a set/clear test's expectation depended on the old constructor path, adjust only the mechanical call-site, not the asserted behaviour (the behaviour is identical because the adapters use the same storage wrapper).

5. Add a `## Unreleased` entry to `CHANGELOG.md` (the section already exists) in the project's existing style: a `refactor:` bullet stating that the board's approve, goal/topic set and goal/topic clear operations are now vault-ui implementations over the vault-api storage wrapper, so the local vault-cli operation layer is reduced to the nine daily-note operations, `Answer` and the three Show operations; name the change set (`pkg/factory/`, `pkg/ops.go` unchanged, their tests, `CHANGELOG.md`) and the Task id `ced153c4-2f95-5874-a2f9-1b1aa9752cfd`. Keep it one bullet.

6. Run the three acceptance greps and confirm the target state (thirteen / zero / four). If any count is off, fix the construction so the invariant holds — do not weaken the grep.

7. Run `make test` and `make precommit`; both must exit 0. The whole suite (including `pkg/mutations` and `pkg/board`) must stay green.
</requirements>

<constraints>
- Copy from spec: the local vault-cli operation layer is reduced to the nine daily-note operations (`WorkOn`, `GoalWorkOn`, `TopicWorkOn`, `Defer`, `GoalDefer`, `TopicDefer`, `Complete`, `GoalComplete`, `TopicComplete`), `Answer`, and the three Show operations (`Show`, `GoalShow`, `TopicShow`). Everything else that vault-api can serve is a vault-ui implementation.
- Copy from spec: no new disk store is constructed — `storage.New[A-Za-z]*Storage(` returns exactly four lines, all in `pkg/factory/factory.go` (`NewTaskStorage`, `NewGoalStorage`, `NewTopicStorage`, `NewDailyNoteStorage`). Do not move a store construction into another file.
- Copy from spec: `vaultui.OpSet`'s field types do not change; `pkg/mutations` and `pkg/factory/cleanup.go` consume them. Implement the existing interfaces; do not edit `pkg/ops.go`.
- Copy from spec: no new dependency and no new package outside `pkg/factory` unless a type must be shared with `pkg/mutations`.
- Copy from spec: the only semantic test edits are mechanical `createOpSet` call-site updates and the new double tests; no existing assertion about operation semantics is removed. List every test file you edit in the PR body with its one-line reason.
- The two intended semantic changes (`approved_at` from vault-api's clock; a vault-api refusal answering its own status) are already in the earlier prompts. Introduce no other behaviour change.
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.
</constraints>

<verification>
Run `make test` — must pass.
Run `make precommit` — must pass.

Then confirm the reduced op layer:
- `grep -rnE 'ops\.New[A-Za-z]*Operation\(' pkg/ --include='*.go' | grep -v '_test.go' | wc -l` must print `13`, and every matching line must be in `pkg/factory/factory.go`.
- `! grep -rnE 'ops\.New(TaskApprove|GoalApprove|TopicApprove|GoalSet|TopicSet|GoalClear|TopicClear)Operation' pkg/ --include='*.go' | grep -v '_test.go'` must succeed (zero non-test matches).
- `grep -rnE 'storage\.New[A-Za-z]*Storage\(' pkg/ --include='*.go' | grep -v '_test.go' | wc -l` must print `4`, all in `pkg/factory/factory.go`.

Before finishing, re-run the two make targets and confirm they pass; walk acceptance criteria 1, 2, 3, 7, 8, 9 and 10 against the greps and the test output.
</verification>
