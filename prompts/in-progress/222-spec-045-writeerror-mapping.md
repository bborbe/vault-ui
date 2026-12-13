---
status: approved
spec: [045-factory-op-layer-through-vault-api]
created: "2026-12-12T13:10:00Z"
queued: "2026-12-12T12:29:19Z"
branch: dark-factory/factory-op-layer-through-vault-api
task: ced153c4-2f95-5874-a2f9-1b1aa9752cfd
---

# Map a vault-api write refusal to its own HTTP status

<summary>
- When vault-api refuses a board write, the board now answers vault-api's status instead of a blanket 500.
- An approve that vault-api answers 404 with now surfaces as 404 to the caller, not 500.
- A clear that vault-api refuses carries vault-api's status too, ahead of the storage-not-found heuristic.
- A transport failure (vault-api unreachable) still surfaces as 500.
- A local storage failure that is not a vault-api refusal keeps its existing 500 mapping.
- A handler-level test drives a synchronous approve against a writer double that refuses with 404 and asserts the route answers 404.
- No operation semantics change; only the error-to-status mapping.
</summary>

<objective>
Make `pkg/mutations` map a `vaultapi.WriteError` to an `*HTTPError` carrying vault-api's status, so a vault-api refusal on an approve or clear answers its own status (a 404 as 404) instead of the hardcoded 500, while transport and local failures keep their current mapping.
</objective>

<context>
Read `docs/dod.md` for the project's definition of done.

Read these before writing anything:
- `pkg/vaultapi/write.go` — `WriteError{Code int, Body string}` implements `error`; its `Error()` text is `vault-api write refused: status <code> <body>`. It is returned by value from `client.write` for any non-2xx.
- `pkg/mutations/mutations.go` — `HTTPError{Status int, Detail string}`, `newHTTPError(status int, detail string) *HTTPError`. Already imports `github.com/bborbe/errors` (as `errors`) and `github.com/bborbe/vault-ui/pkg/vaultapi`.
- `pkg/mutations/tasks.go` — `approveAndQueue` currently does `return newHTTPError(500, approveErr.Error())` on an approve error; `clearFailure(err, taskID)` currently maps `storage.ErrNotFound` → 404 else 500. `tasks.go` already imports `"github.com/bborbe/errors"` (as `errors`), `stderrors "errors"`, and `"github.com/bborbe/vault-ui/pkg/vaultapi"`.
- `pkg/mutations/service_test.go` — the harness: `newHarness()`, `h.writer` (a `recordingWriter` with `FailWith(err error)`), `h.writeTodoTask(name, frontmatter)`, `h.service.RunTask(ctx, vault, taskID)`, and `httpStatus(err error) int` (uses `errors.As` to read `*mutations.HTTPError.Status`). The harness's `opsFactory` builds a real vault-cli approve over the `recordingWriter`-backed storage wrapper, so a failing writer propagates a wrapped `WriteError` through the approve. `RunTask` approves a todo task synchronously before starting a session, so the resulting `*HTTPError` is observable as a returned error.
- `pkg/mutations/writer_double_test.go` — the `recordingWriter` double and its `FailWith` method.
- `github.com/bborbe/errors` — provides `As(err error, target any) bool` and `Is(err, target error) bool`.

Failure modes from the spec this prompt implements:
- vault-api returns non-2xx on a routed write → `vaultapi.WriteError` carrying vault-api's body; `pkg/mutations` maps it to an `*HTTPError` with the matching status.
- vault-api is unreachable → wrapped transport error → 500 (unchanged).
- a route is renamed in a newer vault-api → 404 surfaces as 404 carrying vault-api's body.

Coding-plugin docs to follow (in-container paths):
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-json-error-handler-guide.md`
</context>

<requirements>
1. Add a small shared helper in `pkg/mutations/mutations.go` (e.g. `writeErrorStatus(err error) (int, bool)`) that uses `errors.As` to detect a `vaultapi.WriteError` in the error chain:
   ```go
   func writeErrorStatus(err error) (int, bool) {
       var writeErr vaultapi.WriteError
       if errors.As(err, &writeErr) {
           return writeErr.Code, true
       }
       return 0, false
   }
   ```
   `errors` is `github.com/bborbe/errors` and `vaultapi` is already imported in `mutations.go`; no new import is needed.

2. In `pkg/mutations/tasks.go`'s `approveAndQueue`, replace the hardcoded `newHTTPError(500, approveErr.Error())` with:
   - If `writeErrorStatus(approveErr)` reports true → `newHTTPError(code, approveErr.Error())` (vault-api's status and body win).
   - Otherwise → `newHTTPError(500, approveErr.Error())` (unchanged for transport/local failures).

3. In `pkg/mutations/tasks.go`'s `clearFailure`, check the write-error mapping BEFORE the `storage.ErrNotFound` check:
   - If `writeErrorStatus(err)` reports true → `newHTTPError(code, err.Error())` (vault-api's status and body win).
   - Else if `errors.Is(err, storage.ErrNotFound)` → `newHTTPError(404, taskNotFound(taskID))` (unchanged).
   - Else → `newHTTPError(500, err.Error())` (unchanged).

4. Add a handler-level test in `pkg/mutations/service_test.go` (Ginkgo/Gomega, package `mutations_test`) that proves the mapping end-to-end on the synchronous approve path. Add a new `Describe` block; reuse the existing harness and `httpStatus` helper. Cover:
   - `h.writeTodoTask("Inbox", "status: next\nphase: todo")`.
   - `h.writer.FailWith(vaultapi.WriteError{Code: 404, Body: `{"error":"not_found"}`})`.
   - `_, err := h.service.RunTask(ctx, "personal", "Inbox")`.
   - Assert `httpStatus(err) == 404` (NOT 500). This is the acceptance criterion's status assertion.
   - A second case: `h.writer.FailWith(vaultapi.WriteError{Code: 502, Body: `{"error":"git_rest_failed"}`})` → `httpStatus(err) == 502`.
   - A third case: `h.writer.FailWith(errors.New("disk full"))` → `httpStatus(err) == 500`, proving the transport/local path is unchanged.
   Build a fresh harness per case (a new `h` in each `It`) so the fail mode does not leak between specs.

5. Do not change the approve or clear operation semantics, the write queue, or the `write_failed` frame contract. The queued paths (`UpdatePhase`/`ClearTaskSession`) still publish their `write_failed` frame from `failureReason`; this prompt only changes which `*HTTPError` status is constructed. The goal/topic clear call sites are also queued writes whose `*HTTPError` status is reduced to `failureReason`'s Detail (never an HTTP answer), so they are out of scope here.
</requirements>

<constraints>
- Copy from spec: this is one of the two intended semantic changes. Today an approve failure is hardcoded 500 and a clear failure maps `storage.ErrNotFound` → 404 else 500; after this change a `vaultapi.WriteError` carries vault-api's status, so a 404 surfaces as 404 rather than 500. This is intended, not a regression.
- Copy from spec: vault-api is unreachable → wrapped transport error → 500; a local storage failure that is not a vault-api refusal → 500.
- Copy from spec: semantic parity of the operation behaviour is unchanged; only the error-to-status mapping changes.
- Copy from spec: no new dependency; do not change `pkg/ops.go` or the vault-api client.
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.
</constraints>

<verification>
Run `make test` — must pass.
Run `make precommit` — must pass.

Before finishing, re-run both and confirm they pass; walk the acceptance criterion "a `vaultapi.Writer` double returning `vaultapi.WriteError{Code: 404}` makes the mutation route answer 404, not 500" against the new `RunTask` test's status assertion, plus the 502 and plain-error 500 cases.
</verification>
