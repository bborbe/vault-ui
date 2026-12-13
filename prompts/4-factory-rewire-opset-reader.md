---
status: draft
spec: [045-factory-op-layer-through-vault-api]
created: "2026-12-13T19:10:00Z"
branch: dark-factory/factory-op-layer-through-vault-api
---

# Wire the seven write adapters into the factory op set

<summary>
- `pkg/factory` builds the seven routed write operations from the new vault-ui adapters instead of vault-cli's in-process constructors.
- The op set's field types are unchanged, so `pkg/mutations` and the cleanup sweep compile and behave as before.
- Every `CreateOpSet` call expression is updated to the final signature so the package builds and its tests run.
- After this prompt, no non-test code constructs a vault-cli approve/set/clear operation.

NOTE FOR HUMAN REVIEWER (repo-state open question): the base commit may already wire the adapters into `pkg/factory/factory.go` and already pass a reader to `CreateOpSet`. If so, verify the wiring matches the requirements and update only what is missing. Two spec details are stale relative to the current tree and are NOT to be "fixed" by this prompt: (1) spec AC1 expects exactly 13 `ops.New*Operation` lines all in `factory.go`, including three `ops.New*ShowOperation` calls — but the Shows already moved to `pkg/vaultapiread` under a separate spec, and the three task daily-note operations are built in `pkg/dailynote`; the load-bearing check is AC2 (the seven write constructors are gone) and AC3 (four storage constructors). (2) spec Plumbing says `CreateOpSet` "gains a reader parameter" — the adapters resolve name→id from the row the storage's `Find*ByName` returns, so no unused parameter is added; `CreateOpSet` already carries `reader vaultapiread.PageReader` and `source *vaultapi.Source` for the Shows.
</summary>

<objective>
In `pkg/factory/factory.go`, replace the `ops.NewTaskApproveOperation` / `ops.NewGoalApproveOperation` / `ops.NewTopicApproveOperation` / `ops.NewGoalSetOperation` / `ops.NewGoalClearOperation` / `ops.NewTopicSetOperation` / `ops.NewTopicClearOperation` constructions with the adapters from prompts 1–3, and update every `CreateOpSet` call expression to the final signature.
</objective>

<context>
Read these before making changes.

- `pkg/factory/factory.go` — `CreateOpSet` builds the `vaultui.OpSet`. It already builds `taskStore`, `goalStore`, `topicStore` (the vault-api storage wrappers) and receives `writer vaultapi.Writer`, `reader vaultapiread.PageReader`, `source *vaultapi.Source`, `currentDateTime libtime.CurrentDateTime`. The seven write fields are `Approve`, `GoalApprove`, `TopicApprove`, `GoalSet`, `GoalClear`, `TopicSet`, `TopicClear`.
- `pkg/ops.go` — the `vaultui.OpSet` field types. Do not change them.
- `pkg/factory/approve_adapter.go` (from prompt 1) — `taskApproveAdapter{store, writer, vault}`, `goalApproveAdapter{store, writer, vault}`, `topicApproveAdapter{store, writer, vault}`.
- `pkg/entitywrite/entitywrite.go` (from prompt 2) — `NewGoalSet(goalStorage, currentDateTime)`, `NewGoalClear(goalStorage)`, `NewTopicSet(topicStorage, currentDateTime)`, `NewTopicClear(topicStorage)`.
- `pkg/factory/mutations.go` — `vaultOpsFactory` calls `CreateOpSet(...)` and supplies `reader` and `source`. Update the call to match the final signature.
- `pkg/factory/ops_test.go` — the `createOpSet(vaultDir string)` helper and a second `factory.CreateOpSet` call inside the "read ops" context. Update both call expressions.
- `pkg/factory/opset_reads_test.go` — another `factory.CreateOpSet` call. Update it.
- `pkg/vaultapiread/` — `PageReader` and the Show constructors already used in `CreateOpSet`; leave them as they are (Shows are out of scope for this spec).
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-factory-pattern.md`, `go-composition.md`.
</context>

<requirements>
1. In `pkg/factory/factory.go`, replace the seven write-op constructions in the returned `vaultui.OpSet`:
   - `Approve: &taskApproveAdapter{store: taskStore, writer: writer, vault: vaultAPIName}`
   - `GoalApprove: &goalApproveAdapter{store: goalStore, writer: writer, vault: vaultAPIName}`
   - `TopicApprove: &topicApproveAdapter{store: topicStore, writer: writer, vault: vaultAPIName}`
   - `GoalSet: entitywrite.NewGoalSet(goalStore, currentDateTime)`
   - `GoalClear: entitywrite.NewGoalClear(goalStore)`
   - `TopicSet: entitywrite.NewTopicSet(topicStore, currentDateTime)`
   - `TopicClear: entitywrite.NewTopicClear(topicStore)`
   Keep every other `OpSet` field exactly as it is (the daily-note operations, `Answer`, the three Shows, `SetField`, `ClearField`, the storages).
   Import `github.com/bborbe/vault-ui/pkg/entitywrite`. Keep the `github.com/bborbe/vault-cli/pkg/ops` import for the parameter types (`ops.EscalationPublisher`, `ops.ClaudeSessionStarter`, `ops.ClaudeResumer`, `ops.InteractionCounter`, `ops.LauncherFactory`) and the still-used constructors.

2. Confirm `CreateOpSet`'s signature supplies what the adapters need (the three stores and `writer`). Do not add a parameter the adapters do not consume. If the signature is unchanged, do not change it.

3. Update every `CreateOpSet` call expression in the package to match the final signature:
   - `pkg/factory/mutations.go` (`vaultOpsFactory`) — already passes `reader` and `source`; keep them.
   - `pkg/factory/ops_test.go` — the `createOpSet` helper and the second `factory.CreateOpSet` call.
   - `pkg/factory/opset_reads_test.go` — its `factory.CreateOpSet` call.
   Run `grep -rn 'CreateOpSet(' pkg/ --include='*.go'` and make every non-definition line compile against the final signature. (At generation time the call sites are `mutations.go`, `ops_test.go` (two), and `opset_reads_test.go`; line numbers drift — anchor on the call, not the line.)

4. Do not change `pkg/ops.go`, `pkg/vaultapi/`, the Show constructors, or the daily-note operations.

5. After the change, these probes must hold (run them, paste the output into the completion report):
   - `grep -rnE 'ops\.New(TaskApprove|GoalApprove|TopicApprove|GoalSet|TopicSet|GoalClear|TopicClear)Operation' pkg/ --include='*.go' | grep -v '_test.go'` → 0 lines.
   - `grep -rnE 'storage\.New[A-Za-z]*Storage\(' pkg/ --include='*.go' | grep -v '_test.go'` → exactly four lines: `NewTaskStorage`, `NewGoalStorage`, `NewTopicStorage`, `NewDailyNoteStorage`.
   - `grep -rnE 'ops\.New[A-Za-z]*Operation\(' pkg/ --include='*.go' | grep -v '_test.go'` → only the remaining daily-note / Answer constructors, none of the seven write constructors. (The literal count may differ from the spec's stale "13 all in factory.go" because the Shows moved to `pkg/vaultapiread` and the task daily-note ops live in `pkg/dailynote`; the load-bearing fact is that no write constructor remains.)
</requirements>

<constraints>
- `vaultui.OpSet` field types do not change; `pkg/mutations` and `pkg/factory/cleanup.go` consume them unchanged. Do not edit `pkg/ops.go`.
- The Shows (`Show`, `GoalShow`, `TopicShow`) and the nine daily-note operations plus `Answer` construct exactly as they do now — do not touch them.
- Do not add a new dependency or a new package outside `pkg/factory` / `pkg/entitywrite`.
- Error idiom is `github.com/bborbe/errors`; do not introduce `fmt.Errorf`.
- Do NOT commit — dark-factory handles git; `.dark-factory.yaml` sets `hideGit: true`, so run no `git` command.
- Do NOT add a `## Unreleased` CHANGELOG entry; the parity prompt owns the changelog.
</constraints>

<verification>
Run `make test` — must exit 0.
Run `make precommit` — must exit 0.
Run `grep -rnE 'ops\.New(TaskApprove|GoalApprove|TopicApprove|GoalSet|TopicSet|GoalClear|TopicClear)Operation' pkg/ --include='*.go' | grep -v '_test.go'` — must print 0 lines.
Run `grep -rnE 'storage\.New[A-Za-z]*Storage\(' pkg/ --include='*.go' | grep -v '_test.go'` — must print exactly four lines.
</verification>
