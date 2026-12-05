---
status: completed
spec: [043-board-push-store]
summary: 'Removed the periodic vault-api poll: EventStream now reads the seq cursor, runs one full load with backoff, then streams; stream connectivity drives availability; REST is only first-load/resync.'
execution_id: vault-ui-board-stream-exec-199-spec-043-remove-poll
dark-factory-version: v0.199.11
created: "2026-12-03T02:42:00Z"
queued: "2026-12-03T01:43:47Z"
started: "2026-12-03T01:48:50Z"
completed: "2026-12-03T01:52:35Z"
branch: dark-factory/board-push-store
---

# Remove the periodic poll; REST only for first load and resync

<summary>
- The server stops polling vault-api on a timer.
- Freshness now comes only from the pushed event stream.
- The startup order is: read the sequence cursor, run one full load, then open the stream from that cursor, so no change falls in a gap.
- REST stays for the first load of a view and for a catch-up after a resync.
- A dropped stream marks the board unavailable; a reconnect clears it.
- The browser's only `/api/tasks` reads are the first load and a resync catch-up.
</summary>

<objective>
Retire the periodic vault-api poll and make the event stream the sole freshness driver, with a sequence-cursor startup that cannot miss a change and REST reserved for the first load and a resync catch-up.
</objective>

<context>
Read `CLAUDE.md` (gitignored, mounted). Read these coding guides:
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-concurrency-patterns.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/changelog-guide.md`

Read the code this change extends:
- `pkg/vaultapi/source.go` — `Source.Run` (initial `poll` then a `time.NewTicker(s.interval)` loop), `DefaultPollInterval`, the `interval` field, `Source.Refresh`, `Source.poll`, `Source.setUnavailable`, `Source.Unavailable`, `SetOnChange`/`onChange`.
- `pkg/vaultapi/eventstream.go` — the `EventStream` from prompt 1 (`Run`, `NewEventStream`, `lastSeq`, the `publish` func).
- `pkg/factory/api.go` — `CreateEventStream` (prompt 1), `CreateSourceChangeBroadcaster`, `CreateMutationPublisher`, `CreateAPIHandler`'s `OnPublish: CreateSourceChangeBroadcaster(manager)`.
- `pkg/mutations/mutations.go` — the `Refresher.Refresh(ctx)` call after a write (line ~251); this stays.
- `main.go` — `vaultSource.SetOnChange(factory.CreateSourceChangeBroadcaster(manager))` and the `run.CancelOnFirstErrorWait(...)` group that lists `vaultSource.Run` and (from prompt 1) `eventStream.Run`.

Read `docs/event-stream.md` (written by prompt 1) — the startup cursor rule this prompt implements.
</context>

<requirements>
1. **`EventStream.Run` owns startup ordering.** Change `pkg/vaultapi/eventstream.go`'s `Run` so its first actions are, in order: (a) `GET /api/v1/events/seq` into `e.lastSeq`; (b) run the single full load that replaces the poll's initial `poll`, retrying with the same `initialBackoff`→`maxBackoff` backoff a dropped stream uses; log `glog.Warningf("vault-api events: initial load: %v", err)` on each failure and open the stream only after a load has succeeded. Log-and-continue is the bug: a failed load leaves the cache empty and `loaded=false`, the stream then applies only deltas to it, no resync fires, and the board serves an empty view until the stream happens to drop; (c) open `GET /api/v1/events?since=<e.lastSeq>` and stream. This ordering means a change before the seq read is in the full load and a change after the seq read is replayed by the stream, so no change falls in a gap. Document the ordering under `docs/event-stream.md`'s `## vault-ui behaviour` → `Cursor` bullet (there is no separate startup section).

2. **Remove the periodic poll.** Delete `Source.Run` and the `time.NewTicker` loop. Remove the now-unused `interval` field from `Source` and the `DefaultPollInterval` constant, and drop the `interval: DefaultPollInterval` assignments from `NewSource` and `NewSourceFromData`. `Source.Refresh` and `Source.poll` stay unchanged. Verify no other file references `Source.Run` or `DefaultPollInterval` (only `main.go` and `source.go` do today); update or remove each. Then update the comments and docs this removal invalidates: `Source`'s struct comment ("this poll is the freshness model"), `NewSource`'s "polling client every DefaultPollInterval", `NewSourceFromData`'s "production uses NewSource + Run", `Refresh`'s "the 10s ticker has not replaced yet", `pkg/mutations/mutations.go`'s `refreshSource` comment ("the 10s poll catches the row up"), and the "next poll" wording in `docs/event-stream.md`, `docs/optimistic-writes.md` (~98, ~106), `docs/page-index.md` (~148) and `docs/task-list-rebuild-cost.md` (~456). `docs/filtered-task-fetch.md` stays accurate (it describes `Source.poll`, which still runs) — only drop any sentence that calls the poll periodic.

3. **Startup wiring in `main.go`.** Remove `vaultSource.Run` from the `run.CancelOnFirstErrorWait(...)` group — `eventStream.Run` (already in the group from prompt 1) now performs the initial load. Remove the `vaultSource.SetOnChange(factory.CreateSourceChangeBroadcaster(manager))` line: with no periodic poll, the only `onChange` sources would be `Refresh` on startup/resync/mutation, and the resync's board wake-up is published by the `EventStream` itself. Keeping `SetOnChange` would emit a second `board` per resync and break the "exactly one catch-up" rule. Do **not** remove `CreateSourceChangeBroadcaster` — `CreateAPIHandler`'s `OnPublish` still uses it for background snapshot rebuilds. The mutation publisher still wakes the board through `task_updated`/`goal_updated` frames, so a write still refreshes the view.

4. **Stream connectivity drives availability.** In `EventStream.Run`, call `e.source.setUnavailable(false)` after each successful stream open and `e.source.setUnavailable(true)` when the stream drops (read error or EOF) before reconnecting. `Source.Unavailable()` is true when the stream is disconnected **or** the last full load failed: a failed initial load or a failed resync `Refresh` must leave it true until a load succeeds, so a transient list failure does not clear the banner over an empty cache. `Source.poll`'s own `setUnavailable` calls stay (they now only run on the initial load and a resync).

5. **No periodic `/api/tasks` from the client.** Confirm the frontend has no timer that fetches `/api/tasks` (it does not — `frontend/src/App.tsx`'s only interval is the 30 s clock). The browser's `/api/tasks` reads are now the first load and a `board` wake-up (resync/reconnect). Do not add a client poll.

6. **Tests.** Extend `pkg/vaultapi/eventstream_internal_test.go` (reuse its `streamServer`, which already records `since`, `requests` and `taskRequests`; add an ordered path log):
   - Assert the startup order: the first request to the `httptest` server is `GET /api/v1/events/seq`, the next is the initial `/api/v1/tasks` full load (`Refresh`), and the stream then opens with `since` equal to the seq read.
   - Assert a first load that fails once and then succeeds still populates the cache before the stream opens, and that `Unavailable()` is not cleared over a failed load.
   - Assert a dropped stream sets `Source.Unavailable()` true and a successful reopen clears it to false.
   - Assert that after the initial load no further `/api/v1/tasks` request is made while the stream is idle (proves the poll is gone): hold the connection open for 12 s and assert no further `/api/v1/tasks` request; the single initial `Refresh` issues exactly two (default-status + completed-status), so assert the counter stays at 2 after startup.
   Keep prompt 1's eventstream tests passing.

7. **CHANGELOG.** Append one `perf:` bullet to `## Unreleased`: the periodic vault-api poll is removed — freshness now comes from the pushed `/api/v1/events` stream, startup reads the sequence cursor then runs one full load before streaming, and REST is only the first view load and a resync catch-up.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Existing `make precommit` tests must still pass; the e2e harness is updated by prompt 4. `Source.Refresh`, `Source.poll`, the `aborted` on-demand path, the mutation service's `Refresher.Refresh` call and the `OnPublish` background-rebuild wake-up are unchanged.
- Do not remove `CreateSourceChangeBroadcaster` or the `OnPublish` wiring.
- Exactly one `board` wake-up per resync: the `EventStream` publishes it; `SetOnChange` is removed so `Refresh` does not publish a second.
- The startup order (seq → full load → stream) is load-bearing; do not reorder it.
- Every external call takes a `context.Context`; wrap errors with `errors.Wrap`/`errors.Wrapf(ctx, ...)`; never `fmt.Errorf` or `context.Background()` in `pkg/`.
- No new dependency, endpoint, query parameter, CLI flag or env var.
</constraints>

<verification>

```
export PATH=/usr/local/go/bin:$PATH
make precommit
go vet -tags e2e ./e2e/
test -z "$(gofmt -l e2e/)" || { gofmt -l e2e/; exit 1; }
```

All three must exit 0. Before finishing, re-run the block and confirm it passes.
</verification>
