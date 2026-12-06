---
status: completed
spec: [044-flagged-row-state-badge]
summary: Added the Scenario 003 Playwright board spec that drives the real binary against a stubbed claude-wrapper flagged-states endpoint, with fixture pages per state, a mutable stub, and state-unknown fallbacks.
execution_id: vault-ui-flagged-prompts-exec-206-flagged-state-e2e
dark-factory-version: v0.201.1
created: "2026-12-06T19:35:00Z"
queued: "2026-12-06T18:42:14Z"
started: "2026-12-06T21:37:25Z"
completed: "2026-12-06T21:41:39Z"
pr-url: https://github.com/bborbe/vault-ui/pull/317
branch: dark-factory/flagged-row-state-badge
task: 475421cc-f766-56a0-b0fe-41d56f5e037b
---

# Prove the marker in a real browser board scenario

<summary>
- The end-to-end board suite stubs claude-wrapper's flagged-states endpoint.
- A flagged card is seeded for each state the wrapper can report.
- The suite asserts each flagged card shows its matching marker.
- Running, excluded and unflagged cards are asserted to show no marker.
- A 503 answer makes every flagged card read "state unknown" with no other state class.
- A family that has not ticked makes every flagged card read "state unknown".
- The stub is reset after each spec so one case cannot strand the next.
- The scenario is documented alongside the existing board scenarios.
</summary>

<objective>
Add a Playwright board scenario that drives the real binary with a stubbed `flagged-states` endpoint, proving the full Go-to-JSON-to-React path renders the right marker per state and falls back to "state unknown" when the wrapper is down or a family has not ticked.
</objective>

<context>
Read before changing anything:
- `e2e/harness.go` — `stubHandler`, `stubItem`, `stubItemFor`, `stubFrontmatter`, `startBinary`, `seedFixture`, `taskBody`, `pageBody`.
- `e2e/e2e_suite_test.go` — `BeforeSuite`/`AfterEach`/`AfterSuite` and the stub restore.
- `e2e/board_views_test.go` — the spec style (`newPage`, `Eventually`, `countOf`, `clickView`).
- `e2e/outage_test.go` — how a spec mutates stub state and restores it.
- `e2e/role_badge_test.go` — a small marker assertion to mirror.
- `scenarios/001-board-views-and-filters.md` and `scenarios/002-task-mutations.md` — the scenario document format.
- `frontend/src/components/Card.tsx` — the marker classes added by the previous prompt (`flagged-state-broken`, `flagged-state-waiting`, `flagged-state-waiting-on-operator`, `flagged-state-unknown`).

This suite is run by `make e2e`, which is operator-only (needs Chromium and a free port) and is deliberately not part of `make precommit`. The code you add here must still compile in the container.
</context>

<requirements>
1. In `e2e/harness.go`, add `Flag bool \`json:"flag,omitempty"\`` to `stubItem` and set it in `stubItemFor` from `front["flag"] == "true"`, so a seeded flagged page reaches the board as `flag: true` (the board's `item.Flag`).
2. Add a mutable stub for claude-wrapper's endpoint:
   - package-level `stubFlaggedStatesStatus int` defaulting to `http.StatusOK` and `stubFlaggedStatesBody string` defaulting to the one-row-per-state payload below, plus a `resetFlaggedStatesStub()` helper that restores both defaults.
   - `mux.HandleFunc("/api/1.0/flagged-states", ...)` in `stubHandler` that writes `stubFlaggedStatesStatus` and `stubFlaggedStatesBody`. Guard the two variables with a small mutex (or set them only from spec code between requests) so a handler never reads a torn value.
   Default body (the vault-cli name in the fixture is `fixture`):
   ```json
   {"families":[{"family":"fixture","ticked":true,"ticked_at":"2026-12-06T18:00:00Z",
     "counts":{"running":1,"waiting":1,"waiting_on_operator":1,"broken":2,"excluded":1},"total":6,
     "rows":[
       {"key":"fixture/task/Broken Fixture Task","state":"broken","reason":"progress-stalled"},
       {"key":"fixture/task/Waiting Fixture Task","state":"waiting","reason":"parked-until"},
       {"key":"fixture/task/Waiting On Operator Fixture Task","state":"waiting-on-operator","reason":"parked-on-pr"},
       {"key":"fixture/task/Running Fixture Task","state":"running","reason":""},
       {"key":"fixture/task/Excluded Fixture Task","state":"excluded","reason":""},
       {"key":"fixture/task/Unflagged Fixture Task","state":"broken","reason":"progress-stalled"}
     ]}]}
   ```
   The unflagged task's row proves the card's flag gate: the wrapper classifies it, but an unflagged card must show no marker.
3. In `startBinary`, add `"CLAUDE_WRAPPER_URL="+stubURL` to `cmd.Env` after `os.Environ()`, so both the flagged-state read and the existing openable read point at the stub instead of the operator's live wrapper.
4. In `seedFixture`, add these task pages to `25 Tasks` (all `status: in_progress`, `phase: execution`): `Broken Fixture Task`, `Waiting Fixture Task`, `Waiting On Operator Fixture Task`, `Running Fixture Task`, `Excluded Fixture Task` with `flag: true`, and `Unflagged Fixture Task` with no flag. Add a small `flaggedTaskBody(title string, flag bool)` helper next to `taskBody` that writes the same page shape with a `flag: true` line only when `flag` is true; do not change `taskBody`'s existing call sites.
5. Add `e2e/flagged_state_test.go` (`//go:build e2e`, package `e2e`) with `var _ = Describe("Scenario 003: flagged rows show their wrapper state", ...)`:
   - `It("renders the marker for each non-running state on its flagged card")` — with the default stub, `newPage("/")`, then `Eventually` each assertion with a 15s timeout:
     - `.task-card:has-text('Broken Fixture Task') .flagged-state-broken` count 1 and its `.flagged-state-label` text `broken`;
     - `.task-card:has-text('Waiting Fixture Task') .flagged-state-waiting` count 1;
     - `.task-card:has-text('Waiting On Operator Fixture Task') .flagged-state-waiting-on-operator` count 1;
     - `.task-card:has-text('Running Fixture Task')` has zero `[class*="flagged-state-"]`;
     - `.task-card:has-text('Excluded Fixture Task')` has zero `[class*="flagged-state-"]`;
     - `.task-card:has-text('Unflagged Fixture Task')` has zero `[class*="flagged-state-"]`.
   - `It("renders state unknown on every flagged card when the wrapper is down")` — set `stubFlaggedStatesStatus = http.StatusServiceUnavailable` and a `503 no-tick-yet` body, restore with `DeferCleanup(resetFlaggedStatesStub)`, then `Eventually` with a 35s timeout: each of the five flagged cards shows `.flagged-state-unknown` and zero `.flagged-state-broken`, `.flagged-state-waiting`, `.flagged-state-waiting-on-operator`; the unflagged card still shows zero `[class*="flagged-state-"]`. The 35s window covers the store's 20s refresh.
   - `It("renders state unknown for a family that has not ticked")` — set `stubFlaggedStatesBody` to a family with `"ticked":false` and the same rows, restore with `DeferCleanup(resetFlaggedStatesStub)`, then the same unknown assertions with a 35s timeout.
6. Add `resetFlaggedStatesStub()` to the suite-level `AfterEach` in `e2e/e2e_suite_test.go`, next to `unblockStreams()` and the stub restore, so a failed spec cannot strand the next one with a 503 or an unticked family.
7. Add `scenarios/003-flagged-state-marker.md` with frontmatter `status: draft`, the `# Scenario 003: ...` title, a "Validates that ..." line, and Setup / Action / Expected / Cleanup checkboxes: the board shows a marker per state on flagged cards, no marker on running/excluded/unflagged, and "state unknown" on every flagged card when the endpoint is down or a family has not ticked. Note it is run by `make e2e`.
8. Before finishing, re-run `<verification>` and walk each acceptance criterion this prompt covers against the change.
</requirements>

<constraints>
- The read stays server-side; the browser must never call the wrapper directly.
- Do not change existing scenarios or existing e2e specs; add to them only by seeding new fixture pages and a new stub route.
- Do not add a refresh-interval knob: the store keeps the existing wrapper read interval (20s); the 35s waits absorb it.
- Existing tests must pass unchanged.
- Do NOT commit — dark-factory handles git.
</constraints>

<verification>
go vet -tags e2e ./e2e/
grep -n 'flagged-states' e2e/harness.go
grep -n 'CLAUDE_WRAPPER_URL' e2e/harness.go
make precommit
</verification>
