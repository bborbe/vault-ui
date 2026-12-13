---
spec: ["045-factory-op-layer-through-vault-api"]
status: draft
created: "2026-12-13T00:00:00Z"
---

<!--
REVIEWER NOTE — READ BEFORE APPROVING. AC1 and AC3 location claims are stale.

The spec's acceptance criteria 1 and 3 were written before two sibling specs merged:
  - v0.152.2 moved the nine daily-note constructors AND storage.NewDailyNoteStorage
    into pkg/dailynote/ops.go.
  - v0.153.0 moved Show / GoalShow / TopicShow onto pkg/vaultapiread
    (vaultapiread.New*Show), so no ops.New*ShowOperation remains.

Actual state at v0.154.0 (verified with the spec's own greps):

AC1 `grep -rnE 'ops\.New[A-Za-z]*Operation\(' pkg/ --include='*.go' | grep -v '_test.go'`
returns TEN lines, not thirteen:
  - pkg/dailynote/ops.go:59  ops.NewWorkOnOperation
  - pkg/dailynote/ops.go:63  ops.NewDeferOperation
  - pkg/dailynote/ops.go:64  ops.NewCompleteOperation
  - pkg/factory/factory.go:90  ops.NewTopicCompleteOperation
  - pkg/factory/factory.go:91  ops.NewGoalCompleteOperation
  - pkg/factory/factory.go:125 ops.NewTaskAnswerOperation
  - pkg/factory/factory.go:131 ops.NewGoalWorkOnOperation
  - pkg/factory/factory.go:132 ops.NewGoalDeferOperation
  - pkg/factory/factory.go:137 ops.NewTopicWorkOnOperation
  - pkg/factory/factory.go:138 ops.NewTopicDeferOperation
The spec's "thirteen, all in factory.go, including New*ShowOperation" cannot be met
without regressing v0.152.2 and v0.153.0. The SUBSTANTIVE invariant holds: no
ops.New{Approve,Set,Clear}Operation is constructed anywhere.

AC2 `grep -rnE 'ops\.New(TaskApprove|GoalApprove|TopicApprove|GoalSet|TopicSet|GoalClear|TopicClear)Operation' pkg/ --include='*.go' | grep -v '_test.go'`
returns ZERO lines — matches the spec.

AC3 `grep -rnE 'storage\.New[A-Za-z]*Storage\(' pkg/ --include='*.go' | grep -v '_test.go'`
returns FOUR lines, but NOT all in factory.go:
  - pkg/dailynote/ops.go:55  storage.NewDailyNoteStorage
  - pkg/factory/factory.go:80  storage.NewTaskStorage
  - pkg/factory/factory.go:83  storage.NewGoalStorage
  - pkg/factory/factory.go:87  storage.NewTopicStorage
The count (4) matches; the "all in pkg/factory/factory.go" clause is stale.

RECOMMENDATION: amend AC1 to "no ops.New{Approve,Set,Clear}Operation; the remaining
ops.New*Operation constructions are the daily-note ops, Answer, with Show on
pkg/vaultapiread" and amend AC3's location clause to allow pkg/dailynote. Do NOT let
this prompt force the literal thirteen/all-factory targets — that would delete working
code from the two merged sibling specs.
-->

# Prove the reduced op layer and record the evidence

<summary>
- The reduced operation layer is proven with the spec's own three greps, and their actual output is recorded as evidence.
- The record states the real counts and explains why two of the spec's targets drifted from the sibling specs that moved Show and the daily-note constructors.
- The changelog's Unreleased section accurately describes what actually shipped: the approve adapters, the set/clear adapters, and the write-error status mapping.
- The stale changelog reference to files that do not exist is corrected.
- The full test suite and the precommit gate are green, and their summary lines are quoted.
- Every test file edited across the change is listed with a one-line reason.
</summary>

<objective>
Produce the spec's evidence pass: run the three repository-wide greps, record their real output and the AC1/AC3 drift against the merged sibling specs, correct the changelog's Unreleased section to match the code that actually shipped, confirm `make test` and `make precommit` are green, and list the test-file edits. This is spec acceptance criteria 1, 7, 8, 9 and 10.
</objective>

<context>
Read `docs/dod.md` for the project's definition of done.

Read these before writing anything:
- `pkg/factory/factory.go` — the live `CreateOpSet`. The seven routed write verbs are built from `pkg/factory/approve_adapter.go` (three approve adapters) and `pkg/entitywrite/entitywrite.go` (four set/clear operations). The nine daily-note ops come from `pkg/dailynote/ops.go`; `Answer` is `ops.NewTaskAnswerOperation`; `Show`/`GoalShow`/`TopicShow` are `vaultapiread.New*Show`.
- `pkg/factory/approve_adapter.go` — `taskApproveAdapter`, `goalApproveAdapter`, `topicApproveAdapter`. Each takes the vault-api storage wrapper it reads through, the `vaultapi.Writer`, and the vault-api vault name. `taskApproveAdapter` resolves the owner by precedence and patches `assignee` when it changes.
- `pkg/entitywrite/entitywrite.go` — `NewGoalSet`, `NewTopicSet`, `NewGoalClear`, `NewTopicClear`: the port of vault-cli's goal/topic set/clear (close-out fields, session-displacement append, flag provenance + status promotion, the three refusals).
- `pkg/factory/adapter_internal_test.go` — the Writer-double tests for both adapter sets (the AC4/AC5 evidence).
- `pkg/mutations/writeerror.go` (created by prompt 1) — the `vaultapi.WriteError` → `*HTTPError` mapping.
- `CHANGELOG.md` — the `## Unreleased` section (above `## v0.154.0`) currently has ONE `refactor:` bullet for the approve adapters. It references `pkg/factory/approve.go` and `NewApproveOperation` / `NewGoalApproveOperation` / `NewTopicApproveOperation` / a "three-method `OpReader`" — NONE of which exist in the tree (the actual file is `pkg/factory/approve_adapter.go` with unexported `*ApproveAdapter` structs that read through the storage wrapper). It also does not mention the set/clear adapters or the write-error mapping.

Coding-plugin docs to follow (in-container paths):
- `/home/node/.claude/plugins/marketplaces/coding/docs/changelog-guide.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/definition-of-done.md`
</context>

<requirements>
1. Run the three spec greps and capture their exact stdout for the completion report / PR body:
   - `grep -rnE 'ops\.New[A-Za-z]*Operation\(' pkg/ --include='*.go' | grep -v '_test.go'` — record the lines and the count. Expect the ten lines listed in the REVIEWER NOTE (three in `pkg/dailynote/ops.go`, seven in `pkg/factory/factory.go`). Do NOT edit code to force thirteen or to move a constructor — the daily-note ops and `NewDailyNoteStorage` live in `pkg/dailynote` from a merged sibling spec, and `Show` is on `pkg/vaultapiread`.
   - `grep -rnE 'ops\.New(TaskApprove|GoalApprove|TopicApprove|GoalSet|TopicSet|GoalClear|TopicClear)Operation' pkg/ --include='*.go' | grep -v '_test.go'` — expect zero lines.
   - `grep -rnE 'storage\.New[A-Za-z]*Storage\(' pkg/ --include='*.go' | grep -v '_test.go'` — expect four lines (`NewDailyNoteStorage` in `pkg/dailynote/ops.go`, `NewTaskStorage`/`NewGoalStorage`/`NewTopicStorage` in `pkg/factory/factory.go`).
   In the completion report, state each command, its stdout, and — for AC1 and AC3 — one sentence naming the sibling specs (`v0.152.2` daily-note extraction, `v0.153.0` Show→vaultapiread) that moved the lines, so the reviewer sees why the literal target differs from the substantive invariant.

2. Correct and complete the `## Unreleased` section in `CHANGELOG.md`. Read `pkg/factory/approve_adapter.go`, `pkg/entitywrite/entitywrite.go`, and `pkg/mutations/writeerror.go` first, then rewrite the section so every bullet is TRUE of the code:
   - Fix the existing approve bullet: replace the references to `pkg/factory/approve.go`, `NewApproveOperation`/`NewGoalApproveOperation`/`NewTopicApproveOperation`, and the "three-method `OpReader`" with the actual implementation — `pkg/factory/approve_adapter.go` and the three adapters (`taskApproveAdapter`, `goalApproveAdapter`, `topicApproveAdapter`) that read the row through the vault-api storage wrapper and write through `vaultapi.Writer`. Keep the accurate parts (approver recorded, owner resolved by precedence, blank owner refused before any write, goals/topics write no owner, approval timestamp from vault-api's clock).
   - Ensure there is a bullet covering the goal/topic set and clear operations in `pkg/entitywrite/` (close-out fields, session-displacement append, flag provenance + status promotion, the three refusals), so the reduced op layer is fully described.
   - Keep the `fix:` bullet prompt 1 added for the write-error status mapping.
   - Every bullet names its change set and the Task id `ced153c4-2f95-5874-a2f9-1b1aa9752cfd`. One bullet per logical change; do not merge them into a wall of text.
   Do NOT delete the section; keep it directly above `## v0.154.0`.

3. List, in the completion report, every test file this change set touched across both prompts, with a one-line reason each. At minimum: `pkg/factory/adapter_internal_test.go` (Writer-double parity tests for approve + set/clear), `pkg/mutations/clear_failure_internal_test.go` (WriteError keeps its status), `pkg/mutations/service_test.go` (todo→planning approve answers 404 on a refused write), and any `pkg/factory/ops_test.go` call-site edits. Confirm no existing assertion about operation semantics was removed — only additions plus mechanical `CreateOpSet` call-site updates.

4. Run `make test` and `make precommit`; both must exit 0. Quote each command's summary line (the `ok`/`FAIL` lines for the test run; the final line for precommit) in the completion report — not a paraphrase.
</requirements>

<constraints>
- Copy from spec: the reduced op layer is the nine daily-note operations, `Answer`, and the three Show operations. Prove it with the three greps; do NOT weaken a grep or move a construction to force a count.
- Copy from spec: no new disk store is constructed and `vaultui.OpSet`'s field types are unchanged. This prompt changes no Go code; it only records evidence and corrects documentation.
- Copy from spec: the only semantic test edits are mechanical `createOpSet` call-site updates and the new double/status tests; no existing assertion about operation semantics is removed. List every test file edit.
- The changelog is documentation: every sentence must match the code the executor reads. Do not describe files or constructors that do not exist.
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.
</constraints>

<verification>
Run `make test` — must pass; quote the `ok`/`FAIL` summary lines.
Run `make precommit` — must pass; quote the final line.

Then confirm and record:
- `grep -rnE 'ops\.New[A-Za-z]*Operation\(' pkg/ --include='*.go' | grep -v '_test.go'` — the ten expected lines (three in `pkg/dailynote/ops.go`, seven in `pkg/factory/factory.go`).
- `! grep -rnE 'ops\.New(TaskApprove|GoalApprove|TopicApprove|GoalSet|TopicSet|GoalClear|TopicClear)Operation' pkg/ --include='*.go' | grep -v '_test.go'` — succeeds (zero matches).
- `grep -rnE 'storage\.New[A-Za-z]*Storage\(' pkg/ --include='*.go' | grep -v '_test.go'` — the four expected lines.
- `grep -n '^## Unreleased' CHANGELOG.md` — returns one line, and its bullets name `pkg/factory/approve_adapter.go`, `pkg/entitywrite/`, and the write-error mapping, with no reference to a non-existent `approve.go`/`NewApproveOperation`/`OpReader`.
</verification>
