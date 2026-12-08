---
status: completed
spec: [044-flagged-row-state-badge]
summary: Rendered the wrapper's flagged_state as a distinct broken/waiting/waiting-on-operator/unknown marker on flagged non-terminal cards, with styling, tests, docs and changelog.
execution_id: vault-ui-flagged-prompts-exec-205-flagged-state-marker
dark-factory-version: v0.201.1
created: "2026-12-06T19:30:00Z"
queued: "2026-12-06T18:42:14Z"
started: "2026-12-06T21:33:39Z"
completed: "2026-12-06T21:37:19Z"
branch: dark-factory/flagged-row-state-badge
task: 475421cc-f766-56a0-b0fe-41d56f5e037b
---

# Render the wrapper's state as a card marker

<summary>
- Every flagged, non-terminal card shows the wrapper's verdict at a glance.
- Broken, waiting and waiting-on-operator each get their own glyph and colour.
- Waiting-on-operator reads in the same "needs a human" colour family as broken, not the waiting one.
- Running, excluded and unflagged cards show no marker.
- A card whose wrapper answer is missing reads "state unknown" instead of guessing.
- When a hold chip is already on the card the marker sits inside it; otherwise it stands on its own.
- The card component gains a focused unit test suite naming each case.
- The changelog and the card-render doc describe the new marker.
</summary>

<objective>
Render the `flagged_state` payload as a visible marker on flagged, non-terminal cards, with distinct glyphs and colours for the three non-running states and a "state unknown" fallback, so the operator can tell a broken row from a waiting one without walking the wrapper log.
</objective>

<context>
Read before changing anything:
- `frontend/src/components/Card.tsx` — the `Card` component and the `HoldReasonRow` hold chip.
- `frontend/src/components/Board.tsx` — how `Card` is invoked.
- `frontend/src/model.ts` — `isTerminal`, `CardKind`, `Card`.
- `frontend/src/types.ts` — the generated `FlaggedStateResponse` and `flagged_state?` field added by the previous prompt. Never hand-edit this file.
- `frontend/src/styles.css` — the `.card-hold-reason` / `.hold-reason` section (around line 1694) is the visual precedent.
- `frontend/src/App.test.tsx` — the Vitest + Testing Library render style to match. `frontend/src/components/Card.test.tsx` does not exist yet; create it.
- `docs/frontend-card-render.md` — the card-render reference to extend.

Read the coding plugin guides at `/home/node/.claude/plugins/marketplaces/coding/docs/go-react-web-ui-guide.md` and `/home/node/.claude/plugins/marketplaces/coding/docs/changelog-guide.md`.
</context>

<requirements>
1. In `frontend/src/components/Card.tsx`, read the payload as `const flaggedState = (card as { flagged_state?: FlaggedStateResponse }).flagged_state;` (import the generated `FlaggedStateResponse` type from `../types`).
2. Compute the marker from `flag`, `isTerminal(status)` and `flaggedState` with this precedence, and render nothing for the first matching no-marker case:
   1. `!flag || isTerminal(status) || !flaggedState` → no marker (an older payload with no `flagged_state` also renders nothing).
   2. `flaggedState.state === "excluded"` → no marker.
   3. `flaggedState.state === "running"` → no marker.
   4. `flaggedState.known === false` → unknown marker.
   5. `flaggedState.state === "broken"` → broken marker.
   6. `flaggedState.state === "waiting"` → waiting marker.
   7. `flaggedState.state === "waiting-on-operator"` → waiting-on-operator marker.
   8. any other state with `known === true` → unknown marker (defensive; the store never emits this).
   The class must be a pure function of the `flagged_state` payload (its `state` and `known`) and the flag/terminal gates. `known` is part of the passed-through payload, not a re-derivation. Never choose it from `status`, `session_state`, `defer_date`, `blocked_by`, blockers, the hold reason, or any other card field.
3. Marker markup and classes:
   - broken → wrapper class `flagged-state flagged-state-broken`, glyph `✖`, label `broken`
   - waiting → `flagged-state flagged-state-waiting`, glyph `◷`, label `waiting`
   - waiting-on-operator → `flagged-state flagged-state-waiting-on-operator`, glyph `✋`, label `waiting on you`
   - unknown → `flagged-state flagged-state-unknown`, glyph `?`, label `state unknown`
   Render `<span className={wrapperClass} title={...}><span className="flagged-state-glyph">{glyph}</span><span className="flagged-state-label">{label}</span></span>`. Put the state-to-`{glyph,label}` mapping in one map named `FLAGGED_STATE_MARKERS` (or similar) — do NOT name it `reasonLabels` and do not add a reason-to-wording map.
4. Placement: when the card renders the hold chip, the marker renders inside the same `.hold-reason` span; when it does not, the marker renders in its own `<div className="card-flagged-state">`. Refactor `HoldReasonRow` without changing its existing wording or suppression rules: extract the chip's gate into a `visibleHold(card, flag, status): HoldResponse | null` helper that returns the hold only when it renders today (the existing `!hold || !flag || isTerminal` gate, the `not-absent` + `session_state === "live"` suppression, and the `blocked` + card-blockers suppression). The parent computes `const hold = visibleHold(...)` and `const marker = <FlaggedStateMarker .../>`, passes the marker into `HoldReasonRow` when `hold` is non-null, and renders `<div className="card-flagged-state">{marker}</div>` when `hold` is null and a marker exists.
5. In `frontend/src/styles.css`, add:
   - a `.flagged-state` layout rule (inline-flex, `flex-shrink: 0` so the chip cannot ellipsis it, gap, font-size ~0.7rem, padding, pill radius) that lists no state class;
   - a colour rule whose selector group is `.flagged-state-broken, .flagged-state-waiting-on-operator` (the "needs a human" red family) — `grep -n 'flagged-state-broken' frontend/src/styles.css` must show `flagged-state-waiting-on-operator` in the same group;
   - a separate `.flagged-state-waiting` colour rule (a neutral/blue "will resolve itself" family);
   - a separate `.flagged-state-unknown` colour rule (muted slate).
   No selector group may list both `.flagged-state-waiting-on-operator` and `.flagged-state-waiting`.
6. Create `frontend/src/components/Card.test.tsx` (Vitest + `@testing-library/react`, matching `App.test.tsx`). Render `Card` directly with `kind="task"`, a `TaskResponse` stub (`as unknown as TaskResponse`), an `actions` object whose nine `CardActions` methods are `vi.fn()`, `now={new Date()}`, `starting={new Set()}`, `activeAssignees={[]}`. Add these seven named cases (exact descriptions):
   - `renders the broken marker` → `.flagged-state-broken` present, `.flagged-state-label` text `broken`, payload `{state:"broken", known:true}`
   - `renders the waiting marker` → `.flagged-state-waiting`, label `waiting`, `{state:"waiting", known:true}`
   - `renders the waiting-on-operator marker` → `.flagged-state-waiting-on-operator`, label `waiting on you`, `{state:"waiting-on-operator", known:true}`
   - `renders no marker for a running state` → no `.flagged-state` and no `[class*="flagged-state-"]`, `{state:"running", known:true}`
   - `renders no marker for an excluded state` → none, `{state:"excluded", known:false}`
   - `renders no marker on an unflagged card` → none even with `{state:"broken", known:true}` and `flag:false`
   - `renders state unknown when the wrapper did not answer` → `.flagged-state-unknown`, label `state unknown`, `{state:"", known:false}`
   Add two more cases:
   - `uses a distinct glyph for each non-running state` → render broken, waiting and waiting-on-operator, collect each `.flagged-state-glyph` text, assert the set has size 3.
   - `derives the class only from the flagged state` → with `flag:true` and `{state:"broken", known:true}`, render with varied non-terminal `status` (`in_progress`, `hold`, `next`), `session_state` (`live`, absent), and `blockers` (`["Other"]`, `[]`); assert `.flagged-state-broken` is present every time.
7. Add the CHANGELOG bullet: it must contain the literal `flagged-state` and describe the marker (states, unknown fallback, placement). **Check first whether `## Unreleased` already exists.** If it does, append the bullet to the end of that existing section — do NOT insert a second `## Unreleased` heading above it. If it does not, create it above the topmost `## v…` heading. A duplicate heading is invisible to the `awk` guard below, so after editing assert `grep -c '^## Unreleased$' CHANGELOG.md` prints exactly `1`.
8. In `docs/frontend-card-render.md`, add the marker to the "What every card renders" table and a short paragraph: it renders on flagged, non-terminal cards from the wrapper's `flagged_state`, one class per state (`flagged-state-broken`, `flagged-state-waiting`, `flagged-state-waiting-on-operator`, `flagged-state-unknown`), it sits inside the hold chip when one renders and in its own `.card-flagged-state` row otherwise, and running/excluded/unflagged cards show nothing.
9. Before finishing, re-run `<verification>` and walk each acceptance criterion this prompt covers against the change.
</requirements>

<constraints>
- The state is passed through, never re-derived: the emitted class is a pure function of the `flagged_state` payload; no `progressStallThreshold` comparison, no `defer_date` read and no `blocked_by` read chooses a state.
- No second reason-to-wording map: `grep -rn 'reasonLabels' pkg frontend/src` must match only `pkg/openable/reason.go`.
- Do not change the live-session chip, the hold chip's existing wording or suppression rules, or any other board behaviour.
- Do not add a marker for `manager-liveness` lapses, `excluded` rows, or unflagged cards.
- Do not hand-edit `frontend/src/types.ts`; it is generated.
- Existing tests must pass unchanged.
- Do NOT commit — dark-factory handles git.
</constraints>

<verification>
make precommit
grep -n 'flagged-state-broken' frontend/src/styles.css
grep -c 'flagged-state' docs/frontend-card-render.md
awk '/^## /{sec=$0} /flagged[- ]state/{print sec; exit}' CHANGELOG.md
test "$(grep -c '^## Unreleased$' CHANGELOG.md)" = "1"
test -z "$(grep -rl 'reasonLabels' pkg frontend/src | grep -v 'pkg/openable/reason.go')"
! grep -rqE 'progressStallThreshold|defer_date|blocked_by' pkg/flaggedstate
</verification>
