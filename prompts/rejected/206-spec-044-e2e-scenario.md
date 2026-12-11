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

# Board scenario: flagged cards show the wrapper's verdict end to end

<summary>
- The end-to-end harness can now serve a fake claude-wrapper flagged-states endpoint that a spec sets per test.
- The fixture vault gains flagged task pages so the board has cards to badge, plus one unflagged control card.
- A board scenario drives the real binary and a real browser: one row per state renders the matching marker.
- The scenario also proves the two "unknown" cases: a wrapper answering 503, and a family the wrapper has not ticked.
- It proves the negatives: running, excluded and unflagged cards render no marker.
- The scenario is documented as a runnable board scenario and wired into `make e2e`, which stays the operator's gate.
</summary>

<objective>
Add a Playwright board scenario that stubs claude-wrapper's `flagged-states` endpoint with one row per state and asserts the rendered markers, plus the `503 no-tick-yet`, `ticked: false`, `excluded`, `running` and unflagged cases. Extend the e2e harness with a mutable wrapper stub, flagged fixture pages, and `CLAUDE_WRAPPER_URL` on the child binary.
</objective>

<context>
Read `CLAUDE.md` for project conventions.

Read these first:
- `e2e/harness.go` — `startStub`/`listenStub`/`stopStub`, `stubHandler`, `stubItem`, `stubItemFor`, `stubList`, `stubFrontmatter`, `seedFixture`, `taskBody`, `startBinary` (the `cmd.Env` list), and the package-level stub vars.
- `e2e/e2e_suite_test.go` — `BeforeSuite` (seed → stub → binary → browser), `AfterEach`, `AfterSuite`, `newPage`.
- `e2e/harness_test.go` — `baseFixtureTaskCount` (currently 7), `TestSeedFixtureParsesThroughTheRealLoader` (asserts the count), `TestStubServesEventStream` (the non-tagged harness-test style).
- `e2e/role_badge_test.go` and `e2e/board_views_test.go` — `countOf`, `Eventually`, and the "positive + absence half" assertion style.
- `e2e/board_views_test.go:256` — `countOf(page playwright.Page, sel string) int`.
- `scenarios/001-board-views-and-filters.md` and `scenarios/002-task-mutations.md` — the scenario markdown format.
- `pkg/flaggedstate/` — the payload shape the wrapper serves (`families[]` with `family`, `ticked`, `ticked_at`, `counts`, `total`, `rows[]`; each row `key`, `state`, `reason`).
- `pkg/factory/api.go` — `CreateFlaggedStates` reads `CLAUDE_WRAPPER_URL`; `CreateHolds` reads the same variable and calls `/api/1.0/openable` on the same base URL.

Docs:
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`

Note: the wrapper store polls on `openable.DefaultInterval` (20 s). Each spec sets its payload and waits with `Eventually(..., "30s", "1s")` for the next poll, the resulting `source_changed` broadcast, and the board's re-read.
</context>

<requirements>
1. **Mutable wrapper stub in `e2e/harness.go`** (no build tag — it must compile under `make precommit`). Add package-level state and helpers:
   ```go
   var (
       wrapperServer *http.Server
       wrapperURL    string
       wrapperMu     sync.Mutex
       wrapperBody   string
       wrapperStatus int
   )

   func startWrapperStub(ctx context.Context) error   // reserve a free port, set wrapperURL, serve the two routes, wait until it answers
   func stopWrapperStub()                             // close the server
   func setFlaggedStates(body string, status int)     // store body+status under wrapperMu
   func resetFlaggedStates()                          // set an empty 200 body: `{"families":[]}`
   ```
   The handler serves:
   - `GET /api/1.0/flagged-states` → the current `wrapperStatus` and `wrapperBody` (read under `wrapperMu`), `Content-Type: application/json`.
   - `GET /api/1.0/openable` → `{"rows":[]}` via `writeStubJSON`, so the existing holds store fails open and emits no hold chips.

2. **Flag on the stub list item.** Add `Flag bool \`json:"flag"\`` to `stubItem` and set it in `stubItemFor`: `Flag: front["flag"] == "true"`. This is what makes a flagged fixture page a flagged card; without it the board's `item.Flag` is false and no marker can render.

3. **Flagged fixture pages.** Add a helper `flaggedTaskBody(title string, flag bool) string` that renders a task page like `taskBody` but with `status: in_progress`, `phase: execution`, and a `flag: %t` frontmatter line. In `seedFixture`, add these six task pages under `25 Tasks`:
   - `Flagged Broken Fixture Task` (flag true)
   - `Flagged Waiting Fixture Task` (flag true)
   - `Flagged Waiting On Operator Fixture Task` (flag true)
   - `Flagged Running Fixture Task` (flag true)
   - `Flagged Excluded Fixture Task` (flag true)
   - `Unflagged Control Fixture Task` (flag false)
   Bump `baseFixtureTaskCount` in `e2e/harness_test.go` from `7` to `13` (and update its comment) so `TestSeedFixtureParsesThroughTheRealLoader` and the cleanup probe stay green.

4. **Point the binary at the wrapper stub.** In `startBinary`'s `cmd.Env`, add `"CLAUDE_WRAPPER_URL="+wrapperURL` beside `VAULT_API_URL`. In `e2e_suite_test.go` `BeforeSuite`, call `Expect(startWrapperStub(ctx)).To(Succeed())` before `startBinary`; in `AfterSuite`, call `stopWrapperStub()`; in `AfterEach`, call `resetFlaggedStates()` so one spec's payload does not leak into the next.

5. **Payload helpers in `e2e/harness.go`.** Add:
   ```go
   type stubFlaggedRow struct {
       Key    string `json:"key"`
       State  string `json:"state"`
       Reason string `json:"reason"`
   }

   func flaggedStatesBody(family string, ticked bool, rows []stubFlaggedRow) string
   ```
   It marshals `{"families":[{"family":family,"ticked":ticked,"ticked_at":"2026-12-06T15:00:00Z","counts":{},"total":len(rows),"rows":rows}]}` with `mustStubJSON`. Use the family name `"fixture"` (the board tries the display name after the vault-cli name, so the join resolves). Use the keys `fixture/task/<page name>`.

6. **Board scenario spec** `e2e/flagged_state_test.go` with `//go:build e2e`. Add a Ginkgo `Describe("Scenario 003: flagged cards carry the wrapper's verdict", ...)` with three specs:
   - **One row per state.** `setFlaggedStates(flaggedStatesBody("fixture", true, <five rows: broken, waiting, waiting-on-operator, running, excluded>), 200)`. Open the board and, with `Eventually(..., "30s", "1s")`, assert:
     - `.task-card .flagged-state-broken` count 1 and its text contains `broken`;
     - `.task-card .flagged-state-waiting` count 1 and its text contains `waiting`;
     - `.task-card .flagged-state-waiting-on-operator` count 1 and its text contains `waiting on you`;
     - the three `.flagged-state-glyph` texts are pairwise different;
     - `.task-card:has-text('Flagged Running Fixture Task') .flagged-state` count 0;
     - `.task-card:has-text('Flagged Excluded Fixture Task') .flagged-state` count 0;
     - `.task-card:has-text('Unflagged Control Fixture Task') .flagged-state` count 0;
     - `.task-card .flagged-state-unknown` count 0.
   - **503 no-tick-yet.** `setFlaggedStates("", 503)`, open/reload, then `Eventually` that `.task-card .flagged-state-unknown` count is 5 (the five flagged cards), and `.task-card .flagged-state-broken`, `.flagged-state-waiting`, `.flagged-state-waiting-on-operator` counts are all 0.
   - **A family with `ticked: false`.** `setFlaggedStates(flaggedStatesBody("fixture", false, <the five rows>), 200)`, then the same unknown-on-five / no-verdict-class assertions.
   Each spec sets its own payload first, so Ginkgo's randomized order cannot leak state; `AfterEach` resets to the empty payload.

7. **Scenario document** `scenarios/003-flagged-row-state-badge.md` (`status: draft`) in the format of `scenarios/001-...`: a one-line "Validates that ..." sentence, Setup (repo checked out, `make build`, `make e2e` runs the Playwright suite against a throwaway vault and a fake wrapper), Action (the three cases above), Expected (the marker per state, `state unknown` on 503 and `ticked: false`, no marker for running/excluded/unflagged), and a note that `make e2e` is the entry point.

8. **Harness test.** Add a plain Go test (no build tag, in `e2e/harness_test.go`) that starts the wrapper stub, sets a payload, and asserts `GET <wrapperURL>/api/1.0/flagged-states` returns the body and status, and that `/api/1.0/openable` returns `{"rows":[]}`. This proves the stub compiles and behaves without a browser.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- `make e2e` needs Chromium and a free admin port, so it is the spec's operator-executable gate, not this prompt's; this prompt only keeps `make precommit` green and makes the tagged suite compile.
- Do not narrow `make e2e`; every existing spec must keep meaning what it did. The flagged fixture pages must not break the existing exact-count assertions (role badge counts, `baseFixtureTaskCount`).
- The wrapper stub must be reachable from the child binary over loopback and must be stopped in `AfterSuite`; do not leak the listener or its goroutines.
- The stub serves `flagged-states` and a fail-open `openable`; it need not serve any other wrapper route.
- No new dependency; use the standard library (`net/http`, `encoding/json`, `sync`) and the existing Playwright/Ginkgo helpers.
- Existing tests must pass unchanged except the `baseFixtureTaskCount` bump the new fixtures require.
</constraints>

<verification>

```
export PATH=/usr/local/go/bin:$PATH
make precommit
go vet -tags e2e ./e2e/
test -z "$(gofmt -l e2e/)" || { gofmt -l e2e/; exit 1; }
test "$(grep -c 'flagged-states' e2e/harness.go)" -ge 1
test "$(grep -c 'flagged-state-unknown' e2e/flagged_state_test.go)" -ge 1
test "$(grep -c 'flagged-state' scenarios/003-flagged-row-state-badge.md)" -ge 1
```

All commands must exit 0. `make precommit` compiles the non-tagged harness and runs the frontend tests; `go vet -tags e2e ./e2e/` compiles the tagged spec; `gofmt` is required because `go fmt ./...` skips build-tagged files. The greps are the evidence that the stub serves the endpoint, the spec asserts the unknown case, and the scenario document names the marker. `make e2e` (Chromium + a free port) is the operator's gate, not run here.
</verification>
