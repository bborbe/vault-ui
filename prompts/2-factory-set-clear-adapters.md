---
status: draft
spec: [045-factory-op-layer-through-vault-api]
created: "2026-12-13T19:10:00Z"
branch: dark-factory/factory-op-layer-through-vault-api
---

# Build the goal/topic set and clear adapters in `pkg/entitywrite`

<summary>
- The board's goal and topic set/clear verbs stop being built from vault-cli's in-process frontmatter operations.
- They become a vault-ui package, `pkg/entitywrite`, that computes the same write and lands it through the vault-api storage wrapper.
- A terminal goal set delivers the close-out keys and the terminal phase in one patch; a topic set delivers only the caller's field.
- A `claude_session_id` set records the displaced owner on the same write.
- A `flag` set records provenance and promotes a parked status, exactly as vault-cli did.
- The three refusals (a `blocked_by` scalar, a direct flag-provenance write, a `todo`→`planning` move) each fail with nothing written.
- Clear reaches the matching field-delete with the caller's key.
- A `vaultapi.Writer` double test pins every behaviour above.

NOTE FOR HUMAN REVIEWER (repo-state open question): the base commit may already contain `pkg/entitywrite/entitywrite.go`. If so, read it, verify it against these requirements, and add only what is missing rather than recreating it. Also note a spec-vs-code wording gap surfaced during generation: spec AC5 says a flag set "writes `flag_set_by` and `flag_set_at`"; the vault-api storage wrapper strips both keys before the wire because vault-api writes them itself and refuses them as named fields. The double test below therefore asserts the flag reaches `PatchGoal` and the provenance keys do NOT, with status promotion reflected in the same patch. The auditor should confirm this reading.
</summary>

<objective>
Create `pkg/entitywrite/entitywrite.go` (package `entitywrite`) with `NewGoalSet`, `NewTopicSet`, `NewGoalClear`, `NewTopicClear`, each returning the matching vault-cli `ops.*Operation` interface and computing vault-cli's exact set/clear behaviour, with the write landing through the `vaultapi` storage wrapper. Add a `vaultapi.Writer` double test. Do not wire them into `pkg/factory/factory.go` here; prompt 4 does the wiring.
</objective>

<context>
Read these before making changes.

- `pkg/vaultapi/storage.go` — `NewGoalStorage(disk storage.GoalStorage, w Writer, vaultPath, goalsDir, vault string) storage.GoalStorage` and `NewTopicStorage(disk storage.TopicStorage, w Writer, vaultPath, topicsDir, vault string) storage.TopicStorage`. `WriteGoal`/`WriteTopic` diff the page against a re-read of disk and send the delta as `PatchGoal`/`PatchTopic` plus `DeleteGoalField`/`DeleteTopicField`; they strip `flag_set_by`/`flag_set_at` before sending.
- `pkg/ops.go` — `vaultui.OpSet` fields `GoalSet ops.EntitySetOperation`, `GoalClear ops.EntityClearOperation`, `TopicSet ops.EntitySetOperation`, `TopicClear ops.EntityClearOperation`. Field types do not change.
- `pkg/factory/factory.go` — currently builds these four from `ops.NewGoalSetOperation` / `ops.NewGoalClearOperation` / `ops.NewTopicSetOperation` / `ops.NewTopicClearOperation`. Prompt 4 replaces those.
- vault-cli `pkg/domain` (module `github.com/bborbe/vault-cli@v0.211.0`) — the types and methods this port uses: `domain.Goal` (`Name`, `RawMap()`, `ClaudeSessionID()`, `SetField`, `ClearField`, `Phase() *domain.GoalPhase`, `SetPhase`, `AppendMetricsSession(domain.MetricsSession)`, `FrontmatterMap`), `domain.Topic` (`Name`, `RawMap()`, `GetField`, `SetField`, `ClearField`, `Phase() *domain.TopicPhase`, `AppendMetricsSession`, `FrontmatterMap`), `domain.MetricsSession{SessionID string; StartedAt ...}`, `domain.FrontmatterMap` (`GetString`, `Set`, `Delete`), and the status/phase constants `domain.GoalStatusAborted`, `domain.GoalStatusCompleted`, `domain.GoalPhaseDone`, `domain.GoalPhaseTodo`, `domain.GoalPhasePlanning`, `domain.TopicPhaseTodo`, `domain.TopicPhasePlanning`, `domain.TaskStatusNext`, `domain.TaskStatusBacklog`, `domain.TaskStatusTodo`, `domain.TaskStatusInProgress`. Read the actual definitions in the module before using a constant you are unsure of.
- vault-cli `pkg/ops` (module `github.com/bborbe/vault-cli@v0.211.0`) — the interfaces to implement: `ops.EntitySetOperation` (`Execute(ctx, vaultPath, entityName, key, value, reason, gateSuccessor, actor string) error`) and `ops.EntityClearOperation` (`Execute(ctx, vaultPath, entityName, key string) error`). Verify the exact signatures against the interface definitions.
- vault-cli's goal/topic set source (`pkg/ops/frontmatter_entity.go` in the module) — the behaviour to port faithfully: close-out fields at `frontmatter_entity.go:246-270`, the three refusals, the displaced-session append, and the flag provenance/promotion.
- `libtime "github.com/bborbe/time"` — `libtime.CurrentDateTime` with `.Now()`, and `libtime.DateOrDateTime(...)` for the metrics-session timestamp.
- `github.com/google/uuid` — `uuid.Parse` for the displacement guard.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-patterns.md`, `go-error-wrapping-guide.md`, `go-testing-guide.md`.
</context>

<requirements>
1. Create `pkg/entitywrite/entitywrite.go`, package `entitywrite`. Add a package doc comment stating it is the board's local home for the goal/topic set/clear computation, ported from vault-cli, with the write landing through the vault-api storage wrapper.

2. `NewGoalSet(goalStorage storage.GoalStorage, currentDateTime libtime.CurrentDateTime) ops.EntitySetOperation` returning `*goalSetOperation`. `Execute(ctx, vaultPath, entityName, key, value, reason, gateSuccessor, actor string) error`, in this order:
   - `goal, err := o.goalStorage.FindGoalByName(ctx, vaultPath, entityName)`; wrap `"find goal"`.
   - `previous := goal.ClaudeSessionID()` (read before mutation).
   - Refuse, before mutating anything, when `key == "blocked_by"` and `value != ""`.
   - Refuse, before mutating anything, when `key == "flag_set_by"` or `key == "flag_set_at"`.
   - Refuse, before mutating anything, when `key == "phase"`, `value == domain.GoalPhasePlanning`, and `goal.Phase()` is non-nil and `== domain.GoalPhaseTodo`.
   - If `key == "status"` and the target is `domain.GoalStatusAborted` or `domain.GoalStatusCompleted`: set `aborted_reason` from `reason` when non-empty, set `gate_successor` from `gateSuccessor` when non-empty, and set phase to `domain.GoalPhaseDone` (all in-memory, on the same `goal`).
   - If `key == "claude_session_id"`, `previous != ""`, `value != ""`, `previous != value`, and `previous` parses as a uuid: `goal.AppendMetricsSession(domain.MetricsSession{SessionID: previous, StartedAt: libtime.DateOrDateTime(o.currentDateTime.Now().Time())})`.
   - If `key == "flag"`: compute provenance onto `goal.FrontmatterMap` (truthy `true`/`yes` sets `flag_set_by = actor` and `flag_set_at = currentDateTime.Now().Time()`, refusing a blank `actor`; falsy `false`/`no` deletes both keys; empty does nothing), then promote status (`next`/`backlog`/`todo` → `in_progress`) when the flag is truthy.
   - `goal.SetField(ctx, key, value)`; wrap `"set field"`.
   - `o.goalStorage.WriteGoal(ctx, goal)`; wrap `"write goal"`.

3. `NewTopicSet(topicStorage storage.TopicStorage, currentDateTime libtime.CurrentDateTime) ops.EntitySetOperation` returning `*topicSetOperation`. `Execute(ctx, vaultPath, entityName, key, value, _, _, actor string) error` — note the two ignored parameters (`reason`, `gateSuccessor`): topics have no close-out path. Behaviour: `FindTopicByName` (wrap `"find topic"`); refuse a direct flag-provenance write before mutating; `previous := topic.GetField("claude_session_id")`; refuse a `todo`→`planning` move before mutating; apply the same displaced-session append; for `key == "flag"` compute provenance (no status promotion — topics do not promote); `topic.SetField(ctx, key, value)`; `o.topicStorage.WriteTopic(ctx, topic)`.

4. `NewGoalClear(goalStorage storage.GoalStorage) ops.EntityClearOperation` returning `*goalClearOperation`: `FindGoalByName`, `goal.ClearField(key)`, `goalStorage.WriteGoal(goal)`, each wrapped.
   `NewTopicClear(topicStorage storage.TopicStorage) ops.EntityClearOperation` returning `*topicClearOperation`: `FindTopicByName`, `topic.ClearField(key)`, `topicStorage.WriteTopic(topic)`, each wrapped.

5. Factor the refusals and the flag/close-out helpers into small unexported functions in the same file (`writeGoalCloseOutFieldsIfCloseOut`, `displacesSessionOwner`, `writeFlagProvenance`, `promoteStatusOnFlag`, `flagProvenanceSetRefusal`, `blockedBySetRefusal`, `goalTodoPlanningSetRefusal`, `topicTodoPlanningSetRefusal`) so the goal and topic paths share them. Keep the refusal error text behaviour-compatible with vault-cli (a reader may match on it).

6. Add a double test in package `entitywrite_test` (e.g. `pkg/entitywrite/entitywrite_internal_test.go`). Define a recording double implementing all nine `vaultapi.Writer` methods (it records `PatchGoal`, `PatchTopic`, `DeleteGoalField`, `DeleteTopicField` calls). Build a `t.TempDir()` vault with `Goals/` and `Topics/` subdirectories, real `storage.NewGoalStorage`/`NewTopicStorage` disk stores, wrap them with `vaultapi.NewGoalStorage`/`NewTopicStorage` over the double, and pass the wrapper to the constructor. Pass `libtime.NewCurrentDateTime()`. Cover, at minimum:
   - Terminal `GoalSet`: goal at `status: active`, `Execute(..., "status", "aborted", "no longer needed", "next-goal", "")` → exactly one `PatchGoal` carrying `aborted_reason="no longer needed"`, `gate_successor="next-goal"`, `phase="done"`.
   - Terminal `TopicSet`: `Execute(..., "status", "completed", "reason", "successor", "")` → exactly one `PatchTopic` carrying `status="completed"` and NEITHER `aborted_reason` NOR `gate_successor`.
   - Session displacement: goal carrying `claude_session_id: <uuid-A>`, `Execute(..., "claude_session_id", "<uuid-B>", "", "", "")` → the `PatchGoal` carries a `metrics_sessions` entry.
   - Flag: goal at `status: next`, `Execute(..., "flag", "true", "", "", "operator")` → the `PatchGoal` carries `flag=true` and `status="in_progress"` and does NOT carry `flag_set_by` or `flag_set_at` (the wrapper strips them; vault-api writes them).
   - Refusals: for each of (`blocked_by` set with a non-empty value), (`flag_set_by` direct write), (`phase planning` on a goal at `phase: todo`) the `Execute` returns an error and the double records NO `PatchGoal`.
   - Clear: `GoalClear.Execute(..., "assignee")` records `DeleteGoalField("assignee")`; `TopicClear.Execute(..., "assignee")` records `DeleteTopicField("assignee")`.
   These are boundary tests: they traverse `Execute` → `WriteGoal`/`WriteTopic` → `Writer` (the wrapper's diff path), not just an in-memory struct comparison.

7. Do not edit `pkg/ops.go`, `pkg/vaultapi/`, or `pkg/factory/factory.go` in this prompt.
</requirements>

<constraints>
- Semantic parity is load-bearing. The port must produce the same close-out fields, the same displaced-session append, the same flag provenance and promotion, the same three refusals, and the same single write as vault-cli. Do not invent `start_date`: neither set operation writes it.
- Topics have no close-out path: a terminal topic set writes only the caller's field.
- The write must land through the vault-api storage wrapper (so `vaultapi` stays the single writer); do not call `storage.New*Storage` or write a file directly.
- Error idiom is `github.com/bborbe/errors` (`errors.Errorf`, `errors.Wrap`); never `fmt.Errorf`.
- Every exported identifier needs a GoDoc comment starting with its name.
- Do NOT commit — dark-factory handles git; `.dark-factory.yaml` sets `hideGit: true`, so run no `git` command.
- Do NOT add a `## Unreleased` CHANGELOG entry; the parity prompt owns the changelog.
</constraints>

<verification>
Run `make test` — must exit 0 (the new double test plus existing package tests).
Run `make precommit` — must exit 0.
Run `grep -n 'func NewGoalSet\|func NewTopicSet\|func NewGoalClear\|func NewTopicClear' pkg/entitywrite/entitywrite.go` — must print four lines.
</verification>
