---
status: completed
summary: Gave the PATCH-path boot-gate hold e2e spec its own Second Hold Fixture Task fixture, bumped the base fixture count and added a parse assertion, and documented the change in CHANGELOG.md
execution_id: vault-ui-write-hold2-exec-219-hold-specs-own-fixture-task
dark-factory-version: v0.201.3
created: "2026-12-14T21:30:00Z"
queued: "2026-12-14T20:40:44Z"
started: "2026-12-14T20:44:25Z"
completed: "2026-12-14T20:50:58Z"
branch: dark-factory/219-hold-specs-own-fixture-task
---

# Give each boot-gate hold e2e spec its own fixture task

<summary>
- The two boot-gate hold specs no longer share one card, so their order cannot flip the second one's flag write.
- Each hold spec drives a write on a task only it touches.
- The e2e suite passes in any spec order.
</summary>

<objective>
Both hold specs (`Scenario: a write held at the boot gate still lands`) click the flag button on `Sessionless Fixture Task`. The read-path spec's landed write leaves that card flagged in the board's pending overlay for its TTL, so when the PATCH-path spec runs afterwards the card starts flagged and its click toggles it off — the spec then waits for `.flag-btn.flagged` that never appears. Give the PATCH-path spec its own fixture task so the two cannot interfere.
</objective>

<context>
Read `docs/optimistic-writes.md` before writing code.

- `e2e/harness.go` — `seedFixture` seeds the fixture vault: `Sessionless Fixture Task` is `taskBody("Sessionless Fixture Task", "in_progress", "execution", "")` (unflagged, phase execution — so the flag route's phase guard passes). The role tasks (`Human Role Fixture Task`, `Agent Role Fixture Task`) and flagged tasks are other fixtures.
- `e2e/write_path_test.go` — `Describe("Scenario: a write held at the boot gate still lands")` has two `It`s, both with `const title = "Sessionless Fixture Task"`: the read-path spec (`armStubPageReadFailures(1)`) and the PATCH-path spec (`armStubWriteFailures(1)`).
- The mutation service records the landed write in the board's read-source pending overlay (`pkg/mutations/mutations.go` `recordPending` → `pkg/vaultapi/source.go` `RecordPending`, `DefaultPendingTTL = 3m` in `pkg/vaultapi/overlay.go`) — because the e2e stub never mutates the fixture file, the overlay is never cleared by a caught-up read, so the next page load renders `Sessionless Fixture Task` with `flag: true` until it expires.
- Observed: the read-path spec passes and the PATCH spec fails when run together (order-dependent); the PATCH spec passes when run alone.
</context>

<requirements>
1. **Add a second unflagged execution-phase fixture task.** In `e2e/harness.go` `seedFixture`, add `filepath.Join("25 Tasks", "Second Hold Fixture Task.md"): taskBody("Second Hold Fixture Task", "in_progress", "execution", "")` beside the existing `Sessionless Fixture Task` entry.
2. **Point the PATCH-path hold spec at it.** In `e2e/write_path_test.go`, the second `It` (`holds a write whose PATCH answers the boot answer, then lands it`) changes its `const title` to `"Second Hold Fixture Task"`. Leave the read-path spec on `"Sessionless Fixture Task"`. Keep the rest of both specs' assertions and steps unchanged (requirement 3 adds a comment).
3. **Comment why.** Add a short comment in the PATCH spec: it uses its own card because the read-path spec's landed write leaves `Sessionless Fixture Task` flagged in the pending overlay for its TTL, so a second spec on the same card would toggle it off.
4. **Keep the browser-free fixture tests green.** In `e2e/harness_test.go`, bump `const baseFixtureTaskCount = 13` to `14` and update the comment above it (add the second hold fixture task to the enumeration). `TestSeedFixtureParsesThroughTheRealLoader` and `TestRemoveDeferredFixturesKeepsBaseFixtures` assert `len(tasks)` against that constant and run under `make precommit` (`go test -race ./...`); without the bump both fail. Add an assertion that `Second Hold Fixture Task` parses as `in_progress` / `execution` and carries no `flag: true`, beside the existing Sessionless check.
5. **Changelog.** Add a `CHANGELOG.md` bullet under `## Unreleased` starting `- fix: **…**` with a `Change set:` listing (`e2e/harness.go`, `e2e/write_path_test.go`, `e2e/harness_test.go`, `CHANGELOG.md`).
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.
- Do NOT run `make e2e` in the container: it needs Chromium and binds its own ports, so it is the operator's host-side pre-merge gate (`docs/release-process.md`), not a container step.
- No new subprocess or Claude API calls beyond the existing e2e harness binary launch.
- Repo-relative paths only.
- Before finishing, re-run `<verification>` and confirm it passes; walk each requirement against the change.
</constraints>

<verification>
Run `make precommit` — must pass. Also `go vet -tags e2e ./e2e/` — the e2e specs must compile.
</verification>
