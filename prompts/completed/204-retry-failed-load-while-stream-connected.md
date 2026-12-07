---
status: completed
summary: Added a load-retry loop to EventStream.Run that re-runs a failed full load with 1s→30s backoff while the stream stays connected, clearing the unavailable banner once vault-api recovers; added loadFailed(), a discriminating test, docs, and changelog.
execution_id: vault-ui-stuck-unavailable-exec-204-retry-failed-load-while-stream-connected
dark-factory-version: v0.201.1
created: "2026-12-07T22:37:37Z"
queued: "2026-12-07T22:37:37Z"
started: "2026-12-07T22:38:44Z"
completed: "2026-12-07T22:42:28Z"
branch: dark-factory/204-retry-failed-load-while-stream-connected
---

# Retry a failed full load while the event stream stays connected

<summary>
- One timed-out board reload no longer leaves the "vault-api unavailable" banner up for good
- While the live update stream stays connected, a failed full load is retried on its own schedule
- Retries back off from 1 second up to a 30 second ceiling, the same delays a dropped stream uses
- The banner clears within 30 seconds of vault-api answering again, with no stream drop needed
- Nothing retries while the board is healthy, so a healthy board makes no extra requests
- A test proves the old code left the banner stuck and the new code clears it
- The event-stream doc and the changelog describe the new behaviour
</summary>

<objective>
Make vault-ui retry a failed full load while the event stream is connected, so the board's unavailable flag clears once vault-api recovers. Today only a successful full load clears that flag, and the only retry sits at the top of the stream-reconnect loop in `EventStream.Run`, which runs only after the stream drops. Observed 2026-12-07: one 5 s timeout in the post-write `Refresh` (mutation service `refreshSource`) set the flag at 23:08, and `/api/source-status` still returned `{"unavailable":true}` at 23:23 while vault-api answered the same request in 0.2 s.
</objective>

<context>
Read `README.md` and the `docs/` pages listed below for project conventions. This worktree has no `CLAUDE.md`: it is gitignored and untracked, so the container does not have it.

Read before changing anything:
- `pkg/vaultapi/eventstream.go`: `EventStream.Run` (initial-load retry loop, then reconnect loop with the `if e.source.Unavailable()` retry), `EventStream.stream`, `sleepContext`, constants `initialBackoff` / `maxBackoff`
- `pkg/vaultapi/source.go`: `Source.Refresh`, `Source.poll` (calls `setUnavailable(true)` on each fetch error and sets `unavailable = false` on success), `setUnavailable`, `setStreamDown`, `Unavailable` (returns `unavailable || streamDown`)
- `pkg/mutations/mutations.go`: `service.refreshSource`, the post-write caller whose failure sets the flag while the stream is healthy
- `pkg/vaultapi/eventstream_internal_test.go`: `newStreamServer`, `streamServer` (scripted responses, `tasksRead`, `recordedSince`), `newStreamFixture`, and the existing cases "retries a failed initial load and does not clear availability over it" and "keeps the cursor when a resync refresh fails". These are the patterns to copy.
- `docs/event-stream.md` § Failure modes
</context>

<requirements>
1. In `pkg/vaultapi/source.go`, add an unexported accessor that reports only the failed-load flag, not `streamDown`. For example, `loadFailed() bool`, read under `s.mu.RLock`. The retry must key on the load flag: a stream outage is already handled by the reconnect loop.

2. In `pkg/vaultapi/eventstream.go`, start a load-retry loop in `EventStream.Run` once the initial load has succeeded (after the initial `e.publish("board", ...)`). It runs for the lifetime of `ctx`, concurrently with the reconnect loop.
   - It sleeps via `sleepContext`, starting at `initialBackoff` and doubling to `maxBackoff`.
   - When `loadFailed()` is true, it calls `e.source.Refresh(ctx)`. On success it resets the backoff to `initialBackoff` and publishes the same untyped `board` wake-up the initial load publishes, so open browsers re-read. On failure it logs with `glog.Warningf("vault-api events: retry failed load: %v", err)` and keeps backing off.
   - When `loadFailed()` is false, it does not call `Refresh` and resets the backoff to `initialBackoff`. The backoff resets so that the first check after a new failure fires within `initialBackoff`. A healthy board makes no extra vault-api requests.
   - It exits cleanly when `ctx` is done. `Run` must not return while it is still running. Use a `sync.WaitGroup` or a done channel (`pkg/vaultapi` has no existing pattern).
   - Keep the existing `if e.source.Unavailable()` retry at the top of the reconnect loop unchanged.

3. `Source.Refresh` already serialises overlapping loads via `refreshMu`, so a retry racing a post-write refresh must stay safe. Do not add a second lock around `Refresh`.

4. Add a test to `pkg/vaultapi/eventstream_internal_test.go` in the existing `Describe("EventStream", ...)`: "clears a failed load while the stream stays connected".
   - Start a fixture whose stream stays open, delivering at least one frame and then holding the connection open (no drop).
   - After the initial load succeeds, script the tasks endpoint to fail once. Set `taskFailures` while holding `srv.mu` (add a small `failTasks(n int)` helper on `streamServer` that locks `s.mu`); the fixture is already running, so a bare field write races under `go test -race`. Then call `Refresh` directly, as the mutation service does, and assert `Unavailable()` is true.
   - Make the tasks endpoint succeed again and assert, with `Eventually(..., 4*time.Second)`, that `Unavailable()` becomes false.
   - Prove the test discriminates: temporarily comment out the retry-loop start, run the test, confirm it fails, then restore the line.
   - Also assert that `recordedSince` has no second stream open, proving the flag cleared without a stream drop.
   - This test must fail on the code before this change, because with the stream held open nothing retries. State that in a one-line comment above the `It`.
   - If `streamServer` cannot yet hold a stream open or flip the tasks endpoint between failing and succeeding, extend it minimally in the test file.

5. The existing case "makes no task request while the stream is idle" already guards that a healthy board makes no extra requests; it must stay green with the retry loop running. Do not add a duplicate.

6. Update `docs/event-stream.md` § Failure modes, in the **Stream drop** bullet. Replace the sentence (hard-wrapped across lines in the file) "A failed full load also marks it unavailable and only a successful load clears that flag, so a transient list failure does not clear the banner over a stale or empty cache." with text saying:
   - a failed full load marks the board unavailable;
   - only a successful load clears it;
   - while the stream is connected, a retry loop re-runs the full load with the 1 s → 30 s backoff until one succeeds.

7. Add under `## Unreleased` in `CHANGELOG.md` (create the heading above the first `## ` heading if absent): `- fix: a failed full load is retried while the event stream stays connected, so the "vault-api unavailable" banner clears once vault-api recovers instead of sticking until the stream drops`

8. Before you finish, re-run `<verification>` and confirm it passes. Walk each summary bullet against the change.
</requirements>

<constraints>
- Do NOT commit; dark-factory handles git.
- Existing tests must still pass.
- Do not change `requestTimeout`, the stream reconnect behaviour, or any vault-api code (out of scope).
- Wrap new errors with `github.com/bborbe/errors`; log with `glog` as the surrounding code does.
- Use repo-relative paths only.
</constraints>

<verification>
Run `ROOTDIR=/workspace make precommit`. It must pass.
</verification>
