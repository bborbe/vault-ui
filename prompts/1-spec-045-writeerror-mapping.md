---
spec: ["045-factory-op-layer-through-vault-api"]
status: draft
created: "2026-12-13T00:00:00Z"
---

<!--
REVIEWER NOTE — READ BEFORE APPROVING.
The spec's "Suggested Decomposition" lists five prompts (approve adapters, set/clear
adapters, error mapping, factory rewiring, evidence). Prompts 1, 2 and 4 of that list
are ALREADY satisfied in the current tree (v0.154.0):
  - approve adapters: pkg/factory/approve_adapter.go (taskApproveAdapter,
    goalApproveAdapter, topicApproveAdapter), wired in pkg/factory/factory.go.
  - set/clear adapters: pkg/entitywrite/entitywrite.go (NewGoalSet, NewTopicSet,
    NewGoalClear, NewTopicClear), wired in pkg/factory/factory.go.
  - their vaultapi.Writer-double tests: pkg/factory/adapter_internal_test.go
    (TestApproveSendsApproverAndOwner, TestSetRefusalsWriteNothing, etc.) — green.
  - CreateOpSet already takes a reader (vaultapiread.PageReader) and a source.
So re-implementing them would regress working code. This prompt set therefore covers
ONLY the genuinely-open acceptance criterion: AC6 (vaultapi.WriteError -> HTTPError),
plus an evidence/changelog pass (prompt 2). See prompt 2 for the AC1/AC3 drift note.
-->

# Map a vault-api write refusal to its own HTTP status

<summary>
- A synchronous approve or clear that vault-api refuses now answers vault-api's own status code instead of a blanket 500.
- A 404 from vault-api surfaces as 404 on the route; a 401/409/502 surfaces as that code; the refusal body is carried through as the detail.
- A transport failure (vault-api unreachable) still answers 500 carrying the transport message — only a genuine vault-api refusal changes status.
- The mapping is one small helper reused by the approve and clear paths, so the two sites cannot drift apart.
- Existing clear behaviour is preserved: a genuinely missing task still answers 404 "Task not found", and a non-refusal, non-miss failure still answers 500.
- Tests pin both directions: a `vaultapi.WriteError{Code:404}` double answers 404 on the todo→planning approve route, and a non-refusal error still answers 500.
- The changelog records the change under the existing Unreleased section.
</summary>

<objective>
Add a `vaultapi.WriteError` → `*HTTPError` mapping in `pkg/mutations` and apply it on the synchronous approve and clear error paths, so a vault-api refusal answers vault-api's own status (404 stays 404, not 500) while transport and storage failures remain 500. This is spec acceptance criterion 6 and intended semantic change #2.
</objective>

<context>
Read `docs/dod.md` for the project's definition of done.

Read these before writing anything:
- `pkg/vaultapi/write.go` — `WriteError` is a value type:
  ```go
  type WriteError struct {
      Code int
      Body string
  }
  func (e WriteError) Error() string { ... }
  ```
  The write client returns it (value, not pointer) on any non-2xx answer. `Error()` embeds `"vault-api write refused: status <code> <body>"`.
- `pkg/mutations/tasks.go` — the two sites to change:
  - `clearFailure(err error, taskID string) error` (near the top of the file): today it maps `errors.Is(err, pageerr.ErrNotFound)` → `newHTTPError(404, taskNotFound(taskID))`, else `newHTTPError(500, err.Error())`. The `errors` here is `github.com/bborbe/errors`; the file already imports `stderrors "errors"` for std.
  - `approveAndQueue(ctx, resolved, set, taskID, currentUser) *HTTPError` (near the bottom): today `return newHTTPError(500, approveErr.Error())` on the `set.Approve.Execute` failure, and `return newHTTPError(500, setErr.Error())` on the follow-up `set.SetField.Execute` failure.
- `pkg/mutations/mutations.go` — `HTTPError{Status int, Detail string}` and `newHTTPError(status int, detail string) *HTTPError` (package-private). The HTTP handler (`pkg/handler/api_mutations.go`) writes `HTTPError.Status` as the response status, so a service-level `*HTTPError.Status` assertion IS the route's status.
- `pkg/mutations/phases.go` — `UpdatePhase(ctx context.Context, kind, vault, itemID string, req api.UpdatePhaseRequest) (api.PhaseUpdateResponse, error)` is the synchronous todo→planning approve route. For `kind:"task"` + `req.Phase:"planning"` on a `phase: todo` row it calls `approveTask` → `approveAndQueue`. This is the route the AC6 test drives.
- `pkg/mutations/clear_failure_internal_test.go` — the existing tests for `clearFailure` (`TestClearFailureKeepsNotFoundForAMissingTask`, `TestClearFailureCarriesTheRealCause`). Extend these; do not delete them.
- `pkg/mutations/service_test.go` — the Ginkgo/Gomega harness. `newHarness()` returns `*harness` with fields `writer *recordingWriter`, `service mutations.Service`, `cfgPtr *vaultconfig.Config` (default `CurrentUser: "fixtureuser"`). `h.writeTodoTask(name, frontmatter)` writes a task to `24 Tasks/<name>.md`. The `Describe("UpdateTaskPhase todo-to-planning")` block (~line 1819) already drives `h.service.UpdatePhase(ctx, "task", "personal", "Inbox", api.UpdatePhaseRequest{Phase: "planning"})`.
- `pkg/mutations/writer_double_test.go` — `recordingWriter.FailWith(err error)` makes every following write return `err`. `vaultapi.WriteError` is imported there already; the harness wires the op set over `recordingWriter` (`opsFactory`), so a `FailWith(vaultapi.WriteError{Code:404})` propagates out of `set.Approve.Execute`/`set.ClearField.Execute`.
- `pkg/api/mutations.go` — `UpdatePhaseRequest{Phase string, Reason *string, GateSuccessor *string, Answers []domain.OpenAnswer}`.

Coding-plugin docs to follow (in-container paths):
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/changelog-guide.md`
</context>

<requirements>
1. Add a helper in a new file `pkg/mutations/writeerror.go` (package `mutations`, BSD license header matching the sibling files):
   ```go
   // writeErrorHTTP maps a vault-api write refusal to the status it carried, so a
   // 404 from a routed write surfaces as 404 rather than a blanket 500. Any other
   // error — a transport failure, a storage error — stays a 500 carrying its own
   // message. The refusal body is kept as the detail so the operator sees why.
   func writeErrorHTTP(err error) *HTTPError {
       var refusal vaultapi.WriteError
       if stderrors.As(err, &refusal) {
           return newHTTPError(refusal.Code, refusal.Body)
       }
       return newHTTPError(500, err.Error())
   }
   ```
   Imports: `stderrors "errors"` and `"github.com/bborbe/vault-ui/pkg/vaultapi"`. `stderrors.As` works because `vaultapi.WriteError` implements `error` on a value receiver and `github.com/bborbe/errors.Wrap` preserves `Unwrap` (the existing `clearFailure` already relies on `errors.Is` through a `Wrap`).

2. In `pkg/mutations/tasks.go`, apply the helper:
   - In `clearFailure`: map a `vaultapi.WriteError` FIRST, before the `pageerr.ErrNotFound` branch, so a vault-api refusal keeps its own status:
     ```go
     func clearFailure(err error, taskID string) error {
         var refusal vaultapi.WriteError
         if stderrors.As(err, &refusal) {
             return newHTTPError(refusal.Code, refusal.Body)
         }
         if errors.Is(err, pageerr.ErrNotFound) {
             return newHTTPError(404, taskNotFound(taskID))
         }
         return newHTTPError(500, err.Error())
     }
     ```
     Do not change the `pageerr.ErrNotFound` → 404 branch or the final 500 branch.
   - In `approveAndQueue`: replace `return newHTTPError(500, approveErr.Error())` with `return writeErrorHTTP(approveErr)`, and replace `return newHTTPError(500, setErr.Error())` (the follow-up `set.SetField.Execute` promotion failure) with `return writeErrorHTTP(setErr)`. Leave every other error site in the function unchanged.
   Do NOT touch the phase `setPhase`/`setStatus` 500 sites in `pkg/mutations/phases.go` — the spec's intended-change #2 names only the approve (`tasks.go`) and clear (`tasks.go`) sites. Keeping the diff to those two sites is the scope.

3. Extend `pkg/mutations/clear_failure_internal_test.go` (package `mutations`, internal) with one case that proves a `WriteError` keeps its status:
   ```go
   func TestClearFailureCarriesAVaultAPIStatus(t *testing.T) {
       httpErr, ok := clearFailure(
           vaultapi.WriteError{Code: 404, Body: "not_found"}, "Some Task",
       ).(*HTTPError)
       if !ok {
           t.Fatal("want an HTTPError")
       }
       if httpErr.Status != 404 {
           t.Fatalf("want vault-api's 404, got %d", httpErr.Status)
       }
       if httpErr.Detail != "not_found" {
           t.Fatalf("want the refusal body as detail, got %q", httpErr.Detail)
       }
   }
   ```
   Add the `"github.com/bborbe/vault-ui/pkg/vaultapi"` import. Keep the two existing tests unchanged (they still pass: `pageerr.ErrNotFound` → 404, a plain non-miss error → 500).

4. Add a service-level spec to the `Describe("UpdateTaskPhase todo-to-planning")` block in `pkg/mutations/service_test.go` that drives the real approve route through the writer double:
   ```go
   It("answers vault-api's status when the approve write is refused", func() {
       h.writeTodoTask("Inbox", "status: next\nphase: todo\nassignee: alice")
       h.writer.FailWith(vaultapi.WriteError{Code: 404, Body: `{"error":"not_found"}`})

       _, err := h.service.UpdatePhase(
           ctx, "task", "personal", "Inbox", api.UpdatePhaseRequest{Phase: "planning"},
       )

       var httpErr *mutations.HTTPError
       Expect(errors.As(err, &httpErr)).To(BeTrue())
       Expect(httpErr.Status).To(Equal(404))
       Expect(httpErr.Detail).To(ContainSubstring("not_found"))
   })
   ```
   `errors`, `vaultapi`, `api` and `mutations` are already imported in `service_test.go`. Confirm the `assignee: alice` owner so `approveOwnerGuard` passes and the request reaches `approveAndQueue`. This is the AC6 "mutation route answers 404, not 500" evidence — the service's `*HTTPError.Status` is the status the handler writes.

5. Add a `fix:` bullet to the EXISTING `## Unreleased` section in `CHANGELOG.md` (it is already present above `## v0.154.0`; append, do not create a second Unreleased). Style per the file's other bullets: one `fix:` entry stating that a vault-api write refusal on the synchronous approve and clear paths now answers vault-api's own status instead of a blanket 500, so a 404 (missing row) surfaces as 404 carrying vault-api's refusal body, while a transport/storage failure still answers 500. Name the change set (`pkg/mutations/writeerror.go`, `pkg/mutations/tasks.go`, their tests, `CHANGELOG.md`) and the Task id `ced153c4-2f95-5874-a2f9-1b1aa9752cfd`.

6. Confirm `make test` and `make precommit` exit 0.
</requirements>

<constraints>
- Copy from spec: a vault-api refusal must answer its own status (a 404 surfaces as 404, not 500); a transport failure (vault-api unreachable) stays a 500 carrying the wrapped transport error. Only a `vaultapi.WriteError` changes the status.
- Copy from spec: no new input surface and no new dependency. This prompt adds one package-private helper in `pkg/mutations`; it does not touch `pkg/vaultapi`, `pkg/ops.go`, or `pkg/factory`.
- Copy from spec: the two intended semantic changes are (1) `approved_at` comes from vault-api's clock (already the case — the approve adapters take no `currentDateTime`), and (2) a vault-api refusal answers its own status (this prompt). Introduce no other behaviour change.
- Existing clear behaviour is preserved: `pageerr.ErrNotFound` → 404 "Task not found", and a non-refusal, non-miss error → 500 carrying its message. The two existing `clear_failure_internal_test.go` tests must still pass unchanged.
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.
</constraints>

<verification>
Run `make test` — must pass.
Run `make precommit` — must pass.

Confirm the mapping's two directions:
- `grep -n "WriteError" pkg/mutations/*.go` shows the helper and both call sites.
- The new `TestClearFailureCarriesAVaultAPIStatus` and the new `service_test.go` spec pass under `make test`.
- A non-refusal error still answers 500 (the existing `TestClearFailureCarriesTheRealCause` stays green).
</verification>
