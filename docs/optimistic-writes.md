# Optimistic writes

Eleven frontmatter-writing routes answer before the vault file is touched:

- `PATCH /api/tasks/{id}/phase`
- `PATCH /api/goals/{id}/phase`
- `PATCH /api/topics/{id}/phase`
- `PATCH /api/tasks/{id}/status`
- `PATCH /api/tasks/{id}/flag`
- `PATCH /api/{tasks,goals,topics}/{id}/running`
- `PATCH /api/tasks/{id}/assign-to-me`
- `PATCH /api/tasks/{id}/session`
- `DELETE /api/tasks/{id}/session`
- `PATCH /api/goals/{id}/status`
- `PATCH /api/goals/{id}/assign-to-me`
- `DELETE /api/goals/{id}/session`

Each validates its request synchronously, enqueues one write describing the
frontmatter change, and answers **202** with the same typed body it returned
before, carrying the requested value. The board renders that value at once; the
vault file is rewritten just behind by the vault's queue consumer. The
`execute-command` routes, plus `POST /api/tasks/{id}/jump`,
`POST /api/config/reload` and `POST /api/cache/reload` stay synchronous.

## Queue and ordering

`pkg/queue` exposes exactly three operations: `Enqueue` (append one write,
return without waiting), `Consume` (apply queued writes until the context is
cancelled) and `Done` (a channel closed once a vault has no pending and no
in-flight write). Each configured vault gets one in-memory, unbounded FIFO, and
writes to the same vault are applied one at a time in submission order
(**per-vault FIFO**). A write to another vault is never held up by this vault's
backlog (**cross-vault independence**); there is no cross-vault or global
ordering. A vault with no pending writes runs no consumer goroutine at all.
Queue depth is logged per vault at `V(2)`.

A panic inside a write is recovered and logged at `ERROR`, naming the vault, and
the next write still runs. Nothing is persisted: a crash or shutdown loses only
the writes that had not been applied yet, and those are counted in a log line per
vault. Durable persistence is the separate Bolt-snapshot task.

The checks that stay on the request path are the ones whose bodies are part of
the API contract: request validation (missing vault, malformed body, an
out-of-enum status and a malformed `answers` entry answer the 422 shape), an
unknown vault, a dash-prefixed id, a missing close-out reason, an
unset current user, and the four pre-write reads — assign-to-me's
task-existence check (404), set-session's different-session overwrite check
(409), the phase route's owner check for the todo → planning move together
with its refusal of answers that move cannot record (400, so an operator who is
about to approve an ownerless task, or to send answers any other move would
discard, is told before the request is accepted rather than through an
asynchronous `write_failed` frame), and the flag route's phase check (409, so a
task flag write — which composes a `next → in_progress` promotion — on a row
whose phase is still todo, or has no phase at all, is refused with
`approval_required` and the approve route before the request is accepted).
Everything else — the vault-cli write and
the post-write side-effects — moves to the consumer.

## Frame timing

The `task_updated`/`goal_updated` frame is published only **after the file is
written**, by the consumer, in today's order: invalidate the status cache for the
item, mark the item's own file in the page index, then publish. The mark is
per-file — a queued write edits exactly one item's frontmatter, so the next read
of that key re-reads only that item's file and lists nothing, and a reader of the
key blocks until it has been re-read. When the id does not name a file exactly —
a case-different name, a case-insensitive filesystem, vault-cli's substring
fallback — the mark widens to a folder-level mark of that key, resolved by the
same stat-diff every other folder mark uses, so the file vault-cli actually wrote
is still picked up. Nothing is published and nothing is marked before the write.
A write's page-index mark also invalidates that key's task-list snapshot, so the
next `/api/tasks` read rebuilds before serving.
The write path does not re-read the vault-api source after a write: vault-api
upserts its index and publishes the changed row on its event stream before it
answers the write, so the stream row carries the change and the post-write full
load was redundant (and could time out into a false unavailable banner).
The two task session routes (`DELETE` and `PATCH /api/tasks/{id}/session`)
publish no frame, as before, but still invalidate and mark after the write; the
goal session clear does publish `goal_updated`. The file watcher also sees the
write's own change and publishes its own frame — the echo.

## Failure and revert

A write that fails (or panics) publishes one `write_failed` frame and performs
none of the success side-effects. The frame reaches the board on the
`/api/events` Server-Sent Events stream as a typed event — `event: write_failed`,
with the frame's JSON as its `data` line — next to the payload-free `board`
wake-ups. Its fields are:

- `type` — `write_failed`.
- `task_id` — the **item id**; the key is `task_id` for goals too, like watcher
  frames.
- `item_kind` — `task`, `goal` or `topic`.
- `vault` — the vault name.
- `reason` — the failure text: an `HTTPError`'s detail, otherwise the vault-cli
  error.

The file keeps its previous value, so the next read returns it; a partial write
is picked up by the watcher on its own.

A **transient** failure is retried: the queue gives one write three attempts with
a 1 s / 2 s backoff, so a single slow answer from vault-api no longer costs the
operator the click. What counts as transient is narrow today — a request that
timed out, one whose answer never arrived, or vault-api's boot gate. A
**refusal** is never retried: vault-api answered, and repeating the request
cannot change its decision.

A `503 {"status":"starting"}` is **not** a refusal. It is vault-api's boot gate:
the process is up and still building its first index, so the answer is "not
ready yet", not "no". The gate is recognised on both paths it can arrive by: the
write path's `WriteError.Starting` and the read path's `StatusError.Starting`
(the read a mutation performs first — `find task`). A queued write that meets
it on either path is held, polling `/readiness` every 2 s until vault-api
reports ready, then applied once more.
The hold is bounded at **15 minutes** — the cold-start duration is unmeasured,
but vault task `5E7B367C-9BD9-4194-BE04-D34C4ECF4871` asserts roughly 8 minutes
and pins a 12-minute stub window, and a held write blocks that vault's entire
FIFO for its duration, so the bound sits above both. If the bound expires the
write fails with `reason: starting-timeout`; a shutdown during the hold reports
the cancellation instead, never a boot timeout. Every other refusal — a `409
approval_required`, say — is still never retried and never waits.

The mutation layer preserves the underlying error as the `HTTPError` cause, so
the queue still classifies the boot answer after the wrap.

The `write_failed` frame is published once, after the last attempt. A write that
retried and then succeeded publishes nothing: a per-attempt frame would show a
refusal that the retry contradicted.

## Board overlay

The 202 body is applied to the card immediately and held as pending, per item,
keyed by kind, vault and **file name** (`cardFileKey` in `App.tsx`). The row's id
does not serve: a `row_changed` swaps it for vault-api's own and a reload swaps it
back, which would leave an older write's entry behind to be applied over a newer one.
The board keeps one store of rows keyed by `(kind, lower-cased vault, id)` and
renders from it. A `row_changed` event patches exactly the row it names —
replaced, removed, or inserted for a create/rename — and never re-runs a view
load; every other row keeps its object identity, so only the changed card
re-renders.

A `row_changed` is resolved to its row by the note's vault-relative **path**,
not by the event's `id`: the event's id belongs to vault-api's id space (a
`task_identifier` UUID once stamped, or a slug before one exists) while the
board's rows are keyed by `item.Name`, so the two never match. Both sides carry
the path — the event's `path` and the row's `obsidian_url` `file` parameter — and
the vault from that same link is a secondary check, since one path can exist in
two vaults. When either side has no usable path (no link, or an empty `path`),
the match falls back to the id plus that raw vault, so a frame that matched
before still matches.

The write's own applied `row_changed` clears the pending entry and applies the
server's row: from then on the server's value is the truth. There is no second
echo expectation — a mutation's own frame is the payload-free `board` wake-up,
and the `row_changed` for the write is vault-api's. A full load (a
resync/reconnect `board`, or a filter change) still overlays the pending values
via `mergePending` instead of reverting them; an entry the server has caught up
with is dropped — checked before the TTL, so a write that landed late settles —
and one whose 30 s TTL has lapsed without landing moves to the expired set (see
Sync badge).

**The 202 accepts the write; the echo proves the file changed.** A queued write
is accepted and will be applied, so the card renders its value at once and the
operator is never blocked on vault-api's echo. The sync badge still counts the
write until the file's own `row_changed` (or a caught-up load) reports the
written value: until the file actually changes, the board has a pending action.
vault-api announces the row inside the write (measured 2026-12-23 with v0.94.4:
4–8 ms after the request reached it; the file watcher's second frame follows
about 100 ms later), but a write can still wait in the queue, and versions before
that took up to 14.9 s — so a write whose overlay's 30 s TTL lapses leaves the badge
silently instead of claiming a failure; the 202 already confirmed the write, and
only a `write_failed` frame is a refusal.

The overlay outlives the 202 only as a **value guard**. A read that shows the
written value, or a `row_changed` that agrees with it, ends the entry and the
server's row wins. A `row_changed` that **disagrees** with an unsettled write is
that write's own echo arriving late or out of order — two quick toggles can be
answered out of sequence — so the overlay's fields win and the entry stays,
while the frame's other fields still apply. Applying the frame's value there
would revert what the operator just set. An `expired` entry is not protected:
its overlay already ran out, and the frame is the newer truth. An agreeing late
frame also ends the entry's badge row; a disagreeing one leaves the entry in
place, so the 60 s linger ends the row. Nothing may drop an `expired` entry
without settling its row: the linger settles from the entry, so an orphaned row
would read `waiting` until a page reload.

A `board` wake-up reloads the view only when no write is pending: a successful
write emits one too, so reloading on it would issue a `/api/tasks` read after
every write. A `row_changed` never triggers a load.

A `write_failed` frame clears the entry, shows an error toast and re-reads, so
the card returns to its previous value. A WebSocket reconnect discards all
pending state before its catch-up read.

## Write ids

Every mutation route carries the page's **file name** (`writeID` in
`frontend/src/model.ts`), not whatever id the row currently holds. A fetched
card's `id` is already the name (`pkg/board/tasks.go` sets `ID: item.Name`), but
a `row_changed` patch overwrites it with vault-api's id — the page's
`task_identifier` UUID — so from the first echo onwards every write misses
vault-cli's one-stat lookup and falls back to reading every file in the folder
(1.3 s over a 15 000-file tasks dir, measured 2026-12-09). The name is derived
from the card's own `obsidian_url` `file` parameter, so the route is independent
of the row's id space and needs no extra read. A card whose `obsidian_url` is
missing or unparseable keeps its id: a slow write beats a write against the
wrong page.

A `write_failed` frame names whatever id its route carried, so the board
resolves a refusal against both the row's id and its file name.

### Sync badge

The header shows a `⟳ N` badge next to the live dot while any operator write
(`flag`, `assignee`, `status`, `phase`) is still waiting for its own echo;
session-launch overlays are not counted, because no frame confirms them field
for field. The badge is hidden at zero, amber once a write has waited 10 s, and
red while any row is failed. Hover or click lists each write: card title,
`field → value`, age and state.

A write cleared by its `row_changed` or a caught-up load leaves the list. A
`write_failed` frame turns its row into `failed` with the server's reason and
keeps it for 60 s. An entry whose 30 s overlay TTL lapses without an echo leaves
the list silently — never as `timed out`, because the 202 already confirmed the
write and a slow or lost echo is not a refusal; a once-a-second clock catches
the lapse even when no frame or load arrives, and re-reads the board so a
late-landing write reconciles. The logic lives in `frontend/src/syncLog.ts` and
`frontend/src/pendingWrites.ts`.

## Write-status contract

A queued write answers **202**, never 200, so the client can tell "accepted" from
"applied". The parity harness that once compared mutation statuses against the
Python backend was removed with that backend.
