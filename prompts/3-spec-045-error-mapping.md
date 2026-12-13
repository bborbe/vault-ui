---
spec: ["045-factory-op-layer-through-vault-api"]
status: draft
created: "2026-12-13T19:00:00Z"
---

# Map a vault-api write refusal to its own HTTP status

<summary>
- A vault-api refusal on an approve or a clear now answers its own status instead of a blanket 500.
- A 404 from vault-api surfaces as a 404; a 409 as a 409; anything else keeps today's 500.
- The genuine not-found case on a clear still answers 404 with the task-not-found text.
- A plain (non-vault-api) error keeps today's 500 with its own message.
- A unit test pins the mapping at the service boundary.
</summary>

<objective>
Teach `pkg/mutations` to unwrap a `vaultapi.WriteError` from the approve and clear paths and answer the status it carries. This is the spec's second intended semantic change: today an approve failure is hardcoded 500 and a clear failure maps only `pageerr.ErrNotFound` → 404 else 500; after the approve/set/clear adapters write through vault-api, a refusal carries vault-api's status and must surface as that status.
</objective>

<context>
Read these before making changes.

- `pkg/vaultapi/write.go` — `type WriteError struct { Code int; Body string }`; `func (e WriteError) Error() string` (value receiver). It is returned **by value** from `write()` on any non-2xx.
- `pkg/mutations/tasks.go`:
  - imports already present: `stderrors "errors"` (stdlib), `"github.com/bborbe/errors"` (aliased `errors`), `"github.com/bborbe/vault-ui/pkg/vaultapi"`, `"github.com/bborbe/vault-ui/pkg/pageerr"`. No new import is needed for the helper.
  - `func clearFailure(err error, taskID string) error` (near line 32) — today: `errors.Is(err, pageerr.ErrNotFound)` → 404 `taskNotFound(taskID)`, else 500.
  - `func approveAndQueue(ctx context.Context, resolved vaultconfig.Vault, set vaultui.OpSet, taskID, currentUser string) *HTTPError` (near line 585) — its approve-error branch is today `return newHTTPError(500, approveErr.Error())` (near line 606).
- `pkg/mutations/mutations.go` — `func newHTTPError(status int, detail string) *HTTPError` and `type HTTPError struct { Status int; Detail string }`.
- The repo convention for classifying wrapped errors is `stderrors.As` / `stderrors.Is` (see `pkg/handler/api_common.go`, `pkg/vaultapiread/read.go:38`). `bborbe/errors.Wrap` preserves the chain, so `stderrors.As` finds a wrapped `WriteError` value.
- `pkg/mutations/clear_failure_internal_test.go` — two existing tests, `TestClearFailureKeepsNotFoundForAMissingTask` and `TestClearFailureCarriesTheRealCause`. The second wraps a **plain** `errors.Errorf("vault-api write refused: status 400 unknown_field")` and asserts 500 — it is not a `vaultapi.WriteError`, so it keeps mapping to 500 and MUST stay passing unchanged.
- The spec's first intended semantic change — `approved_at` from vault-api's clock — needs **no code here**: `ApproveTask`/`ApproveGoal`/`ApproveTopic` let vault-api stamp `approved_at`, and `pkg/mutations` never writes it. Do not add an `approved_at` write.
- `github.com/bborbe/vault-cli/mocks` (alias `vcmocks`) provides `ShowOperation` and `TaskApproveOperation` counterfeiter fakes with `ExecuteStub`/`ExecuteReturns`, for the approve test.
</context>

<requirements>
1. Add a helper in `pkg/mutations/tasks.go`:
   ```go
   // writeFailureStatus reports the status a vault-api write refusal carries and
   // whether err is one, so a refusal answers its own status instead of a blanket 500.
   func writeFailureStatus(err error) (int, bool) {
       var we vaultapi.WriteError
       if stderrors.As(err, &we) {
           return we.Code, true
       }
       return 0, false
   }
   ```

2. In `clearFailure`, consult the helper **first**, then the existing not-found branch, then the 500 fallback:
   ```go
   func clearFailure(err error, taskID string) error {
       if code, ok := writeFailureStatus(err); ok {
           return newHTTPError(code, err.Error())
       }
       if errors.Is(err, pageerr.ErrNotFound) {
           return newHTTPError(404, taskNotFound(taskID))
       }
       return newHTTPError(500, err.Error())
   }
   ```
   Keep `taskNotFound(taskID)` as the 404 detail for the genuine-miss branch; keep the vault-api refusal's own `err.Error()` as the detail for the WriteError branch.

3. In `approveAndQueue`'s approve-error branch, map a refusal to its status, else keep 500:
   ```go
   if _, approveErr := set.Approve.Execute(
       ctx, resolved.Path, taskID, resolved.Name, "operator", "", currentUser,
   ); approveErr != nil {
       if code, ok := writeFailureStatus(approveErr); ok {
           return newHTTPError(code, approveErr.Error())
       }
       return newHTTPError(500, approveErr.Error())
   }
   ```
   Change nothing else in `approveAndQueue` (the `next`/`backlog` promotion that follows stays as-is).

4. Add `pkg/mutations/write_failure_mapping_internal_test.go` (package `mutations`, plain `testing`). Imports: `context`, `testing`, `stderrors "errors"`, `"github.com/bborbe/errors"`, `vaultui "github.com/bborbe/vault-ui/pkg"`, `"github.com/bborbe/vault-ui/pkg/vaultapi"`, `"github.com/bborbe/vault-ui/pkg/vaultconfig"`, `"github.com/bborbe/vault-ui/pkg/pageerr"`, `vcmocks "github.com/bborbe/vault-cli/mocks"`, `"github.com/bborbe/vault-cli/pkg/ops"`. Write:
   - `TestClearFailureMapsWriteError` — a table over `clearFailure(err, "Task X")`:
     - `errors.Wrap(context.Background(), vaultapi.WriteError{Code: 404, Body: "not found"}, "clear")` → `*HTTPError` with `Status == 404`;
     - `vaultapi.WriteError{Code: 409}` → `Status == 409`;
     - `pageerr.ErrNotFound` → `Status == 404` and `Detail == "Task not found: Task X"`;
     - `stderrors.New("disk full")` → `Status == 500`.
   - `TestApproveAndQueueMapsWriteError` — build a `vaultui.OpSet{Show: show, Approve: approve}` with:
     - `show := &vcmocks.ShowOperation{}` whose `ExecuteStub = func(_ context.Context, _, _, _ string) (ops.TaskDetail, error) { return ops.TaskDetail{}, stderrors.New("read skipped") }` so the status-promotion branch is skipped (status stays "");
     - `approve := &vcmocks.TaskApproveOperation{}` whose `ExecuteReturns(ops.MutationResult{}, errors.Wrap(context.Background(), vaultapi.WriteError{Code: 404}, "approve"))` — then `approveAndQueue(context.Background(), vaultconfig.Vault{}, set, "Task X", "")` returns an `*HTTPError` with `Status == 404`;
     - a second sub-case where `approve.ExecuteReturns(ops.MutationResult{}, stderrors.New("boom"))` → `Status == 500`.
   Use `context.Background()` at the test boundary only; the production helpers thread the caller's `ctx`.
</requirements>

<constraints>
- Only the approve and clear error mapping changes; do not alter any other route's status mapping.
- Do NOT edit `pkg/ops.go`, `pkg/vaultapi`, or `pkg/factory` in this prompt.
- Do NOT add an `approved_at` write — vault-api stamps it (the spec's first intended change needs no code here).
- A vault-api refusal's `err.Error()` is the HTTP detail for the mapped branch; do not rewrite it to `taskNotFound`.
- Do NOT remove or weaken `TestClearFailureKeepsNotFoundForAMissingTask` / `TestClearFailureCarriesTheRealCause`; both must still pass.
- `.dark-factory.yaml` sets `hideGit: true` — never run a `git` command.
- Do NOT commit — dark-factory handles git.
- If `writeFailureStatus` already exists and both call sites already map, verify and do NOT rewrite working code.
</constraints>

<verification>
Run `go test ./pkg/mutations/... -run 'TestClearFailure|TestApproveAndQueueMapsWriteError' -v` — must exit 0 and print every matched test as PASS.
Run `go build ./...` — must succeed.
Run `grep -n 'writeFailureStatus' pkg/mutations/tasks.go` — must show the definition and both call sites (at least three lines).
</verification>
