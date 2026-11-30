---
status: draft
spec: [041-deferred-rows-sink-to-column-bottom]
created: "2026-11-30T13:24:33Z"
branch: dark-factory/deferred-rows-sink-to-column-bottom
---

<summary>
- The card-render document now records that a parked card shows its own defer date.
- The same document states that the deferred group sinks between the upcoming and held groups.
- The changelog records the behaviour under a new unreleased section.
- The stale "beyond the window is hidden" wording is gone from the rule's Go comments.
- No behaviour changes in this prompt; it records what the previous two prompts shipped.
</summary>

<objective>
Record the shipped deferred-row behaviour in the project's own documentation and changelog, and verify the stale rule wording is gone from the Go doc comments that the browser types are generated from.
</objective>

<context>
Read `docs/frontend-card-render.md` (the single description of what a card renders) and `docs/dod.md` (its "Documentation" section requires a `CHANGELOG.md` entry under `## Unreleased`).

The two preceding prompts already changed the behaviour and the wire fields. This prompt only records it:
- `docs/frontend-card-render.md` gains a defer-date row in "What every card renders" and a sentence about the deferred group.
- `CHANGELOG.md` gains a `## Unreleased` section with one `feat:` bullet.
- The Go doc comments were corrected alongside the behaviour change; this prompt verifies the old wording is gone.

Coding guides (in-container paths):
- `/home/node/.claude/plugins/marketplaces/coding/docs/changelog-guide.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/documentation-guide.md`
</context>

<requirements>
1. **Add the defer-date row** to the "What every card renders" table in `docs/frontend-card-render.md`. Add a row whose description contains the literal lowercase phrase "defer date", for example:

```
| Defer date | `.card-deferred` when the card's `deferred` flag is set; the `.deferred-badge` shows the card's own defer date as its `YYYY-MM-DD` prefix. |
```

2. **State the sinking order** in `docs/frontend-card-render.md`. Add a sentence (a short paragraph after the "What every card renders" table is fine) that contains the literal lowercase phrase "deferred group", for example:

```
Within a column the deferred group sinks between the upcoming cards and the held cards, and a deferred card is never placed in Done.
```

3. **Add the changelog entry** in `CHANGELOG.md`. Insert a new `## Unreleased` section immediately below the file's intro (above the topmost existing `## vX.Y.Z` heading), carrying exactly one `feat:` bullet that names the behaviour. The bullet text must contain the phrase "deferred rows sink" so the acceptance probe can find it. For example:

```markdown
## Unreleased

- feat: **deferred rows sink to the bottom of their column.** A task, goal or topic deferred beyond the upcoming window is no longer dropped from the board: all three list paths emit it with a `deferred` flag and its own `defer_date`, the card renders it greyed with its date, and `bucketCards` places it between the upcoming and held groups (never in Done). Widening the upcoming window moves the row into the upcoming group.
```

4. **Verify the stale Go comments are gone.** The rule's comment in `pkg/board/tasks.go` and the topic-response comment in `pkg/api/api.go` were rewritten by the backend prompt. Confirm `grep -c 'beyond the window is hidden' pkg/board/tasks.go` prints `0` and `grep -c 'omitted from the list entirely' pkg/api/api.go` prints `0`. If either prints a nonzero count, rewrite that comment to describe the deferred outcome (a defer beyond the window is visible and marked deferred; a topic deferred beyond the window is emitted with `deferred` true) and run `make types` so `frontend/src/types.ts` picks up the corrected comment.

5. **Acceptance self-check (run these and confirm the printed values; they are the spec's AC7 evidence).**
    - `grep -c 'defer date' docs/frontend-card-render.md` must print at least `1`.
    - `grep -c 'deferred group' docs/frontend-card-render.md` must print at least `1`.
    - `grep -c 'beyond the window is hidden' pkg/board/tasks.go` must print `0`.
    - `grep -c 'omitted from the list entirely' pkg/api/api.go` must print `0`.
    - `awk '/^## /{sec=$0} /deferred rows sink/{print sec}' CHANGELOG.md` must print `## Unreleased`.

</requirements>

<constraints>
- `docs/frontend-card-render.md` stays the single description of what a card renders; do not add a new document.
- Do not change any behaviour, wire field, style, or test in this prompt — it records only.
- Do not touch `frontend/src/components/Toolbar.tsx`.
- The changelog bullet goes under `## Unreleased`, not under a version heading.
- Existing tests must keep passing.
- Do NOT commit — dark-factory handles git.
</constraints>

<verification>
Run `make precommit` — must pass. It is the container check; the documentation probes below are self-checks in the requirements, not commands this block runs.
</verification>
