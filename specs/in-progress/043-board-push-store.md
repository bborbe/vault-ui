---
status: verifying
approved: "2026-12-03T01:11:39Z"
generating: "2026-12-03T01:12:19Z"
prompted: "2026-12-03T01:27:39Z"
verifying: "2026-12-03T01:32:15Z"
branch: dark-factory/board-push-store
---

## Summary

- The board stops polling vault-api; it holds one store of rows and applies server-pushed row patches.
- vault-ui subscribes to vault-api's `GET /api/v1/events` stream (implemented in `bborbe/vault-api#96`) with `?since=<seq>`, applies each row to the page index, and forwards it to the browser on `/api/events` as a typed `row_changed` event.
- The browser keeps one store of rows as its model: views render from it, an operator action updates it at once and is sent to the server, and a server event patches one row.
- REST stays for the first load of a view and for catching up after a reconnect ("everything since sequence N").
- Deletes and renames arrive as `deleted` events and drop the row; a rename is a delete plus a create.

## Problem

`App.tsx:286-296` treats every `/api/events` `board` event as a wake-up and re-runs `loadView`, so every change costs a full view reload. vault-api had no push signal, so the board polled: the filtered poll from task 2 still re-reads a view on a timer, and `SourceChangedFrame()` carries no item identity. A change reaches the board only on the next poll, and an idle board keeps a core busy re-reading data that did not change.

vault-api now publishes one sequence-numbered event per indexed row change. vault-ui has no consumer for it, and the frontend has no store that can apply a single-row patch.

## Goal

Within 5 s of a vault file change, the open board shows the new value for an edited row, no longer shows a deleted row, and shows a renamed row under its new name only, in `private-personal` and in `private-agent`, with no `/api/tasks` request and no view re-render in the observation window, and no periodic request while idle.

## Blocked By

None — `bborbe/vault-api#96` merged as `d93eb1ab` and released as `v0.45.0`. The local deploy of that build is a verification step, not a precondition for the code prompts.

## Non-goals

- The vault-api stream itself: `bborbe/vault-api#96` implements it and is a prerequisite, merged and released before this change.
- Kafka on the laptop; the stream is the local endpoint, not the broker.
- Changing how the board looks or how rows are laid out.
- The vault-api instances on the sun and nuke clusters.
- Deleting the ~31k generated pages in `private-agent`.

## Alternatives Considered

- **Push stream + one browser store (chosen).** vault-api already publishes the row delta; vault-ui forwards it and the browser patches one row. This is the parent goal's Approach.
- **Keep the filtered poll and shorten the interval.** Rejected: a poll that meets 5 s scales with activity and keeps the idle CPU cost the goal exists to remove.
- **Forward every event to every browser and let the client filter.** Rejected: the board already knows which vaults and statuses its open view selects; filtering server-side keeps a 31k-row vault's events off the wire.
- **Replace the page index with the store.** Rejected: the page index serves list reads and the optimistic-write overlay; the store is the browser model, not a second server index.

## Do-Nothing Option

Do nothing and the board keeps polling: a change is visible only on the next tick, an idle board keeps re-reading unchanged data, and the CPU and freshness criteria of the parent goal stay unmet. The board is the fleet's supervision surface, so this is a recurring operational cost.

## Assumptions

- `bborbe/vault-api#96` is merged and released as `v0.45.0`; the local deploy is the measurement step. The event shape is `{seq, vault, kind, id, path, deleted, item}`; `item` is the `TaskItem`/`GoalItem`/`TopicItem` the REST endpoints serve.
- The stream delivers frames in sequence order on one connection; a subscriber that overflows gets a gap, which the client treats as a resync.
- The stream sends a `resync` event when its buffer no longer reaches the requested `since`, and `GET /api/v1/events/seq` returns the current sequence number.
- The local vault-api serves `private-personal` (primary, watched) and `private-agent` (attached, 2 s stat-diff).
- The page index and the optimistic-write overlay remain the server-side read path; the store is the browser's model only.
- The event contract is recorded in `docs/event-stream.md`, written by prompt 1.

## Desired Behavior

1. vault-ui reads `GET /api/v1/events/seq` **before** the first view load, then opens `GET /api/v1/events?since=<seq>`. The server delivers frames in sequence order on one connection; a frame at or below the highest applied number is dropped, and a gap triggers a resync. This is the same cursor the reconnect path uses.
2. A `RowChange` updates the vault-ui page index for that one row (present → upsert, `deleted` → drop), then publishes a typed `row_changed` event on `/api/events` carrying the same payload.
3. A `resync` frame makes vault-ui full-load the affected views, publish a `board` wake-up, and resume the stream from the resync's sequence number.
4. The browser keeps one store keyed by `(vault, kind, id)`. A `row_changed` event replaces or removes exactly that row; a view renders from the store and does not re-run a view load.
5. The operator's actions update the store immediately and are sent to the server (the existing optimistic writes); the echo of the server's own frame is ignored once, and `write_failed` reverts the row.
6. The periodic `/api/tasks` poll is removed. REST remains for the first load of a view and for a reconnect catch-up.
7. A reconnect after a disconnect re-reads only what it missed: the stream resumes from the last seen sequence number, and a `/api/tasks` call is made only when the server answers `resync`.

## Constraints

- `docs/optimistic-writes.md` stays in force: pending overlay, echo ceiling (30 s), reconnect drops pending state before its catch-up read, and a refused write reverts the row. The echo is identified exactly as that doc specifies.
- `docs/page-index.md` frame ordering stays in force: a `row_changed` frame is published only after the page index has applied the change.
- The store must handle a delete and a rename: a `deleted` event drops the row, and a rename arrives as a delete of the old path plus a create of the new one.
- Only rows the open view selects are patched; an event for another vault or a status the view excludes changes no rendered row.
- The first load still uses the filtered REST queries; the store must not reintroduce the 35 MB unfiltered fetch.
- The e2e harness gains an SSE `/api/v1/events` route and a `/api/v1/events/seq` route; `e2e/outage_test.go`'s down-state is re-driven by closing the stream instead of by a failed poll; `App.test.tsx`'s `/api/tasks` call assertions are updated for the store. Without this the existing suite cannot pass once the poll is removed.
- `make precommit` stays green.

## Failure Modes

| Trigger | Expected behavior | Detection | Recovery |
|---|---|---|---|
| vault-api stream drops | The board keeps its store and shows a disconnected state; on reconnect it resumes from the last sequence number. | `connected=false` in the UI and a reconnect log line. | The EventSource reconnects; a `resync` triggers a full load. |
| A gap in sequence numbers | The client treats it as a resync, full-loads, and resumes from the server's current number. | A `resync` log line naming the gap. | None needed; the full load reconciles. |
| A frame arrives out of order or a frame is dropped | Delivery is in order per connection; a gap (received `seq` > last + 1) triggers a resync, so a dropped frame is repaired rather than applied late. | A `resync` log line naming the gap. | None; the resync full-loads. |
| Two tabs both streaming | Each tab patches its own store from the same stream; there is no server-side fan-out to one client. | Both DOMs show the change. | None. |
| A rename arrives as delete + create | Drop the old row, insert the new one; the view shows the new name only. | The old card is gone and the new name is present. | None. |
| The page index update fails | Do not publish the frame; log and let the next event or resync reconcile. | A `row_changed` for that row is absent; the next resync repairs it. | `touch` the page; the stream re-emits it. |
| A `write_failed` event | Revert the optimistic row and show the toast, as today. | The row shows the previous value and the toast is visible. | The operator acts again. |
| vault-api restarts and its sequence resets | The client sees a `since` ahead of the server and receives `resync`; it full-loads. | A `resync` frame with the server's new sequence number. | None. |

## Security / Abuse Cases

- The stream URL is built from the configured vault-api base URL only; no user input becomes a host or a path.
- A frame is parsed as JSON and rejected on a malformed body; it is never evaluated.
- No credential or secret is added to a frame or a log line.

## Acceptance Criteria

- [ ] **AC1: a file change reaches the open card within 5 s with no list request and no view re-render.** For each of edit/delete/rename in each of `private-personal` and `private-agent`, the card's DOM shows the new value, the absence, or the new name within 5 s of the file write; the browser network log shows **zero** `GET /api/tasks?...` requests (the write's own `PATCH /api/tasks/{id}/…` is excluded) in a 30 s window after the write, except that a server `resync` allows exactly one catch-up; and a row outside the viewport keeps its DOM node identity and the scroll position is unchanged. Evidence: file mtime, DOM read, network log per case per vault.
- [ ] **AC2: a reconnect catches up without a full view reload.** Edit a row's title during a 30 s disconnect; after reconnect the card shows the new title, vault-ui's outbound log shows exactly one `/api/v1/events?since=<seq>` request whose `since` equals the sequence number observed immediately before the disconnect, and the browser network log shows at most one `GET /api/tasks?...` catch-up read — the browser's `/api/events` has no replay, so a reconnect must re-read once to recover events missed while disconnected — and no periodic follow-up. Evidence: vault-ui outbound log, browser network log and DOM read.
- [ ] **Post-Deploy (Rung-2):** `deploy_check: plutil -extract ProgramArguments.0 raw ~/Library/LaunchAgents/com.github.bborbe.vault-ui.plist`; `deploy_target: /Users/bborbe/Documents/workspaces/go/bin/vault-ui`. **AC3: the board is light when idle.** With one browser tab open and no interaction, vault-ui averages under 10 % of one CPU core over 5 minutes, and its RSS stays at or below the 816 MB baseline measured 2026-12-02 (parent goal SC4). Evidence: `ps -o %cpu= -p <pid>` sampled every 30 s for 5 minutes, mean < 10; `ps -o rss= -p <pid>` at the start and end; `GET /api/tasks` returns 200 at the start and end so the reading is on a serving board.
- [ ] **AC4: the board is push, not poll.** During a 5-minute idle window with one tab open, the browser network log shows no periodic `GET /api/tasks` request, and a file change updates a card with no `/api/tasks` entry and a `row_changed` line in vault-ui's own stream log. Evidence: network log plus the stream log over the window.
- [ ] **AC5: the store is the model, not a reload.** With two tabs open, an edit in tab 1 appears in tab 2 within 5 s. In tab 1, start an optimistic edit of row A and, while it is pending, write row B from a second terminal; A keeps its pending value and B updates. Evidence: DOM reads in both tabs.
- [ ] **AC6: optimistic writes still work.** A board write renders at once (the row shows the pending value); its own echo leaves the row's DOM node identity unchanged (one render, not two); and a `write_failed` frame reverts the row and shows the toast. Evidence: DOM read of the row's node identity and the toast.
- [ ] **AC7: nothing regresses.** `make precommit` exits 0; `make e2e` exits 0 after the harness serves the stream; `git diff --stat "$(git merge-base origin/master HEAD)"..HEAD -- pkg/factory/pageindex.go pkg/pageview pkg/handler` is empty; `grep -c '/api/v1/events' e2e/harness.go` ≥ 1 (the stub serves the stream) and `grep -c 'close' e2e/outage_test.go` ≥ 1 (the outage is driven by closing the stream); `grep -c 'PATCH' frontend/src/App.test.tsx` ≥ 1.

## Verification

### Container-executable

```
export PATH=/usr/local/go/bin:$PATH
make precommit
go vet -tags e2e ./e2e/
test -z "$(gofmt -l e2e/)" || { gofmt -l e2e/; exit 1; }
```

### Operator-executable

- Confirm the running vault-api carries `bborbe/vault-api#96` (`GET /api/v1/events/seq` returns `{"seq":N}`).
- Deploy locally (`make -C ~/Documents/workspaces/vault-ui build`, `launchctl kickstart -k gui/$(id -u)/com.github.bborbe.vault-ui`).
- Edit, delete and rename a task in `private-personal` and `private-agent`; read each card's DOM within 5 s and confirm no `/api/tasks` in the network log.
- Disconnect the browser for 30 s while editing a title; reconnect and read the card and the network log.
- Sample vault-ui CPU and RSS over 5 minutes with one tab idle; confirm no periodic `/api/tasks`.

## Suggested Decomposition

| # | Prompt focus | Covers behavior | Covers ACs | Depends on |
|---|---|---|---|---|
| 1 | Write `docs/event-stream.md`; vault-api client subscribes to `/api/v1/events` with a sequence cursor, applies each row to the page index, forwards a typed `row_changed` frame; `resync` full-loads | 1, 2, 3 | AC1, AC2, AC4 | vault-api #96 |
| 2 | Browser store keyed by `(vault, kind, id)`; views render from it; `row_changed` patches one row; optimistic writes and echo handling | 4, 5 | AC1, AC5, AC6 | 1 |
| 3 | Remove the periodic poll; REST only for first load and reconnect catch-up; sequence-cursor rule at startup | 6, 7 | AC2, AC3, AC4 | 1, 2 |
| 4 | e2e harness serves the stream: SSE `/api/v1/events` + seq route; outage driven by closing the stream; `App.test.tsx` updated; evidence pass | — | AC7 | 1, 2, 3 |
