---
status: draft
spec: [045-factory-op-layer-through-vault-api]
created: "2026-12-13T23:10:00Z"
branch: dark-factory/factory-op-layer-through-vault-api
---

# Verify the routed write ops are vault-ui implementations and capture parity evidence

<summary>
- Confirms the seven routed write operations (`Approve`, `GoalApprove`, `TopicApprove`, `GoalSet`, `TopicSet`, `GoalClear`, `TopicClear`) are vault-ui's own implementations over `vaultapi.Writer`, not vault-cli in-process constructors.
- Confirms the parity double tests that lock the approve/owner separation and the set/clear behaviours all pass.
- Confirms the repo-wide grep finds zero routed `ops.New*Approve`/`New*Set`/`New*Clear` constructors and exactly four `storage.New*Storage` constructors.
- Runs the full suite and the precommit gate green.
- Captures the grep output, the `make test` summary and the `make precommit` final line as the PR evidence.
- Fixes only a genuine divergence a parity test reveals — never by weakening the test.
</summary>

<objective>
Verify the spec's write-layer rewire is complete and behaviour-preserving: the seven routed write operations are vault-ui implementations over vault-api, the parity double tests pass, the repo-wide greps hold, and the full suite plus precommit are green. Capture the evidence. This is the integration checkpoint after the write-error-mapping change (prompt 1).
</objective>

<context>
Read these before running anything.

- `pkg/factory/factory.go` — `CreateOpSet` builds the three page storages as `vaultapi.NewTaskStorage`/`NewGoalStorage`/`NewTopicStorage` wrappers, wires `Approve`/`GoalApprove`/`TopicApprove` to the adapters and `GoalSet`/`TopicSet`/`GoalClear`/`TopicClear` to `entitywrite.New*`, and keeps the daily-note ops (`pkg/dailynote`), `Answer`, and the three Show ops (`pkg/vaultapiread`) as they are. Its signature already carries `writer vaultapi.Writer`, `reader vaultapiread.PageReader` and `source *vaultapi.Source`.
- `pkg/factory/approve_adapter.go` — `taskApproveAdapter`, `goalApproveAdapter`, `topicApproveAdapter`, `resolveTaskOwner`, `writeID`, `identifierOf`.
- `pkg/entitywrite/entitywrite.go` — `NewGoalSet`, `NewTopicSet`, `NewGoalClear`, `NewTopicClear` and the ported helpers (close-out, session displacement, flag provenance, the three refusals).
- `pkg/factory/adapter_internal_test.go` — the `recordWriter` double and the parity specs: `TestApproveSendsApproverAndOwner`, `TestApproveRefusesUnownedTask`, `TestApproveKeepsAnExistingOwner`, `TestGoalAndTopicApproveTakeNoOwner`, `TestGoalSetCloseOutDeliversTheKeys`, `TestTopicSetTerminalDeliversNoCloseOutKeys`, `TestGoalSetSessionDisplacementAppends`, `TestGoalFlagWriteSendsOnlyTheFlag`, `TestSetRefusalsWriteNothing`, `TestClearDeliversTheKey`.
- `pkg/ops.go` — `vaultui.OpSet` field types (must be unchanged).
- `pkg/vaultapi/storage.go` — the wrappers that route writes through `vaultapi.Writer` and strip `flag_set_by`/`flag_set_at` before a goal/topic patch.
- `Makefile` — `make test` and `make precommit`.
- `/home/node/.claude/plugins/marketplaces/coding/docs/definition-of-done.md` — verification and completion criteria.

IMPORTANT — do NOT rewrite working code. The approve adapters, the set/clear operations, and the factory rewiring were released under `v0.151.2` (and the Show surface under `v0.153.0`); they are already in the tree and covered by the double tests. This prompt verifies them and captures evidence. Only if a parity double test fails do you change code — and you fix the adapter so the intended behaviour holds, never the test's expectation.

Note on `hideGit`: `.dark-factory.yaml` sets `hideGit: true`, which masks `/workspace/.git`. No `git` command runs in this container. If `make test` reports an empty package list because VCS stamping fails, run `GOFLAGS=-buildvcs=false go test ./pkg/...` as the equivalent and quote that summary instead.
</context>

<requirements>
1. Read `pkg/factory/factory.go`, `pkg/factory/approve_adapter.go` and `pkg/entitywrite/entitywrite.go` and confirm, against the spec:
   - The seven routed fields are the vault-ui implementations: `Approve`/`GoalApprove`/`TopicApprove` are the `*ApproveAdapter` structs and `GoalSet`/`TopicSet`/`GoalClear`/`TopicClear` are `entitywrite.New*`. None is built from `ops.New*Approve`/`New*Set`/`New*Clear`.
   - The three page storages are the `vaultapi.New*Storage` wrappers over `storage.New*Storage`.
   - `CreateOpSet` carries `writer vaultapi.Writer`, `reader vaultapiread.PageReader` and `source *vaultapi.Source`.
   - The daily-note ops, `Answer` and the three Show ops keep their current construction.
   If everything matches, do not change it. If something diverges from the spec, fix only that divergence.

2. Run the parity double tests and confirm they pass:
   `go test ./pkg/factory/ -run 'Approve|GoalAndTopic|GoalSet|TopicSet|SetRefusals|ClearDelivers|FlagWrite|SessionDisplacement' -v`
   This covers the approve/owner separation and zero-write refusal, the goal close-out keys, the topic no-close-out path, the session-displacement append, the flag-provenance strip, the three refusals, and the clear keys. If a spec fails, fix the adapter code so the spec's behaviour holds; do not change the spec's assertion.

3. Run the two repo-wide greps and confirm the counts:
   - `grep -rnE 'ops\.New(TaskApprove|GoalApprove|TopicApprove|GoalSet|TopicSet|GoalClear|TopicClear)Operation' pkg/ --include='*.go' | grep -v '_test.go'` → **0 lines** (a no-match grep exits 1, which is the expected result).
   - `grep -rnE 'storage\.New[A-Za-z]*Storage\(' pkg/ --include='*.go' | grep -v '_test.go'` → **exactly 4 lines**: `NewTaskStorage`, `NewGoalStorage`, `NewTopicStorage` in `pkg/factory/factory.go` and `NewDailyNoteStorage` in `pkg/dailynote/ops.go`.

4. Run `make test`. If it fails, fix the failure in the package that owns it — a compile error, or a spec assertion that no longer matches the rewired path (fix the code, not the assertion). Re-run until it exits 0. Quote its `ok`/`FAIL` summary line in the completion report.

5. Run `make precommit`. If it fails, fix the reported issue and re-run only the failing target (`make lint`, `make gosec`, `make errcheck`, `make test-frontend`) until it passes, then run `make precommit` once more. It must exit 0. Quote its final line in the completion report.

6. Confirm the changelog from prompt 1 is present: `grep -n '^## Unreleased' CHANGELOG.md` prints at least one line, and the `- fix:` bullet for the write-error mapping sits under it.

7. Produce the evidence in the completion report: the stdout of the two greps in requirement 3, the `make test` summary line, and the final line of `make precommit`. Do not claim success on any command whose exit code was non-zero.
</requirements>

<constraints>
- Do NOT rewrite the already-released approve adapters, set/clear operations, or factory wiring; verify them and fix only a genuine divergence.
- Do not weaken or delete any existing assertion about operation semantics; if a test's expectation is wrong for the rewired path, fix the code so the intended behaviour holds.
- Do not edit `pkg/ops.go`; `vaultui.OpSet`'s field types are unchanged.
- The read/Show/List surface stays on the local layer; do not move `Show`, `GoalShow`, `TopicShow`.
- The only semantic behaviour change in this spec is the write-error mapping from prompt 1; everything else must be parity with the pre-rewire behaviour.
- No `git` command: `.git` is masked. Use filesystem checks and `make`/`go test` only.
- No operator-only command: do NOT run `brew`, the `vault-ui` binary, `kubectl`, or `docker`. The Post-Deploy acceptance criterion (an approve lands through vault-api on the released build) is operator-rung on the host; do not attempt it here.
- Do NOT commit — dark-factory handles git.
</constraints>

<verification>
Run `go test ./pkg/factory/ -run 'Approve|GoalAndTopic|GoalSet|TopicSet|SetRefusals|ClearDelivers|FlagWrite|SessionDisplacement' -v` — must exit 0.
Run `grep -rnE 'ops\.New(TaskApprove|GoalApprove|TopicApprove|GoalSet|TopicSet|GoalClear|TopicClear)Operation' pkg/ --include='*.go' | grep -v '_test.go'` — 0 lines.
Run `grep -rnE 'storage\.New[A-Za-z]*Storage\(' pkg/ --include='*.go' | grep -v '_test.go'` — exactly 4 lines.
Run `make test` — must exit 0; quote its summary line.
Run `make precommit` — must exit 0; quote its final line.
Run `grep -n '^## Unreleased' CHANGELOG.md` — at least 1 line.
</verification>

<!--
Reviewer notes (two acceptance criteria whose evidence is host-side, not container-side):

1. AC1 stale count: the spec's AC1 asks for "exactly thirteen ops.New*Operation lines, all in pkg/factory/factory.go". That literal count predates two later refactors: the three daily-note work-on/defer/complete constructors moved into pkg/dailynote/ops.go (v0.151.2), and the three Show operations moved into pkg/vaultapiread (v0.153.0). The current tree has 10 such lines split across pkg/dailynote/ops.go (3) and pkg/factory/factory.go (7). The meaningful invariants for this spec are AC2 (zero routed approve/set/clear constructors repo-wide) and AC3 (exactly four storage constructors), both of which hold. Do NOT move the daily-note constructors back into factory.go to satisfy the stale literal count — that would undo the dailynote package boundary. Paste the actual grep output into the PR body and note the count difference.

2. AC10 PR-body listing: the spec asks that every test-file edit be listed in the PR body with a one-line reason, "produced on the host". The container cannot run `git` (hideGit) and does not write the PR body, so this listing is assembled by the management session from the diff. The container-side evidence is the greps and the green suite/precommit captured above; the per-file PR-body list is operator-rung.
-->
