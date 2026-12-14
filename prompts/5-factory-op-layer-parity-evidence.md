---
status: draft
spec: [045-factory-op-layer-through-vault-api]
created: "2026-12-13T19:10:00Z"
branch: dark-factory/factory-op-layer-through-vault-api
---

# Full-suite green, parity evidence, and the changelog entry

<summary>
- The whole test suite and precommit pass with the seven write operations on the vault-api client.
- The two constructor probes are captured: no non-test approve/set/clear constructor remains, and exactly four disk storage constructors remain.
- The changelog records the move under a new `## Unreleased` section.
- This is the evidence pass; it changes no behaviour and only adds the changelog entry.

NOTE FOR HUMAN REVIEWER (repo-state open question): the spec's AC1 expects exactly 13 `ops.New*Operation` lines all in `pkg/factory/factory.go`. That count is stale relative to the current tree: the three Show operations already live in `pkg/vaultapiread` (a separate spec) and the three task daily-note operations are built in `pkg/dailynote`, so the literal count will not be 13. The load-bearing evidence is the AC2 probe (0 approve/set/clear constructors) and the AC3 probe (exactly four storage constructors). Record both; note the AC1 divergence in the completion report rather than forcing the stale count.
</summary>

<objective>
Confirm the feature is complete: run the full suite and precommit, capture the constructor and storage probes, and add the changelog entry under `## Unreleased`. Change no production behaviour.
</objective>

<context>
Read these before making changes.

- `CHANGELOG.md` — the current top section is a version heading (e.g. `## v0.156.0`); there is no `## Unreleased` yet.
- `/home/node/.claude/plugins/marketplaces/coding/docs/changelog-guide.md` — entry format `- <prefix>: <what> [context]`, one bullet per logical change, specific not generic.
- `docs/dod.md` — the Definition of Done the daemon validates against.
- `/home/node/.claude/plugins/marketplaces/coding/docs/definition-of-done.md` — coverage and verification rules.
- The spec's Verification section (`specs/in-progress/045-factory-op-layer-through-vault-api.md`) — the container-executable commands this prompt runs.
</context>

<requirements>
1. Run the full suite and precommit, and capture their exit status and summary lines:
   - `make test` — must exit 0. Quote the `ok`/`FAIL` summary line(s).
   - `make precommit` — must exit 0. Quote its final line.
   If either fails, fix the cause in the owning code (prompts 1–4) and re-run only the failing target until it passes; do not weaken an assertion to make it pass.

2. Run and capture these probes (paste the exact stdout into the completion report):
   - `grep -rnE 'ops\.New(TaskApprove|GoalApprove|TopicApprove|GoalSet|TopicSet|GoalClear|TopicClear)Operation' pkg/ --include='*.go' | grep -v '_test.go'` — must print 0 lines (AC2).
   - `grep -rnE 'storage\.New[A-Za-z]*Storage\(' pkg/ --include='*.go' | grep -v '_test.go'` — must print exactly four lines: `NewTaskStorage`, `NewGoalStorage`, `NewTopicStorage`, `NewDailyNoteStorage` (AC3).
   - `grep -rnE 'ops\.New[A-Za-z]*Operation\(' pkg/ --include='*.go' | grep -v '_test.go'` — record the output; confirm none of the seven write constructors appear (AC1 intent; the literal count differs — see the summary note).

3. Add a `## Unreleased` section at the top of `CHANGELOG.md` (above the current top version heading) with one `refactor:` bullet describing this change: the board's seven routed write operations (task/goal/topic approve, goal/topic set, goal/topic clear) are now built over `vaultapi.Writer` instead of vault-cli's in-process operations, so vault-api is the single writer for those routes; name the two intended deltas — `approved_at` comes from vault-api's clock, and a vault-api refusal now answers its own status (a 404 surfaces as 404, not 500). Be specific (name the packages `pkg/factory`, `pkg/entitywrite`, `pkg/mutations`); do not write a generic "moved ops" line.

4. Verify the changelog:
   - `grep -n '^## Unreleased' CHANGELOG.md` — must print at least one line.

5. Change no production code in this prompt beyond the changelog. If step 1 surfaced a real defect, fix it in the owning prompt's file and say so in the report.
</requirements>

<constraints>
- Do not weaken or delete an existing assertion to reach green. The only test edits across this spec are mechanical `createOpSet` / `CreateOpSet` call-site updates and the new double tests; if a test now fails, the adapter behaviour is wrong — fix the adapter, not the test.
- Do not run `git` (`.dark-factory.yaml` sets `hideGit: true`, which masks `.git`). Evidence that would need a diff (`git diff`) is operator-rung and is described in the report, not run here.
- Changelog format follows the changelog guide: one bullet, `refactor:` prefix, specific.
- Do NOT commit — dark-factory handles git.
</constraints>

<verification>
Run `make test` — must exit 0; quote the summary line.
Run `make precommit` — must exit 0; quote the final line.
Run `grep -rnE 'ops\.New(TaskApprove|GoalApprove|TopicApprove|GoalSet|TopicSet|GoalClear|TopicClear)Operation' pkg/ --include='*.go' | grep -v '_test.go'` — must print 0 lines.
Run `grep -rnE 'storage\.New[A-Za-z]*Storage\(' pkg/ --include='*.go' | grep -v '_test.go'` — must print exactly four lines.
Run `grep -n '^## Unreleased' CHANGELOG.md` — must print at least one line.
</verification>
