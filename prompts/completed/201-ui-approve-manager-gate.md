---
status: completed
summary: Wired the vault-cli manager resolver into the board's approval path so board approvals obey require_manager_on_approve and record manager_at_approval, with package, service, and factory wiring tests plus docs.
execution_id: vault-ui-approve-gate-exec-201-ui-approve-manager-gate
dark-factory-version: v0.199.12
created: "2026-12-05T02:05:00Z"
queued: "2026-12-05T01:42:48Z"
started: "2026-12-05T01:43:43Z"
completed: "2026-12-05T01:49:38Z"
pr-url: https://github.com/bborbe/vault-ui/pull/310
branch: dark-factory/201-ui-approve-manager-gate
---

# Enforce the manager gate on the board's approve path

<summary>
- Approving a task from the board now obeys the same manager requirement as the command line
- A task dragged to Planning is refused, and nothing is written, when its goal (or the manager recorded on the task) resolves no live manager
- A task whose subject resolves a live manager is approved and records which manager authorised it
- The gate stays off when the config key is off, so existing vaults are unchanged
- The refusal surfaces through the board's existing error path
</summary>

<objective>
Close the bypass that let approvals land from the board with no `manager_at_approval`: the board's approve operation is built with a `nil` manager resolver, so `require_manager_on_approve` never runs. Wire the same resolver the CLI uses, so a board approval is refused exactly when a CLI approval would be.
</objective>

<context>
Read `docs/dod.md` (the project Definition of Done), `docs/optimistic-writes.md` (the write-queue and `write_failed` path this change rides on), and the coding plugin's `go-factory-pattern.md`, `go-error-wrapping-guide.md`, and `go-testing-guide.md`. There is no `CLAUDE.md` in this repo — it is gitignored.

The writer path:
- `pkg/handler/router.go` — `PATCH /api/tasks/{task_id}/phase` and `POST /api/tasks/{task_id}/run`; both reach the same approve call.
- `pkg/mutations/phases.go` — a task phase move to `planning` calls `s.approveTask(...)`.
- `pkg/mutations/tasks.go` — `approveAndQueue` calls `set.Approve.Execute(ctx, resolved.Path, taskID, resolved.Name, "operator", "", currentUser)`.
- `pkg/factory/factory.go` — `CreateOpSet` builds `Approve: ops.NewTaskApproveOperation(taskStore, currentDateTime, nil)`; the third argument is the manager resolver.
- `pkg/factory/mutations.go` — `mutationOpsFactory` and `vaultOpsFactory` build the OpSet; `CreateMutationService` receives the `config.Loader` and sets `Ops: mutationOpsFactory` (line 121).
- `pkg/factory/cleanup.go` — `cleanupOpsFor` is the second `vaultOpsFactory` caller.
- `main.go` — `execute(ctx)` builds `loader := factory.CreateConfigLoader("")` and calls `factory.CreateAPIHandler(...)`.

The CLI reference lives in the module cache, at
`$(go env GOMODCACHE)/github.com/bborbe/vault-cli@v0.203.1/pkg/cli/cli.go` (`managerResolverForApprove`):

```go
requireManager, _ := (*configLoader).RequireManagerOnApprove(ctx)
if !requireManager {
	return nil
}
script, _ := (*configLoader).ManagerResolverScript(ctx)
return ops.NewScriptManagerResolver(script)
```

`ops.NewTaskApproveOperation` writes `manager_at_approval` only when its resolver is non-nil; with a nil resolver it writes `approved_by`, `approved_at` and `phase: planning` and silently skips the gate. The resolver shells out to `script --goal <subject> --vault <path> --json` and reads `{"manager": "<name>"}` from stdout; vault-cli bounds each call at 30 s (`managerResolverTimeout`), so a board approval cannot hang forever, but a slow script blocks that vault's write queue.
</context>

<requirements>
1. Add `pkg/managerresolver/managerresolver.go` (standard 3-line BSD-2-Clause header, as every file in the repo) with `Provider` (`For(ctx context.Context) ops.ManagerResolver`) and `New(loader config.Loader) Provider`. `For` returns `nil` when `loader.RequireManagerOnApprove(ctx)` is false, otherwise `ops.NewScriptManagerResolver(script)` from `loader.ManagerResolverScript(ctx)`. Log each ignored error with `glog.Warningf` and state the resulting behaviour in the package doc comment: a `RequireManagerOnApprove` error leaves the gate off (fail-open, matching the CLI); a `ManagerResolverScript` error passes an empty path, which `NewScriptManagerResolver` resolves to its own default-script lookup. Keep the config branch here, not in a `Create*` factory (`docs/dod.md`: factory `Create*` functions contain no business logic).
1b. Add `pkg/managerresolver/managerresolver_test.go` (external `managerresolver_test` package; Ginkgo with a `managerresolver_suite_test.go` `RunSpecs` bootstrap, matching the repo's other packages; if you keep plain `testing.T` like `pkg/events/hub_test.go`, do not use `t.Run` table loops — `go-testing/no-stdlib-table-tests` is a MUST rule) with a `mocks.Loader` fake (`github.com/bborbe/vault-cli/mocks`) covering `For`: gate off → `nil`; gate on → a non-nil `ops.ManagerResolver`; a `RequireManagerOnApprove` error leaves the gate off (nil); a `ManagerResolverScript` error still returns a non-nil resolver carrying an empty script path, which falls back to `NewScriptManagerResolver`'s default lookup. Add the contract case: `mocks.Loader.RequireManagerOnApproveReturns(true, nil)` and `mocks.Loader.ManagerResolverScriptReturns(scriptPath, nil)` where `scriptPath` is a temp executable (`#!/bin/sh` + `echo '{"manager":"Goal Manager"}'`), then call `provider.For(ctx).LiveManagerForGoal(ctx, "GoalOne", vaultDir)` and assert `"Goal Manager"` — this proves the configured script path reaches `ops.NewScriptManagerResolver`, not merely that the result is non-nil. `docs/dod.md` requires ≥80% coverage for new code, and requirements 7-8 pass a fake resolver straight to the op, so nothing else exercises `For`.
2. Add a `managerResolver ops.ManagerResolver` parameter to `CreateOpSet` in `pkg/factory/factory.go` (last, after `launcherFactory`) and pass it to `ops.NewTaskApproveOperation(taskStore, currentDateTime, managerResolver)`.
3. Thread the resolver through every `vaultOpsFactory` call site: add the parameter to `vaultOpsFactory` and to `mutationOpsFactory` in `pkg/factory/mutations.go`; in `pkg/factory/cleanup.go` pass `nil` from `cleanupOpsFor`, because the cleanup sweep never approves and must not read the gate config. Add a `managerResolver ops.ManagerResolver` parameter to `CreateMutationService` and replace `Ops: mutationOpsFactory` (line 121) with `Ops: func(v vaultconfig.Vault) vaultui.OpSet { return mutationOpsFactory(v, managerResolver) }`.
4. Resolve the resolver once in `main.go`'s `execute(ctx)` — `managerresolver.New(loader).For(ctx)` — and pass it into `factory.CreateAPIHandler(...)`, which forwards it to `CreateMutationService`. Do not use `context.Background()` anywhere in `pkg/`; `go-errors/no-context-background-in-business-logic` is a MUST rule. State in the `CreateAPIHandler` doc comment that the gate is resolved at startup, so a config change takes effect on restart.
5. Update the `factory.CreateAPIHandler` and `factory.CreateOpSet` call sites in tests: `pkg/factory/api_test.go` and `pkg/factory/pane_test.go` (pass `nil`), and the `factory.CreateOpSet(...)` call site in `pkg/factory/ops_test.go` (pass `nil` at ~line 255). If requirement 8 adds a `resolver` parameter to `createOpSetWithListStore`, update its callers too: `pkg/factory/ops_test.go` (~line 97) and `pkg/factory/pageindex_test.go` (lines 58, 77).
6. Extend the mutations test harness: `opsFactory` in `pkg/mutations/service_test.go` gains a `resolver ops.ManagerResolver` parameter and passes it to `ops.NewTaskApproveOperation(taskStore, clock, resolver)` at its construction site (line 253); `opsFactoryWithStarter` keeps `nil` — its `RunTask` spec at ~line 938 does approve a todo task, but with a nil resolver the gate stays off and that spec's behaviour is unchanged. Update every `opsFactory(...)` caller (lines 189, 351, 403, 2098, 2115) to pass a resolver — `nil` where the spec does not exercise the gate. Add the todo fixtures per test with the existing `h.writeTodoTask` helper, not to the shared harness vault: `TaskTodo` (`status: todo`, `phase: todo`, no `goals`) and `TaskTodoGoal` (`status: todo`, `phase: todo`, `goals: [GoalOne]`) — the existing `TaskOne` is `phase: planning`, so it never reaches the approval.
7. Add the service-level test in `pkg/mutations/service_test.go`. Build the service with the real op set over the fake resolver — mirror the `newService` helper (~line 1849) but set `Ops: opsFactory(h.config.Vaults[0], fakeResolver)` and share `h.queue` / `h.publisher` — so the fake resolver reaches the real approve op. Note: in this file `mocks` is the vault-ui-local package and the vault-cli mocks are imported as `vcmocks`; use `vcmocks.ManagerResolver`:
   - `TaskTodo` with a fake `vcmocks.ManagerResolver` returning `("", false, nil)` → `UpdatePhase(ctx, "task", "personal", id, api.UpdatePhaseRequest{Phase: "planning"})` returns no error (202), then `h.drain()`; assert the single `write_failed` frame's reason names the gate (read `PublishWriteFailedArgsForCall(0)` and assert `ContainSubstring("resolves no manager")`, as the `writeFailedReason()` pattern at ~line 1520 does) and the file is unchanged — no `approved_by`, no `approved_at`, `phase: todo` still on disk.
   - `TaskTodoGoal` with a fake resolver returning `("Goal Manager", true, nil)` → `h.drain()`; assert the file carries `approved_by: operator`, `approved_at`, and `manager_at_approval: Goal Manager`.
   - `TaskTodo` with a fake resolver returning an error → refused and nothing written (a failed fleet read is never treated as "no manager").
   - `TaskTodo` with a `nil` resolver (gate off) → approved, and the file carries `approved_by: operator` and `approved_at` but no `manager_at_approval`.
8. Add the wiring test in `pkg/factory/ops_test.go` (external `factory_test` package; there the vault-cli mocks are imported as `mocks`, so `mocks.Loader` / `mocks.ManagerResolver` are available). Give `createOpSetWithListStore` a `resolver ops.ManagerResolver` parameter (pass `nil` from `createOpSet`) or build the OpSet inline for this test. Drive `set.Approve.Execute(ctx, vaultDir, taskName, vaultName, "operator", "", "operator")` on a `phase: todo` goal-less fixture: a resolver returning `("", false, nil)` must refuse and leave the file unchanged; one returning `("Goal Manager", true, nil)` must write `manager_at_approval` (pass a non-empty `currentUser` or write an `assignee`, so the post-gate `resolveOwner` has an owner in the success case). This is the test that fails against today's `CreateOpSet(..., nil)`; without it the regression still passes. Also add an internal test in `pkg/factory` (`package factory`, like `cleanup_internal_test.go`) that calls `mutationOpsFactory(vault, fakeResolver)` — the production hop between `CreateMutationService` and `CreateOpSet` — and drives the same two cases on a `phase: todo` fixture carrying an `assignee`, so the success case's post-gate `resolveOwner` has an owner and cannot mask the gate result. A `nil` at that hop reproduces the bypass with every other test green.
9. Add a `## Unreleased` bullet to `CHANGELOG.md` (create the section; the top is currently `## v0.130.0`) describing the gate now applying to board approvals, and update the task `todo → planning` approval documentation in `README.md` (the phase-route paragraph at ~lines 130-133, or a new paragraph after it — lines 138-141 are the `answers` paragraph) to mention `require_manager_on_approve` / `manager_at_approval`, noting the key lives in vault-cli's config (vault-ui's `config.yaml.example` does not carry it). Also document the manager gate in `docs/optimistic-writes.md` under **Failure and revert** (~line 75): the gate runs inside the queued approve operation, so a refusal leaves the file unchanged and surfaces as an asynchronous `write_failed` frame. It is NOT one of the request-path checks listed at ~lines 43-54.
10. Before finishing, re-run `<verification>` and confirm it passes; walk each requirement above and the four service test cases against the change.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git
- Existing tests must still pass
- The gate must stay off when `require_manager_on_approve` is absent or false, so no vault without the key changes behaviour
- Do not change the hardcoded `"operator"` approver in `pkg/mutations/tasks.go` in this prompt — that is a separate provenance concern
- Do not use `context.Background()` in new non-test `pkg/` code (`go-errors/no-context-background-in-business-logic`); existing tests may keep it
- Wrap with `github.com/bborbe/errors` — `errors.Wrap(ctx, err, ...)` for a fixed message, `errors.Wrapf` when the message carries values (`go-error-wrapping-guide.md`)
</constraints>

<verification>
make precommit
go test -cover ./pkg/managerresolver/
</verification>
