---
spec: ["045-factory-op-layer-through-vault-api"]
status: draft
created: "2026-12-13T19:00:00Z"
---

# Full suite green, parity evidence, and the CHANGELOG entry

<summary>
- The full Go suite and the precommit gate both pass on the rewired tree.
- The repo-wide parity greps are captured as evidence: no routed approve/set/clear constructor remains, and no new disk store was added.
- The change is recorded under a new `## Unreleased` heading in `CHANGELOG.md`.
- The test files touched by the adapter and error-mapping prompts are listed with a one-line reason each.
- This is the final gate; it changes only `CHANGELOG.md` (plus any evidence-driven fix in the owning area).
</summary>

<objective>
Prove the whole spec holds together on one tree: run the full suite and precommit, capture the acceptance-criteria greps, record the change in the CHANGELOG, and list every test file edit with its reason. If a check fails, fix the defect in the owning prompt's area rather than weakening a test.
</objective>

<context>
Read these before making changes.

- `CHANGELOG.md` — the file currently opens with `## v0.155.1`; there is **no** `## Unreleased` heading. Add one immediately below the `All notable changes...` preamble, above `## v0.155.1`.
- Changelog convention (`changelog-guide.md`): one bullet per logical change, prefix required (`feat:` → minor bump), be specific (name the operations and the routes), never `- fix: fix bug`.
- The spec's acceptance criteria (in `specs/in-progress/045-factory-op-layer-through-vault-api.md`) and its Verification section.

Open question for the human reviewer (do NOT block on it, but note it in the report): the spec's AC1 says the `ops.New*Operation` grep returns "exactly thirteen lines, all in pkg/factory/factory.go". On this tree it returns **10** lines — the nine daily-note constructors (three in `pkg/dailynote/ops.go`, six in `pkg/factory/factory.go`) plus `NewTaskAnswerOperation` in `factory.go`. The three Show constructors named in the spec no longer exist as `ops.New*Operation`: they moved to `pkg/vaultapiread` (`NewTaskShow`/`NewGoalShow`/`NewTopicShow`) in v0.153.0 (the separate show-through-vault-api spec). The load-bearing check is therefore "no routed approve/set/clear constructor appears"; the literal count of 13 is stale relative to the current tree.
</context>

<requirements>
1. Add a `## Unreleased` section to `CHANGELOG.md` (immediately after the preamble, before `## v0.155.1`) with one `feat:` bullet that states: the board's seven routed write verbs (task/goal/topic approve; goal/topic set; goal/topic clear) are now vault-ui implementations over `vaultapi.Writer` and reach vault-api's approve / PATCH / field-DELETE routes, while the nine daily-note operations, `Answer`, and the three Show operations keep their construction; name the two intended semantic changes (approver/owner separation on task approve; a vault-api refusal answering its own status, 404 not 500). Keep the house style (bold lead sentence, specifics, `Change set:` listing the touched files).

2. Run the full suite and the precommit gate. Quote the summary line of each in the completion report:
   - `make test` — must exit 0; quote the `ok`/`FAIL` summary.
   - `make precommit` — must exit 0; quote its final line.

3. Capture the parity evidence into the completion report (paste the stdout of each):
   - `grep -rnE 'ops\.New(TaskApprove|GoalApprove|TopicApprove|GoalSet|TopicSet|GoalClear|TopicClear)Operation' pkg/ --include='*.go' | grep -v '_test.go'` — must print **0 lines**.
   - `grep -rnE 'ops\.New[A-Za-z]*Operation\(' pkg/ --include='*.go' | grep -v '_test.go'` — must show **only** the excluded constructors (the nine daily-note operations and `NewTaskAnswerOperation`); no routed approve/set/clear constructor may appear. Note the count (expected 10) and that Show is absent (vaultapiread).
   - `grep -rnE 'storage\.New[A-Za-z]*Storage\(' pkg/ --include='*.go' | grep -v '_test.go'` — must print exactly four lines (task, goal, topic, daily-note).

4. List every test file edited by prompts 1–3 with a one-line reason each, in the completion report. Expected set: `pkg/factory/adapter_internal_test.go` (adapter double tests, prompts 1–2), `pkg/mutations/write_failure_mapping_internal_test.go` (new error-mapping test, prompt 3), and any `createOpSet` call-site updates in `pkg/factory/ops_test.go` / `pkg/factory/opset_reads_test.go` (prompt 4). If a test file was edited for a different reason, list it and the reason.

5. If any check in steps 2–3 fails, diagnose it and fix the defect in the area that owns it (adapter, error mapping, or wiring) — do not delete or loosen a test to make the suite pass. If a failure looks like a pre-existing, unrelated breakage, report `status: partial` with the failing output and the file/line.
</requirements>

<constraints>
- This prompt changes only `CHANGELOG.md` (plus any evidence-driven fix in the owning area). Do not add features or metrics.
- Do NOT edit `pkg/ops.go`, `pkg/vaultapi`, or add a vault-api endpoint.
- The Post-Deploy acceptance criterion (Rung-2: homebrew cask + restart + approving one inbox task on the released build) is **operator-only** and outside this prompt — do not attempt it, and do not add a `deploy_target` here.
- `.dark-factory.yaml` sets `hideGit: true` — never run a `git` command (no `git diff`, no `git log`). The evidence is the greps and the `make` output, not a git diff.
- Do NOT commit — dark-factory handles git.
</constraints>

<verification>
Run `make test` — must exit 0; quote the summary line.
Run `make precommit` — must exit 0; quote the final line.
Run the three parity greps from step 3 and paste each stdout.
Run `grep -n '^## Unreleased' CHANGELOG.md` — must print one line.
</verification>
