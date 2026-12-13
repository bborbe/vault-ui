---
spec: ["045-factory-op-layer-through-vault-api"]
status: draft
created: "2026-12-13T19:00:00Z"
---

# Rewire `CreateOpSet`: the seven routed writes are adapters, the reader parameter is threaded

<summary>
- The production op set builds its seven routed write verbs from the new adapters over `vaultapi.Writer`, not from vault-cli operations.
- The remaining vault-cli `ops.New*Operation` calls are exactly the excluded set: the nine daily-note constructors and `Answer` (the three Show constructors already moved to `pkg/vaultapiread` in v0.153.0).
- `CreateOpSet` takes a reader parameter, threaded through every call site.
- No new disk store is constructed; the four storage constructors stay.
- The op-set shape (`vaultui.OpSet`) and everything `pkg/mutations` and the cleanup sweep consume is unchanged.
</summary>

<objective>
Ensure the seven routed write adapters (three approve from prompt 1, four set/clear from prompt 2) are wired into `factory.CreateOpSet`, the `reader` parameter is threaded through every `CreateOpSet` call expression, and the local vault-cli operation layer is reduced to the nine daily-note operations and `Answer`. The wiring already exists in the current tree; this prompt verifies it against the acceptance greps and fixes any drift. Do NOT rewrite working code.
</objective>

<context>
Read these before making changes.

- `pkg/factory/factory.go` — `CreateOpSet` builds `vaultui.OpSet`. Its current signature (verbatim):
  ```go
  func CreateOpSet(
      vault *config.Vault,
      vaultAPIName string,
      currentDateTime libtime.CurrentDateTime,
      publisher ops.EscalationPublisher,
      starter ops.ClaudeSessionStarter,
      resumer ops.ClaudeResumer,
      interactionCounter ops.InteractionCounter,
      uuidGenerator func() string,
      launcherFactory ops.LauncherFactory,
      writer vaultapi.Writer,
      reader vaultapiread.PageReader,
      source *vaultapi.Source,
  ) vaultui.OpSet
  ```
  The seven routed fields are already built as: `Approve: &taskApproveAdapter{store: taskStore, writer: writer, vault: vaultAPIName}`, the same for `GoalApprove`/`TopicApprove` (goal/topic stores), and `GoalSet: entitywrite.NewGoalSet(goalStore, currentDateTime)`, `TopicSet: entitywrite.NewTopicSet(topicStore, currentDateTime)`, `GoalClear: entitywrite.NewGoalClear(goalStore)`, `TopicClear: entitywrite.NewTopicClear(topicStore)`. Confirm this wiring.
- `pkg/factory/approve_adapter.go` (prompt 1) — `taskApproveAdapter{store, writer, vault}`, `goalApproveAdapter{...}`, `topicApproveAdapter{...}`.
- `pkg/entitywrite/entitywrite.go` (prompt 2) — `NewGoalSet(goalStore, currentDateTime)`, `NewTopicSet(topicStore, currentDateTime)`, `NewGoalClear(goalStore)`, `NewTopicClear(topicStore)`.
- `pkg/vaultapiread` — `PageReader`. In this tree `CreateOpSet` already carries it.
- The `CreateOpSet` call expressions in the tree (four, not the three the spec listed):
  - `pkg/factory/mutations.go` — `vaultOpsFactory` calls `CreateOpSet(..., defaultWriter(), reader, source)`.
  - `pkg/factory/ops_test.go` — `createOpSet(vaultDir)` passes `newDiskWriter(vault)`, `diskPageReader{vaultDir}`, `nil`.
  - `pkg/factory/ops_test.go` — the direct `factory.CreateOpSet(...)` launcher-factory case.
  - `pkg/factory/opset_reads_test.go` — a direct `factory.CreateOpSet(...)` call.
  Update every caller that exists in the tree so `go build ./...` and `go test ./pkg/factory/...` compile.
- `pkg/ops.go` — `vaultui.OpSet`'s field types do not change; `GoalSet`/`TopicSet` are `ops.EntitySetOperation`, `GoalClear`/`TopicClear` are `ops.EntityClearOperation`, the approve fields are the vault-cli approve interfaces. The adapters already satisfy these.
- vault-cli `v0.211.0` constructors that must NOT appear for the seven routed verbs: `ops.NewTaskApproveOperation`, `ops.NewGoalApproveOperation`, `ops.NewTopicApproveOperation`, `ops.NewGoalSetOperation`, `ops.NewTopicSetOperation`, `ops.NewGoalClearOperation`, `ops.NewTopicClearOperation`.

Note on the reader: the spec describes it as the name→id resolver. In this tree the write adapters resolve name→id through the storage's `Find*ByName` (a read through the vault-api storage wrapper), so the `reader` parameter is threaded for the op set's read surface rather than used inside the adapters. Keep and thread the parameter; do not force the adapters to read through it.
</context>

<requirements>
1. Confirm `pkg/factory/factory.go` builds the seven routed write fields from the adapters as listed in `<context>`. If a field is still built with an `ops.New*Operation`, replace it with the adapter; if it already uses the adapter, leave it. Remove any now-unused `ops.New*ApproveOperation` / `ops.New*SetOperation` / `ops.New*ClearOperation` construction.

2. Keep the excluded constructors exactly as they are: the nine daily-note operations (`WorkOn`, `Defer`, `Complete`, `GoalWorkOn`, `GoalDefer`, `GoalComplete`, `TopicWorkOn`, `TopicDefer`, `TopicComplete` — the first three built in `pkg/dailynote/ops.go`, the goal/topic ones in `factory.go`) and `Answer` (`ops.NewTaskAnswerOperation`). Do not move or rewrite them.

3. Confirm `CreateOpSet`'s signature includes `reader vaultapiread.PageReader` after `writer vaultapi.Writer` (and the trailing `source *vaultapi.Source`). The import `"github.com/bborbe/vault-ui/pkg/vaultapiread"` is already present.

4. Confirm every `CreateOpSet` call expression passes a reader (the four in `<context>`). If a caller still passes only the writer, add the reader argument (`nil` is acceptable where the write path does not read through it; the tests use `diskPageReader{vaultDir}`). Ensure `go build ./...` and `go test ./pkg/factory/...` compile.

5. Confirm the four disk stores stay: `storage.NewTaskStorage`, `storage.NewGoalStorage`, `storage.NewTopicStorage` (each wrapped by `vaultapi.New*Storage` in `factory.go`) and `storage.NewDailyNoteStorage` (in `pkg/dailynote/ops.go`). Do not construct a new disk store and do not remove these four.
</requirements>

<constraints>
- Only the seven routed write fields change construction; the excluded constructors are untouched.
- No new disk store is constructed (`grep -rnE 'storage\.New[A-Za-z]*Storage\(' pkg/ --include='*.go' | grep -v '_test.go'` stays at exactly four lines: task, goal, topic, daily-note).
- No new vault-api endpoint; `vaultapi.Writer` already carries every method used.
- Do NOT edit `pkg/ops.go` — the `OpSet` field types are fixed and the adapters already satisfy them.
- No new dependency and no new package.
- `.dark-factory.yaml` sets `hideGit: true` — never run a `git` command.
- Do NOT commit — dark-factory handles git.
- If the wiring already matches (the seven fields already use the adapters and the reader parameter is threaded at every call site), verify and do NOT rewrite working code.
</constraints>

<verification>
Run `go build ./...` — must succeed.
Run `go test ./pkg/factory/...` — must exit 0; the Ginkgo spec `CreateOpSet / populates every operation` (in `pkg/factory/ops_test.go`) must pass.
Run `grep -rnE 'ops\.New(TaskApprove|GoalApprove|TopicApprove|GoalSet|TopicSet|GoalClear|TopicClear)Operation' pkg/ --include='*.go' | grep -v '_test.go'` — must print 0 lines (AC2).
Run `grep -rnE 'storage\.New[A-Za-z]*Storage\(' pkg/ --include='*.go' | grep -v '_test.go'` — must print exactly four lines (AC3).
</verification>
