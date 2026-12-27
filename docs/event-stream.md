# vault-api event stream

vault-ui consumes vault-api's sequence-numbered row stream so a row pushed by
vault-api reaches the browser without a REST re-read. The stream is the sole
freshness driver: there is no periodic poll. REST stays for the first load of a
view and for a resync catch-up, and serves the same `Task`/`Goal`/`Topic` rows
the stream carries.

## vault-api contract

Two endpoints, both on the configured `VAULT_API_URL` origin:

- `GET /api/v1/events/seq` returns `{"seq": N}` — the server's current sequence
  number. vault-ui reads it once at startup for its initial cursor.
- `GET /api/v1/events?since=<seq>` is a Server-Sent Events stream. Every row
  frame's `data:` is one JSON object:

  ```json
  {
    "seq": 42,
    "vault": "personal",
    "kind": "task",
    "id": "2026-12-02-fix-thing",
    "path": "tasks/2026-12-02-fix-thing.md",
    "deleted": false,
    "item": { "id": "...", "title": "...", "vault": "...", "status": "todo" }
  }
  ```

  `kind` is `task`, `goal` or `topic`; `id` is the page name; `path` is the
  vault-relative `.md` path; `deleted` marks a delete (and the old path of a
  rename); `item` is the same item shape the REST endpoints serve, and decodes
  into `vaultapi.Task`, `vaultapi.Goal` or `vaultapi.Topic`. A delete frame may
  carry no `item`.

- A `resync` event means the stream's buffer no longer reaches the requested
  `since`. Its `data:` carries `{"seq": N}`, the server's current sequence
  number. A subscriber that overflowed its buffer gets a gap instead.

Delivery is in sequence order on one connection.

## vault-ui behaviour

- **Cursor.** At startup vault-ui reads `/api/v1/events/seq` for its initial
  cursor, then runs one full REST load (`Source.Refresh`), and only then opens
  `/api/v1/events?since=<cursor>`. This order is load-bearing: a change before
  the cursor read is in the full load, and a change after it is replayed by the
  stream, so no change falls in a gap. The full load retries with the same
  bounded backoff a dropped stream uses, and the stream opens only after a load
  succeeds. Every reconnect resumes from the last applied sequence, never from
  zero.
- **Duplicate.** A frame at or below the last applied sequence is dropped; it
  was already applied.
- **Gap.** A frame whose `seq` is greater than `last+1` is treated as a resync:
  the cache is reloaded in full before the stream resumes.
- **Apply before forward.** Each row is applied to the server-side row cache
  (the `vaultapi.Source` cache the board's REST reads rebuild from) before it is
  forwarded. A present row is upserted, a deleted row is dropped, and the vault's
  page revision advances so the next task-list read rebuilds. A task that leaves
  the polled set (an `aborted` row, or a completion outside the 8 h lookback) is
  dropped, mirroring what the next full load would produce.
- **Slow load.** A full load fetches without holding the cache lock. A row
  change applied while the load is in flight is recorded and, after the swap, is
  applied again over the load's stale rows in order (including deletes), bumping
  the vault revision. A failed load drops the record: the streamed row stays in
  the cache and is not replayed on the next load.
- **Forward.** Each applied row is forwarded on vault-ui's own `/api/events`
  stream as a typed `row_changed` event carrying the same envelope, with one key
  added to a present item: `defer_at`, the `defer_date` as one UTC instant (null
  when there is none or it cannot be read). Each page derives its upcoming and
  deferred marks from it, because each has its own Upcoming window. A
  `resync` is forwarded as a full reload plus an untyped `board` wake-up, which
  makes the browser re-read the board.

## Per-vault readiness

The stream carries rows; it cannot carry "this vault has no built index". When
vault-api's index for an attached vault never built — a denied scan, say — a
list query for that vault answers exactly as an empty vault does, so nothing in
the row stream distinguishes the two. vault-ui therefore reads `GET /readiness`
on the same origin every 10 s (`EventStream.watchReadiness`), outside the
stream's freshness model, and stores `unavailable_vaults` and `indexing_vaults`
on the source. `GET /api/source-status` reports both sets. The browser names
unavailable vaults in a red banner and indexing ones, whose first build is still
running and has not failed, in a neutral notice. A change in either set
publishes a `board` wake-up, so an open board shows and clears the banner
without waiting for a row event.

A readiness read that fails keeps the previous set: readiness is advisory while
the lists still load. A `503` (`ready: false`) is the board's own outage banner's
concern, not this one's, so the source treats it as "no fresh verdict".

## Failure modes

- **Stream drop.** Keep the cache and reconnect from the last applied sequence
  with a bounded backoff (1 s doubling to 30 s). A dropped stream starts an
  outage; a successful reopen ends it. A failed full load also starts one, and
  only a successful load ends it. While the stream stays connected, a retry loop
  re-runs the full load with the same 1 s → 30 s backoff until one succeeds, so
  the banner clears once vault-api recovers instead of sticking until the stream
  drops.
- **Silent stream.** vault-api writes a `: keepalive` comment every 15 s on
  `GET /api/v1/events`. A frozen vault-api keeps the TCP connection open and
  sends nothing, so vault-ui waits at most 45 s (`streamIdleLimit`, three missed
  keepalives) for any line — frame, comment or anything — before cancelling the
  connection and handling it exactly like a dropped stream. The same limit
  covers the wait for the response headers, because a frozen process accepts
  connections and never answers. The time spent applying a frame does not count
  as silence: a resync's full load can take 20 s and the watchdog is paused
  while the frame is applied. The drop log names the silence as the reason.
- **Banner levels.** The source reports an outage in two levels. Red
  (`unavailable`) shows when the source is in an outage and either never
  completed a load, vault-api answers that it is still booting (`starting`), or
  the stream has been down for 35 s (`unavailableGrace`, just past the fifth reconnect attempt). A failed load with a
  connected stream is never red, however long it lasts. Amber (`degraded`) shows
  when the source has been in an outage for 10 s (`degradedGrace`) and is not
  red. `EventStream.watchOutage` publishes exactly one `board` wake-up per level
  change and one on recovery, so an open board shows, changes and clears the
  banner without a reload.
- **Gap.** Resync: read the cursor first (when the frame carries none), then
  `Refresh` the cache, publish `board`, and advance the cursor only after the
  load succeeded. A change published between the cursor read and the load is
  replayed by the stream rather than skipped as a duplicate; a failed load keeps
  the old cursor.
- **Malformed frame.** Reject it, log it, and do not forward it. The cursor does
  not advance, so the next frame is evaluated against the last good sequence.
- **Apply failure.** Do not forward the row; log it and let the next event or a
  resync reconcile the cache.
