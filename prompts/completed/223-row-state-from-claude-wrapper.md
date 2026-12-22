---
status: completed
summary: Board now renders claude-wrapper's per-row row-state answer verbatim for tasks/goals/topics, with the five-state vocabulary in the frontend and updated tests; make dist, go test ./pkg/... and frontend npm test all pass (make precommit remains blocked only by the pre-existing hideGit ownership guard).
execution_id: vault-ui-remove-session-decisions-exec-223-row-state-from-claude-wrapper
dark-factory-version: v0.201.6
created: "2026-12-22T14:15:00Z"
queued: "2026-12-22T14:56:21Z"
started: "2026-12-22T15:19:01Z"
completed: "2026-12-22T15:30:54Z"
branch: feat/remove-session-decisions
---

# Read card session state from claude-wrapper's row-state endpoint

<summary>
- Each card's session state is read from claude-wrapper's per-row endpoint and shown as-is
- vault-ui stops classifying sessions from the attention store, transcript probes and liveness sets
- The five state strings are exactly: `no session`, `starting`, `live`, `closing`, `unknown`
- A card's live session type and pane also come from the same per-row answer
- The old session-classifier packages stay in place for now; the next prompt deletes them
</summary>

<objective>
Make claude-wrapper the single source of a card's session state: vault-ui calls
`GET /api/1.0/row-state?vault=<vault>&kind=<kind>&name=<name>` per row and renders
the returned `state`, `session_type` and `pane` as-is. No session state is
classified by vault-ui from its own probes — only the wrapper's answer, the
literal `no session` for a gated row, and `unknown` for a failed call.
</objective>

<context>
Read `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md` (Ginkgo/Gomega, external test package, DescribeTable), `go-error-wrapping-guide.md`, `go-context-cancellation-in-loops.md`, `go-concurrency-patterns.md`.
Read `pkg/wrapperapi/client.go` — the claude-wrapper HTTP client; add the row-state call beside the existing methods.
Read `pkg/board/board.go`, `pkg/board/tasks.go`, `pkg/board/goals.go`, `pkg/board/topics.go` — the board's per-row session-state derivation.
Read `pkg/api/api.go` — `TaskResponse`, `GoalResponse`, `TopicResponse` (`SessionState`, `SessionType`, `JumpPane`, `SessionReason`, `Location`).
Read `pkg/factory/api.go` and `main.go` — the board's dependency wiring (`Deps.Panes`, `Deps.SessionTypes`, `paneResolver`).
Read `frontend/src/model.ts`, `frontend/src/components/Card.tsx`, `frontend/src/types.ts` — how the card renders `session_state`.
Read `docs/frontend-card-render.md`, `docs/pane-resolution.md`, `docs/liveness-classification.md` — the docs describing the old behaviour.

Row-state contract (claude-wrapper `GET /api/1.0/row-state`):
- Query: `vault=<vault-cli vault name>`, `kind=task|goal|topic` (singular), `name=<page title, no .md>`.
- A malformed kind/name/vault is a `400`; an unknown vault answers `200` with `state: "unknown"` and a `detail`.
- Response JSON: `{"vault","kind","name","session_id","state","session_type","pane","detail"}`.
- `state` ∈ `no session` | `starting` | `live` | `closing` | `unknown` (the exact strings, `no session` with a space).
- `session_type` ∈ `headless` | `interactive` | `""` (filled for `live`, `closing`, `starting`); `pane` = WezTerm pane id or `""` (interactive live only).
</context>

<requirements>
1. In `pkg/wrapperapi/client.go`, add:
   - a `RowState` struct mirroring the response JSON (`Vault`, `Kind`, `Name`, `SessionID`, `State`, `SessionType`, `Pane`, `Detail` string fields with the exact json tags above);
   - a `RowState(ctx context.Context, vault, kind, name string) (RowState, error)` method on the `Client` interface and its `httpClient` implementation;
   - the request is `GET /api/1.0/row-state` with query values built with `url.Values` (`vault`, `kind`, `name`) — the existing `do` helper takes no query parameter, so pass `"/api/1.0/row-state?" + values.Encode()` as its path; a non-2xx or transport error returns an error (wrap with `github.com/bborbe/errors`).
   - add `RowState` to every `Client` test double so the package compiles: `pkg/mutations/wrapper_run_test.go` `recordingWrapperClient`, `pkg/factory/wrapper_stub_test.go` `stubWrapperClient`, `pkg/vaultuiops/session_adapter_test.go` `stubWrapperClient` (and any other implementation of `Client`).
   - Ginkgo test in `pkg/wrapperapi` (`wrapperapi_test` package, `httptest` server): a `DescribeTable` over `kind` = `task`, `goal`, `topic` asserting the exact request path and query string and the decoded response, a case asserting the five `state` strings decode verbatim (`no session`, `starting`, `live`, `closing`, `unknown`), plus a non-2xx case returning an error.
2. In `pkg/board`, replace the session-state derivation used for every task, goal and topic card with the wrapper's per-row answer — call it from both the full build (`deriveTaskRow`, `goalResponse`, `ListTopics`) and the patch path (`refreshTaskRows`), so a refreshed row carries the same state as a full rebuild:
   - Define a small dependency interface on the board (e.g. `RowStateSource` with `RowState(ctx context.Context, vault, kind, name string) (wrapperapi.RowState, error)`), wired in `pkg/factory/api.go` to the existing `wrapperapi.Client`.
   - Call it with `vault.VaultName` (the vault-cli name claude-wrapper resolves — `Vault.Name` is the display name; see `holdFor`/`flaggedStateFor` in `pkg/board/board.go`, which try `VaultName` first and fall back to `Name` when they differ), `kind` exactly `task` / `goal` / `topic` (reuse `holdKindTask` / `holdKindGoal` / `holdKindTopic`), and `item.Name` (the page title, no `.md`). The wrapper rejects any other `kind` with 400 and an unknown vault with `state: unknown`.
   - For each row, `SessionState` is set to the wrapper's `state` string verbatim when the call succeeds, and to `unknown` when the call fails (never a vault-ui-inferred value). A row skipped by the gate below (empty kind/name, empty or non-UUID `claude_session_id`, or a finished status) gets `no session` — the literal string `"no session"` (non-null), the wrapper's answer for a row with no session — never `unknown`. Change `sessionStatePtr` to take the plain state `string` and return a pointer to it verbatim (do not map `no session` to nil).
   - `SessionType` is set from the wrapper's `session_type` (null when empty); `JumpPane` is set from the wrapper's `pane` (null when empty). Delete the old batch stamping that would overwrite them: `attachJumpPanes`, `attachSessionTypes` (and the pane/type block in `refreshTaskRows`), `attachGoalJumpPanes`, `attachGoalSessionTypes`, `attachTopicJumpPanes`, `attachTopicSessionTypes`, `resolveSessionTypes`, plus the now-unused `Deps.Panes` / `Deps.SessionTypes` fields and their `pkg/factory/api.go` wiring (`paneResolver` parameter of `CreateAPIHandler`, `CreatePaneResolver`, and `main.go`'s `paneResolver`) if no other caller remains.
   - `SessionReason` and `Location` are no longer derived: leave them null (nil).
   - Remove the use of `session.ClassifySession`, `session.ClassifyParams`, `session.Evidence` and the snapshot-backed `SessionEvidence` probe from the board's session-state classification (`deriveTaskRow`, `refreshTaskRows`, `goalResponse`, `ListTopics`); also remove `SessionEvidence` from the `SessionProbe` interface, delete `evidenceProbe` in `pkg/board/board.go` and the `transcriptMemo.SessionEvidence` method with its `evidence` field and `ev` map in `pkg/board/tasks.go` (they only fed the classifier), delete the now-dead `classifySessionID` helper in `pkg/board/goals.go`, and delete the now-dead `sessionReasonPtr` / `liveLocationPtr` helpers in `pkg/board/tasks.go`. Leave `Deps.Signals` in place — the next prompt removes it with `pkg/sessionsnapshot`. Keep the transcript probe used for `activity_date` (`activity.ComputeActivityDateWith`) — only the classification's `TranscriptMtime` and `Evidence` inputs go. Do NOT delete `pkg/session`, `pkg/sessionsnapshot`, `pkg/sessionstate`, `pkg/heartbeat`, `pkg/cleanup`, `pkg/stop` yet — the next prompt removes them and their remaining callers.
   - `isLiveRow` and any filter/badge logic that compares `session_state` to `"live"` keeps working: the wrapper's live value is exactly `live`. Replace remaining `session.SessionStateLive` comparisons in `pkg/board` with the `"live"` literal.
   - The board's per-row call must be bounded: at most `DefaultResolveConcurrency` (or an equivalent small cap) calls in flight under a per-call context timeout — reuse `DefaultBatchTimeout` (10s, `pkg/pane/resolver.go`) as the per-call timeout or pick a shorter constant, and say which in the code comment. (See `pkg/pane/resolver.go` for the concurrency cap exemplar.) Do not call the wrapper for a row whose kind/name is empty, whose `claude_session_id` is empty or not a UUID, or whose status is finished (`finishedStatuses[item.Status]`) — the same gate `deriveTaskRow` uses for the transcript probe plus the empty kind/name check, so the historical-row cost `deriveTaskRow` documents does not return; a nil `RowStateSource` leaves `SessionState` nil (tests only, no panic).
3. Frontend: the card must render the wrapper's state string as-is. Update `frontend/src/model.ts` and `frontend/src/components/Card.tsx` (and their tests) so the recognised states are `no session`, `starting`, `live`, `closing`, `unknown`:
   - `no session` and the empty/absent fallback (currently the `"none"` literal in `model.ts:679` and `Card.tsx:133`) map to the same absent branch (Ready/Idle) — a `session_state: "no session"` card with a `claude_session_id` follows that old `"none"` branch, not the `unknownState` branch;
   - `live` uses the existing live branch (`key: "live"`, `● Live`);
   - `starting` uses the existing starting branch (`key: "starting"`, `◌ Starting…`);
   - `closing` and `unknown` use the existing not-live unknown branch (`key: "unknown"`, label `"Session unknown"`);
   - delete the `quiet` / `transcript_missing` branches and retire the old `indeterminate` state from the code and tests; keep the live-only filter (`row.session_state === "live"`) unchanged.
   Update the `session_reason` / `location` comments in `pkg/api/api.go` where they describe `SessionState` / `SessionType` / `JumpPane` as classifier-derived or live-only (the state now comes from claude-wrapper's per-row endpoint), then run `make types` to regenerate `frontend/src/types.ts` (never hand-edit `types.ts` — tygo generates it from `pkg/api`; see `tygo.yaml`).
4. Update the existing Go tests that assert the old classification outcomes in `pkg/board`, `pkg/factory` and `pkg/sessionsnapshot/snapshot_test.go` (its `classifyFirstTask` drives `board.New` and expects `live`/`quiet` from the classifier) and `pkg/board/bench_internal_test.go` (dropping the `SessionEvidence` methods and `evidence` maps from `board_test.go`'s `fakeProbe`, `refresh_internal_test.go`'s `stubProbe`/`countingProbe` and `bench_internal_test.go`'s `benchProbe`, and the `SessionTypes` field on `board_test.go`'s harness) to assert the wrapper answer instead: use a fake `RowStateSource` that records its `(vault, kind, name)` arguments and assert a task row passes `task`, a goal row `goal`, a topic row `topic`, and the vault argument is the vault-cli name (`VaultName`). Add tests that a wrapper error sets `SessionState` to `unknown`, that a row with empty kind/name makes no wrapper call, that a finished-status or non-UUID `claude_session_id` row makes no wrapper call and gets `no session`, that `SessionType` and `JumpPane` map from the wrapper answer (null when empty), that `refreshTaskRows` calls the source, and that the per-row call is bounded (concurrency cap and timeout); this includes `pkg/factory/pane_test.go` (the pane/session_type stamping specs and its `CreateAPIHandler` call) and `pkg/factory/api_test.go` (`CreateAPIHandler` callers). Cover the new `RowState` client method and the board's row-state wiring to the `docs/dod.md` coverage target (≥ 80%).
5. Add a `## Unreleased` CHANGELOG bullet (e.g. `refactor:`) for the state-vocabulary change.
6. Before finishing, re-run `<verification>` and walk each acceptance criterion above against the change.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git
- Existing tests must still pass (update them where the behaviour changed as specified)
- Do NOT remove `pkg/session`, `pkg/sessionsnapshot`, `pkg/sessionstate`, `pkg/heartbeat`, `pkg/cleanup`, `pkg/stop`, the stop/take-over handlers or the sweep in this prompt — the next prompt does that
- Docs describing the old classification (`README.md`, `docs/frontend-card-render.md`, `docs/page-index.md`, `docs/liveness-classification.md`, `docs/pane-resolution.md`) are updated by the sibling prompt `2-remove-session-decisions` — leave them for now
- Use `github.com/bborbe/errors` for error wrapping; no `fmt.Errorf`
- Keep `SessionState`/`SessionType`/`JumpPane` JSON field names unchanged
</constraints>

<verification>
Run `make dist` then `GOFLAGS=-buildvcs=false go test ./pkg/...` and `cd frontend && npm ci && npm test` — both must pass.
Note: `.dark-factory.yaml` sets `hideGit: true`, so the pre-existing root `ownership_grep_guard_test.go` (which shells out to `git grep`/`git rev-parse`) fails with `not a git repository`; that also makes `make precommit` and `go test ./...` fail. Do not treat that failure as a test failure — report it; the `./pkg/...` and frontend runs above are the container-safe verification.
Self-check: `grep -n 'RowState' pkg/wrapperapi/client.go pkg/board/*.go pkg/factory/api.go` shows the new path wired; `! grep -qE 'ClassifySession|ClassifyParams' pkg/board/*.go` and `! grep -qE 'session\.Evidence' pkg/board/*.go` both exit 0.
</verification>
