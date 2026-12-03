---
status: completed
spec: [043-board-push-store]
summary: The e2e fixture vault-api now serves /api/v1/events/seq and the SSE row stream, emits row_changed frames on fixture changes, and simulates a stream-only outage; the outage spec is re-driven by a closed stream and a plain-Go test pins the stream serialization.
execution_id: vault-ui-board-stream-exec-200-spec-043-e2e-stream-harness
dark-factory-version: v0.199.11
created: "2026-12-03T02:43:00Z"
queued: "2026-12-03T01:43:47Z"
started: "2026-12-03T01:52:40Z"
completed: "2026-12-03T01:56:21Z"
branch: dark-factory/board-push-store
---

# e2e harness serves the stream; outage is a closed stream

<summary>
- The fixture vault-api stub serves the two new routes: the sequence number and the SSE event stream.
- The stub emits a `row_changed` frame when a fixture page changes, so the "vault change reaches the board" specs pass without a server poll.
- The outage spec is driven by blocking the stream instead of by a failed poll.
- The stub can close or refuse its stream without stopping its list routes, so a stream-only outage is simulated.
- The existing e2e assertions and the store-based `App.test.tsx` read counts stay valid.
</summary>

<objective>
Make the e2e fixture vault-api serve the event stream and emit a row event on a fixture change, and re-drive the outage spec by closing/blocking the stream, so the suite passes once the periodic poll is gone.
</objective>

<context>
Read `CLAUDE.md` (gitignored, mounted). Read `docs/release-process.md` (the `make e2e` gate and "do not narrow" rule).

Read the e2e harness and specs:
- `e2e/harness.go` — `startStub`, `restartStub`, `listenStub`, `stubHandler`, `stubList`, `stubItem`, `stubFrontmatter`, `waitStub`, `stopStub`, `seedFixture`, `writeFixtureTask`, `writeConfig`, the package-level `stubServer`/`stubURL`/`stubRoot` vars.
- `e2e/e2e_suite_test.go` — `BeforeSuite`, `AfterEach` (restores the stub when a spec left it down), `AfterSuite`.
- `e2e/outage_test.go` — the current down-state via `stopStub()` and `sourceUnavailable()`; this is the spec being re-driven.
- `e2e/board_views_test.go` — "reaches the open board ... when the vault changes" (`writeFixtureTask` then waits for a new card) and the console-cleanliness spec (both write a fixture task mid-run and expect the board to update without a reload).
- `e2e/harness_test.go` — `baseFixtureTaskCount`, the seed/parse tests.
- `frontend/src/App.test.tsx` — already updated by prompt 2; the `/api/tasks` read assertions and the `PATCH` presence are the AC7 checks.
- Prompt 3 (`3-spec-043-remove-poll.md`) makes a dropped stream call `Source.setUnavailable(true)` and a successful open call `setUnavailable(false)`; requirement 5's outage re-drive depends on that change having landed.

The vault-api contract the stub must imitate (see `docs/event-stream.md`, written by prompt 1):
- `GET /api/v1/events/seq` → `{"seq": N}`.
- `GET /api/v1/events?since=<seq>` → `text/event-stream`, frames `data: {seq,vault,kind,id,path,deleted,item}` (event name `row_changed`), separated by a blank line.
- A `resync` event is not required from the stub; the client tolerates its absence.
</context>

<requirements>
1. **Stub sequence counter and seq route.** Add a package-level monotonic counter (e.g. `var stubSeq atomic.Int64`) and a handler `GET /api/v1/events/seq` in `stubHandler` returning `{"seq": <current>}` via `writeStubJSON`. Register it before the `/api/v1/pages/` prefix handler.

2. **Stub event stream.** Add a handler `GET /api/v1/events` that:
   - sets `Content-Type: text/event-stream`, `Cache-Control: no-cache`, `Connection: keep-alive`, and clears the write deadline (`http.NewResponseController(w).SetWriteDeadline(time.Time{})`), then `WriteHeader(200)` and flushes.
   - subscribes to a package-level broadcaster (`chan []byte`) fed by the fixture watcher (requirement 3), and on each payload writes `event: `+vaultapi.RowChangedEvent+`\ndata: <payload>\n\n` and flushes.
   - sends `: ping\n\n` every 15 s so an idle proxy does not close it.
   - registers the connection in a package-level set (mutex-guarded) so `blockStreams` can close it; removes it on `r.Context().Done()`.
   - when `stubStreamsBlocked` is true, returns `http.StatusServiceUnavailable` immediately instead of streaming.
   Implement the broadcaster as a simple fan-out that copies each frame to every subscriber without blocking (a full subscriber's frame may be dropped; the specs write one change at a time).

3. **Fixture watcher emits row events.** Start a watcher in `listenStub` and stop it in `stopStub` (a `context.CancelFunc` stored on the package). Every ~200 ms it stats the three fixture folders (`25 Tasks`, `24 Goals`, `23 Topics`), compares each `.md` file's size+modtime against a baseline recorded when the watcher starts, and for each new or changed file builds a `vaultapi.RowChange` (`Seq` = the incremented counter, `Vault: "fixture"`, `Kind: deferredFixtureKind[dir]` — `task`/`goal`/`topic`, matching `vaultapi.KindTask`/`KindGoal`/`KindTopic`; `ID`/`Path` from the file, `Deleted: false`, `Item: json.RawMessage(mustStubJSON(item))`) and sends `mustStubJSON(change)` to the broadcaster. A file that disappears emits `deleted: true` with the same `id`/`path` and no `item`. The baseline is re-recorded at watcher start so pre-existing files emit nothing. Reuse `stubList`'s `stubItem`/`stubFrontmatter` mapping for the `item`.

4. **Stream block/unblock helpers.** Add `var stubStreamsBlocked atomic.Bool`; `blockStreams()` (calls `stubStreamsBlocked.Store(true)` and closes every registered connection) and `unblockStreams()` (calls `stubStreamsBlocked.Store(false)`). The handler reads it with `stubStreamsBlocked.Load()` so the flag is race-free. These simulate a stream-only outage: the list routes keep serving, but the event stream refuses and any live stream is closed. Both are package-level helpers the specs call.

5. **Re-drive `e2e/outage_test.go` by the stream.** Replace the `stopStub()`/`restartStub()` down-state with `blockStreams()`/`unblockStreams()`:
   - Up: the board shows fixture rows and the banner is hidden (unchanged assertions).
   - Down: call `blockStreams()`, then `Eventually(sourceUnavailable).Should(BeTrue())` — the vault-ui EventStream's dropped connection sets `Source.Unavailable()`. Reload the page and assert the banner is visible and the last-good rows are unchanged (unchanged assertions).
   - Recovery: call `unblockStreams()`, then `Eventually(sourceUnavailable).Should(BeFalse())` after the EventStream reconnects, and assert the banner is hidden and the rows are back.
   Update the explanatory comment: the down-state is a closed stream, not a failed poll; the old 10 s-poll wording goes. Ensure the string `close` appears in the file (the `blockStreams()` call closes the live connections, and its comment says so) so the AC7 `grep -c 'close' e2e/outage_test.go` is ≥ 1.

6. **`AfterEach` restores streams, not just the stub.** In `e2e/e2e_suite_test.go`, extend `AfterEach` to call `unblockStreams()` so a spec that left the stream blocked does not strand the specs after it. Keep the existing `restartStub` guard for a spec that stopped the whole stub.

7. **Harness test.** Add one `e2e/harness_test.go` case (plain Go, no browser, no build tag — this file compiles under `make precommit`) asserting the stub's `GET /api/v1/events/seq` returns a JSON object with a numeric `seq`, and that `GET /api/v1/events` responds `200` with `Content-Type: text/event-stream` (assert the header and close the body; do not read a line — the stub sends only a 15 s ping, so a line read blocks 15 s). Also assert the row frame in the same plain-Go test: start the stub, write a task into `25 Tasks`, read the next `data:` line from `GET /api/v1/events`, `json.Unmarshal` it into `vaultapi.RowChange`, and assert `Seq > 0`, `Vault == "fixture"`, `Kind == vaultapi.KindTask`, `ID == <title>`, `Deleted == false`, and a non-empty `Item`. This is the serialization contract the browser suite would otherwise be the only thing to catch; do not add a browser spec for the raw stream, because `board_views_test.go` already covers the browser path.

8. **Evidence self-checks.** Before finishing, confirm (all non-git, runnable in the container):
   - `grep -c '/api/v1/events' e2e/harness.go` ≥ 1
   - `grep -c 'close' e2e/outage_test.go` ≥ 1
   - `grep -c 'PATCH' frontend/src/App.test.tsx` ≥ 1
   The `git diff --stat` check in AC7 is operator-only and is not run here (the checkout masks `.git`).
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Do not narrow `make e2e`; the board is one page and every existing spec must keep meaning what it did.
- `make e2e` needs Chromium and a free :9090, so it is the spec's operator-executable verification, not this prompt's. This prompt only makes the harness compile (`go vet -tags e2e ./e2e/`) and keeps `make precommit` green.
- The stub's watcher and broadcaster must be stopped on `stopStub` and restarted on `listenStub`; do not leak goroutines across a stub restart.
- The stub emits `row_changed` only; it need not emit `resync` or replay history.
- No new dependency; use the standard library (`net/http`, `encoding/json`, `sync/atomic`, `context`).
- Existing harness tests and `baseFixtureTaskCount` stay as they are unless a new fixture is genuinely required (it is not).
</constraints>

<verification>

```
export PATH=/usr/local/go/bin:$PATH
make precommit
go vet -tags e2e ./e2e/
test -z "$(gofmt -l e2e/)" || { gofmt -l e2e/; exit 1; }
test "$(grep -c '/api/v1/events' e2e/harness.go)" -ge 1
test "$(grep -c 'close' e2e/outage_test.go)" -ge 1
test "$(grep -c 'PATCH' frontend/src/App.test.tsx)" -ge 1
```

All commands must exit 0. `make precommit` compiles the non-tagged harness and runs the frontend tests; `go vet -tags e2e ./e2e/` compiles the tagged specs; `gofmt` is required because `go fmt ./...` skips build-tagged files. The three `grep` checks are the AC7 evidence that the stub serves the stream, the outage is stream-driven, and `App.test.tsx` still exercises a `PATCH`. `make e2e` (Chromium + :9090) is the operator's gate, not run here. Before finishing, re-run the block and confirm it passes.
</verification>
