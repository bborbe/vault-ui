---
status: completed
summary: Replaced the raw goroutine/WaitGroup with run.CancelOnFirstFinish and extracted reconnectLoop, removing the sync import
execution_id: vault-ui-stuck-unavailable-exec-205-load-retry-via-bborbe-run
dark-factory-version: v0.201.1
created: "2026-12-07T22:45:48Z"
queued: "2026-12-07T22:45:48Z"
started: "2026-12-07T22:46:48Z"
completed: "2026-12-07T22:49:04Z"
---

# Run the load-retry loop through bborbe/run instead of a raw goroutine

<summary>
- The background retry of a failed board load starts the same way every other background job in the project does
- Behaviour is unchanged: the retry still runs alongside the live update stream and stops with it
- The one hand-rolled goroutine-and-wait-group in the package is gone
- All existing tests keep passing, including the stuck-banner test
</summary>

<objective>
Replace the raw `go func` plus `sync.WaitGroup` that `EventStream.Run` uses to start `retryFailedLoad` with `github.com/bborbe/run`, the project's standard way to run concurrent loops. Every other background loop in `pkg/` goes through `bborbe/run`, and the code-review rule `go-concurrency/no-raw-go-func` flags the raw goroutine.
</objective>

<context>
Read `README.md` for project conventions. This worktree has no `CLAUDE.md`: it is gitignored and untracked.

Read before changing anything:
- `pkg/vaultapi/eventstream.go`: `EventStream.Run`, where the block after the initial `e.publish("board", ...)` starts `retryFailedLoad` in a raw goroutine with `var loadRetry sync.WaitGroup` and then enters the reconnect `for` loop; also `retryFailedLoad`.
- `github.com/bborbe/run`: `func CancelOnFirstFinish(ctx context.Context, funcs ...Func) error` runs all funcs in parallel and cancels the rest when the first returns; `run.Func` is `func(ctx context.Context) error` (`GOFLAGS=-mod=mod go doc github.com/bborbe/run CancelOnFirstFinish`).
- `pkg/factory/api.go` (`CreateAPIServer` returns a `run.Func`) and `pkg/mutations/mutations.go` (`run.CatchPanic`): existing `bborbe/run` usage to match.
</context>

<requirements>
1. In `pkg/vaultapi/eventstream.go`, move the reconnect `for` loop that follows the initial load out of `Run` into its own method, `func (e *EventStream) reconnectLoop(ctx context.Context) error`. Its body and comments stay unchanged, and it returns `nil` where `Run` returned `nil`.
2. Change `retryFailedLoad` to the `run.Func` shape: `func (e *EventStream) retryFailedLoad(ctx context.Context) error`, returning `nil` where it returned before.
3. In `Run`, replace the `sync.WaitGroup` / `go func` block and the inline reconnect loop with one call:
   `return run.CancelOnFirstFinish(ctx, e.reconnectLoop, e.retryFailedLoad)`.
   Both loops run until `ctx` is done, and `Run` returns only after both have returned. Keep the comment explaining why the retry loop exists, placed above this call.
4. Remove the now-unused `sync` import. `github.com/bborbe/run` is already a direct dependency in `go.mod`; do not run `go mod vendor`.
5. Change no behaviour and no test. Keep every existing test in `pkg/vaultapi/eventstream_internal_test.go` passing, including "clears a failed load while the stream stays connected" and "makes no task request while the stream is idle".
6. Add no CHANGELOG entry: the `## Unreleased` bullet from the retry fix already covers this.
7. Before you finish, re-run `<verification>` and confirm it passes. Then check that `grep -n 'go func' pkg/vaultapi/eventstream.go` prints nothing.
</requirements>

<constraints>
- Do NOT commit; dark-factory handles git.
- Existing tests must still pass. Do not weaken or delete any assertion.
- Use repo-relative paths only.
</constraints>

<verification>
Run `ROOTDIR=/workspace make precommit` (must pass), then `! grep -q 'go func' pkg/vaultapi/eventstream.go`.
</verification>
