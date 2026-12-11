---
status: completed
summary: Added claude-wrapper-backed pane.NewWrapperResolver and pane.NewWrapperJumper with httptest coverage, leaving the legacy wezterm/jump-token implementations and their callers untouched
execution_id: vault-ui-wrapper-session-state-exec-209-pane-wrapper-resolver
dark-factory-version: v0.201.3
created: "2026-12-10T00:50:00Z"
queued: "2026-12-10T08:14:11Z"
started: "2026-12-10T08:17:14Z"
completed: "2026-12-10T08:20:58Z"
branch: dark-factory/209-pane-wrapper-resolver
---

# Resolve panes and jump through claude-wrapper

<summary>
- A session's WezTerm pane id comes from claude-wrapper instead of a `wezterm cli list` subprocess
- A jump is asked of claude-wrapper instead of the fleet-jump server and its shared credential
- vault-ui stops reading the jump token file and stops building a WezTerm environment
- A session with no pane answers "no pane" instead of an empty result, so the caller can say so
- The batch pane lookup becomes one request per session; the board's call shape does not change
- The old implementations stay in place in this prompt; they are removed once their last caller moves
</summary>

<objective>
Add claude-wrapper-backed implementations of the pane resolver and the jump, so the board stops running `wezterm` and stops holding the fleet-jump credential. This prompt adds the implementations and their tests; it rewires nothing.
</objective>

<context>
Read `docs/dod.md`, then `docs/pane-resolution.md` for what a pane answer means.

Read `pkg/pane/resolver.go` — `Resolver` has `Resolve(ctx, sessionID) (string, bool)` and `ResolveAll(ctx, sessionIDs) map[string]string`. `ResolveAll` is the shape the board consumes (`pkg/board/tasks.go`, `goals.go`, `topics.go`).

Read `pkg/pane/pane.go` — `PerformJump(ctx, jumpServerURL, paneID, token, timeout)` and `ReadJumpToken(path)` are today's jump path; `pkg/factory/mutations.go` wires them into `mutations.JumpClient`, whose shape is:
```go
type JumpClient interface {
	ReadToken() (string, bool)
	Perform(ctx context.Context, paneID, token string) error
}
```

Read `pkg/wrapperapi/client.go` — `Pane(ctx, sessionID)` returns `PaneID`, and `Jump(ctx, sessionID)` returns `Activated`. A session with no pane answers `404` and `IsNotFound` reports `("no-pane", true)`.

**The jump interface must change from pane id to session id.** The wrapper activates a pane from a *session* id and holds no token; `ReadToken`/`Perform(paneID, token)` cannot express that. `mutations.JumpClient` becomes:
```go
type JumpClient interface {
	Jump(ctx context.Context, sessionID string) error
}
```
The mutation service already holds the session id before it resolves a pane, so the call site has what it needs. Changing that interface and its wiring is a later prompt; this prompt only provides the implementation that satisfies it.
</context>

<requirements>
1. In `pkg/pane/resolver.go`, add `NewWrapperResolver(client wrapperapi.Client) Resolver`.

2. `Resolve` must call `client.Pane(ctx, sessionID)` and return `(pane.PaneID, true)` on success. It returns `("", false)` — never an error — for: an empty session id, a `no-pane` answer, a `not_found` answer, and any other failure (logged at `glog.V(4)`). This matches the existing `Resolver` contract, which has no error return.

3. `ResolveAll` must call `Resolve` once per id and put only the successful answers in the returned map. Document in the method comment that this is N requests where the legacy `resolver` made one `wezterm cli list` — the trade is the removed subprocess and registry read. An empty input returns an empty non-nil map; a cancelled context stops the loop and returns what it has. Also amend the `Resolver` interface doc in `pkg/pane/resolver.go` (~lines 52-57): its "reads the registry once and runs `wezterm cli list` once for the whole batch" sentence describes the legacy `resolver`, not the interface contract.

4. In `pkg/pane/pane.go`, add `NewWrapperJumper(client wrapperapi.Client) Jumper` where `Jumper` is a new interface with `Jump(ctx context.Context, sessionID string) error`. `Jump` calls `client.Jump(ctx, sessionID)` and returns nil when the wrapper answers `activated: true`. A `no-pane` answer returns a sentinel error `ErrNoPane`, declared as `var ErrNoPane = stderrors.New("no pane")` with `stderrors "errors"` imported — the package-level sentinel convention (`github.com/bborbe/errors.New` takes a `ctx` and cannot declare a package var). Detect the answer with `wrapperapi.IsNotFound(err)` returning `("no-pane", true)`, and return the sentinel wrapped so `errors.Is(err, ErrNoPane)` works: `errors.Wrapf(ctx, ErrNoPane, "jump session %s", sessionID)`. An answer with `activated: false` is a failure and returns a wrapped error, not nil. Any other failure is wrapped and returned.

5. Do NOT delete or change `PerformJump`, `ReadJumpToken`, `JumpTokenPath`, `WeztermBinDir`, `BuildSubprocessEnv`, `NewResolver` or the existing `resolver` type in this prompt. They still have callers.

6. Add tests using `httptest.NewServer` — no `wezterm` process, no registry directory, no token file. Cover:
   - `Resolve` returns the pane id from a `200` body;
   - `Resolve` returns `("", false)` for a `404` `no-pane` body, a `404` `not_found` body, a `500`, and an empty session id;
   - `ResolveAll` over three ids where one has no pane returns a map with exactly the two resolved ids;
   - `ResolveAll` with an empty slice makes zero requests;
   - `Jump` returns nil for `{"activated":true}`;
   - `Jump` returns an error for which `errors.Is(err, ErrNoPane)` is true on a `404` `no-pane` body;
   - `Jump` returns a non-nil error for `{"activated":false}`;
   - `Jump` returns a non-nil error that is NOT `ErrNoPane` on a `502` `jump-failed` body.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Do NOT modify any file outside `pkg/pane/`, except the single `## Unreleased` entry in `CHANGELOG.md` that `docs/dod.md` requires.
- Import `github.com/bborbe/vault-ui/pkg/wrapperapi`.
- Follow the existing error idiom (`github.com/bborbe/errors`), never `fmt.Errorf`, never a bare `return err`.
- Every exported identifier needs a GoDoc comment starting with its name.
- No network or filesystem in tests: `httptest` only.
</constraints>

<verification>
Run `ROOTDIR=/workspace go test ./pkg/pane` — must pass.
Run `ROOTDIR=/workspace make precommit` — must pass.

Before you finish: re-run both commands and confirm they pass, then walk each numbered requirement above against the code you wrote and confirm it is satisfied.
</verification>
