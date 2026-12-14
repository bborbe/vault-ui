---
status: draft
spec: [045-factory-op-layer-through-vault-api]
created: "2026-12-13T19:10:00Z"
branch: dark-factory/factory-op-layer-through-vault-api
---

# Map a `vaultapi.WriteError` to the route's HTTP status

<summary>
- A vault-api refusal on a synchronous approve or clear now answers its own status instead of a blanket 500.
- A 404 from vault-api surfaces as 404; any other refusal surfaces as that status; a non-vault-api error stays 500.
- The clear route keeps its existing "genuine miss is 404" rule and delegates the rest to the new mapping.
- An internal test pins the mapping through the real clear-failure function.

NOTE FOR HUMAN REVIEWER (repo-state open question): this prompt's scope is the two sites the spec names — the synchronous approve failure (`approveAndQueue` in `pkg/mutations/tasks.go`) and the clear failure (`clearFailure` in the same file). The goal/topic set sites (`pkg/mutations/goals.go`, `pkg/mutations/topics.go`) also hardcode 500 today; the spec does not name them, so they are left unchanged here. If the reviewer wants them mapped too, say so at audit and this prompt's helper applies to them unchanged.
</summary>

<objective>
Add a `writeFailure` helper in `pkg/mutations/tasks.go` that turns a wrapped `vaultapi.WriteError` into an `*HTTPError` carrying vault-api's status and body, and use it for the synchronous approve failure and the clear failure, so a vault-api 404 answers 404 rather than 500.
</objective>

<context>
Read these before making changes.

- `pkg/mutations/tasks.go`:
  - `clearFailure(err error, taskID string) error` maps `pageerr.ErrNotFound` → 404 and everything else → 500.
  - `approveAndQueue(ctx, resolved, set, taskID, currentUser) *HTTPError` returns `newHTTPError(500, approveErr.Error())` when `set.Approve.Execute` fails.
- `pkg/mutations/mutations.go` — `type HTTPError struct { Status int; Detail string }`, `func newHTTPError(status int, detail string) *HTTPError`.
- `pkg/vaultapi/write.go` — `type WriteError struct { Code int; Body string }` with a value-receiver `Error()`.
- `pkg/mutations/read_not_found_internal_test.go` — the existing pattern for asserting `clearFailure` returns an `*HTTPError` with a given status. Mirror its style (package `mutations`, plain `testing`, `stderrors`/`errors` as imported).
- `pkg/handler/api_common.go`, `pkg/pageview/pageview.go` — the established `stderrors.As(err, &typed)` pattern this repo uses to extract a typed error from a bborbe/errors wrap chain.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md`.
</context>

<requirements>
1. In `pkg/mutations/tasks.go`, add:
   ```go
   // writeFailure maps a write error to the response the caller sees: a vault-api
   // refusal carries its own status and body; any other error is a 500.
   func writeFailure(err error) *HTTPError {
       var writeErr vaultapi.WriteError
       if stderrors.As(err, &writeErr) {
           return newHTTPError(writeErr.Code, writeErr.Body)
       }
       return newHTTPError(500, err.Error())
   }
   ```
   `vaultapi` and `stderrors "errors"` are already imported in this file; do not add duplicate imports.

2. Change `clearFailure` so the non-not-found branch delegates to the helper, preserving the existing miss rule:
   ```go
   func clearFailure(err error, taskID string) error {
       if errors.Is(err, pageerr.ErrNotFound) {
           return newHTTPError(404, taskNotFound(taskID))
       }
       return writeFailure(err)
   }
   ```

3. In `approveAndQueue`, replace `return newHTTPError(500, approveErr.Error())` on the `set.Approve.Execute` failure branch with `return writeFailure(approveErr)`. Leave the other error branches in that function unchanged.

4. Add `pkg/mutations/write_error_mapping_internal_test.go` (package `mutations`, plain `testing`). Cover:
   - `writeFailure(vaultapi.WriteError{Code: 404, Body: `{"error":"not_found"}`})` returns an `*HTTPError` with `Status == 404` and `Detail == `{"error":"not_found"}`.
   - `writeFailure(errors.New("disk full"))` returns `*HTTPError` with `Status == 500`.
   - `clearFailure(errors.Wrap(context.Background(), vaultapi.WriteError{Code: 404, Body: "missing"}, "clear"), "Missing")` returns an `*HTTPError` with `Status == 404` — this proves a wrapped `WriteError` traverses the bborbe/errors chain via `stderrors.As`.
   - `clearFailure(pageerr.ErrNotFound, "Missing")` still returns `*HTTPError` with `Status == 404` (existing rule preserved).
   Use `errors` = `github.com/bborbe/errors` for `Wrap`, and `stderrors`/plain type assertions as the existing tests do. This is the boundary test for the mapping: it drives the same function the clear route calls.

5. Do not change any other error branch, and do not touch `pkg/mutations/goals.go` or `pkg/mutations/topics.go`.
</requirements>

<constraints>
- The two declared deltas stand: `approved_at` comes from vault-api's clock; a refusal answers its own status. This prompt delivers the second.
- A non-vault-api error must remain 500 with its own message; do not turn every failure into a vault-api status.
- Do not weaken the existing "genuine miss is 404" rule in `clearFailure`.
- Error idiom is `github.com/bborbe/errors` for wrapping; use `stderrors.As` (stdlib `errors`) to extract the typed `WriteError`, matching the repo's existing extraction pattern.
- Do NOT commit — dark-factory handles git; `.dark-factory.yaml` sets `hideGit: true`, so run no `git` command.
- Do NOT add a `## Unreleased` CHANGELOG entry; the parity prompt owns the changelog.
</constraints>

<verification>
Run `make test` — must exit 0 (the new internal test plus existing `pkg/mutations` tests).
Run `make precommit` — must exit 0.
Run `grep -n 'func writeFailure' pkg/mutations/tasks.go` — must print one line.
</verification>
