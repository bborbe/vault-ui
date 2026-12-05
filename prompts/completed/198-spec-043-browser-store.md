---
status: completed
spec: [043-board-push-store]
summary: The board now renders from one browser row store and patches a single row per row_changed event instead of reloading the view, preserving optimistic-write and echo semantics.
execution_id: vault-ui-board-stream-exec-198-spec-043-browser-store
dark-factory-version: v0.199.11
created: "2026-12-03T02:41:00Z"
queued: "2026-12-03T01:43:47Z"
started: "2026-12-03T01:43:51Z"
completed: "2026-12-03T01:48:41Z"
branch: dark-factory/board-push-store
---

# Browser store: render from one row store and patch one row per event

<summary>
- The board keeps one store of rows keyed by `(vault, kind, id)`.
- A `row_changed` event replaces or removes exactly that row and nothing else.
- A view renders from the store; it does not re-run a view load on a row change.
- A delete drops the row; a rename (delete of the old path plus create of the new) shows the new name only.
- The operator's optimistic writes still render at once and are sent to the server.
- A write's own `row_changed` clears the pending overlay and applies the row; `write_failed` reverts it.
- The `board` wake-up triggers a full reload only for a resync/reconnect, not for a write.
</summary>

<objective>
Replace the "every event re-runs loadView" model with a browser store that renders from one row set and applies a single-row patch per `row_changed`, preserving the existing optimistic-write and echo semantics.
</objective>

<context>
Read `CLAUDE.md` (gitignored, mounted). Read `docs/optimistic-writes.md` in full — the pending overlay, the echo ceiling (`OWN_WRITE_ECHO_CEILING_MS` = 30 s), "a reconnect drops pending state before its catch-up read", and the `write_failed` revert are the contract this prompt must keep. Read `docs/page-index.md` (frame ordering: a row is applied before it is forwarded — the server already guarantees this; the client must not re-fetch to see it).

Read the frontend:
- `frontend/src/App.tsx` — `cards` state (the current list), `loadView`, `mergePending`, `pending`/`refused` refs, `optimistic`, `subscribeBoard` wiring, `visibleCards`.
- `frontend/src/api.ts` — `subscribeBoard(onChange, onStatus, onWriteFailed)`, `EVENTS_URL`, `WriteFailure`.
- `frontend/src/model.ts` — `Card`, `CardKind`, `cardKey`, `itemKey`, `matchesStatus`, `matchesRole`, `pageUrlFromObsidianUrl`, `ALL_STATUSES`.
- `frontend/src/types.ts` — `TaskResponse`, `GoalResponse`, `TopicResponse` (the store row shapes).
- `frontend/src/App.test.tsx` — the `FakeEventSource`, the `/api/tasks` read assertions, the `write_failed` tests, the optimistic flag tests.

The `row_changed` payload forwarded by prompt 1 is the vault-api envelope verbatim:
```json
{"seq":N,"vault":"<raw vault-cli name>","kind":"task|goal|topic","id":"<page name>","path":"<vault-relative .md path>","deleted":false,"item":{...raw TaskItem/GoalItem/TopicItem...}}
```
`item` is the raw REST item, not a `TaskResponse`; the store maps it onto the row shape (requirement 1). The raw `vault` may differ from a loaded row's `vault` only by case (`vault.Name` is the title-cased key or a `vault_name` override), so row lookup compares vault case-insensitively. The pending-write overlay is keyed by the existing `cardKey`/`itemKey` (`itemKey(kind, vault, id)` returns the bare id for tasks and goals, `vault\0id` for topics), so the echo check reuses `itemKey`, not the store key.

<!-- OPEN QUESTION (review at audit): the spec's Assumptions define the event `item` as the raw TaskItem/GoalItem/TopicItem, so this prompt maps it onto the store row client-side. If a reviewer prefers the server to forward an already-derived TaskResponse, the browser patch becomes a straight replace; that is a smaller client change but a larger server change (the board's derive functions are unexported). This prompt follows the spec's stated payload. -->
</context>

<requirements>
1. **`frontend/src/store.ts` — new pure module.** No DOM, no fetch. Export:
   ```ts
   export interface RowChange {
     seq: number;
     vault: string;
     kind: "task" | "goal" | "topic";
     id: string;
     path: string;
     deleted: boolean;
     item: Record<string, unknown>;
   }
   // storeKey is the store identity: kind, lower-cased vault, and id.
   export function storeKey(kind: CardKind, vault: string, id: string): string;
   // applyRowChange returns a new list with exactly the changed row replaced,
   // removed (deleted) or inserted (a create/rename), leaving every other row's
   // object identity unchanged.
   export function applyRowChange(cards: Card[], change: RowChange): Card[];
   ```
   `applyRowChange`:
   - Build `key = storeKey(change.kind, change.vault, change.id)` and find the existing row whose `storeKey(change.kind, row.vault, row.id) === key` (vault compared case-insensitively via the lower-casing in `storeKey`). If `change.deleted`, return the list without that row (a no-op when absent).
   - If a row exists, return the list with that one element replaced by `{ ...row, ...pickItem(item), modified_date: item.updated_at ?? row.modified_date }` — the item's own keys override, and every derived key the item does not carry (`blocked`, `blockers`, `upcoming`, `deferred`, `recently_completed`, `session_state`, `location`, `jump_pane`, `activity_date`, `claude_session_started`, `hold_reason`, and the display `vault`) is preserved from the existing row. Recompute nothing else, except the completed-row derivation: when `item.status === "completed"` set `phase: "done"` and `recently_completed: true` (the server's `pkg/board/tasks.go` `phaseOverride`); when it is not `completed` set `recently_completed: false`. A task completed from the board must move to Done, not stay in its old column. The insert branch already applies this rule, so both branches share one derivation function.
   - If no row exists, insert a synthesized row built from the item: `{ ...defaults(kind), ...pickItem(item), id: change.id, title: item.title ?? change.id, vault: item.vault ?? change.vault, obsidian_url: obsidianFromPath(item.vault ?? change.vault, change.path), modified_date: item.updated_at, open_questions: item.open_questions ?? [] }`. `defaults(kind)` supplies the response defaults the item lacks: `blocked:false, blockers:[], upcoming:false, deferred:false, recently_completed:false, goals:[]`; for a task with `status === "completed"` set `recently_completed:true` and `phase:"done"` so a created completed row still lands in Done.
   - `pickItem(item)` copies only the frontmatter keys the row shape owns: `id, title, status, phase, priority, assignee, goals, flag, blocked_by, defer_date, planned_date, due_date, claude_session_id, jira, mode, role, open_questions`. It never copies `path`, `updated_at`, `vault`, `task_type`, `stage`, or `cluster`.
   - `obsidianFromPath(vault, path)` returns `obsidian://open?vault=<encodeURIComponent(vault)>&file=<encodeURIComponent(path)>` (the `item.vault` is the raw vault-cli name, which is what `board.ObsidianURL` uses).

2. **`frontend/src/api.ts` — subscribe to `row_changed`.** Extend `subscribeBoard` to a fourth argument `onRowChanged?: (change: RowChange) => void` (import the type from `./store`). Add `source.addEventListener("row_changed", (event) => { let change; try { change = JSON.parse((event as MessageEvent<string>).data) as RowChange; } catch { return; } if (change && typeof change.id === "string") onRowChanged?.(change); })`. Keep the `board`, `write_failed`, `error` handlers and the jsdom `EventSource` guard unchanged. The `open` handler keeps its reconnect reload: `/api/events` is a hub fan-out with no replay and no browser cursor, so a reconnect must re-read once to recover events missed while disconnected. That is the one catch-up read AC2 allows per reconnect; record it in the PR body.

3. **`frontend/src/App.tsx` — render from the store, patch per event.** Wire the new callback:
   - Keep the `board` handler re-running `loadRef.current()` **only when no optimistic write is pending** (`pending.current.size === 0`). A successful write also emits a `board` wake-up (`pkg/websocket/publisher.go` → `notifyingManager.Broadcast` → `hub.Notify()` → `event: board`), so a bare `board` is not always a resync; reloading on it would issue a `/api/tasks` read after every write and fail AC1. With a write pending, the `row_changed` for that row is the update; a resync/reconnect while a write is pending is rare and the next `board` (or the pending entry's 30 s TTL) resolves it.
   - On `row_changed`, do **not** call `loadView`. Gate the apply on the open view before touching state, reading the filters through a `filtersRef` kept current by an effect (keep the subscription effect's deps `[addToast]`):
     - `if (change.kind !== kindOfView(state.view)) return;` — `kindOfView` maps the view name to `task`/`goal`/`topic` (add it to `store.ts`).
     - If `state.vaults.length > 0` and no selected vault equals `change.vault` case-insensitively, return.
     - For a non-deleted frame, if `state.statuses.length > 0 && !state.statuses.includes(item.status)` return; a `deleted` frame is always applied.
   - Then `setCards((current) => current ? applyRowChange(current, change) : current)`.
   - The row a `row_changed` patches must keep its object identity when unchanged: `applyRowChange` returns the same element for every untouched row, so React re-renders only the changed card (this keeps the DOM node identity for AC6).

4. **Optimistic writes and the single frame (keep `docs/optimistic-writes.md`).** Keep the `pending` map and `optimistic` unchanged; their keys stay `cardKey`/`itemKey`. A write produces exactly one `row_changed`: the mutation publisher's own frame is the payload-free `board` wake-up (see requirement 3), and the only `row_changed` for the write is vault-api's watcher frame. Do **not** add a second echo expectation — it would never be consumed and would swallow the next genuine external edit to that row for 30 s.
   In the `row_changed` handler, before applying:
   - Resolve the row the change names; compute the pending key as `cardKey(change.kind, row)` when a row exists, else `itemKey(change.kind, change.vault, change.id)`. `itemKey` for a topic is `${vault}\u0000${id}` with an exact vault, and the event's raw vault may differ from the row's display vault by case (or a `vault_name` override), so a bare `itemKey(change.vault, …)` does not match the entry `optimistic` stored from the card.
   - If `pending.current.has(key)` → delete the pending entry and **apply** the change (the server's row is the truth now).
   - Else apply normally.
   If a duplicate frame for the same row is ever observed, add an "ignore once" expectation then, guarded by `!change.deleted` and cleared by the first applied frame — the `docs/optimistic-writes.md` wording ("the first non-`deleted` watcher frame") must not become a 30 s blanket skip. Update that doc's "Board overlay" section to describe the store model (one applied frame clears the pending entry; no second expectation).
   `optimistic` is unchanged (it still renders the 202 value at once and records the pending entry with its 30 s TTL). `mergePending` is unchanged and still runs after a full load. On `write_failed`, keep the existing behaviour: drop the pending entry, record `refused`, toast, and `void loadRef.current()`.

5. **Derived fields preserved on an edit.** A `row_changed` for an existing row must not blank the blocked-by badge, the session state, the activity age or the hold reason the loaded row already carries — requirement 1's spread guarantees this. A delete removes the row; a rename arrives as a delete of the old path plus a create of the new, so the old card disappears and the new name appears.

6. **Tests.**
   - `frontend/src/store.test.ts` (new, Vitest): a present change to an existing row updates only that row's frontmatter fields and preserves `blockers`/`session_state`/`activity_date` and the other rows' object identity; a `deleted` change removes exactly that row; a create (rename) inserts a row with the derived `obsidian_url`, `recently_completed`/`phase:"done"` for a completed status, and the response defaults; the vault key matches case-insensitively. Assert the inserted row's `obsidian_url` round-trips through `pageUrlFromObsidianUrl` to `/v/<vault>/page/<encoded path>` — the parser returns `""` on a malformed URI, so a string-only assertion hides a dead link.
   - `frontend/src/App.test.tsx` (extend): emit a `row_changed` from the `FakeEventSource` and assert the card's text changes with **no** additional `/api/tasks` read (reuse the existing `taskReads` filter); assert an optimistic flag write then its `row_changed` echo leaves the row's DOM node identity unchanged (capture the element and assert the same node after the echo); assert `write_failed` still reverts the row and shows the toast. Keep the existing tests green; the `/api/tasks` read-count assertions stay valid because a `row_changed` adds no read.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass except the ones this prompt updates; `mergePending`, `optimistic`, `refused`, `loadView` and the `board` reload path keep their behaviour.
- No new JS/TS library; use the existing React/TS/Vitest setup.
- Keep the `EventSource === undefined` guard: jsdom (Vitest) has no EventSource.
- The store is pure: no fetch, no DOM. Derived-only fields are never recomputed from a raw item on an edit.
- A `row_changed` never triggers `loadView`; only a resync/reconnect `board` does (a write's `board` is skipped while a write is pending).
- Append one `feat:` bullet to the `## Unreleased` section (added by prompt 1): the board renders from one browser store and patches a single row per `row_changed` event instead of reloading a view.
- Test coverage injection goes through a constructor parameter or a pure function argument, never a package-level mutable.
</constraints>

<verification>

```
export PATH=/usr/local/go/bin:$PATH
make precommit
go vet -tags e2e ./e2e/
test -z "$(gofmt -l e2e/)" || { gofmt -l e2e/; exit 1; }
```

All three must exit 0. `make precommit` runs the frontend tests (`npm ci && npm test`). Before finishing, re-run the block and confirm it passes.
</verification>
