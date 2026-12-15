---
status: completed
summary: Added armStubWriteRefusals with a plain non-starting 503 body, pointed the refusal e2e spec at it, updated comments, added browser-free harness coverage, and recorded the fix in CHANGELOG.md.
execution_id: vault-ui-write-hold2-exec-218-refusal-spec-non-starting-write-failure
dark-factory-version: v0.201.3
created: "2026-12-14T19:20:00Z"
queued: "2026-12-14T18:28:12Z"
started: "2026-12-14T18:57:08Z"
completed: "2026-12-14T19:02:40Z"
branch: dark-factory/218-refusal-spec-non-starting-write-failure
---

# Give the refusal e2e spec a non-starting write failure

<summary>
- The refusal end-to-end spec tests a write the board cannot apply, not a boot gate.
- The stub can fail a write with a plain 503 that is not vault-api's boot answer.
- The boot-gate knob keeps its current behaviour for the hold specs.
- A browser-free harness test covers both stub write-failure knobs under precommit.
- The changelog records the fix.
- All e2e specs pass again.
</summary>

<objective>
The refusal end-to-end spec no longer produces a refusal: its write failure uses vault-api's boot-gate answer, which is now held and retried until the write lands. Give that spec a non-boot-gate write failure so it exercises the refusal path again, while the hold specs keep the boot-gate answer.
</objective>

<context>
Read `docs/optimistic-writes.md` § Failure and revert before writing code.

- `e2e/harness.go` — `armStubWriteFailures(n)` and the `/api/v1/tasks/` PATCH stub: it answers `503` with `{"status":"starting"}` while armed. Used by the refusal spec (`e2e/write_path_test.go`, `Scenario: a write the board cannot apply raises one refusal`, `armStubWriteFailures(3)`) and by the PATCH-path hold spec (`Scenario: a write held at the boot gate still lands`, `armStubWriteFailures(1)`).
- `pkg/queue/queue.go` — `isStarting` classifies `StatusError.Starting` and `WriteError.Starting`; `applyOne` holds on the boot answer, then retries transient errors `writeAttempts = 3` times.
- The hold spec relies on `armStubWriteFailures(1)` returning the boot-gate body. Do not change that behaviour.
- The refusal spec expects a `Write failed:` toast containing `503`. A non-starting `503` is a refusal, so `queue.IsTransient` returns false and the write fails on its first attempt — no retry budget is spent.
</context>

<requirements>
1. **Add a non-starting write-failure knob to the stub.** In `e2e/harness.go`, add `armStubWriteRefusals(n int)` (same mutex/state pattern as `stubWriteFails`, e.g. `stubWriteRefusalsMu`/`stubWriteRefusals`) that makes the next n `PATCH /api/v1/tasks/` requests answer `503` with a **non-starting** body, e.g. `{"error":"vault-api unavailable"}`. A non-starting `503` is a refusal: `queue.IsTransient` returns false, so the queue does not retry it and the write fails on its first attempt. In the stub's PATCH handler, check the refusal counter first, then the boot-gate counter, and never decrement both for one request; keep `armStubWriteFailures` behaviour exactly as it is — `503 {"status":"starting"}`. Also update the PATCH-handler comment (`e2e/harness.go` lines 359-362) and the `armStubWriteFailures` doc comment (lines 390-392) so they describe the boot-gate body and the plain-refusal body accurately.
2. **Point the refusal spec at the new knob.** In `e2e/write_path_test.go`, `Scenario: a write the board cannot apply raises one refusal`: replace `armStubWriteFailures(3)` with `armStubWriteRefusals(3)` (and its `DeferCleanup` accordingly). Leave every other spec and `armStubWriteFailures` untouched — the PATCH-path hold spec must keep the boot-gate body. The refusal is raised on the first attempt (the plain 503 is not retried); the extra armed refusals are harmless because `DeferCleanup` resets the counter.
3. **Update the spec's comments.** In `e2e/write_path_test.go`, rewrite both the top-of-scenario comment (lines 15-23, which still names `armStubWriteFailures` and says the queue retries a transient failure three times) and the inline comment above the arm call (lines 43-46, which claims the retry budget is exhausted): say the failure is a plain 503 (not the boot gate, which is held), that a plain 503 is a refusal, and that the write fails on its first attempt so the refusal is published once.
4. **Changelog.** Add a `CHANGELOG.md` bullet under `## Unreleased` starting `- fix: **…**` with a `Change set:` listing (`e2e/harness.go`, `e2e/write_path_test.go`, `e2e/harness_test.go`, `CHANGELOG.md`).
5. **Browser-free coverage for the new knob.** In `e2e/harness_test.go` (plain `testing`, runs under `make precommit`), add a test that exercises the stub PATCH handler through `httptest.NewServer(stubHandler())` and `vaultapi.NewWriter(...).PatchTask(...)`: `armStubWriteRefusals(1)` must produce `WriteError{Code: 503, Starting: false}` (and `queue.IsTransient` false), while `armStubWriteFailures(1)` must still produce `WriteError{Code: 503, Starting: true}`. Reset both counters in `t.Cleanup`.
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
