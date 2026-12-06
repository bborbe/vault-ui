---
status: rejected
originalStatus: approved
spec: [044-flagged-row-state-badge]
created: "2026-12-06T15:00:00Z"
queued: "2026-12-06T17:54:09Z"
branch: dark-factory/flagged-row-state-badge
task: 475421cc-f766-56a0-b0fe-41d56f5e037b
rejected: "2026-12-06T18:42:10Z"
rejectedReason: superseded by the regenerated 2/3/4-flagged-state-* set, which matches the landed pkg/flaggedstate client (State returns state+known); these were written against the earlier client API and would not compile
---

# Render the wrapper's verdict as a marker on each flagged card

<summary>
- A flagged card now shows the wrapper's own verdict as a small marker: broken, waiting, or waiting on you.
- Each of the three states has its own glyph and its own colour, and "waiting on you" shares the "needs a human" colour family with "broken" rather than the waiting one.
- A card the wrapper has not classified reads "state unknown" instead of claiming broken, waiting or waiting on you.
- A card whose row the wrapper excludes, a running row, and a card the board did not give a verdict to show no marker at all.
- When the card already shows the wrapper's hold chip the marker sits inside it; otherwise the marker gets its own row.
- The marker's class depends only on the verdict the server sent; the component never re-derives the state from dates, blockers or flags.
- A Vitest suite pins each case, the stylesheet groups the two "needs a human" states, the changelog records the feature, and the card-rendering doc describes it.
</summary>

<objective>
Render the `flagged_state` verdict on the shared `Card` component, with distinct glyphs and colours, a "state unknown" fallback, and placement inside or beside the existing hold chip. Add the Vitest card suite, the stylesheet rules, the changelog entry and the card-rendering doc update.
</objective>

<context>
Read `CLAUDE.md` for project conventions.

Read these first:
- `frontend/src/components/Card.tsx` — the whole component, especially `HoldReasonRow` and how `flag`, `status` and `isTerminal(status)` gate it. The class names are the e2e suite's contract; do not rename existing ones.
- `frontend/src/types.ts` — the generated `FlaggedStateResponse` and the `flagged_state?: FlaggedStateResponse` field on the three responses (added by prompt 2). Never hand-edit this file.
- `frontend/src/model.ts` — `isTerminal(status)`, `CardKind`, and the `Card` union.
- `frontend/src/App.test.tsx` — the stubbed-payload render style (`routeMock`, `as unknown as TaskResponse[]`).
- `frontend/src/styles.css` — the `.card-hold-reason` / `.hold-reason` block near line 1698 and the `.hold-badge` block near line 1248, so the new marker reads as a sibling badge, not a new visual language.
- `docs/frontend-card-render.md` — the "What every card renders" table and the "Adding an affordance" steps.
- `CHANGELOG.md` — it currently starts at `## v0.131.2`; there is no `## Unreleased` section yet.

Docs:
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-react-web-ui-guide.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/changelog-guide.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/documentation-guide.md`
</context>

<requirements>
1. **Add a marker component** in `frontend/src/components/Card.tsx` (same file; no new component file needed). Import `FlaggedStateResponse` from `../types` alongside `HoldResponse`. Add:
   ```tsx
   const FLAGGED_STATE_GLYPHS: Record<string, string> = {
     broken: "⛔",
     waiting: "⏳",
     "waiting-on-operator": "🙋",
   };
   const FLAGGED_STATE_LABELS: Record<string, string> = {
     broken: "broken",
     waiting: "waiting",
     "waiting-on-operator": "waiting on you",
   };

   function FlaggedStateMarker({ state, known }: FlaggedStateResponse) {
     if (state === "excluded") return null;
     if (!known) {
       return (
         <span className="flagged-state flagged-state-unknown" title="claude-wrapper has not classified this row">
           <span className="flagged-state-glyph">?</span>
           <span className="flagged-state-label">state unknown</span>
         </span>
       );
     }
     const glyph = FLAGGED_STATE_GLYPHS[state];
     const label = FLAGGED_STATE_LABELS[state];
     if (!glyph || !label) return null; // running, and any unrecognised state, render nothing
     return (
       <span className={`flagged-state flagged-state-${state}`} title={`claude-wrapper: ${label}`}>
         <span className="flagged-state-glyph">{glyph}</span>
         <span className="flagged-state-label">{label}</span>
       </span>
     );
   }
   ```
   Add a sibling predicate so an empty wrapper row is never emitted:
   ```tsx
   function markerVisible(fs?: FlaggedStateResponse): boolean {
     if (!fs) return false;
     if (fs.state === "excluded") return false;
     if (!fs.known) return true; // state unknown
     return Boolean(FLAGGED_STATE_GLYPHS[fs.state]); // running and unrecognised states render nothing
   }
   ```
   The class is a pure function of the verdict (`state` plus `known`); the component must NOT read `flag`, `status`, `session_state`, `defer_date`, `blocked_by` or `blockers` to choose it. `excluded` is checked before `!known` so an excluded row never renders "state unknown".

2. **Extract the hold-chip predicate** so placement and rendering agree. In `Card.tsx`, pull the current early-return conditions of `HoldReasonRow` into a function:
   ```tsx
   function showHoldChip(card: CardModel, flag: boolean, status?: string): boolean {
     const hold = (card as { hold_reason?: HoldResponse }).hold_reason;
     if (!hold || !flag || isTerminal(status)) return false;
     if (hold.reason === "not-absent" && (card as { session_state?: string }).session_state === "live") return false;
     const cardBlockers = (card as { blockers?: string[] }).blockers ?? [];
     if (hold.reason === "blocked" && cardBlockers.length > 0) return false;
     return true;
   }
   ```
   `HoldReasonRow` keeps its existing markup and title. **Keep the `!hold` check inline** — write `if (!hold || !showHoldChip(card, flag, status)) return null;`. Replacing the whole early-return with only `if (!showHoldChip(card, flag, status)) return null;` loses TypeScript's narrowing of `hold` to non-null, so every later `hold.blockers` / `hold.label` / `hold.summary` read fails with TS2532 under `"strict": true` and `make precommit` fails at `tsc`.

3. **Place the marker.** In `Card`, read `const flaggedState = (card as { flagged_state?: FlaggedStateResponse }).flagged_state;` and `const holdChip = showHoldChip(card, flag, status);`.
   - Pass `flaggedState` into `HoldReasonRow` as a new prop. Inside the rendered `.hold-reason` span, after the existing label/summary/PR children, render `{flaggedState && <FlaggedStateMarker {...flaggedState} />}` so the marker sits inside the chip.
   - Replace the existing unconditional `<HoldReasonRow ... />` call with:
     ```tsx
     {holdChip && <HoldReasonRow card={card} flag={flag} status={status} flaggedState={flaggedState} />}
     {!holdChip && markerVisible(flaggedState) && (
       <div className="card-flagged-state">
         <FlaggedStateMarker {...flaggedState!} />
       </div>
     )}
     ```
   Do not render a marker for an unflagged or terminal card: prompt 2 already leaves `flagged_state` null there, so the `flaggedState &&` guard is the only gate needed and the component must not re-check flag/status (see requirement 1).

4. **Stylesheet.** In `frontend/src/styles.css`, add a block near the `.card-hold-reason` rules. The "needs a human" rule MUST be a single-line selector group so `grep -n 'flagged-state-broken' frontend/src/styles.css` shows `flagged-state-waiting-on-operator` on the same line:
   ```css
   .card-flagged-state {
       display: flex;
       padding-top: 0.25rem;
       min-width: 0;
   }

   .flagged-state {
       display: inline-flex;
       align-items: center;
       gap: 3px;
       font-size: 0.7rem;
       font-weight: 600;
       line-height: 1rem;
       padding: 1px 7px;
       border-radius: 999px;
       white-space: nowrap;
   }

   .flagged-state-glyph { flex-shrink: 0; }
   .flagged-state-label { font-weight: 600; }

   /* needs a human: waiting-on-operator shares this rule with broken */
   .flagged-state-broken, .flagged-state-waiting-on-operator { background: #7f1d1d; color: #fee2e2; }
   /* each has its own colour within that family */
   .flagged-state-broken { background: #b91c1c; }
   .flagged-state-waiting-on-operator { background: #9a3412; }

   /* resolves itself: its own cool family, sharing no rule with the two above */
   .flagged-state-waiting { background: #1e3a8a; color: #dbeafe; }

   .flagged-state-unknown { background: #334155; color: #cbd5e1; }
   ```
   The three non-running states therefore have three different glyphs (`⛔`, `⏳`, `🙋`) and three different colours, and `flagged-state-waiting` never appears in a selector group with the other two.

5. **Vitest suite.** Create `frontend/src/components/Card.test.tsx`. Render the real `Card` with a stubbed task payload (as `App.test.tsx` does), passing all required props (`kind="task"`, `actions` with a `vi.fn()` for every handler, `now={new Date()}`, `starting={new Set()}`, `activeAssignees={[]}`). Cover:
   - `broken` → `container.querySelector(".flagged-state-broken")` exists and its text contains `broken`;
   - `waiting` → `.flagged-state-waiting` exists and text contains `waiting`;
   - `waiting-on-operator` → `.flagged-state-waiting-on-operator` exists and text contains `waiting on you`;
   - `running` → no element whose class contains `flagged-state-`, and the rendered text does not contain `running`;
   - `excluded` → no element whose class contains `flagged-state-`;
   - an unflagged card with no `flagged_state` → no `flagged-state-` element;
   - `{ state: "", known: false }` → `.flagged-state-unknown` exists and text contains `state unknown`;
   - the three glyphs differ: render each of broken/waiting/waiting-on-operator and assert the three `.flagged-state-glyph` text contents are pairwise different;
   - placement: with a `hold_reason` and `flag: true`, status `in_progress`, the marker is inside `.hold-reason`; with no `hold_reason`, it is inside `.card-flagged-state`;
   - pass-through: rendering the same `flagged_state` (`{state:"broken", known:true}`) on cards whose `flag`, `status`, `session_state` and `blockers` differ yields the same `.flagged-state-broken` class. (The card keeps `flagged_state` in this test; absence is the only thing that suppresses the marker.)

6. **Docs.** In `docs/frontend-card-render.md`, add a row to the "What every card renders" table:
   `| Flagged state | `.flagged-state-broken` / `.flagged-state-waiting` / `.flagged-state-waiting-on-operator` (or `.flagged-state-unknown` reading `state unknown`) from the card's `flagged_state`; rendered inside `.hold-reason` when a hold chip is present, otherwise in its own `.card-flagged-state` row. `running`, `excluded` and an absent `flagged_state` render nothing. |`
   Also note that the class is a pure function of `flagged_state.state` (plus `known`) and is never derived from card dates, blockers or flags.

7. **CHANGELOG.** Add the bullet under `## Unreleased`: the board now shows claude-wrapper's own coarse verdict on every flagged card — broken, waiting, or waiting on you, with "state unknown" when the wrapper cannot be reached — read from its `flagged-states` endpoint and never derived by the board. **Check first whether `## Unreleased` already exists.** If it does, append the bullet to the end of that existing section — do NOT insert a second `## Unreleased` heading above it. If it does not, create it above the topmost `## v…` heading. A duplicate heading is invisible to the `awk` guard below, so after editing assert `grep -c '^## Unreleased$' CHANGELOG.md` prints exactly `1`.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Never hand-edit `frontend/src/types.ts`; it is generated.
- Do not rename or remove any existing class the e2e suite asserts (`.task-card`, `.goal-card`, `.topic-card`, `.task-title-link`, `.menu-btn`, `.start-btn`, `.jump-btn`, `.live-badge`, `.hold-badge`, `.card-hold-reason`, `.hold-reason`).
- Do not change the live-session chip, the hold chip's existing wording, or its suppression rules.
- The marker's verdict class must be a pure function of the server-sent `flagged_state`; no `progressStallThreshold`, `defer_date` or `blocked_by` logic.
- Do not add a reason-to-wording map; the marker text is one word per state, and the longer detail stays with the existing hold chip.
- Existing tests must pass unchanged.
</constraints>

<verification>

```
export PATH=/usr/local/go/bin:$PATH
make precommit
cd frontend && npx vitest run src/components/Card.test.tsx && cd ..
grep -n "flagged-state-broken" frontend/src/styles.css
grep -c "flagged-state" docs/frontend-card-render.md
awk '/^## /{sec=$0} /flagged[- ]state/{print sec; exit}' CHANGELOG.md
test "$(grep -c '^## Unreleased$' CHANGELOG.md)" = "1"
test -z "$(grep -rl 'reasonLabels' pkg frontend/src | grep -v '^pkg/openable/reason.go$')"
```

All commands must exit 0. The `grep -n "flagged-state-broken"` output must include `flagged-state-waiting-on-operator` on the same line (the shared "needs a human" selector group). The doc count must be at least `1`. The `awk` output must be exactly `## Unreleased`. `make precommit` runs format, vet, the Go tests and the frontend tests (it installs `node_modules` via `npm ci`), so the explicit Vitest run after it is the named card suite. `make e2e` is the operator's gate, not this prompt's.
</verification>
