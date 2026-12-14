---
status: completed
summary: Widened queue.isStarting to recognise the boot gate on both WriteError and read-path StatusError, added unit and e2e hold-and-land specs, and updated the contract doc and changelog.
execution_id: vault-ui-write-hold2-exec-216-widen-boot-gate-classification
dark-factory-version: v0.201.3
created: "2026-12-14T17:00:00Z"
queued: "2026-12-14T16:46:58Z"
started: "2026-12-14T16:49:00Z"
completed: "2026-12-14T16:55:46Z"
branch: dark-factory/216-widen-boot-gate-classification
---

# Widen the boot-gate classification to the read inside a write

<summary>
- A board write that meets vault-api's boot gate on its first read is now held instead of failed.
- The boot answer is recognised on both error types vault-api returns — the write path's and the read path's.
- A unit spec proves a read-path boot answer is classified as transient and held.
- An end-to-end spec proves a write whose first read meets the boot answer once still lands, with no failure published.
- The write-queue contract doc and the changelog are updated.
- Ordinary refusals are still never retried.
</summary>

<objective>
Close the gap the live cold-start probe found: a mutation's first step is a read (`find task`) that answers `vaultapi.StatusError{Code:503, Starting:true}`, while the starting classification matches only `vaultapi.WriteError{Starting:true}` — so the write is classified as a refusal and lost instead of held.
</objective>

<context>
Read `docs/optimistic-writes.md` (the write-queue contract this changes) and `docs/dod.md` before writing code. The relevant coding guides are in the container at `/home/node/.claude/plugins/marketplaces/coding/docs/`: `go-error-wrapping-guide.md` (sentinel + `errors.Wrapf`), `go-testing-guide.md` (external vs internal test package), and `changelog-guide.md`.

- `pkg/queue/queue.go` — `isStarting(err error) bool` (currently `stderrors.As(err, &writeErr)` against `vaultapi.WriteError` and `writeErr.Starting` only), `IsTransient` (calls `isStarting` first), `applyOne` (the hold branch is `if err != nil && isStarting(err) && write.Ready != nil`), `holdUntilReady`, `writeHoldMax`.
- `pkg/vaultapi/client.go` — `StatusError{Code int; Starting bool}` (the **read** path's error; `get` builds it via `isStartingBody`), `IsStarting(err) bool` (matches `StatusError` only).
- `pkg/vaultapi/write.go` — `WriteError{Code int; Body string; Starting bool}` (the **write** path's error).
- The live probe's log line: `write queue vault=private-personal item=… failed: apply task write …: find task: status 503` — the read inside `SetField` returned `StatusError{Code:503, Starting:true}`, which `queue.isStarting` does not match.
- `e2e/harness.go` — `armStubWriteFailures(n)` (line ~393) makes the stub's **write** endpoint answer `503 {"status":"starting"}` for the next n write requests; the stub's `/readiness` is hardcoded `{"ready":true}`.
- `e2e/write_path_test.go` — the existing refusal spec arms `armStubWriteFailures(3)` and asserts the refusal; it is the template for the new hold-and-land spec.
</context>

<requirements>
1. **Widen `queue.isStarting` to both error types.** In `pkg/queue/queue.go`:
   ```go
   func isStarting(err error) bool {
       if vaultapi.IsStarting(err) { return true } // StatusError{Starting:true} — the read inside a write
       var writeErr vaultapi.WriteError
       return stderrors.As(err, &writeErr) && writeErr.Starting
   }
   ```
   Keep it unexported. Both errors are wrapped several times on the way up (`errors.Wrapf`), so `errors.As` must still find them — verify with a wrapped value in the spec (requirement 2).
2. **Unit spec in `pkg/queue`** (Ginkgo/Gomega, extend the `Describe` blocks in `pkg/queue/retry_test.go`, package `queue_test` — the exported `IsTransient` and the `Enqueue`-driven hold, not the internal `hold_internal_test.go` package):
   - `IsTransient(vaultapi.StatusError{Code: 503, Starting: true})` is **true**; wrapped in `errors.Wrapf(ctx, …)` still true; `StatusError{Code: 503}` (`Starting` false) is **false**; `WriteError{Code: 503, Starting: true}` still true.
   - A hold test through the queue (`Enqueue` with `Ready`, `Apply` and `Failed` hooks, as the existing `Starting hold` Describe does) whose `Apply` returns a wrapped `StatusError{Code: 503, Starting: true}` once then succeeds: it is held (not published through `Failed`) while `Ready` reports false, re-applied and lands once `Ready` turns true.
3. **e2e spec for the hold-and-land path** — the read inside the write is the fixed path, so the stub must fail the **page read**, not the PATCH: `armStubWriteFailures` only intercepts `PATCH /api/v1/tasks/` (`e2e/harness.go`), while `FindTaskByName` reads `GET /api/v1/pages/...` through `vaultapi.client.get`, which is where `StatusError{Code:503, Starting:true}` comes from. In `e2e/harness.go` add a stub knob `armStubPageReadFailures(n int)` (same mutex/state pattern as `stubWriteFails`, e.g. `stubPageReadFailsMu`/`stubPageReadFails`) that makes the next n page-read `GET /api/v1/pages/...` requests (not the `/backlinks` suffix route) answer `503 {"status":"starting"}`. Then add to `e2e/write_path_test.go` (or a sibling `e2e/*_test.go` in the same package) a spec that:
   - arms `armStubPageReadFailures(1)` and `DeferCleanup(func() { armStubPageReadFailures(0) })` — the mutation's first `find task` read answers `503 {"status":"starting"}` (`StatusError{Code:503, Starting:true}`), the next read and the write succeed. The spec waits for the card to render first, which proves the source cache is warm, so `flagPhaseGuard`'s `Show` read is served from cache and does not consume the armed failure; to keep this true if the cache ever misses, have the stub count consumed page failures and assert the queued read met the 503.
   - drives the flag write on the seeded `Sessionless Fixture Task` card (`.task-card` filtered by title, `.flag-btn` click) and asserts the write **lands** (the card shows the flagged state) and **no** `.toast.error` or `.sync-row-failed` row appears.
   - states in a comment that the harness `/readiness` is hardcoded `{"ready":true}`, so the hold resolves on its first poll — the spec covers read-path classification + hold + re-apply, not a duration.
   - optionally adds a second case arming `armStubWriteFailures(1)` for the write-path `WriteError{Starting:true}` hold-and-land, so both error types are covered end-to-end.
4. **Docs and changelog.** Update `docs/optimistic-writes.md` § Failure and revert: the boot gate is recognised on both the write path's `WriteError.Starting` and the read path's `StatusError.Starting` (the read a mutation performs first), both held until `/readiness` reports ready. Add an `## Unreleased` section at the top of `CHANGELOG.md` above `## v0.156.6` if absent (it has none today), with a bullet starting `- fix: **…**` and a `Change set:` listing (`pkg/queue/queue.go`, `pkg/queue/retry_test.go`, `e2e/harness.go`, `e2e/write_path_test.go`, `docs/optimistic-writes.md`, `CHANGELOG.md`).
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.
- No real subprocess or Claude API calls in tests; an `httptest` server is the only network allowed.
- An ordinary refusal (e.g. `409 approval_required`) must never wait — only the boot answer does.
- The request path must keep answering `202` on enqueue.
- Repo-relative paths only.
- Before finishing, re-run `<verification>` and confirm it passes; walk each requirement against the change.
</constraints>

<verification>
Run `make precommit` — must pass. Also run `go vet -tags e2e ./e2e/` — the new e2e spec must compile (the Playwright suite itself needs Chromium and runs host-side, not in the container).
</verification>
