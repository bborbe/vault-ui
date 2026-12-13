---
spec: ["045-factory-op-layer-through-vault-api"]
status: draft
created: "2026-12-13T19:00:00Z"
---

# Goal/topic set and clear adapters, preserving close-out, session displacement, flag provenance and the three refusals

<summary>
- The board's four goal/topic field verbs (goal set, topic set, goal clear, topic clear) are vault-ui implementations over the vault-api storage wrappers instead of vault-cli operations.
- Goal close-out still writes `aborted_reason`, `gate_successor` and `phase: done` in one patch, only when the reason and successor are non-empty.
- Topics have no close-out path: a terminal topic set writes only the caller's field.
- Replacing a session owner still appends the displaced owner to `metrics_sessions`; a flag write still promotes status.
- The three refusals (blocked_by set, direct flag-provenance write, `todo`→`planning`) still return an error and write nothing.
- Goal/topic clear still reach the field-delete route with the caller's key.
- A `vaultapi.Writer` double locks all of the above.
</summary>

<objective>
Ensure the four goal/topic set/clear operations are vault-ui implementations (`pkg/entitywrite/entitywrite.go`) of the vault-cli interfaces (`ops.EntitySetOperation`, `ops.EntityClearOperation`) that write through the vault-api storage wrappers, faithfully porting vault-cli `v0.211.0`'s `frontmatter_entity.go` semantics, and confirm the double tests that pin them. The implementation already exists in the current tree; this prompt verifies it against the requirements below and fixes any drift. Do NOT rewrite working code.
</objective>

<context>
Read these before making changes.

- `pkg/entitywrite/entitywrite.go` — the current implementation (package `entitywrite`). It is the board's local home for the goal/topic set/clear verbs and mirrors the pre-existing `pkg/fieldwrite` package for tasks. Read it fully. Its exported constructors (verbatim):
  - `func NewGoalSet(goalStorage storage.GoalStorage, currentDateTime libtime.CurrentDateTime) ops.EntitySetOperation`
  - `func NewTopicSet(topicStorage storage.TopicStorage, currentDateTime libtime.CurrentDateTime) ops.EntitySetOperation`
  - `func NewGoalClear(goalStorage storage.GoalStorage) ops.EntityClearOperation`
  - `func NewTopicClear(topicStorage storage.TopicStorage) ops.EntityClearOperation`
  The package also owns `writeGoalCloseOutFieldsIfCloseOut`, `displacesSessionOwner`, `writeFlagProvenance`, `promoteStatusOnFlag`, `flagProvenanceSetRefusal`, `blockedBySetRefusal`, `goalTodoPlanningSetRefusal`, `topicTodoPlanningSetRefusal`.
- `pkg/fieldwrite/fieldwrite.go` — the sibling that already owns the task set/clear. The goal/topic versions follow the same shape (a `New*` returning the interface, an unexported struct, `Execute` doing find → guard → mutate → write).
- `pkg/vaultapi/storage.go` — `NewGoalStorage(disk, w, vaultPath, goalsDir, vault string)` / `NewTopicStorage(disk, w, vaultPath, topicsDir, vault string)` wrap a `storage.*Storage` so `WriteGoal` / `WriteTopic` send a `PatchGoal` / `PatchTopic` (and `DeleteGoalField`/`DeleteTopicField` for a cleared key). Their `WriteGoal`/`WriteTopic` **delete `flag_set_by` and `flag_set_at`** from the field map before sending, because vault-api writes provenance itself from the flag value and refuses them as named fields. That stripping is existing behaviour — rely on it; do not re-implement it.
- `pkg/vaultapi/write.go` — `Writer.PatchGoal`, `PatchTopic`, `DeleteGoalField`, `DeleteTopicField` (the methods the storage wrappers call).
- vault-cli `v0.211.0` `frontmatter_entity.go:246-270` — the goal close-out path. `domain.Goal`/`domain.Topic` methods used: `SetField`, `ClearField`, `AppendMetricsSession(domain.MetricsSession{...})`, `ClaudeSessionID()`, `GetField(key)`, `FrontmatterMap`, `RawMap()`, `Phase()`, `SetPhase`. Enums: `domain.GoalStatus` (`Aborted`, `Completed`), `domain.GoalPhaseDone.Ptr()`, `domain.GoalPhase`, `domain.TopicPhase`, `domain.TaskStatus`.
- `libtime` — the timestamps use `libtime.CurrentDateTime`; `o.currentDateTime.Now().Time()` and `libtime.DateOrDateTime(...)`.
- `pkg/factory/adapter_internal_test.go` — the set/clear double tests and helpers already exist (package `factory`): `recordWriter`, `adapterVault`, `adapterStorages`, the `activeGoal` fixture, the six tests listed in step 5, and the helpers `NewGoalSetForTest`, `NewTopicSetForTest`, `NewGoalClearForTest`, `NewTopicClearForTest` which wrap a store in `vaultapi.New*Storage` over the double. Read it fully; reuse these helpers. Do not duplicate them.
</context>

<requirements>
1. Confirm `pkg/entitywrite/entitywrite.go` exists with the four exported constructors listed in `<context>`, each returning the vault-cli interface. If the file is missing, create it with the behaviour below; if it exists and matches, leave it.

2. `Execute` signatures (the vault-cli interfaces):
   ```go
   func (o *goalSetOperation) Execute(ctx context.Context, vaultPath, entityName, key, value, reason, gateSuccessor, actor string) error
   func (o *topicSetOperation) Execute(ctx context.Context, vaultPath, entityName, key, value, _, _, actor string) error
   func (o *goalClearOperation) Execute(ctx context.Context, vaultPath, entityName, key string) error
   func (o *topicClearOperation) Execute(ctx context.Context, vaultPath, entityName, key string) error
   ```

3. Goal set — in this order, before any write:
   a. `goal, err := o.goalStorage.FindGoalByName(ctx, vaultPath, entityName)`; on error wrap and return.
   b. `previous := goal.ClaudeSessionID()` (read before the mutation overwrites it).
   c. Refuse a non-empty `blocked_by` (`blockedBySetRefusal`): if `key == "blocked_by" && value != ""`, return an `errors.Errorf` refusal.
   d. Refuse a direct provenance write (`flagProvenanceSetRefusal`): if `key == "flag_set_by" || key == "flag_set_at"`, return an `errors.Errorf` refusal.
   e. Refuse a direct `todo`→`planning` move (`goalTodoPlanningSetRefusal`): if `key == "phase" && value == "planning"` and the goal's current phase is `todo`, return an `errors.Errorf` refusal.
   f. Close-out (`writeGoalCloseOutFieldsIfCloseOut`): only when `key == "status"` and `domain.GoalStatus(value)` is `Aborted` or `Completed` — set `aborted_reason` if `reason != ""`, set `gate_successor` if `gateSuccessor != ""`, and `goal.SetPhase(domain.GoalPhaseDone.Ptr())`. Non-close-out targets never receive these.
   g. Session displacement: if `displacesSessionOwner(key, previous, value)` (key is `claude_session_id`, both non-empty, differ, and `previous` parses as a uuid), `goal.AppendMetricsSession(domain.MetricsSession{SessionID: previous, StartedAt: libtime.DateOrDateTime(o.currentDateTime.Now().Time())})`.
   h. Flag provenance: if `key == "flag"`, call `writeFlagProvenance(ctx, &goal.FrontmatterMap, value, actor, "goal", entityName, o.currentDateTime)` (truthy → set `flag_set_by=actor`, refusing a blank actor before mutation, and `flag_set_at=now`; falsy → delete both keys; empty → no-op), then `promoteStatusOnFlag(&goal.FrontmatterMap, value)` (truthy and current status in `next`/`backlog`/`todo` → set status `in_progress`).
   i. `goal.SetField(ctx, key, value)`; if it errors and `key == "status"` with a "missing close-out field(s)" message, append the `Try: vault-cli goal set ...` hint. Then `o.goalStorage.WriteGoal(ctx, goal)`. Do not write `start_date`.

4. Topic set — in this order: find topic; refuse direct provenance write; `previous := topic.GetField("claude_session_id")`; refuse `todo`→`planning` (topic arm); session displacement append (same predicate); if `key == "flag"` write provenance (no status promotion for topics); `topic.SetField(ctx, key, value)`; `o.topicStorage.WriteTopic(ctx, topic)`. **No close-out path** — topics never write `aborted_reason`/`gate_successor`/`phase: done`.
   Goal clear: `FindGoalByName`, `goal.ClearField(key)`, `o.goalStorage.WriteGoal(ctx, goal)`. Topic clear: `FindTopicByName`, `topic.ClearField(key)`, `o.topicStorage.WriteTopic(ctx, topic)`.

5. Confirm the six double tests in `pkg/factory/adapter_internal_test.go` exist and pass, using `NewGoalSetForTest` / `NewTopicSetForTest` / `NewGoalClearForTest` / `NewTopicClearForTest` (which wrap the double in the vault-api storage wrapper so `WriteGoal`/`WriteTopic` land on it). If missing, add them:
   - `TestGoalSetCloseOutDeliversTheKeys` — set `status=aborted`, `reason="no longer needed"`, `gateSuccessor="next-goal"`; the single `patchGoal` map carries `aborted_reason`, `gate_successor` and `phase: done`.
   - `TestTopicSetTerminalDeliversNoCloseOutKeys` — set `status=completed` with a reason and successor; the single `patchTopic` map carries `status` and **neither** `aborted_reason` nor `gate_successor`.
   - `TestGoalSetSessionDisplacementAppends` — a goal carrying `claude_session_id: <uuid>`; setting a new `claude_session_id` makes `metrics_sessions` present in the `patchGoal` map.
   - `TestGoalFlagWriteSendsOnlyTheFlag` — a goal with `status: next`; set `flag=true`, `actor="operator"`; the `patchGoal` map carries `flag: true` and the promoted `status: in_progress`, and **no** `flag_set_by`/`flag_set_at` (the storage wrapper strips them).
   - `TestSetRefusalsWriteNothing` — three sub-cases (`blocked_by` set on a goal; `flag_set_by` direct write; `phase=planning` on a `todo` goal): each returns an error and `len(w.patchGoal) == 0`.
   - `TestClearDeliversTheKey` — goal and topic clear reach `DeleteGoalField`/`DeleteTopicField` with the caller's key (e.g. `assignee`).

6. Use `github.com/bborbe/errors` throughout; thread the caller's `ctx`; never `fmt.Errorf` or `context.Background()` in production code.
</requirements>

<constraints>
- Only the four goal/topic set/clear verbs live here; the three approve verbs (prompt 1), the nine daily-note operations, `Answer`, and the three Show operations are untouched.
- Do NOT edit `pkg/ops.go`, `pkg/vaultapi`, or `pkg/mutations`.
- `pkg/entitywrite` mirrors the pre-existing `pkg/fieldwrite` package — keep this as the home; do not relocate the logic into `pkg/factory` (that would duplicate a working package).
- Do NOT add a new vault-api endpoint; `vaultapi.Writer` already carries `PatchGoal`, `PatchTopic`, `DeleteGoalField`, `DeleteTopicField`.
- The two intended semantic changes in this spec (vault-api's `approved_at` clock; a refusal answering its own status) are not part of this prompt — the set/clear verbs do not touch them.
- `.dark-factory.yaml` sets `hideGit: true` — never run a `git` command.
- Do NOT commit — dark-factory handles git.
</constraints>

<verification>
Run `go test ./pkg/factory/... -run 'TestGoalSetCloseOutDeliversTheKeys|TestTopicSetTerminalDeliversNoCloseOutKeys|TestGoalSetSessionDisplacementAppends|TestGoalFlagWriteSendsOnlyTheFlag|TestSetRefusalsWriteNothing|TestClearDeliversTheKey' -v` — must exit 0 and print each test as PASS.
Run `go build ./...` — must succeed.
Run `grep -rnE 'ops\.New(GoalSet|TopicSet|GoalClear|TopicClear)Operation' pkg/ --include='*.go' | grep -v '_test.go'` — must print 0 lines.
</verification>
