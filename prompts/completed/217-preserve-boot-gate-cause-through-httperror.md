---
status: completed
summary: Added a cause and Unwrap to HTTPError, converted all 45 error-text 500 sites to newHTTPErrorFrom, added unit and wiring specs, and updated docs and changelog.
execution_id: vault-ui-write-hold2-exec-217-preserve-boot-gate-cause-through-httperror
dark-factory-version: v0.201.3
created: "2026-12-14T18:40:00Z"
queued: "2026-12-14T17:55:18Z"
started: "2026-12-14T17:55:21Z"
completed: "2026-12-14T18:04:09Z"
branch: dark-factory/217-preserve-boot-gate-cause-through-httperror
---

# Preserve the boot-gate error through the HTTPError flattening

<summary>
- A write that meets vault-api's boot gate on its first read is now held instead of failed, end to end.
- The mutation layer no longer discards the underlying error when it wraps one for an HTTP response.
- The write queue can still recognise vault-api's boot answer after that wrapping.
- The e2e hold specs are left intact and expected to pass when the operator runs them host-side; the new in-container unit spec proves the classification through the wrapped error.
- Ordinary refusals are unchanged: same status, same detail text, never retried.
</summary>

<objective>
The e2e hold specs fail because the mutation write closures flatten every ops error into `newHTTPError(500, setErr.Error())` — an `*HTTPError` carrying only `Detail`. `queue.isStarting` never sees the `vaultapi.StatusError{Code:503, Starting:true}` (or `WriteError.Starting`), so the hold branch never runs. Keep the cause reachable through `HTTPError` so the classification works on the real error chain.
</objective>

<context>
Read `docs/optimistic-writes.md` § Failure and revert before writing code.

Coding guides in the container at `/home/node/.claude/plugins/marketplaces/coding/docs/`: `go-error-wrapping-guide.md` (errors.Wrapf / sentinel) and `go-testing-guide.md` (internal vs external test package). `docs/release-process.md` explains why `make e2e` is the operator's host-side pre-merge gate.

- `pkg/mutations/mutations.go` — `HTTPError{Status int; Detail string}` (implements `error` on the pointer receiver), `newHTTPError(status int, detail string) *HTTPError`. There are ~45 call sites of the form `newHTTPError(500, X.Error())` across `pkg/mutations/*.go`, including the write closures (`UpdateFlag`, `SetField`/`ClearField` writes, goals, topics).
- `pkg/queue/queue.go` — `isStarting(err error) bool` (checks `vaultapi.IsStarting(err)` — `StatusError.Starting` — then `vaultapi.WriteError.Starting`), `IsTransient`, `applyOne`'s hold branch `if err != nil && isStarting(err) && write.Ready != nil`.
- `pkg/mutations/mutations.go` `enqueueWrite` wraps the write closure's error with `errors.Wrapf(ctx, err, "apply %s write %s in vault %s", …)`.
- `pkg/vaultapi/client.go` — `StatusError{Code, Starting}` and `IsStarting(err) bool` (`stderrors.As` on `StatusError`).
- The failing e2e spec (on this branch): `e2e/write_path_test.go` `Scenario: a write held at the boot gate still lands` — its failure message is `Write failed: find task: status 503`, i.e. the `HTTPError.Detail` text, proving the `StatusError` was flattened before the queue saw it.
- `pkg/mutations` imports `pkg/queue` — `pkg/queue` must NOT import `pkg/mutations` (cycle). The cause must stay reachable via the standard `errors.As` chain (`Unwrap`), which `queue.isStarting` already walks.
</context>

<requirements>
1. **Give `HTTPError` an optional cause and an `Unwrap`.** In `pkg/mutations/mutations.go`:
   - add an unexported `cause error` field to `HTTPError`;
   - add `func (e *HTTPError) Unwrap() error { return e.cause }`;
   - add a nil-safe constructor:
     ```go
     func newHTTPErrorFrom(err error) *HTTPError {
     	if err == nil {
     		return nil
     	}
     	return &HTTPError{Status: 500, Detail: err.Error(), cause: err}
     }
     ```
   The exported fields and `Error()` stay exactly as they are.
2. **Replace the flattening in the write closures with `newHTTPErrorFrom`.** Every `newHTTPError(500, X.Error())` call site in `pkg/mutations/*.go` becomes `newHTTPErrorFrom(X)` — same `Status` (500), same `Detail` (`X.Error()`), plus the cause. There are 45 such sites (18 in `tasks.go`, 11 each in `goals.go` and `topics.go`, 2 each in `mutations.go` and `phases.go`, 1 in `maintenance.go`); convert all 45, including the non-closure 500 sites (`clearFailure`, `RunTask`'s SetField errors, `ReloadConfig`). The one non-500 error-text site (`newHTTPError(400, resolveErr.Error())` in `tasks.go`) and every literal-string site (`newHTTPError(500, unknownVault(vault))`, etc.) keep `newHTTPError`. Do not change any other `newHTTPError` call.
3. **Unit specs in `pkg/mutations`** (Ginkgo/Gomega in a new internal sibling file, e.g. `pkg/mutations/http_error_internal_test.go`, `package mutations`, following `flagguard_internal_test.go`'s Ginkgo style rather than the stdlib `testing.T` in `failure_reason_internal_test.go`):
   - Build the production chain: `cause := errors.Wrapf(ctx, vaultapi.StatusError{Code: 503, Starting: true}, "find task")`; `httpErr := newHTTPErrorFrom(cause)`; `wrapped := errors.Wrapf(ctx, httpErr, "apply task write")`. Assert `queue.IsTransient(wrapped)` is true and `httpErr.Detail == cause.Error()`.
   - The same chain with `vaultapi.WriteError{Code: 503, Starting: true}` is transient (the PATCH-path branch of `queue.isStarting`).
   - `newHTTPErrorFrom(stderrors.New("boom"))` is NOT transient (`queue.IsTransient` false); `newHTTPErrorFrom(nil)` returns nil.
   - Assert `var statusErr vaultapi.StatusError; Expect(stderrors.As(wrapped, &statusErr)).To(BeTrue())` finds the cause. Note `errors.Wrapf` is `github.com/bborbe/errors.Wrapf(ctx, err, ...)` and stdlib errors is imported as `stderrors`.
4. **Do not modify or weaken the e2e hold specs.** `e2e/write_path_test.go` `Scenario: a write held at the boot gate still lands` — both `It`s (the read-path and the PATCH-path) — is the regression guard for this change; leave the spec and `e2e/harness.go` untouched. Do NOT run `make e2e` in the container: it needs Chromium and binds its own ports, so it is the operator's host-side pre-merge gate (`docs/release-process.md`). The in-container verification for this fix is `make precommit` (requirement 3's unit spec).
   - **Also add a container-runnable wiring spec** for a converted write closure: drive a real queued write through the fake-queue pattern in `pkg/mutations/readiness_test.go` (`newServiceWithQueue` captures the `queue.Write` via `writeQueue.EnqueueArgsForCall(0)`), make the write closure's operation return `errors.Wrap(ctx, vaultapi.StatusError{Code: 503, Starting: true}, "find task")`, call the captured `write.Apply(ctx)`, and assert the returned error satisfies `queue.IsTransient(err)` is true and is an `*HTTPError` with `Status == 500` and the original detail text.
5. **Docs and changelog.** Update `docs/optimistic-writes.md` § Failure and revert with one line: the mutation layer preserves the underlying error as the `HTTPError` cause, so the queue still classifies the boot answer after the wrap. Add a `CHANGELOG.md` bullet under `## Unreleased` (create the heading above the newest version if absent) starting `- fix: **…**` with a `Change set:` listing (`pkg/mutations/mutations.go`, `pkg/mutations/…_test.go`, `docs/optimistic-writes.md`, `CHANGELOG.md`).
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.
- No real subprocess or Claude API calls in tests; `httptest` is the only network.
- An ordinary refusal must never wait — only the boot answer does.
- The HTTP response for every `newHTTPError` site must be unchanged: same status, same `detail` text.
- Repo-relative paths only.
- Before finishing, re-run `<verification>` and confirm it passes; walk each requirement against the change.
</constraints>

<verification>
Run `make precommit` — must pass. Do NOT run `make e2e`: it needs Chromium and binds its own ports, so it is the operator's host-side pre-merge gate (`docs/release-process.md`), not a container step.
</verification>
