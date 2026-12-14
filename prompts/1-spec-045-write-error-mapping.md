---
status: draft
spec: [045-factory-op-layer-through-vault-api]
created: "2026-12-13T23:10:00Z"
branch: dark-factory/factory-op-layer-through-vault-api
---

# Surface a vault-api refusal's own status on the write-error paths

<summary>
- When vault-api refuses a routed write, the mutation route answers vault-api's own HTTP status instead of a hardcoded 500.
- A vault-api 404 (a route or row it cannot resolve) surfaces as 404, carrying vault-api's own refusal body.
- A non-vault-api failure keeps today's mapping: a genuine missing row is still 404, everything else still 500.
- The change is one small helper consulted by the approve and clear error paths; no other status code changes.
- New tests lock the 404-for-vault-api-refusal and prove the existing fallbacks are untouched.
- The change is recorded under a fresh `## Unreleased` changelog section.
</summary>

<objective>
Make the synchronous mutation write-error paths in `pkg/mutations` honour a `vaultapi.WriteError`'s status, so a vault-api refusal answers its own status (a 404 surfaces as 404 rather than a blanket 500) without changing the existing not-found and generic-error fallbacks. This is the only intended behaviour change of the spec's write-layer rewire.
</objective>

<context>
Read these before changing anything.

- `pkg/vaultapi/write.go` — `WriteError` is `type WriteError struct { Code int; Body string }` with `func (e WriteError) Error() string` (value receiver). `writeInto` returns it on any non-2xx; `Code` is vault-api's HTTP status and `Body` is vault-api's own error text. It is returned directly (not wrapped) by the client, but callers above it wrap with `errors.Wrap`, so use `errors.As` to find it.
- `pkg/mutations/tasks.go` — `clearFailure(err error, taskID string) error` (currently `errors.Is(err, pageerr.ErrNotFound)` → 404 with `taskNotFound(taskID)`, else 500) and `approveAndQueue(...) *HTTPError` (the `set.Approve.Execute` error and the follow-up `set.SetField.Execute` error each `return newHTTPError(500, …)` today). These are the two sites the spec names (`tasks.go:33` and the approve block in `tasks.go`). The file already imports `github.com/bborbe/errors`, `github.com/bborbe/vault-ui/pkg/pageerr` and `github.com/bborbe/vault-ui/pkg/vaultapi`.
- `pkg/mutations/mutations.go` — `type HTTPError struct { Status int; Detail string }` and `newHTTPError(status int, detail string) *HTTPError`. `failureReason` already uses `errors.As(err, &httpErr)` with `github.com/bborbe/errors`, so the `As` idiom is established in this package.
- `pkg/mutations/clear_failure_internal_test.go` — the existing `clearFailure` specs (package `mutations`, standard `testing`). Match this style for the new internal unit tests; keep these two tests passing unchanged.
- `pkg/mutations/writer_double_test.go` — the Ginkgo suite's `recordingWriter` double. `FailWith(err error)` makes every following write return `err` and change nothing; the `approve`/`patch`/`deleteField` helpers all return `w.fail` when set. The suite lives in package `mutations_test`; its entry point is `TestMutations` in `mutations_suite_test.go`.
- `pkg/mutations/service_test.go` — `httpStatus(err error) int` extracts the `*mutations.HTTPError` status from a mutation error (returns 0 otherwise); `(h *harness) writeTodoTask(name, frontmatter string)` writes a todo task. The spec `It("approves a todo task before failing on the unavailable starter")` in the `RunTask` Describe block is the proven pattern for reaching `approveAndQueue` through `h.service.RunTask`.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md` — the `github.com/bborbe/errors` `As`/`Is`/`Wrap` idiom; never `fmt.Errorf`, never `context.Background()` inside `pkg/`.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md` — Ginkgo/Gomega suite conventions and the standard-`testing` internal-test style.
- `/home/node/.claude/plugins/marketplaces/coding/docs/changelog-guide.md` — `## Unreleased` rules, required `- fix:` prefix, one bullet per logical change.

The spec's intended change, verbatim: "an approve failure is hardcoded 500 (`tasks.go:606`) and a clear failure maps `storage.ErrNotFound` → 404 else 500 (`tasks.go:33`). After the rewiring a `vaultapi.WriteError` carries vault-api's status, so a 404 surfaces as 404 rather than 500."
</context>

<requirements>
1. In `pkg/mutations/tasks.go` (package `mutations`) add one helper:
   ```go
   // writeRefusal maps a vault-api write refusal to the HTTPError carrying
   // vault-api's own status and body, so a 404 surfaces as 404 rather than a
   // blanket 500. Any other error returns nil and is left to the caller's own
   // mapping.
   func writeRefusal(err error) *HTTPError {
       var writeErr vaultapi.WriteError
       if errors.As(err, &writeErr) {
           return newHTTPError(writeErr.Code, writeErr.Body)
       }
       return nil
   }
   ```
   Use the `github.com/bborbe/errors` `As` already imported in the file (`func As(err error, target any) bool`). `WriteError` has a value `Error()` receiver, so `errors.As(err, &writeErr)` with `writeErr vaultapi.WriteError` is correct.

2. Change `clearFailure` to consult `writeRefusal` first, then keep the existing fallbacks byte-for-byte:
   ```go
   func clearFailure(err error, taskID string) error {
       if refusal := writeRefusal(err); refusal != nil {
           return refusal
       }
       if errors.Is(err, pageerr.ErrNotFound) {
           return newHTTPError(404, taskNotFound(taskID))
       }
       return newHTTPError(500, err.Error())
   }
   ```
   Do not change `taskNotFound` or the 500 detail text.

3. Change the two error returns in `approveAndQueue` so each consults `writeRefusal` before falling back to 500. The approve block becomes:
   ```go
   if _, approveErr := set.Approve.Execute(
       ctx, resolved.Path, taskID, resolved.Name, "operator", "", currentUser,
   ); approveErr != nil {
       if refusal := writeRefusal(approveErr); refusal != nil {
           return refusal
       }
       return newHTTPError(500, approveErr.Error())
   }
   ```
   Apply the same `writeRefusal`-then-500 shape to the `set.SetField.Execute(...)` error block below it. Do not change any other status code in the function, and do not touch the queued-write `write_failed` frame path or `failureReason`.

4. Add `pkg/mutations/write_refusal_internal_test.go` (package `mutations`, standard `testing`, matching `clear_failure_internal_test.go`) with four tests:
   - `TestWriteRefusalMapsVaultAPIStatus`: `writeRefusal(vaultapi.WriteError{Code: 404, Body: "not_found"})` is a non-nil `*HTTPError` with `Status == 404` and `Detail == "not_found"`.
   - `TestWriteRefusalFindsAWrappedRefusal`: `writeRefusal(errors.Wrap(context.Background(), vaultapi.WriteError{Code: 409, Body: "conflict"}, "write"))` is non-nil with `Status == 409` and `Detail == "conflict"`.
   - `TestWriteRefusalIgnoresOtherErrors`: `writeRefusal(errors.Errorf(context.Background(), "boom"))` returns nil.
   - `TestClearFailureCarriesVaultAPIStatus`: `clearFailure(vaultapi.WriteError{Code: 404, Body: "not_found"}, "Some Task")` is a `*HTTPError` with `Status == 404` (not 500) and `Detail == "not_found"`.

5. Add one Ginkgo spec in `pkg/mutations/writer_double_test.go` (package `mutations_test`) that proves the route answers vault-api's status. Model it on the existing `It("approves a todo task before failing on the unavailable starter")` spec so it reaches `approveAndQueue` through the real service path:
   ```go
   It("answers vault-api's own status for an approve refusal", func() {
       h.writer.FailWith(vaultapi.WriteError{Code: 404, Body: `{"error":"not_found"}`})
       h.writeTodoTask("Inbox404", "status: next\nphase: todo\nlauncher: missing-launcher")
       _, err := h.service.RunTask(ctx, "personal", "Inbox404")
       Expect(httpStatus(err)).To(Equal(404))
   })
   ```
   Use the existing `(h *harness) writeTodoTask(name, frontmatter string)` helper — do not add a `path/filepath` import to this file — and call `RunTask` with the same name you wrote. Place it inside the existing `Describe("the writer double", …)` block (or a sibling `Describe` in the same file) where `h`, `ctx`, `writeTodoTask` and `httpStatus` are in scope. Before the fix this path returns 500; after it returns 404. Do not weaken any existing assertion.

6. Add a `## Unreleased` section at the top of `CHANGELOG.md`, immediately after the introductory paragraph and above `## v0.156.1`, with one `- fix:` bullet. Describe what changed: a vault-api write refusal now answers vault-api's own status (e.g. a 404 instead of a 500) on the mutation write-error paths, carrying vault-api's refusal body, while a non-`WriteError` failure keeps today's 404-for-missing-row / 500-otherwise mapping. Name the files changed (`pkg/mutations/tasks.go`, `pkg/mutations/write_refusal_internal_test.go`, `pkg/mutations/writer_double_test.go`, `CHANGELOG.md`). Follow `changelog-guide.md` (prefix required, one bullet per logical change).
</requirements>

<constraints>
- No new input surface; the mapping only re-reads an error the route already produced.
- Keep `clearFailure`'s existing not-found mapping: a genuine `pageerr.ErrNotFound` still answers 404 with the `"Task not found: <id>"` detail.
- Keep the generic fallback: any non-`WriteError`, non-not-found error still answers 500 with its own message.
- Do not change the queued-write `write_failed` frame path or `failureReason`; this prompt only changes the synchronous status mapping.
- Do not remove or weaken any existing assertion about operation semantics; the only test edits are the new tests above.
- Follow the existing error idiom (`github.com/bborbe/errors`), never `fmt.Errorf`, never a bare `return err`.
- Every exported identifier needs a GoDoc comment starting with its name.
- Do NOT commit — dark-factory handles git.
- This change is not yet released, so the `## Unreleased` entry is required.
</constraints>

<verification>
Run `go test ./pkg/mutations/ -run 'WriteRefusal|ClearFailure' -v` — must exit 0 and show the 404 mapping for a `WriteError` plus the unchanged not-found and generic fallbacks.
Run `go test ./pkg/mutations/ -run TestMutations -ginkgo.focus='approve refusal' -v` — must exit 0 and show `httpStatus(err)` equal to 404.
Run `grep -n '^## Unreleased' CHANGELOG.md` — must print at least one line.
Run `go build ./pkg/mutations/...` — must succeed.
</verification>
