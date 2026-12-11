---
status: completed
spec: [044-flagged-row-state-badge]
summary: 'Added pkg/flaggedstate: a fail-open client and briefly cached store for claude-wrapper''s GET /api/1.0/flagged-states, keyed by session id and vault/kind/name, plus api.FlaggedStateResponse, 15 passing Ginkgo specs (94.4% coverage), and a CHANGELOG entry.'
execution_id: 475421cc-f766-56a0-b0fe-41d56f5e037b-exec-203-spec-044-flagged-state-client
dark-factory-version: dev
created: "2026-12-06T15:00:00Z"
queued: "2026-12-06T15:11:49Z"
started: "2026-12-06T15:11:53Z"
completed: "2026-12-06T15:18:48Z"
branch: dark-factory/flagged-row-state-badge
task: 475421cc-f766-56a0-b0fe-41d56f5e037b
---

# Read claude-wrapper's flagged-states verdict, fail-open, keyed two ways

<summary>
- vault-ui can now ask claude-wrapper, once per short interval, for the wrapper's coarse verdict on every flagged row.
- Each row's verdict is held in memory and can be looked up either by the row's session id or by its vault/kind/name identity.
- A wrapper that is down, answers an error, or sends an unparseable body yields no verdicts at all and never an error, so the board still renders.
- A family the wrapper has not ticked yet yields no verdicts, so its cards will read "state unknown" rather than a guess.
- A row the wrapper marks `excluded`, an unknown key, and an unrecognised state all yield "not known" rather than a verdict.
- Two families that each hold a row of the same name resolve within their own family and never collide.
- The package's test suite names a spec for each of the fail-open and key-shape contracts the spec requires.
</summary>

<objective>
Create `pkg/flaggedstate`: a server-side client and a briefly cached, fail-open store for claude-wrapper's `GET /api/1.0/flagged-states` endpoint, exposing each row's coarse `state` (and whether it is known) addressable by session id and by `(vault, kind, name)`. This prompt builds and unit-tests the package only; it is not wired into the board yet.
</objective>

<context>
Read `CLAUDE.md` for project conventions (gitignored, mounted when present).

Read these existing files first — this package deliberately mirrors `pkg/openable`:
- `pkg/openable/openable.go` — `DefaultBaseURL`, `DefaultTimeout`, `NewClient(baseURL string, client *http.Client) Client`, the `httpClient.Rows` request/parse shape, and the error wrapping with `github.com/bborbe/errors`.
- `pkg/openable/holds.go` — `DefaultInterval`, the `Lookup`/`Holds` interfaces, `NewHolds(HoldsParams)`, the `Refresh`/`Run` loop, the mutex-guarded index, `Generation`, and the `Changed` callback.
- `pkg/openable/reason.go` — the `api.HoldResponse` construction pattern (for reference only; do NOT copy reason labels).
- `pkg/openable/openable_suite_test.go` — the Ginkgo suite bootstrap to mirror.
- `pkg/openable/openable_test.go` — the `serve(payload, status)` httptest helper and the `Describe`/`It` style to mirror.
- `pkg/api/api.go` — `HoldResponse`, the wire-type conventions, and the nullable-pointer rule.

The wrapper contract (from the spec):
- `GET /api/1.0/flagged-states`
- payload: `families[]`, each with `family`, `ticked`, `ticked_at`, `counts`, `total`, `rows[]`.
- each row: `key`, `state`, `reason`.
- row `state` is one of `running`, `waiting`, `waiting-on-operator`, `broken`, `excluded`. The `counts` object uses underscore keys (`waiting_on_operator`); those are a different token and are NOT read. The store reads the row `state` only.

Docs to follow:
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-glog-guide.md`
</context>

<requirements>
1. **Create the package `pkg/flaggedstate`** with a BSD license header matching the sibling files. Files: `flaggedstate.go` (types + client), `states.go` (store), `flaggedstate_suite_test.go` (Ginkgo bootstrap, `package flaggedstate_test`, `TestFlaggedState`), `flaggedstate_test.go` (specs). The test package is `flaggedstate_test` and imports the package as `github.com/bborbe/vault-ui/pkg/flaggedstate`.

2. **Constants and types.** In `flaggedstate.go`:
   ```go
   const (
       DefaultBaseURL = openable.DefaultBaseURL
       DefaultTimeout = openable.DefaultTimeout
       DefaultInterval = openable.DefaultInterval
       flaggedStatesPath = "/api/1.0/flagged-states"

       StateRunning           = "running"
       StateWaiting           = "waiting"
       StateWaitingOnOperator = "waiting-on-operator"
       StateBroken            = "broken"
       StateExcluded          = "excluded"
   )

   type Row struct {
       Key    string `json:"key"`
       State  string `json:"state"`
       Reason string `json:"reason"`
   }

   type Family struct {
       Family   string         `json:"family"`
       Ticked   bool           `json:"ticked"`
       TickedAt string         `json:"ticked_at"`
       Counts   map[string]int `json:"counts"`
       Total    int            `json:"total"`
       Rows     []Row          `json:"rows"`
   }

   type envelope struct {
       Families []Family `json:"families"`
   }
   ```
   Import `github.com/bborbe/vault-ui/pkg/openable` for the three default constants. `Reason` is parsed but never forwarded by this package.

3. **Client.** Mirror `openable.NewClient` and `httpClient.Rows` exactly, at path `flaggedStatesPath`:
   ```go
   type Client interface {
       Families(ctx context.Context) ([]Family, error)
   }

   func NewClient(baseURL string, client *http.Client) Client
   ```
   A blank `baseURL` falls back to `DefaultBaseURL`; a nil client falls back to `&http.Client{Timeout: DefaultTimeout}`. `Families` does one GET, closes the body, returns an error (wrapped with `github.com/bborbe/errors`) on a non-200 or an unparseable body, and otherwise returns `payload.Families`.

4. **Store interfaces.** In `states.go`:
   ```go
   type Lookup interface {
       // State returns claude-wrapper's verdict for the row. Known is true only for
       // a classified state (running, waiting, waiting-on-operator, broken). An
       // excluded row returns Known=false with State=="excluded" so the caller can
       // suppress the marker. An unknown/absent/unticked row returns the zero
       // value (Known=false, State=="").
       State(sessionID, vault, kind, name string) api.FlaggedStateResponse
       Generation() uint64
   }

   type States interface {
       Lookup
       Refresh(ctx context.Context) bool
       Run(ctx context.Context) error
   }

   type StatesParams struct {
       Client   Client
       Interval time.Duration
       Changed  func()
   }

   func NewStates(params StatesParams) States

   // Key is the join key of one row in the wrapper's own form: vault/kind/name.
   func Key(vault, kind, name string) string { return vault + "/" + kind + "/" + name }
   ```
   This prompt also adds the wire type the store returns, to `pkg/api/api.go`, because `Lookup.State` returns it:
   ```go
   // FlaggedStateResponse is claude-wrapper's coarse verdict for a flagged row:
   // the state it reports and whether that verdict is known. The board passes it
   // through to the card and never derives it.
   type FlaggedStateResponse struct {
       State string `json:"state"`
       Known bool   `json:"known"`
   }
   ```
   Add only this struct to `pkg/api/api.go`; prompt 2 adds the `flagged_state` fields that use it and regenerates `frontend/src/types.ts`. Do not add any other api type here.

5. **Store internals and Refresh.** Keep:
   ```go
   type states struct {
       params     StatesParams
       mu         sync.RWMutex
       rows       map[string]api.FlaggedStateResponse
       ticked     map[string]bool
       generation uint64
   }
   ```
   `NewStates` defaults a non-positive `Interval` to `DefaultInterval` and starts with empty maps. `Refresh`:
   - build `nextRows := map[string]api.FlaggedStateResponse{}` and `nextTicked := map[string]bool{}`.
   - call `params.Client.Families(ctx)`; on error, log at `glog.V(3).Infof("[FlaggedState] cannot read claude-wrapper flagged-states: %v", err)` and leave both maps empty (fail-open — never return the error).
   - on success, for every family set `nextTicked[family.Family] = family.Ticked`. For every family whose `Ticked` is true, index each row under its raw `Key` with the normalised verdict.
   - normalise a row's state: `running`/`waiting`/`waiting-on-operator`/`broken` → `{State: <state>, Known: true}`; `excluded` → `{State: "excluded", Known: false}`; any other value → the zero value `{}`.
   - under the write lock, compare both maps with `reflect.DeepEqual` to the stored maps; if either changed, replace both, increment `generation`, and after unlocking call `params.Changed` when non-nil. Return whether it changed.

6. **State lookup.** `State(sessionID, vault, kind, name string)` under the read lock:
   - if `!ticked[vault]` (family absent or `ticked: false`) → return the zero value. This is what makes a `ticked: false` family read as not-known for every card in it, even if the family carried rows.
   - if `sessionID != ""` and `rows[sessionID]` exists → return it.
   - if `rows[Key(vault, kind, name)]` exists → return it.
   - otherwise return the zero value.
   Indexing by the raw `Key` is what lets a session-id key and a `vault/kind/name` key both resolve, and keeps two families' identically named rows apart because their `vault/kind/name` keys differ.

7. **Run.** `Run(ctx)` calls `Refresh(ctx)` once, then refreshes once per `Interval` until `ctx.Done()`, returning nil on cancellation. Mirror `openable`'s `Run` exactly (timer, select, reset). It never returns an error.

8. **Unit suite — named specs.** `flaggedstate_test.go` must contain a Ginkgo spec whose `It` description contains each of these exact phrases (the auditor greps the verbose output):
   - `503 no-tick-yet yields known=false` — serve `503`, `Refresh`, assert `State("", vault, "task", name).Known` is false for a card that the pre-503 payload had classified.
   - `an unknown key yields known=false` — a ticked family with a different key; assert `Known` false.
   - `an excluded row yields known=false` — a ticked family with a row whose state is `excluded`; assert `Known` false (and, for the caller's benefit, `State == StateExcluded`).
   - `a family with ticked: false yields known=false for every card in that family` — a family with `ticked: false` carrying rows; assert `Known` false for those keys.
   - `a session-id key resolves to its row` — a ticked family with a row keyed by a session id; assert the state.
   - `a <vault>/<kind>/<name> key resolves to its row` — a ticked family with a row keyed `vault/kind/name`; assert the state.
   - `two families' identical row names do not collide` — two ticked families each holding a row of the same bare name, with different states and different vault prefixes; assert each resolves to its own state.
   Also cover: the client parses a valid payload; an unreachable server / non-200 / malformed body yields an error from the client and an empty store from `Refresh`; `Refresh` advances `Generation` only when the set changes and calls `Changed` once; `Run` returns nil when the context is cancelled. Use a `serve(payload string, status int) *httptest.Server` helper like `openable_test.go`.

9. **Boundary test.** The session-id and `vault/kind/name` lookup cases are the boundary this package crosses; do not replace them with a struct-equality assertion. Each named spec must call `State` and assert on the returned `Known`/`State` values.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Fail-open is the contract: an unreachable, non-200 or unparseable wrapper yields no verdicts and never an error.
- Read only the row `state`; never read `counts`, never build a reason-to-wording map, and never forward `reason` from this package.
- No `progressStallThreshold`, `defer_date` or `blocked_by` reference anywhere in `pkg/flaggedstate`.
- Do not change `pkg/openable` behaviour, its `reasonLabels`, or `api.HoldResponse`.
- No new dependency beyond what `go.mod` already has (`github.com/bborbe/errors`, `github.com/golang/glog`, Ginkgo/Gomega).
- Existing tests must pass unchanged.
</constraints>

<verification>

```
export PATH=/usr/local/go/bin:$PATH
go test ./pkg/flaggedstate/ -count=1
go test ./pkg/flaggedstate/ -v | grep -q "503 no-tick-yet yields known=false"
go test ./pkg/flaggedstate/ -v | grep -q "an unknown key yields known=false"
go test ./pkg/flaggedstate/ -v | grep -q "an excluded row yields known=false"
go test ./pkg/flaggedstate/ -v | grep -q "a family with ticked: false yields known=false for every card in that family"
go test ./pkg/flaggedstate/ -v | grep -q "a session-id key resolves to its row"
go test ./pkg/flaggedstate/ -v | grep -q "a <vault>/<kind>/<name> key resolves to its row"
go test ./pkg/flaggedstate/ -v | grep -q "two families' identical row names do not collide"
make precommit
```

All commands must exit 0. `make precommit` runs format, vet, the Go tests and the frontend checks; it may build the frontend on a clean checkout (`npm ci`), which is expected. The seven `grep -q` lines are the AC's named-spec evidence.
</verification>
