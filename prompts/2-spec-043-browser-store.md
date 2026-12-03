---
status: draft
spec: [043-board-push-store]
created: "2026-12-03T02:41:00Z"
branch: dark-factory/board-push-store
---

# Browser store: render from one row store and patch one row per event

<summary>
- The board keeps one store of rows keyed by `(vault, kind, id)`.
- A `row_changed` event replaces or removes exactly that row and nothing else.
- A view renders from the store; it does not re-run a view load on a row change.
- A delete drops the row; a rename (delete of the old path plus create of the new) shows the new name only.
- The operator's optimistic writes still render at once and are sent to the server.
- The echo of a write's own frame is ignored once; `write_failed` reverts the row.
- The `board` wake-up still triggers a full reload (used for resync and reconnect).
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
   - If a row exists, return the list with that one element replaced by `{ ...row, ...pickItem(item), modified_date: item.updated_at ?? row.modified_date }` — the item's own keys override, and every derived key the item does not carry (`blocked`, `blockers`, `upcoming`, `deferred`, `recently_completed`, `session_state`, `location`, `jump_pane`, `activity_date`, `claude_session_started`, `hold_reason`, and the display `vault`) is preserved from the existing row. Recompute nothing else.
   - If no row exists, insert a synthesized row built from the item: `{ ...defaults(kind), ...pickItem(item), id: change.id, title: item.title ?? change.id, vault: item.vault ?? change.vault, obsidian_url: obsidianFromPath(item.vault ?? change.vault, change.path), modified_date: item.updated_at, open_questions: item.open_questions ?? [] }`. `defaults(kind)` supplies the response defaults the item lacks: `blocked:false, blockers:[], upcoming:false, deferred:false, recently_completed:false, goals:[]`; for a task with `status === "completed"` set `recently_completed:true` and `phase:"done"` so a created completed row still lands in Done.
   - `pickItem(item)` copies only the frontmatter keys the row shape owns: `id, title, status, phase, priority, assignee, goals, flag, blocked_by, defer_date, planned_date, due_date, claude_session_id, jira, mode, role, open_questions`. It never copies `path`, `updated_at`, `vault`, `task_type`, `stage`, or `cluster`.
   - `obsidianFromPath(vault, path)` returns `obsidian://open?vault=<encodeURIComponent(vault)>&file=<encodeURIComponent(path)>` (the `item.vault` is the raw vault-cli name, which is what `board.ObsidianURL` uses).

2. **`frontend/src/api.ts` — subscribe to `row_changed`.** Extend `subscribeBoard` to a fourth argument `onRowChanged?: (change: RowChange) => void` (import the type from `./store`). Add `source.addEventListener("row_changed", (event) => { let change; try { change = JSON.parse((event as MessageEvent<string>).data) as RowChange; } catch { return; } if (change && typeof change.id === "string") onRowChanged?.(change); })`. Keep the existing `board`, `write_failed`, `open`, `error` handlers and the jsdom `EventSource` guard unchanged.

3. **`frontend/src/App.tsx` — render from the store, patch per event.** Wire the new callback:
   - Keep the `board` handler re-running `loadRef.current()` (a full load is still the resync/reconnect path).
   - On `row_changed`, do **not** call `loadView`. Apply the change to the `cards` state with `setCards((current) => current ? applyRowChange(current, change) : current)`, subject to the echo rule below.
   - The row a `row_changed` patches must keep its object identity when unchanged: `applyRowChange` returns the same element for every untouched row, so React re-renders only the changed card (this keeps the DOM node identity for AC6).

4. **Optimistic writes and echo (keep `docs/optimistic-writes.md`).** Keep the `pending` map and `optimistic` unchanged; their keys stay `cardKey`/`itemKey`. Add an echo-expectation ref `echoPending: Map<string, number>` (key → expiry `Date.now() + 30000`). In the `row_changed` handler, before applying:
   - Compute `key = itemKey(change.kind, change.vault, change.id)` — the same key `optimistic` stored the pending entry under (`itemKey` returns the bare id for tasks/goals, so a raw-vs-display vault casing difference does not break the match).
   - If `pending.current.has(key)` → this is the write's own frame: delete the pending entry, set `echoPending.set(key, Date.now() + 30000)`, and **apply** the change (the server's row is the truth now).
   - Else if `echoPending.has(key)` → this is the echo of our own write (the file watcher's frame for the same change): delete the expectation and **skip** applying it (one ignored frame). If the entry is expired, delete it and fall through to apply.
   - Else apply normally.
   `optimistic` is unchanged (it still renders the 202 value at once and records the pending entry with its 30 s TTL). `mergePending` is unchanged and still runs after a full load. On `write_failed`, keep the existing behaviour: drop the pending entry, record `refused`, toast, and `void loadRef.current()`.

5. **Derived fields preserved on an edit.** A `row_changed` for an existing row must not blank the blocked-by badge, the session state, the activity age or the hold reason the loaded row already carries — requirement 1's spread guarantees this. A delete removes the row; a rename arrives as a delete of the old path plus a create of the new, so the old card disappears and the new name appears.

6. **Tests.**
   - `frontend/src/store.test.ts` (new, Vitest): a present change to an existing row updates only that row's frontmatter fields and preserves `blockers`/`session_state`/`activity_date` and the other rows' object identity; a `deleted` change removes exactly that row; a create (rename) inserts a row with the derived `obsidian_url`, `recently_completed`/`phase:"done"` for a completed status, and the response defaults; the vault key matches case-insensitively.
   - `frontend/src/App.test.tsx` (extend): emit a `row_changed` from the `FakeEventSource` and assert the card's text changes with **no** additional `/api/tasks` read (reuse the existing `taskReads` filter); assert an optimistic flag write then its `row_changed` echo leaves the row's DOM node identity unchanged (capture the element and assert the same node after the echo); assert `write_failed` still reverts the row and shows the toast. Keep the existing tests green; the `/api/tasks` read-count assertions stay valid because a `row_changed` adds no read.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass except the ones this prompt updates; `mergePending`, `optimistic`, `refused`, `loadView` and the `board` reload path keep their behaviour.
- No new JS/TS library; use the existing React/TS/Vitest setup.
- Keep the `EventSource === undefined` guard: jsdom (Vitest) has no EventSource.
- The store is pure: no fetch, no DOM. Derived-only fields are never recomputed from a raw item on an edit.
- A `row_changed` never triggers `loadView`; only a `board` wake-up does.
- Append one `feat:` bullet to the `## Unreleased` section (added by prompt 1): the board renders from one browser store and patches a single row per `row_changed` event instead of reloading a view.
- Test coverage injection goes through a constructor parameter or a pure function argument, never a package-level mutable.
</constraints>

<verification>

```
export PATH=/usr/local/go/bin:$PATH
ROOTDIR=/workspace make precommit
go vet -tags e2e ./e2e/
test -z "$(gofmt -l e2e/)" || { gofmt -l e2e/; exit 1; }
```

All three must exit 0. `make precommit` runs the frontend tests (`npm ci && npm test`). Before finishing, re-run the block and confirm it passes.
</verification>
