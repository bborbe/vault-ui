---
status: completed
summary: 'Verified the branch already contains the complete wrapper rewiring and direct-read deletions: JumpClient is addressed by session id (ErrNoPane→409, other→502), factory constructs one wrapperapi.Client feeding NewWrapperProbe/NewWrapperLiveIDs/NewWrapperResolver/NewWrapperJumper, the board, snapshot, cleanup and classifier use wrapper sources with nil probe meaning indeterminate, the legacy activity/pane/ps code is gone, docs and the Unreleased CHANGELOG entry are updated, the structural grep returns zero lines, and make precommit exits 0.'
execution_id: bdf8df4f-c732-52f5-8804-745c00b78c40-exec-211-wire-and-delete
dark-factory-version: dev
created: "2026-12-10T01:15:00Z"
queued: "2026-12-10T08:26:59Z"
started: "2026-12-12T14:33:28Z"
completed: "2026-12-12T14:35:02Z"
branch: dark-factory/211-wire-and-delete
---

# Wire the wrapper and delete the direct reads

<summary>
- The board, the mutation service and the cleanup pass all read session state from claude-wrapper
- vault-ui no longer reads `~/.claude`, runs `ps`, or runs `wezterm`
- The shared jump credential is no longer read, and the fleet-jump URL is gone
- A jump is addressed by session id, not by pane id
- The code that existed only to support the direct reads is deleted
- The board behaves the same on screen; only where the answers come from changes
</summary>

<objective>
Replace the last direct reads of the harness with claude-wrapper calls and delete the code that served them, so vault-ui's non-test code no longer contains a `~/.claude` path or an `exec.Command`. This is the prompt that makes the structural criterion true.
</objective>

<context>
Read `docs/dod.md`.

Read `pkg/factory/api.go` and `pkg/factory/mutations.go` — every dependency the board and the mutation service receive is constructed here. `pkg/factory/mutations.go` currently builds a `paneJumpClient` from `pane.ReadJumpToken(pane.JumpTokenPath(homeDir))` and `pane.PerformJump(...)`.

Read `pkg/mutations/mutations.go` — `PaneResolver` (`Resolve(ctx, sessionID) (string, bool)`) and `JumpClient` (`ReadToken() (string, bool)`, `Perform(ctx, paneID, token string) error`). The mutation service resolves the pane from the session id before it jumps, so it holds the session id at the call site.

The new implementations are added by `prompts/4-session-wrapper-liveness.md` and `prompts/in-progress/209-pane-wrapper-resolver.md`; this prompt assumes both have landed:
- `activity.NewWrapperProbe(client wrapperapi.Client) activity.TranscriptMtimeGetter`
- `session.NewWrapperLiveIDs(client wrapperapi.Client) session.LiveIDs`
- `pane.NewWrapperResolver(client wrapperapi.Client) pane.Resolver`
- `pane.NewWrapperJumper(client wrapperapi.Client) pane.Jumper` (`Jump(ctx, sessionID) error`, `pane.ErrNoPane`)

`wrapperapi.NewClient(wrapperapi.ConfigFromEnv(), nil)` builds the client. `wrapperapi.ConfigFromEnv()` reads `CLAUDE_WRAPPER_URL` and defaults to `http://localhost:18090`.
</context>

<requirements>
1. In `pkg/mutations/mutations.go`, change `JumpClient` to a single method:
   ```go
   type JumpClient interface {
       Jump(ctx context.Context, sessionID string) error
   }
   ```
   Update every call site in `pkg/mutations/` to pass the session id it already has. Where the service previously mapped a jump failure to a status code, map `pane.ErrNoPane` to `409` with the existing `"no pane resolves for this session"` detail — a deliberate 409→404 change is not in scope — and any other error to `502`, preserving the existing response shape.

2. In `pkg/factory/api.go`, construct one `wrapperapi.Client` and pass it to the new implementations in place of the old ones:
   - the board's transcript probe becomes `activity.NewWrapperProbe(client)`;
   - the board's live-id source becomes `session.NewWrapperLiveIDs(client)`: add a `LiveIDs` field to `sessionsnapshot.Params`, use `LiveSessionIDs(ctx)` in place of the `Scanner` call in `RefreshOnce`, and on `known == false` keep the previous ids — the same behaviour `RefreshOnce` already has when its scanner errors. Do NOT map `known` onto `ClassifyParams.LiveIDsUnknown`; that flag belongs to the attention-store read. Remove `Scanner` from `Params` and from the factory;
   - the pane resolver becomes `pane.NewWrapperResolver(client)`.

3. In `pkg/factory/mutations.go`, replace `paneJumpClient` with `pane.NewWrapperJumper(client)` and delete the `paneJumpClient` type.

4. **Rewire every remaining caller before deleting anything.** The delete list below is unsafe until each of these is done:
   - `pkg/sessionsnapshot/snapshot.go`: set `Params.Probe` to `activity.NewWrapperProbe(client)` and delete the snapshot's own transcript-index set (`transcriptIndexSet`, the `byRoot map[string]*activity.TranscriptIndex` field, and the `activity.DefaultProjectsRoot()` / `activity.NewTranscriptIndex` calls in the refresh).
   - `pkg/board/board.go`: `transcriptProbe()`'s nil-snapshot fallback currently returns `activity.TranscriptMtime` — make it return a probe that answers nil instead.
   - `pkg/cleanup`: replace the `session.ProcessScanner` / `ProcessTable` use (`LiveNames: processTable.LiveSessionNames`) with `session.NewWrapperLiveIDs`, wired through `pkg/factory/cleanup.go`.
   - `pkg/factory/api.go`: `CreatePaneResolver(homeDir)` drops its `homeDir` parameter (it only built the registry dir); update `main.go`'s call.
   - `pkg/mutations`: drop `Deps.HomeDir` and its wiring in `pkg/factory/mutations.go`; **keep `Deps.Scanner`** — `tasks.go` passes it into `pkg/terminate`, which stays on the `ps` scan.
   - `pkg/session/classify.go`: `probe = activity.TranscriptMtime` becomes a nil probe meaning "no transcript signal" (see req 5).

   Then delete the code that existed only for the direct reads, once nothing references it:
   - `pkg/activity/activity.go`: `TranscriptMtime`, `DefaultProjectsRoot`, `DefaultRegistryRoot`, `ReadRegistrySessionIDs`, `TranscriptIndex`, `NewTranscriptIndex`, `homeDir`, `mtimeOrNone`, `transcriptSuffix`.
   - `pkg/pane/pane.go`: `PerformJump`, `ReadJumpToken`, `JumpTokenPath`, `WeztermBinDir`, `WeztermGuiSocket`, `BuildSubprocessEnv`, `PidAlive`, `guiSocketDir`, `prependPath`, `setEnv`, `envValue`, `isASCIIDigits`, `DefaultJumpServerURL`, `DefaultWeztermBundleDir`.
   - `pkg/pane/resolver.go`: `NewResolver`, the `resolver` type, `weztermPane`, `listPanes`, `weztermBinary`, `runCommand`, `readRegistryNames`, `candidateName`, `candidateNameFrom`, `matchPaneID`, `stripStatusGlyph`, `isNameRune`, `ExecFunc`, `RegistryNamesFunc`, `ResolverParams`.
   - `pkg/session/process.go`: `NewPSScanner` and every `Parse*` function and `ProcessTable`/`NewProcessTable` once the board no longer uses them. If a `Parse*` function still has a caller, keep it and say which in the PR body.

5. Where a deleted default was the fallback for a nil probe — `pkg/session/classify.go`'s `probe = activity.TranscriptMtime`, and `pkg/sessionsnapshot`'s equivalent — a nil probe must now mean "no transcript signal": return `SessionStateIndeterminate` rather than panic or reach for a deleted symbol.

6. Delete or rewrite the tests that exercised the deleted code. A test that asserted filesystem or `ps` behaviour is removed with the behaviour; a test that asserted a classification outcome is kept and driven through the wrapper fake.

7. `git grep -nE 'exec\.Command|"\.claude"|~/\.claude' -- '*.go' ':!*_test.go' ':!e2e/*'` must return zero lines.

8. Update `docs/pane-resolution.md` and `docs/liveness-classification.md` where they describe vault-ui's own `wezterm cli list` / registry / `ps` derivation: those paragraphs now describe the legacy path. State that the answer comes from claude-wrapper and name the endpoint. Leave the behavioural contract (what "no pane" and "live" mean) unchanged.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Do NOT modify `e2e/` — it is test-only and out of scope.
- Do NOT change what the board shows, only where the answers come from.
- Follow the existing error idiom (`github.com/bborbe/errors`), never `fmt.Errorf`, never a bare `return err`.
- Every exported identifier that remains needs a GoDoc comment starting with its name.
- No network or filesystem in tests: `httptest` only.
- Add the single `## Unreleased` entry in `CHANGELOG.md` that `docs/dod.md` requires.
</constraints>

<verification>
Run `ROOTDIR=/workspace make precommit` — must pass.
Run `! grep -rnE 'exec\.Command|"\.claude"|~/\.claude' --include='*.go' --exclude='*_test.go' --exclude-dir=e2e .` — must exit 0 (no matches).

Before you finish: re-run both commands and confirm they pass, then walk each numbered requirement above against the code you wrote and confirm it is satisfied.
</verification>
