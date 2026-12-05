---
status: completed
spec: [043-board-push-store]
summary: vault-ui now consumes vault-api's sequence-numbered event stream, applying rows to the Source cache and forwarding them as typed row_changed events with cursor, gap detection, resync and reconnect handling
execution_id: vault-ui-board-stream-exec-197-spec-043-event-stream-consumer
dark-factory-version: v0.199.11
created: "2026-12-03T02:40:00Z"
queued: "2026-12-03T01:25:49Z"
started: "2026-12-03T01:25:53Z"
completed: "2026-12-03T01:32:15Z"
branch: dark-factory/197-spec-043-event-stream-consumer
---

# Consume vault-api's event stream, apply rows, forward row_changed

<summary>
- vault-ui gains a client that subscribes to vault-api's `GET /api/v1/events` stream.
- It starts from a sequence cursor read from `GET /api/v1/events/seq`, so a reconnect resumes without a gap.
- Each row event is applied to the server's row cache before anything is forwarded.
- A present row is upserted, a deleted row is dropped, and the vault's revision advances so the next REST read rebuilds.
- vault-ui forwards each applied row as a typed `row_changed` event on its own `/api/events` stream.
- A `resync` frame (or a sequence gap) triggers a full reload and publishes a `board` wake-up.
- The event contract is recorded in `docs/event-stream.md`.
- Nothing about the board's appearance changes.
</summary>

<objective>
Make vault-ui a consumer of vault-api's sequence-numbered row stream: apply each pushed row to the server's row cache, then forward it to browsers as a typed `row_changed` event, with a `since` cursor, gap detection and a `resync` full-load.
</objective>

<context>
Read `CLAUDE.md` (gitignored, mounted). Read these coding guides in the container:
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md` — `github.com/bborbe/errors`, `ctx` first, never `fmt.Errorf`.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-concurrency-patterns.md` — run loops, context cancellation.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-time-injection.md` — `libtime.CurrentDateTimeGetter`, never `time.Now()` in a service.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md` — Ginkgo v2 / Gomega, external test package, `httptest`.
- `/home/node/.claude/plugins/marketplaces/coding/docs/changelog-guide.md`.

Read the code this change extends:
- `pkg/vaultapi/source.go` — `Source` holds the row cache (`tasks`, `goals`, `topics`, `vaults`, `revisions map[string]*vaultRevision`), `Source.poll`, `Source.Refresh`, `Source.setUnavailable`, `Source.Tasks/Goals/Topics`, `hashVaults`, `advanceRevisionsLocked`, `vaultKey`, `matchesVault`, `filterTasks`. `Source.mu` guards the cache; `Source.clock` is the injected `libtime.CurrentDateTimeGetter`; `Source.completedLookback` is 8 h.
- `pkg/vaultapi/client.go` — `New(cfg Config) Client` builds an `*http.Client` whose `CheckRedirect` refuses a target on a different host. `DefaultBaseURL`, `requestTimeout`. `ConfigFromEnv()`. The `Task`, `Goal`, `Topic` structs and their JSON tags.
- `pkg/vaultapi/overlay.go` — `KindTask`, `KindGoal`, `KindTopic` constants.
- `pkg/events/hub.go` — `Hub.Publish(events.Event{Name string, Data []byte})` writes one typed SSE event; `Hub.Notify()` is the untyped `board` wake-up.
- `pkg/handler/events.go` — `NewEventsHandler` writes a typed event as `event: <Name>\ndata: <Data>\n\n`, and an untyped notification as `event: board`.
- `pkg/factory/api.go` — `CreateNotifyingManager`, `CreateMutationPublisher` (the typed-event wiring pattern), `CreateAPIHandler`.
- `main.go` — `vaultSource := vaultapi.NewSource(...)`, `hub := events.NewHub()`, the `run.CancelOnFirstErrorWait(...)` group that includes `vaultSource.Run`.

The vault-api contract this consumes (from the spec's Assumptions; `bborbe/vault-api#96`, released v0.45.0):
- `GET /api/v1/events/seq` returns `{"seq": N}` — the current sequence number.
- `GET /api/v1/events?since=<seq>` is a Server-Sent Events stream. Each row frame's `data:` is a JSON object `{seq, vault, kind, id, path, deleted, item}` where `kind` is `task|goal|topic`, `id` is the page name, `path` is the vault-relative `.md` path, `deleted` marks a delete (and the old path of a rename), and `item` is the same `TaskItem`/`GoalItem`/`TopicItem` the REST endpoints serve (it unmarshals into `vaultapi.Task`/`Goal`/`Topic`).
- A `resync` event is sent when the stream's buffer no longer reaches the requested `since`; its `data:` carries `{seq: N}`, the server's current sequence number.
- Delivery is in sequence order on one connection; a subscriber that overflows gets a gap.

<!-- OPEN QUESTION (review at audit): the spec calls the cache it updates "the vault-ui page index" and references docs/page-index.md, but pkg/pageindex is not wired into the board today — the board's server read path is the vaultapi.Source cache (board.Deps.Index == *vaultapi.Source). This prompt therefore applies each row to the Source cache, which is what the next REST read rebuilds from. If a reviewer wants the literal pkg/pageindex updated instead, the board must first be re-wired to read from it; that is out of scope here. -->
</context>

<requirements>
1. **Record the contract in `docs/event-stream.md`.** Document: the two vault-api endpoints and the frame shape `{seq, vault, kind, id, path, deleted, item}`; the `resync` event and its `{seq}` payload; that vault-ui reads `/api/v1/events/seq` for its initial cursor and resumes every reconnect from the last applied sequence; that a frame at or below the last applied sequence is dropped and a gap (`seq > last+1`) is treated as a resync; that vault-ui applies the row to its server-side row cache before forwarding; that vault-ui forwards each applied row as a typed `row_changed` SSE event carrying the same envelope, and a `resync` as a full reload plus a `board` wake-up; and the failure modes (stream drop → keep cache + reconnect from last seq; gap → resync; malformed frame → reject, log, do not forward; page-index apply failure → do not forward, let the next event/resync reconcile). Reference it from `docs/page-index.md` under "Frame ordering" with one line.

2. **`pkg/vaultapi/eventstream.go` — new file.** Add:
   ```go
   // RowChange is one vault-api row event: the SSE data frame.
   type RowChange struct {
       Seq     int64           `json:"seq"`
       Vault   string          `json:"vault"`
       Kind    string          `json:"kind"`
       ID      string          `json:"id"`
       Path    string          `json:"path"`
       Deleted bool            `json:"deleted"`
       Item    json.RawMessage `json:"item"`
   }

   // RowChangedEvent is the SSE event name a forwarded row carries.
   const RowChangedEvent = "row_changed"

   // EventPublisher publishes one typed SSE event by name.
   type EventPublisher func(name string, data []byte)

   // EventStream subscribes to vault-api's /api/v1/events stream and applies
   // each row to the source cache, forwarding it as a typed event.
   type EventStream struct { /* source *Source; publish EventPublisher; baseURL string; http *http.Client; lastSeq int64 */ }

   // NewEventStream returns an EventStream reading from cfg.BaseURL.
   func NewEventStream(source *Source, publish EventPublisher, cfg Config) *EventStream

   // Run reads the sequence cursor, opens the stream, and applies/forwards
   // frames until ctx is done.
   func (e *EventStream) Run(ctx context.Context) error
   ```
   Build the `*http.Client` inside `NewEventStream` with the same cross-host `CheckRedirect` policy `New` uses (`url.Parse(cfg.BaseURL)`; refuse `req.URL.Host != base.Host`) and **no** `Timeout` — the stream is long-lived, so cancellation is the context, not a client deadline. The base URL is the only source of the host; no request data builds a host or path.

3. **Sequence cursor and SSE parsing.** `Run` first calls `GET /api/v1/events/seq` under `context.WithTimeout(ctx, 5*time.Second)`, decoding `{"seq": N}` into `e.lastSeq`. It then opens `GET /api/v1/events?since=<e.lastSeq>` (`strconv.FormatInt`; query built with `url.Values`). Read the response with `bufio.Scanner` (raise the buffer to at least 1 MiB — an `item` can be large). Ignore comment lines beginning `:` and any field other than `event:`/`data:`; a blank line with no accumulated event or data is a no-op. Accumulate `event:` and `data:` lines until a blank line, then dispatch:
   - event name `resync` → resync (requirement 5).
   - any other event name with a non-empty `data` → decode `RowChange` (requirement 4). The frame name may be `row_changed` or empty; treat both as a row frame.

4. **Apply then forward, with gap detection.** For a row frame, compare `change.Seq` to `e.lastSeq`:
   - `change.Seq <= e.lastSeq` → already applied, drop.
   - `change.Seq > e.lastSeq+1` → a gap: log `glog.Warningf("vault-api events: sequence gap at %d (last %d)", change.Seq, e.lastSeq)`, then resync (requirement 5), then continue.
   - otherwise → `if err := e.source.ApplyRowChange(ctx, change); err != nil { glog.Warningf("vault-api events: apply seq %d: %v", change.Seq, err); continue }` (do **not** publish on apply failure — the spec's "page index update fails" row). On success set `e.lastSeq = change.Seq` and call `e.publish(RowChangedEvent, rawData)` with the original frame bytes, so the forwarded payload is the same envelope.

5. **Resync.** On a `resync` frame (or a gap): log `glog.Warningf("vault-api events: resync (reason=%s) at seq %d", reason, seq)`, then `if err := e.source.Refresh(ctx); err != nil { glog.Warningf("vault-api events: resync refresh: %v", err) }`, then `e.publish("board", []byte("{}"))`. Set `e.lastSeq` from the resync frame's `data` `{"seq": N}` when present, else from a fresh `GET /api/v1/events/seq` under a 5 s timeout. The board wake-up makes the browser full-load; `Refresh` reconciles the server cache.

6. **Reconnect.** On any read error or EOF, log one line (`glog.Warningf("vault-api events: stream dropped: %v", err)`), then retry: sleep with a bounded backoff (e.g. 1 s doubling to a 30 s cap) using a `select` on `ctx.Done()`, and reopen `GET /api/v1/events?since=<e.lastSeq>` on each attempt. The stream resumes from the last applied sequence, never from zero. `Run` returns `nil` when `ctx` is cancelled.

7. **`Source.ApplyRowChange` in `pkg/vaultapi/source.go`.**
   ```go
   // ApplyRowChange applies one row event to the cache: a present item is
   // upserted into the polled set, a deleted item is dropped, and the vault's
   // page revision advances so the task-list snapshot rebuilds on its next read.
   func (s *Source) ApplyRowChange(ctx context.Context, change RowChange) error
   ```
   When `change.Deleted`, drop by `change.Vault`/`change.Kind`/`change.ID` without decoding `change.Item` (a delete frame may carry no item). Otherwise decode `change.Item` into `Task`, `Goal` or `Topic` by `change.Kind` (a malformed body or unknown kind returns a wrapped error and mutates nothing). Under `s.mu.Lock()`:
   - `KindTask`: drop any cached task where `matchesVault(t.Vault, change.Vault) && taskIdentity(t) == change.ID` (reuse the identity helper `mergeTasks` uses; do not hardcode `Title`); when `!change.Deleted` and the decoded task is in the polled set, append it. "In the polled set" = status in `{todo,next,in_progress,hold,backlog}` OR (`status == "completed"` AND `updated_at` parses to a time not before `s.clock.Now().UTC().Time().Add(-s.completedLookback)`); an unparseable `updated_at` counts as in-set. A task that moves out of the set (e.g. `aborted`, or completed outside the window) is dropped from the cache — this mirrors what the next poll would produce and keeps the on-demand `aborted` path the only holder of aborted rows.
   - `KindGoal` / `KindTopic`: drop the cached row by `matchesVault(g.Vault, change.Vault) && g.Title == change.ID`; when `!change.Deleted` append it (the poll fetches all goals/topics, so every status is in-set).
   Then call a new `func (s *Source) bumpRevisionLocked(vault string)` that sets `rv := s.revisions[vaultKey(vault)]` (creating it when absent), increments `rv.page`, and sets `rv.present = true`. Do not recompute `hashVaults` here: the event is O(1) in the changed row, and a later poll's `advanceRevisionsLocked` harmlessly re-bumps on its stale hash. The `Revision(vault)` reader then sees the bump and the snapshot rebuilds on the next read.

8. **Wiring.** Add `func CreateEventStream(source *vaultapi.Source, hub *events.Hub) *vaultapi.EventStream` to `pkg/factory/api.go`:
   ```go
   return vaultapi.NewEventStream(source, func(name string, data []byte) {
       hub.Publish(events.Event{Name: name, Data: data})
   }, vaultapi.ConfigFromEnv())
   ```
   In `main.go`, build `eventStream := factory.CreateEventStream(vaultSource, hub)` after `hub` and `vaultSource` exist, and add `eventStream.Run` to the `run.CancelOnFirstErrorWait(...)` group (next to `vaultSource.Run`).

9. **Tests.** Add `pkg/vaultapi/eventstream_internal_test.go` (in-package, Ginkgo/Gomega) driving `EventStream.Run` against an `httptest.NewServer` that serves `GET /api/v1/events/seq` and a scripted `GET /api/v1/events?since=` SSE response. Assert: (a) the stream opens with the `since` equal to the seq it read; (b) a present row frame is applied to `Source.Tasks(vault)` and forwarded as a `row_changed` publish with the original bytes; (c) a `deleted` frame removes the row and is forwarded; (d) a frame with `seq <= last` is dropped and not published; (e) a gap (`seq > last+1`) causes a `Refresh` (observable as a follow-up `/api/v1/tasks` request) and a `board` publish; (f) a malformed frame is logged and not published; (g) a `row_changed` frame published through `events.Hub` reaches `NewEventsHandler`'s output as `event: row_changed\ndata: <same bytes>`. Add `pkg/vaultapi/apply_internal_test.go` asserting `ApplyRowChange` upserts in-set rows, drops out-of-set rows (aborted / completed-old), drops on `deleted`, and advances `Revision(vault)` by one per applied row.

10. **CHANGELOG.** Add `## Unreleased` above the topmost `## v0.125.8` heading in `CHANGELOG.md`, with one `feat:` bullet: vault-ui now consumes vault-api's sequence-numbered `/api/v1/events` stream, applies each row to its cache and forwards it as a typed `row_changed` event with a `since` cursor, gap detection and `resync` handling.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass; `Source.poll`/`Refresh` behaviour and the `aborted` on-demand path are unchanged by this prompt.
- No new third-party dependency: parse SSE with `bufio`/`net/http`/`encoding/json` from the standard library.
- The stream URL is built from the configured vault-api base URL only; no user input becomes a host or a path. Refuse a cross-host redirect (reuse the `New` policy).
- A frame is parsed as JSON and rejected on a malformed body; it is never evaluated. No credential or secret is added to a frame or a log line.
- The `row_changed` frame is published only after `ApplyRowChange` succeeds (docs/page-index.md frame ordering).
- Every external call takes a `context.Context`; wrap errors with `errors.Wrap`/`errors.Wrapf(ctx, ...)`; never `fmt.Errorf` or `context.Background()` in `pkg/`.
- Apply the row under `Source.mu`; never mutate a published cache slice without the lock.
- Test coverage injection goes through a constructor parameter, never a package-level `var` + `Set*` pair.
</constraints>

<verification>

```
export PATH=/usr/local/go/bin:$PATH
make precommit
go vet -tags e2e ./e2e/
test -z "$(gofmt -l e2e/)" || { gofmt -l e2e/; exit 1; }
```

All three must exit 0. `make precommit` runs `go fmt`, `go vet`, `go test -race ./...` and the frontend tests. Before finishing, re-run the block and confirm it passes.
</verification>
