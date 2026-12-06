---
status: completed
summary: row_changed now resolves its row by the shared vault-relative path (with id fallback), so a change replaces its card instead of appending a duplicate; regression tests pin both observed id shapes and the negative path case
execution_id: vault-ui-duplicate-card-row-identity-exec-202-duplicate-card-row-identity
dark-factory-version: v0.201.0
created: "2026-12-06T01:12:00Z"
queued: "2026-12-06T00:04:42Z"
started: "2026-12-06T00:05:31Z"
completed: "2026-12-06T00:08:49Z"
branch: fix/duplicate-card-row-identity
---

# Match a row_changed to its row by path, not by id

<summary>
- A live-update frame for a changed card identifies the card by vault-api's internal id, while the board identifies it by file name — so the two never match.
- Because the match fails, the board appends a second card instead of updating the one already on screen; the card renders twice after any write, including a flag toggle.
- The fix matches the two on the one identity both carry: the note's vault-relative path.
- Both sides already carry that path (the event's `path` and the card's link), so no new data is needed.
- A regression test reproduces the exact live pair and fails against the old matching, so the duplicate cannot silently return.
</summary>

<objective>
Make a `row_changed` event replace the row it names instead of appending a duplicate, by resolving the row on the event's `path` (which the row's `obsidian_url` also carries) rather than on the event's `id` (which belongs to vault-api's id space, not the board's).
</objective>

<context>
Read `docs/optimistic-writes.md`, `docs/frontend-card-render.md`, and `docs/event-stream.md` (and `CLAUDE.md` if the harness mounts it).

The defect, confirmed against the running board on 2026-12-06:

| Source | id value |
|---|---|
| `GET /api/tasks` row (`pkg/board/tasks.go:862`, `ID: item.Name`) | `Repro Duplicate Card Probe` — the file basename |
| `row_changed` on create, before vault-cli stamped an identifier | `repro-duplicate-card-probe` — slugified |
| `row_changed` on flag/unflag, after `task_identifier` existed | `dad17338-50c7-4ec5-95fe-f1a6d3c76db4` — the UUID |

Both frames carried `path: "25 Tasks/Repro Duplicate Card Probe.md"`, and the row's `obsidian_url` carried `file=25%20Tasks/Repro%20Duplicate%20Card%20Probe.md`.

Read:
- `frontend/src/store.ts` — `storeKey` (:23), `rowMatchesChange` (:101), `applyRowChange` (:117). The append branch is the defect.
- `frontend/src/App.tsx` — the `row_changed` handler (:362-404, insert at :401-403), `optimistic()` (:423-441), `mergePending()` (:196-221).
- `frontend/src/store.test.ts` — the existing `rowMatchesChange`/`applyRowChange` cases and the `obsidian_url` fixtures.
- `pkg/board/tasks.go:862` — `ID: item.Name`, which is where the board id comes from.
</context>

<requirements>
1. **Resolve the row by path.** In `rowMatchesChange` (`frontend/src/store.ts:101`), compare the event's `change.path` against `new URL(row.obsidian_url).searchParams.get("file")` — which already URL-decodes — not against the row's `id`. Do not wrap it in `decodeURIComponent` again: a second decode throws on a filename containing `%`. Keep the vault comparison as a secondary check: the vault read from the same `obsidian_url` must still match `change.vault` (case-insensitively), because the same path can exist in two vaults.

2. **Keep a working fallback.** When either side has no usable path — the row carries no `obsidian_url`, or `change.path` is empty — fall back to the current id comparison. Do not make a row unmatched that matches today; a goal or topic frame whose id already equals its row id must keep resolving.

3. **Do not change the append branch.** `applyRowChange`'s insert path stays as it is; a genuinely new row must still be inserted. The fix is the predicate, not the branch.

4. **Pin the observed pair in a regression test.** Add a case to `frontend/src/store.test.ts` built from the live values: a row whose `id` is `"Repro Duplicate Card Probe"` and whose `obsidian_url` is `obsidian://open?vault=private-personal&file=25%20Tasks/Repro%20Duplicate%20Card%20Probe.md`, fed a `RowChange` with `id: "dad17338-50c7-4ec5-95fe-f1a6d3c76db4"`, `vault: "private-personal"`, `path: "25 Tasks/Repro Duplicate Card Probe.md"`, `deleted: false` and an `item` whose `flag` differs from the row's. Assert `applyRowChange([row], change)` returns length 1 and that the returned row carries the item's `flag`. Add a sibling case for the slug id (`repro-duplicate-card-probe`) so both observed shapes are covered.

5. **Keep the existing identity cases green.** Every current `store.test.ts` expectation must still pass — in particular a change whose `path` is absent must still match by id, and a change naming a different row must still insert. Add one case pinning the negative path branch: a row in the same vault with a **different** path is not matched and inserts, so the new predicate cannot over-match.

6. **Document the identity.** In `docs/optimistic-writes.md`, state that a `row_changed` is resolved to its row by `path` (with the id fallback) and why: vault-api's id space (`task_identifier` UUID, or a slug before one exists) is not the board's (`item.Name`). Correct the `frontend/src/store.ts:96-100` comment if it now describes the id comparison instead of the path one.

7. **CHANGELOG.** The file currently has no `## Unreleased` section (it ends at `## v0.131.1`) — create one above that heading, then add the bullet under it: a `row_changed` now replaces its row instead of appending a duplicate card. Do not place the bullet under a released heading; `## Unreleased` is what the release cut reads.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- No new dependency; `new URL(...)` and `decodeURIComponent` are already available in the bundle.
- Do not touch `cardKey` (`frontend/src/model.ts:328`) or the pending-entry map in this change. The `write_failed` frame has no `path`, so matching it to a pending entry is a separate defect with its own task; keep this prompt to the duplicate.
- Do not narrow or delete any existing test.
- Keep `applyRowChange`'s object-identity contract: rows other than the matched one must keep their object identity, so React re-renders only the changed card.
</constraints>

<verification>

```
export PATH=/usr/local/go/bin:$PATH
make precommit
cd frontend && npx vitest run src/store.test.ts
```

Both must exit 0. `make precommit` runs format, vet, the Go tests and the frontend checks; the Vitest run is the regression case itself. The new test must fail when `rowMatchesChange` is reverted to the id-only comparison — check that by running it once against the reverted predicate before finishing, then restore the fix and re-run.

`make e2e` (Chromium + a free :9090) is the operator's gate, not this prompt's.
</verification>
