# Optimistic writes

Eleven frontmatter-writing routes answer before the vault file is touched:

- `PATCH /api/tasks/{id}/phase`
- `PATCH /api/goals/{id}/phase`
- `PATCH /api/topics/{id}/phase`
- `PATCH /api/tasks/{id}/status`
- `PATCH /api/tasks/{id}/flag`
- `PATCH /api/tasks/{id}/assign-to-me`
- `PATCH /api/tasks/{id}/session`
- `DELETE /api/tasks/{id}/session`
- `PATCH /api/goals/{id}/status`
- `PATCH /api/goals/{id}/assign-to-me`
- `DELETE /api/goals/{id}/session`

Each validates its request synchronously, enqueues one write describing the
frontmatter change, and answers **202** with the same typed body it returned
before, carrying the requested value. The board renders that value at once; the
vault file is rewritten just behind by the vault's queue consumer. The six
process-spawning routes — task and goal `run`, `take-over` and
`execute-command` — plus `POST /api/tasks/{id}/jump`,
`POST /api/config/reload` and `POST /api/cache/reload` stay synchronous and
unchanged.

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
unset current user, and the three pre-write reads — assign-to-me's
task-existence check (404), set-session's different-session overwrite check
(409), and the phase route's owner check for the todo → planning move together
with its refusal of answers that move cannot record (400, so an operator who is
about to approve an ownerless task, or to send answers any other move would
discard, is told before the request is accepted rather than through an
asynchronous `write_failed` frame). Everything else — the vault-cli write and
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
is picked up by the watcher on its own. There is no retry — the operator acts
again.

## Board overlay

The 202 body is applied to the card immediately and held as pending, per item.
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
and the one `row_changed` for the write is the watcher frame. A full load (a
resync/reconnect `board`, or a filter change) still overlays the pending values
via `mergePending` instead of reverting them; an entry the server has caught up
with is dropped — checked before the TTL, so a write that landed late settles —
and one whose 30 s TTL has lapsed without landing moves to the expired set (see
Sync badge).

**The 202 is the confirmation, not the echo.** A queued write is accepted and
will be applied, so the board does not wait for vault-api's echo to tell the
operator the write landed: the value renders at once and the sync badge clears
in the same step. Measured on 2026-12-09, the echo arrived after 0.8 s, 1.6 s,
2.3 s, 14.9 s, and twice not within 60 s, so waiting on it cost 15-25 s of
"waiting" per toggle.

The overlay outlives the 202 only as a **value guard**. A read that shows the
written value, or a `row_changed` that agrees with it, ends the entry and the
server's row wins. A `row_changed` that **disagrees** with an unsettled write is
that write's own echo arriving late or out of order — two quick toggles can be
answered out of sequence — so the overlay's fields win and the entry stays,
while the frame's other fields still apply. Applying the frame's value there
would revert what the operator just set. An `expired` entry is not protected:
its overlay already ran out, and the frame is the newer truth.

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
(`flag`, `assignee`, `status`, `phase`) is unconfirmed; session-launch overlays
are not counted, because no frame confirms them field for field. Because the 202
is the confirmation, the badge appears only for a write that ends badly — it is
hidden at zero, and red while any row is failed or timed out; the amber 10 s
level applies only to a write still in flight. Hover or click lists each write:
card title, `field → value`, age and state.

A write cleared by its `row_changed` or a caught-up load leaves the list. A
`write_failed` frame turns its row into `failed` with the server's reason, and an
entry whose 30 s TTL lapses turns into `timed out` instead of vanishing — a
once-a-second clock catches a lapse even when no frame or load arrives, and
re-reads the board. Under load a write can land after its TTL, so a lapsed
write is kept in an expired set for 60 s: a later `row_changed`, or a load whose
card already carries the written values, settles its row and removes it from the
list. Only a write the re-read still shows unapplied stays `timed out`. Failed
and timed-out rows stay listed for 60 s. The logic lives in
`frontend/src/syncLog.ts` and `frontend/src/pendingWrites.ts`.

## Write-status contract

A queued write answers **202**, never 200, so the client can tell "accepted" from
"applied". The parity harness that once compared mutation statuses against the
Python backend was removed with that backend.
