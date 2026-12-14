---
status: completed
spec: [047-vault-ui-reads-through-vault-api]
summary: 'Added the read-leg boundary test proving write diffs read through the vault-api page reader, confirmed all five no-disk-read probes are clean, passed make test and make precommit, and recorded the change under ## Unreleased.'
execution_id: vault-ui-exec-214-spec-047-parity-evidence
dark-factory-version: v0.201.3
created: "2026-12-13T18:32:27Z"
queued: "2026-12-14T01:29:41Z"
started: "2026-12-14T01:33:32Z"
completed: "2026-12-14T01:36:48Z"
branch: dark-factory/vault-ui-reads-through-vault-api
task: 640f0c4c-45bb-4801-8fd0-0f3114a63798
---

# Parity: prove the read leg runs through vault-api, lock the probes, record the change

<summary>
- A new test proves a write's diff read now goes through the vault-api page reader, not a local file read.
- The four no-disk-read probes and the config probe are all green on the working tree.
- The full Go suite and precommit pass with the reimplemented operations and the vault-api-backed wrappers.
- The change is recorded under a new `## Unreleased` section in the changelog.
- No existing test assertion was weakened; every test edit is mechanical.
- The operator-side parity captures (byte-identical list payloads, daily-note line delta, e2e) remain on the spec's Verification ladder, not in this prompt.
</summary>

<objective>
Lock in the read-through-vault-api behaviour with one boundary test that exercises a write's diff read through the page reader, confirm all five no-disk-read probes are green on the working tree, run the full suite, and record the change in the changelog. This is the final prompt of the spec; its postcondition is the whole spec's container-verifiable acceptance set.
</objective>

<context>
Read these before making changes.

- `pkg/vaultapi/storage.go` and `pkg/vaultapi/dailynote.go` — the vault-api-backed wrappers (`NewTaskStorage`, `NewGoalStorage`, `NewTopicStorage`, `NewDailyNoteStorage`), each of which does its write diff against a page read.
- `pkg/vaultuiops/` — the reimplemented operations (`NewTaskDefer`, `NewTaskWorkOn`, …) from the previous prompt.
- `pkg/factory/ops_test.go` — `diskPageReader{root string}` (a `vaultapi.PageReader` that serves pages from a temp vault's files) and the op-set construction pattern. Reuse `diskPageReader` as the model for a counting reader in the new test.
- `pkg/vaultapi/write.go` — the `Writer` interface; a recording double records `PatchTask`/`PatchGoal`/`PatchTopic`/`Delete*`/`WriteDailyNote` calls.
- `CHANGELOG.md` — the changelog. There is no `## Unreleased` section yet; the most recent entry is `## v0.155.1`.
</context>

<requirements>
1. Add `pkg/vaultuiops/readleg_internal_test.go` (package `vaultuiops`) proving the spec's Failure Modes row "a `Source` row used for a diff → read via the page endpoint". Build a `vaultapi.NewTaskStorage` wrapper over a **counting** `vaultapi.PageReader` (a fake whose `Page` increments a counter and returns a task page carrying `defer_date`/`status` frontmatter) and a **recording** `vaultapi.Writer` (a double recording calls). Build `NewTaskDefer(taskStore, libtime.NewCurrentDateTime())`, call `Execute(ctx, vaultDir, "Some Task", "<a future date>", "v")`, and assert:
   - the page reader's `Page` was called at least once (the diff read went through vault-api), and
   - the recording writer received a write (a `PatchTask` or `DeleteTaskField` — whichever the diff produces for the fixture).
   Log both the page-call count and the recorded writer calls so the test output quotes them. The fixture vault directory may be empty: the counting reader is the only read path.

2. Run the five no-disk-read probes and confirm each prints 0 lines on the working tree (these are the AC1 four plus the AC2 probe, expressed as plain `grep` because the container masks `.git`):
   - `grep -rnE 'New(WorkOn|Defer|Complete|TopicComplete|GoalComplete|TaskAnswer|GoalWorkOn|GoalDefer|TopicWorkOn|TopicDefer)Operation\(' --include='*.go' . | grep -v '_test.go' | grep -v e2e/`
   - `grep -rnE 'storage\.New[A-Za-z]*Storage\(' --include='*.go' . | grep -v '_test.go' | grep -v e2e/`
   - `grep -nE '^[[:space:]]+disk[[:space:]]+storage\.' pkg/vaultapi/*.go | grep -v '_test.go'`
   - `grep -nE 'os\.(ReadFile|Open)\(' pkg/vaultapi/*.go | grep -v '_test.go'`
   - `grep -rnE 'NewConfigFromVault\(' --include='*.go' . | grep -v '_test.go' | grep -v e2e/`
   If any prints a line, fix the source (it is a leftover from the previous prompts) rather than the probe.

3. Add a `## Unreleased` section immediately below the changelog header and above `## v0.155.1`, with one `refactor:` bullet describing the change (follow `docs`/`changelog-guide.md` style: `- refactor: <what> [context]`, specific, naming the packages — e.g. the board's task/goal/topic/daily-note reads and the ten operations now go through vault-api; `pkg/vaultapi` wrappers read via the page endpoint, `pkg/vaultuiops` reimplements the operations, `pkg/factory` builds neither a disk store nor a vault-cli operation constructor). One bullet, no sub-bullets.
</requirements>

<constraints>
- Do not change the HTTP surface, routes, status codes or response bodies.
- Do not weaken any existing test assertion; any test edit in this prompt is additive (the new read-leg test) or a mechanical follow-up. The `git diff origin/master -- '*_test.go'` review that proves this is operator-side (see the spec's Verification ladder) — the container cannot run `git`.
- The operator-side parity captures — AC4 (each `assign-to-me` route answers 202 and publishes a `write_failed` event naming `find task:`/`find goal:`/`find topic:` with vault-api stopped) and AC5 (byte-identical list payloads across the pre/post binaries) and AC6 (`make e2e`) — are on the spec's Operator-executable rung. Do NOT attempt them here; they need a released binary and a stopped vault-api.
- Follow the existing error idiom; every exported identifier needs a GoDoc comment starting with its name.
- Do NOT commit — dark-factory handles git.
</constraints>

<verification>
Run `go test ./pkg/vaultuiops/... -run 'ReadLeg|Defer' -v` — must exit 0 and quote the page-call count (≥1) and the recorded writer call.
Run the five probes from requirement 2 — each must print 0 lines.
Run `make test` — must exit 0.
Run `make precommit` — must exit 0.
Run `grep -n '^## Unreleased' CHANGELOG.md` — must print one line, and the bullet under it must start with `- refactor:`.
</verification>
