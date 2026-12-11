---
status: completed
spec: [044-flagged-row-state-badge]
summary: Reworked pkg/flaggedstate to expose a fail-open (state, known) lookup that indexes only ticked families, resolves composite then session-id keys, and added the seven named contract specs plus client and Run coverage; CHANGELOG updated.
execution_id: 475421cc-f766-56a0-b0fe-41d56f5e037b-exec-203-flagged-state-read-client
dark-factory-version: dev
created: "2026-12-06T19:20:00Z"
queued: "2026-12-06T18:32:12Z"
started: "2026-12-06T18:32:15Z"
completed: "2026-12-06T18:35:33Z"
branch: dark-factory/flagged-row-state-badge
task: 475421cc-f766-56a0-b0fe-41d56f5e037b
---

# Read claude-wrapper's flagged states into a fail-open lookup

<summary>
- The board server gains a reader for claude-wrapper's per-row flagged-state verdict.
- The reader is fail-open: an unreachable, non-200 or unparseable wrapper yields no verdicts and never an error.
- A row's verdict can be found both by its session id and by its vault, kind and name.
- Rows in a family the wrapper has not ticked are treated as unresolved, not as stale verdicts.
- An excluded row is reported as not a verdict, so the board can leave it unmarked.
- A wrapper that answers an unrecognised state is treated as unresolved rather than guessed at.
- The reader refreshes on the same short interval the existing wrapper read uses.
- The package ships with a unit suite naming each contract case.
</summary>

<objective>
Add a `pkg/flaggedstate` package that reads claude-wrapper's `GET /api/1.0/flagged-states` server-side and exposes a briefly cached, fail-open lookup of each flagged row's coarse verdict, so later prompts can carry that verdict to the board without the browser ever calling the wrapper.
</objective>

<context>
Read the existing wrapper-read pattern before writing anything:
- `pkg/openable/openable.go` — the HTTP client shape to mirror (`NewClient`, `Rows`, `DefaultBaseURL`, `DefaultTimeout`, the `github.com/bborbe/errors` wrapping style).
- `pkg/openable/holds.go` — the store shape to mirror (`Lookup`, `Holds`, `HoldsParams`, `NewHolds`, `Refresh`, `Run`, the `sync.RWMutex`, the `generation` counter, the fail-open `Refresh`).
- `pkg/openable/openable_suite_test.go` and `pkg/openable/openable_test.go` — the Ginkgo bootstrap and test style.

Read the coding plugin guides at `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`, `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md`, and `/home/node/.claude/plugins/marketplaces/coding/docs/go-glog-guide.md`.

There is no `CLAUDE.md` in this repo (it is gitignored). Follow the BSD-2-Clause header every Go file in the repo carries.

claude-wrapper's payload shape (from the spec's Assumptions):

```json
{
  "families": [
    {
      "family": "private-personal",
      "ticked": true,
      "ticked_at": "2026-12-06T18:00:00Z",
      "counts": {"running": 1, "waiting": 2, "waiting_on_operator": 0, "broken": 1, "excluded": 0},
      "total": 4,
      "rows": [
        {"key": "private-personal/task/Foo", "state": "broken", "reason": "progress-stalled"},
        {"key": "sess-abc", "state": "running", "reason": ""}
      ]
    }
  ]
}
```

The row `state` uses hyphens (`waiting-on-operator`); the `counts` object keys use underscores (`waiting_on_operator`). They are different tokens. The verdict comes from the row `state` only — never from `counts`.

Open questions for the reviewer: the spec defines `family` only as a grouping with a `ticked` flag and does not say what a card's family is. This prompt treats `family` purely as a tick gate — rows from a `ticked: false` family are not indexed, so every card that would have resolved there falls back to unknown, and rows from all ticked families are flattened into one index keyed by the raw row key. If two ticked families ever carry the same raw key with different states, first-in-payload wins; the collision spec uses two vaults, which is the shape the board can actually address. A second open question: the spec's acceptance criterion says an `excluded` row yields `known=false` but does not say what `state` it should carry; this prompt returns `("excluded", false)` so the card can suppress it (desired behaviour 6) while an unknown key returns `("", false)`.
</context>

<requirements>
1. Create `pkg/flaggedstate/flaggedstate.go` with the standard BSD-2-Clause header. Its package doc states: it reads claude-wrapper's `flagged-states` endpoint; fail-open is the contract; a wrapper that cannot be reached, answers non-200 or sends an unparseable body yields no states and never an error, so the board renders what it rendered before this package existed.
2. Declare the wire types with exactly these JSON tags:
   - `type Row struct { Key string \`json:"key"\`; State string \`json:"state"\`; Reason string \`json:"reason"\` }`
   - `type Family struct { Family string \`json:"family"\`; Ticked bool \`json:"ticked"\`; TickedAt string \`json:"ticked_at"\`; Counts map[string]int \`json:"counts"\`; Total int \`json:"total"\`; Rows []Row \`json:"rows"\` }`
   - a private `envelope struct { Families []Family \`json:"families"\` }`
   The package never reads `Counts`, `Total`, `TickedAt` or `Reason` to decide a verdict. `Reason` is parsed only because the wire carries it; it is never forwarded.
3. Declare `const flaggedStatesPath = "/api/1.0/flagged-states"` and `const DefaultBaseURL = openable.DefaultBaseURL` (import `github.com/bborbe/vault-ui/pkg/openable`). Add `const DefaultInterval = openable.DefaultInterval` so the store refreshes on the same period the existing wrapper read uses.
4. Declare `type Client interface { Families(ctx context.Context) ([]Family, error) }` and `func NewClient(baseURL string, client *http.Client) Client`, mirroring `openable.NewClient`: a blank `baseURL` falls back to `DefaultBaseURL`; a nil `client` falls back to `&http.Client{Timeout: openable.DefaultTimeout}`; `baseURL` is trimmed of a trailing slash. `Families` performs one GET of `baseURL + flaggedStatesPath` with `http.NewRequestWithContext`, wraps build/do/read/parse errors with `errors.Wrap(ctx, err, ...)`, and returns `errors.Errorf(ctx, "flagged-states returned HTTP %d", response.StatusCode)` for a non-200. It must not special-case 503: the store is what fails open.
5. Create `pkg/flaggedstate/states.go` with the store, mirroring `pkg/openable/holds.go`:
   - `type Lookup interface { State(sessionID, vault, kind, name string) (state string, known bool); Generation() uint64 }`
   - `type States interface { Lookup; Refresh(ctx context.Context) bool; Run(ctx context.Context) error }`
   - `type StatesParams struct { Client Client; Interval time.Duration; Changed func() }`
   - `func NewStates(params StatesParams) States` — a non-positive `Interval` falls back to `DefaultInterval`; returns an empty store that resolves nothing until the first `Refresh`.
   - an unexported `states` with `mu sync.RWMutex`, `index map[string]rowState`, `generation uint64`, where `rowState` is `struct { state string; known bool }`.
6. Add a private `verdict(state string) (string, bool)` mapping exactly:
   - `"running"`, `"waiting"`, `"waiting-on-operator"`, `"broken"` → `(state, true)`
   - `"excluded"` → `("excluded", false)`
   - every other value, including `""` → `("", false)`
   The `excluded` state is returned verbatim with `known=false` so the board and card can suppress it (desired behaviour 6); an unrecognised state is collapsed to `("", false)` so it reads as unknown.
7. `Refresh` mirrors `holds.Refresh`: call `Client.Families(ctx)`; on error log at `glog.V(3).Infof("[FlaggedState] cannot read claude-wrapper flagged states: %v", err)` and continue with an empty map; otherwise build `next` from **only** families whose `Ticked` is true, inserting `next[row.Key] = verdict(row.State)` for each row. Swap under the write lock, bump `generation` only when `!reflect.DeepEqual(old, next)`, and call `Changed` after the unlock when changed. `Refresh` returns the changed bool and never returns an error.
8. `State` resolves in this order under the read lock:
   1. the composite key `vault + "/" + kind + "/" + name`;
   2. when `sessionID` is non-empty, the raw `sessionID`;
   3. otherwise `("", false)`.
   The index is keyed by the row's raw `key`, so a `<vault>/<kind>/<name>` key and a session-id key both resolve without parsing the key. Do not read `defer_date`, `blocked_by`, a progress-stall threshold, the card's status or any other field to choose a state.
9. `Run` mirrors `holds.Run`: `Refresh` once, then once per interval until `ctx` is done; it never returns an error.
10. Add `pkg/flaggedstate/flaggedstate_suite_test.go` mirroring `openable_suite_test.go` (`func TestFlaggedState(t *testing.T)`, `RunSpecs(t, "Flagged State Suite")`).
11. Add `pkg/flaggedstate/states_test.go` in the external `flaggedstate_test` package using Ginkgo/Gomega and `net/http/httptest` (mirror `openable_test.go`'s `serve` helper). It must name these seven specs, one `It` each, with these exact descriptions so `go test -v` shows them:
    - `fails open on 503 no-tick-yet: known=false`
    - `yields known=false for an unknown key`
    - `yields known=false for an excluded row`
    - `yields known=false for every card in a family with ticked=false`
    - `resolves a session-id key to its row`
    - `resolves a <vault>/<kind>/<name> key to its row`
    - `does not collide two families' identical row names`
    For the `ticked=false` case, serve a ticked sibling family as well and assert the sibling's row resolves while the unticked family's row yields `known=false` — so the test proves the tick gate, not an empty payload. For the collision case, serve two ticked families each carrying a row with the same task **name** but different vaults (e.g. `vaultA/task/Same Name` → `broken`, `vaultB/task/Same Name` → `waiting`) and assert each lookup returns its own family's state. Also add: the client parses a valid payload; the client errors on a non-200; the client errors on a malformed body; `Run` returns nil when the context is cancelled (mirror the openable test).
12. Before finishing, re-run `<verification>` and walk each acceptance criterion that this prompt covers (the unit-suite contract) against the change.
</requirements>

<constraints>
- Fail-open is load-bearing: an unreachable, non-200 or unparseable wrapper yields no state values and never an error.
- Read the wrapper server-side only; the browser is never asked to call it.
- Do not forward the row's `reason`; the marker's verdict is the row `state` alone.
- Do not add a reason-to-wording map anywhere; `pkg/openable/reason.go` keeps its current contents.
- Do not change `pkg/openable`'s openable behaviour, the hold chip, or `api.HoldResponse`.
- Do not read `defer_date`, `blocked_by` or a progress-stall threshold to choose a state; `grep -rnE 'progressStallThreshold|defer_date|blocked_by' pkg/flaggedstate` must print nothing.
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.
</constraints>

<verification>
go test ./pkg/flaggedstate/ -count=1
go test ./pkg/flaggedstate/ -v
! grep -rqE 'progressStallThreshold|defer_date|blocked_by' pkg/flaggedstate
make precommit
</verification>
