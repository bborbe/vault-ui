---
status: verifying
approved: "2026-12-06T14:43:29Z"
generating: "2026-12-06T14:46:58Z"
prompted: "2026-12-06T15:05:20Z"
verifying: "2026-12-06T21:41:39Z"
branch: dark-factory/flagged-row-state-badge
task: 475421cc-f766-56a0-b0fe-41d56f5e037b
---

## Summary

- The board already shows why claude-wrapper holds a flagged row, and already shows a live chip while a session runs.
- What it cannot show is the wrapper's coarse verdict: whether that row is broken and needs a human, or merely waiting and will resolve itself.
- This adds that verdict as a marker on every flagged, non-terminal card, read from the wrapper's `flagged-states` endpoint.
- A card shows "state unknown" when the wrapper cannot be reached, instead of a false "running" or "broken".
- Rows the wrapper excludes, and unflagged cards, are left exactly as they are today.

## Problem

On 2026-12-06 the operator read a flagged `in_progress` card on the board as being worked. It was not: its worker had been resumed about ten times while waiting for a release tag, the wrapper marked the row `progress-stalled` and stopped reopening it, and the tag had since shipped. The same trace found 21 flagged rows held that way while the board showed them as ordinary work. Distinguishing "waiting, leave it alone" from "broken, needs a human" currently takes a manual walk through the wrapper log, the task file and GitHub.

## Goal

Every flagged, non-terminal card carries the wrapper's own verdict for that row — broken, waiting, or waiting on the operator — visibly distinct from a row that is running, and reads "state unknown" rather than guessing when the wrapper cannot be reached. The board never derives that verdict itself.

## Non-goals

- Not a change to claude-wrapper's classifier, its reason codes, or what it decides.
- Not a second reason-to-wording table: the marker's own text is one word per state, and the longer `reason` detail stays with the existing hold chip.
- Not a badge for `manager-liveness` lapses, for `excluded` rows, or for unflagged cards.
- Not a change to the live-session chip, the hold chip's existing wording, or any other board behaviour.

## Assumptions

- claude-wrapper serves `GET /api/1.0/flagged-states` and is at least v0.88.0, the release that added it.
- The payload is per family — `families[]` each with `family`, `ticked`, `ticked_at`, `counts`, `total` and `rows[]` — and each row carries `key`, `state` and `reason`.
- A row's `state` is one of `running`, `waiting`, `waiting-on-operator`, `broken`, `excluded`. The `counts` object keys these with underscores (`waiting_on_operator`); the row `state` value uses hyphens. They are different tokens and the marker reads the row `state`.
- `CLAUDE_WRAPPER_URL` is already set where vault-ui runs; `pkg/openable` depends on the same variable.
- An older wrapper answers 404, which the fail-open path renders as "state unknown" rather than an error.

## Acceptance Criteria

- [ ] `make precommit` exits 0, including the frontend test run.
  - evidence: exit code
- [ ] The new read client's unit suite covers the fail-open contract and both key shapes — `go test ./pkg/flaggedstate/ -count=1` exits 0, and `go test ./pkg/flaggedstate/ -v` names a spec for each of: `503 no-tick-yet` yields `known=false`; an unknown key yields `known=false`; an `excluded` row yields `known=false`; a family with `ticked: false` yields `known=false` for every card in that family; a session-id key resolves to its row; a `<vault>/<kind>/<name>` key resolves to its row; two families' identical row names do not collide.
  - evidence: stdout match — seven named specs present, exit 0
- [ ] A **card** rendered with a `flagged_state` payload carries the marker class and text for its row's state, and the right absence for the rest. In `frontend/src/components/Card.test.tsx`, rendering `Card` with a stubbed payload (as `App.test.tsx` does with tasks): `broken` → class `flagged-state-broken`, text `broken`; `waiting` → `flagged-state-waiting`, text `waiting`; `waiting-on-operator` → `flagged-state-waiting-on-operator`, text `waiting on you`; `running` → no `flagged-state-*` class and no marker text; `excluded` → none; an unflagged card → none; `known: false` → `flagged-state-unknown`, text `state unknown`.
  - evidence: `npm test` inside `make precommit` exits 0 with those seven cases named
- [ ] The three non-running states are distinguishable in the rendered DOM: each has its own glyph, and in `frontend/src/styles.css` `flagged-state-waiting-on-operator` shares one rule (a selector group) with `flagged-state-broken` and shares no rule with `flagged-state-waiting`.
  - evidence: the same Vitest file asserts the three rendered glyphs differ, and `grep -n 'flagged-state-broken' frontend/src/styles.css` shows `flagged-state-waiting-on-operator` in that same selector group
- [ ] A board scenario stubbing `flagged-states` with one row per state renders the matching marker on each flagged card, and the `503 no-tick-yet` and `ticked: false` cases render `flagged-state-unknown` on every flagged card with no other `flagged-state-*` class present.
  - evidence: `make e2e` exits 0 with the named scenario passing
- [ ] The state is passed through, never re-derived: the emitted class is a pure function of `flagged_state.state`, the new code contains no `progressStallThreshold` comparison, no `defer_date` read and no `blocked_by` read used to choose a state, and no second reason-to-wording map exists.
  - evidence: negative evidence — the `Card.test.tsx` case asserts the same `flagged_state.state` produces the same class regardless of every other card field (flag, status, session state, blockers); `grep -rnE 'progressStallThreshold|defer_date|blocked_by' pkg/flaggedstate` prints nothing; and `grep -rn 'reasonLabels' pkg frontend/src` matches only `pkg/openable/reason.go`
- [ ] `CHANGELOG.md` carries an entry under `## Unreleased`, and `docs/frontend-card-render.md` describes the new marker.
  - evidence: `awk '/^## /{sec=$0} /flagged[- ]state/{print sec; exit}' CHANGELOG.md` prints `## Unreleased`; `grep -c 'flagged-state' docs/frontend-card-render.md` is ≥ 1

## Verification

### Container-executable (runs inside the YOLO container at prompt time)

- `make precommit` — format, vet, Go tests, frontend tests and frontend checks pass
- `go test ./pkg/flaggedstate/ -count=1` — the new client's suite passes
- `grep -rnE 'progressStallThreshold|defer_date|blocked_by' pkg/flaggedstate` — prints nothing

### Operator-executable (runs on the host after PR merge)

- `make e2e` — Playwright board scenarios pass (needs Chromium and a free port)
- After the release tag is deployed, read the served board on `:8000` and compare five cards' markers against `curl -s localhost:18090/api/1.0/flagged-states` for the same keys

## Desired Behavior

1. The board reads claude-wrapper's `GET /api/1.0/flagged-states` server-side and keeps each row's `state`, addressable both by session id and by `(vault, kind, name)`, refreshed on the same short interval the existing wrapper reads use.
2. Each of the three card payloads (task, goal, topic) carries a `flagged_state` object with `state` and `known`, generated into `frontend/src/types.ts` by the repo's existing tygo step. The row's `reason` stays with the hold chip and is not forwarded.
3. A flagged, non-terminal card renders a marker from that object: `broken` → `flagged-state-broken`, `waiting` → `flagged-state-waiting`, `waiting-on-operator` → `flagged-state-waiting-on-operator`, `running` → no marker. When the card already shows a hold chip the marker renders inside it; when it does not, the marker renders on its own.
4. The three non-running states are distinguishable at a glance: each has its own glyph and its own colour, and `waiting-on-operator` sits in the same "needs a human" colour family as `broken` rather than the `waiting` one.
5. When the endpoint is unreachable, answers non-200, or answers `503 no-tick-yet` — and for any family whose payload says `ticked: false` — the affected cards render `flagged-state-unknown` with the text `state unknown`, and no card claims `broken`, `waiting` or `waiting-on-operator`.
6. A row whose state is `excluded`, and any unflagged card, receives no marker. A flagged card whose key is absent from a ticked family's `rows[]` renders `state unknown` — the wrapper answered but did not classify that row, which is a transient race rather than a verdict.

## Constraints

- Read the wrapper the way `pkg/openable` already does: base URL from `CLAUDE_WRAPPER_URL` defaulting to `http://localhost:18090`, a 3 s client timeout (`openable.DefaultTimeout`), and a **fail-open** contract — an unreachable or unparseable wrapper yields no state values and never an error; the affected cards render `state unknown`, and no other board behaviour changes.
- The read happens server-side and travels to the browser inside the existing board payload. The browser must not be asked to call the wrapper directly.
- Do not change `pkg/openable`'s openable behaviour or the hold chip's existing wording and suppression rules. `api.HoldResponse` (in `pkg/api/api.go`) stays as it is; the new state is its own `flagged_state` field, not a widening of the hold.
- Do not add a reason-to-wording map anywhere beyond `pkg/openable/reason.go`, which keeps its current contents.
- Unflagged cards, terminal cards and every existing board view keep their current rendering.
- Existing tests must pass unchanged.
- Do NOT commit — dark-factory handles git.

## Failure Modes

| Trigger | Expected behavior | Recovery |
|---|---|---|
| Wrapper unreachable | Every flagged card shows `state unknown`; the board still renders | Restart the wrapper; `curl -s localhost:18090/api/1.0/flagged-states` returns 200 with `families[].ticked: true`, and the board's next refresh replaces `state unknown` |
| Endpoint answers `503 no-tick-yet` | Same as unreachable | Wait one tick; the same `curl` shows a ticked family |
| A family reports `ticked: false` while its siblings are ticked | That family's cards show `state unknown`; its siblings render normally | Wait for that family's next tick |
| Endpoint answers an unrecognised `state` value | Treated as unknown — no state class | Extend the mapping when the wrapper adds a state |
| Endpoint returns a malformed body | Same as unreachable: `state unknown`, no error | Restart the wrapper; confirm the `curl` parses |
| Reason code absent from the shared labels | Unchanged: the hold chip keeps its `⏸ held: <code>` fallback; the marker is unaffected | Add the label to `pkg/openable/reason.go` if the detail matters |
| Two families hold a row of the same name | Each resolves within its own family | — |
| Endpoint names a row with no card on the board | No marker; nothing else changes | — |
| The read cache is refreshed while a request renders | The render sees one consistent snapshot; the existing `pkg/openable` `holds` mutex is the pattern to follow | — |

## Security / Abuse

The endpoint is loopback-only and refuses non-loopback callers. This change keeps it server-side: vault-ui reads it over loopback and carries the resulting `state` — never the `reason` — to the browser inside the board payload, which is the same trust boundary the hold chip already crosses. No new browser-reachable surface is created and the browser never calls the wrapper. No user input reaches the endpoint; the row keys are vault-controlled identifiers already rendered on the board.

## Suggested Decomposition

| # | Prompt focus | Covers DBs | Covers ACs | Depends on |
|---|---|---|---|---|
| 1 | `flagged-states` read client: fail-open fetch, dual-key lookup, family separation, `ticked` handling, unit suite | 1 | 2 | — |
| 2 | Payload plumbing: `flagged_state` on the three card responses, tygo regeneration, board wiring | 2 | 1 | prompt 1 |
| 3 | Marker render on the card: glyphs, colours, unknown state, placement inside or beside the hold chip; Vitest card tests; CHANGELOG + docs | 3, 4, 5, 6 | 3, 4, 6, 7 | prompt 2 |
| 4 | Playwright board scenario: one row per state, the 503 case, the `ticked: false` case, the `excluded` and unflagged negatives | — | 5 | prompt 3 |

Rationale: prompt 1 establishes the client contract. Prompt 2 is the serialization seam between Go and React and must land before any render code can compile against the type. Prompt 3 is the only user-visible change and carries the tests that make it verifiable in-container. Prompt 4 is the host-only belt-and-braces layer over states the live endpoint cannot produce on demand.

## Do-Nothing Option

The board keeps showing a stalled row as ordinary work. The operator keeps tracing wrapper logs, task files and GitHub by hand to learn whether a flagged row is progressing, and the 2026-12-06 misread — a shipped release read as active work — recurs. The cost is not a defect but a repeated manual investigation; the classification already exists and is already served.
