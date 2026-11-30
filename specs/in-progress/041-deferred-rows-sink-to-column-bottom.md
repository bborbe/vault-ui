---
status: verifying
approved: "2026-11-30T13:15:32Z"
generating: "2026-11-30T13:18:53Z"
prompted: "2026-11-30T13:36:24Z"
verifying: "2026-11-30T13:55:45Z"
branch: dark-factory/deferred-rows-sink-to-column-bottom
---

## Summary

- A task, goal or topic deferred beyond the upcoming window stops disappearing from the board.
- It appears in its own phase column, greyed, below the active and upcoming cards.
- It sinks above the held cards, which stay the last group in every column.
- Each such card shows its own defer date, so it reads as parked rather than broken.
- Widening the upcoming window moves the row out of that group and into the upcoming one.

## Problem

The board applies one shared defer rule to tasks, goals and topics: a row with no defer date is visible, a defer in the past is visible, a defer inside the upcoming window is visible and marked upcoming, and a defer beyond the window is dropped server-side and never reaches the browser. The board therefore gives no hint that the row exists — "deferred far out" and "deleted" look identical, and the only way to find the row is to search the vault by hand. On 2026-08-09 a review task was invisible for days this way.

## Goal

Every row the vault holds is reachable from the board. A row parked by a defer date sits visibly at the bottom of its own column, styled as parked and showing the date it comes back, instead of being silently omitted.

## Non-goals

- No "show all deferred" toggle and no persisted filter state. The operator chose sinking over a toggle on 2026-11-30.
- The upcoming-window default and its maximum stay as they are.
- Column order and the rendering of held cards do not change.
- No new query parameter.

## Assumptions

- The three list paths already share one defer rule, so the change lands in one place and each path only carries the outcome outward.
- The topic response omits `defer_date` today while the task and goal responses already carry it, so the topic wire struct gains a field the other two already have.
- The frontend type definitions are generated from the Go structs by `make types`, so the new fields reach the browser without a hand edit.
- The e2e suite already seeds a fixture row deferred far beyond the window in each of the three views, so the end-to-end assertion is a flip of an existing check rather than new scaffolding.
- `docs/frontend-card-render.md` is the existing home of the card-render rules and is the document this change updates.

## Acceptance Criteria

- [ ] **AC1 — a beyond-window row is emitted by all three list paths.** Evidence: `go test -race -count=1 ./pkg/board/...` exits 0; `grep -rho 'deferred far future' pkg/board/*_test.go | wc -l` prints `3` — one table entry per list path (tasks, goals, topics), and only the tasks path has one today; and `grep -rhc 'Deferred).To(BeTrue' pkg/board/*_test.go | awk '{s+=$1} END {print s}'` prints at least `3`, so each path asserts the flag rather than only naming the fixture.
- [ ] **AC2 — the topic response carries its defer date.** Evidence: `go test -race -count=1 ./pkg/board/...` exits 0 with an assertion that a deferred `api.TopicResponse` carries a non-nil `DeferDate`, and `grep -c 'DeferDate' pkg/api/api.go` prints at least `3` (task, goal and topic structs).
- [ ] **AC3 — the browser renders the deferred card in each view.** Evidence: `make e2e` exits 0, and `e2e/deferred_visibility_test.go` asserts, for `/?view=tasks`, `/?view=goals` and `/?view=topics`, that the far-future fixture card is present exactly once, that its class list contains `deferred`, and that its text contains the defer date rendered as its `YYYY-MM-DD` prefix — the fixture is seeded with a full timestamp, so the card formats it and the assertion names the formatted string, never the raw value. The same file's header comment is updated, because it currently states that a far-future defer is absent. Plus `grep -c 'task-card.deferred' frontend/src/styles.css` prints `1` and the rule it matches sets `border-left` and `opacity` to the same values the existing `.task-card.upcoming` rule sets.
- [ ] **AC4 — the card sinks below upcoming and above held, and never lands in Done.** Evidence: `make test-frontend` exits 0, with one `bucketCards` case asserting a single column ordering of `["active", "upcoming", "deferred", "hold"]` and a second asserting a deferred card whose phase is `done` lands in the `todo` column.
- [ ] **AC5 — widening the window moves the row into the upcoming group.** Evidence: one board table entry with a defer of exactly `100h` asserts `Deferred` true and `Upcoming` false at `UpcomingHours: 8`, and `Deferred` false and `Upcoming` true at `UpcomingHours: 168`; `go test -race -count=1 ./pkg/board/...` exits 0.
- [ ] **AC6 — nothing that exists today changes.** Evidence: the existing `no defer date` and `deferred in the past` table entries still assert the row is present with `Deferred` false and `Upcoming` false; `git diff origin/master -- frontend/src/components/Toolbar.tsx` prints nothing; `git diff origin/master -- pkg/handler/ | grep -c 'upcoming_hours'` prints `0` (that grep exits 1 on a zero count, so read the printed `0`, not the exit status); `go test -race -count=1 ./pkg/board/...` exits 0.
- [ ] **AC7 — the documentation and the changelog record the behaviour.** Evidence: `docs/frontend-card-render.md` gains a row in "What every card renders" for the defer date and a sentence stating the deferred group sinks between upcoming and held — verified by `grep -c 'defer date' docs/frontend-card-render.md` printing at least `1` and `grep -c 'deferred group' docs/frontend-card-render.md` printing at least `1`; the two Go doc comments that still state the old rule are rewritten — `grep -c 'beyond the window is hidden' pkg/board/tasks.go` prints `0` and `grep -c 'omitted from the list entirely' pkg/api/api.go` prints `0`, the second mattering because `make types` copies that comment into the generated browser types; `CHANGELOG.md` gains a `## Unreleased` section carrying one `feat:` bullet that names deferred rows sinking — verified by `awk '/^## /{sec=$0} /deferred rows sink/{print sec}' CHANGELOG.md` printing `## Unreleased` (run before any release cut renames that heading); `make precommit` exits 0.

## Verification

### Container-executable

```bash
make precommit
```

This is the only command a prompt may carry in its own verification block. It runs the Go tests and the frontend tests, and it is the check the three table entries and the two `bucketCards` cases turn from failing to passing.

### Operator-executable

Run on the host, never inside the prompt container: the e2e suite downloads a browser, drives the real binary and binds its own ports, and every `git diff origin/master` probe in AC6 fails under `hideGit: true` because the container has no working `.git`.

```bash
make e2e
git diff origin/master -- frontend/src/components/Toolbar.tsx
```

## Desired Behavior

1. A row whose defer date is beyond the upcoming window appears in its own phase column rather than being omitted from the response — in all three views, from one shared rule.
2. Such a row is rendered greyed, with the same left-border colour and opacity the upcoming treatment already uses.
3. Within a column the order is active, then upcoming, then deferred, then held.
4. A deferred card displays its own defer date.
5. Widening the upcoming window past a row's defer date moves that row from the deferred group into the upcoming group — one rule, two renderings.
6. A row with no defer date, or a defer in the past, renders exactly as it does today: present, not marked deferred, and not marked upcoming.
7. A deferred row whose phase is `done` is placed in the todo column, the same way a held row already is: parked work is not finished work.

## Constraints

- The wire field is named `deferred` on all three responses, emitted always as a boolean; `defer_date` is added to the topic response on the same terms the task and goal responses already carry it.
- The frontend type definitions are generated from the Go structs. They are never edited by hand.
- The upcoming-window default and its server-side maximum are unchanged, and the toolbar's window options are unchanged.
- No persisted filter state and no new query parameter.
- A held card's rendering and every column's identity are unchanged.
- Existing tests keep passing; the completed/lookback behaviour is untouched.
- `docs/frontend-card-render.md` remains the single description of what a card renders; the new row belongs there, not in a new document.
- `bucketCards` in `frontend/src/model.ts` is the frozen name of the column-bucketing unit the frontend assertions drive; it is named in AC4 deliberately, as a contract, not as incidental implementation detail.

## Failure Modes

| Trigger | Expected behavior | Recovery |
|---|---|---|
| `defer_date` is unparseable | the list call returns an error, exactly as today — the row is not silently treated as deferred | the list call's error body names the invalid `defer_date` value; operator corrects the frontmatter |
| A stale `frontend/dist` after the type regeneration | the browser keeps rendering the previous bundle and the deferred group does not appear | rebuild the frontend before verifying; the e2e target builds it first by design |
| A `defer_date` sits exactly on the window boundary | the row is upcoming, not deferred — the boundary test is `after`, not `at or after`, and it is unchanged by this work | none needed; the existing boundary behaviour is the specified one |
| The defer date is written date-only in the frontmatter | the row is still classified correctly, because the existing parser accepts both forms | none needed; no new parsing is introduced |
| The e2e fixture teardown runs before a sibling spec reads the same vault | the fixture rows are missing and the assertion fails as an absence | keep the teardown in the suite's own teardown hook, as today; the existing removability test proves the fixtures can be cleaned up without disturbing a sibling |

## Security / Abuse Cases

The change widens what an existing list endpoint returns by rows that already pass every existing filter and vault selection. It adds no parameter, no input, and no new route, so the request surface is unchanged.

## Suggested Decomposition

| # | Prompt focus | Covers DBs | Covers ACs | Depends on |
|---|---|---|---|---|
| 1 | The shared rule returns a deferred outcome; all three list paths emit it, and the wire structs carry `deferred` plus the topic's `defer_date` | 1, 5, 6 | 1, 2, 5, 6 | — |
| 2 | The frontend buckets and renders the deferred group with its date, the styles give it the grey treatment, the types are regenerated, and the e2e assertion flips | 2, 3, 4, 7 | 3, 4 | prompt 1 (reads the new fields) |
| 3 | The card-render doc and the changelog record the behaviour | — (records DBs 1-7) | 7 | prompts 1 and 2 |

Rationale: prompt 1 establishes the wire contract every later layer reads; prompt 2 consumes it in the browser and proves it there; prompt 3 records the behaviour once both are in.

## Do-Nothing Option

The board keeps silently hiding parked work. Every deferred row stays discoverable only by searching the vault by hand, and a row deferred far enough out is indistinguishable from a deleted one — the exact failure that cost days of invisibility on a review task in August.
