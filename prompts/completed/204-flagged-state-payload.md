---
status: completed
spec: [044-flagged-row-state-badge]
summary: Added flagged_state to task/goal/topic cards, wired pkg/flaggedstate into the board, factory and main run group, regenerated types.ts, and covered the join and JSON boundary with tests
execution_id: vault-ui-flagged-prompts-exec-204-flagged-state-payload
dark-factory-version: v0.201.1
created: "2026-12-06T19:25:00Z"
queued: "2026-12-06T18:42:14Z"
started: "2026-12-06T21:25:50Z"
completed: "2026-12-06T21:33:33Z"
branch: dark-factory/flagged-row-state-badge
task: 475421cc-f766-56a0-b0fe-41d56f5e037b
---

# Carry the flagged state on every card payload

<summary>
- Task, goal and topic cards gain a `flagged_state` object carrying the wrapper's state and whether it is a verdict.
- The board reads the state server-side from the lookup added in the previous prompt and attaches it only to flagged rows.
- A flagged row the wrapper did not classify still carries an empty state with known false, so the card can read it as unknown.
- An excluded row carries its state with known false, so the card can suppress it.
- The task list's cached body is invalidated when the wrapper's state set changes.
- The TypeScript types are regenerated from the Go structs, never hand-edited.
- The production wiring runs the reader alongside the existing wrapper read.
- Unit tests exercise the board-to-JSON boundary, not just the struct shape.
</summary>

<objective>
Add a `flagged_state` field to the three card responses, wire `pkg/flaggedstate` into the board and the process run group, and regenerate `frontend/src/types.ts`, so the browser receives the wrapper's verdict inside the existing board payload without any new browser-reachable surface.
</objective>

<context>
Read before changing anything:
- `pkg/flaggedstate/flaggedstate.go` and `pkg/flaggedstate/states.go` (added by the previous prompt) — `Lookup`, `State`, `States`, `NewStates`, `DefaultBaseURL`.
- `pkg/api/api.go` — `HoldResponse`, `TaskResponse.HoldReason`, `GoalResponse.HoldReason`, `TopicResponse.HoldReason`.
- `pkg/board/board.go` — `Deps`, the `board` struct, `holdFor`, `holdsSignalName`.
- `pkg/board/tasks.go` — `ListTasks`, `taskSnapshotSignals`, `taskResponse`.
- `pkg/board/goals.go` — `goalsForVault`, `goalResponse`.
- `pkg/board/topics.go` — `ListTopics`, the topic response literal.
- `pkg/board/holds_test.go` — the `fakeHolds` and harness pattern to mirror.
- `pkg/factory/api.go` — `CreateHolds`, `CreateAPIHandler`, the `board.New(board.Deps{...})` call.
- `main.go` — `execute`, the `holds := factory.CreateHolds(manager)` line and the `run.CancelOnFirstErrorWait` group.
- `tygo.yaml` and the `types` target in `Makefile`.

Read the coding plugin guides at `/home/node/.claude/plugins/marketplaces/coding/docs/go-factory-pattern.md`, `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md`, and `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`.

There is no `CLAUDE.md` in this repo (it is gitignored). Follow the BSD-2-Clause header and the `github.com/bborbe/errors` style already in these files.
</context>

<requirements>
1. In `pkg/api/api.go`, add:
   - `type FlaggedStateResponse struct { State string \`json:"state"\`; Known bool \`json:"known"\` }` with a doc comment: it is claude-wrapper's coarse verdict for a flagged row, read from the `flagged-states` endpoint; `Known` is true only for `running`, `waiting`, `waiting-on-operator` and `broken`; an `excluded` row carries `state:"excluded"` with `known:false`; an unresolved row carries an empty state with `known:false`.
   - `FlaggedState *FlaggedStateResponse \`json:"flagged_state"\`` on `TaskResponse`, `GoalResponse` and `TopicResponse`, placed after `HoldReason`, each with a doc comment: Go-only, always emitted (null when the row is unflagged or no lookup is wired), and separate from the hold — the hold is why the tick did not open the row, this is the wrapper's verdict on the row.
2. In `pkg/board/board.go`:
   - add `FlaggedStates flaggedstate.Lookup` to `Deps` and `flaggedStates flaggedstate.Lookup` to the `board` struct; set it in `New`.
   - add `func (b *board) flaggedStateFor(vault Vault, kind, name, sessionID string) *api.FlaggedStateResponse`, mirroring `holdFor`: return nil when `b.flaggedStates` is nil; otherwise call `State(sessionID, vault.VaultName, kind, name)`; when that returns no verdict and `vault.Name != vault.VaultName`, retry with `vault.Name`; always return `&api.FlaggedStateResponse{State: state, Known: known}` (a non-nil response for a flagged row, so an unresolved row is `{"state":"","known":false}` and the card can read it as unknown).
3. In `pkg/board/tasks.go`, `pkg/board/goals.go` and `pkg/board/topics.go`, after the existing `HoldReason` assignment, attach the state only to flagged rows:
   - tasks: `if response.Flag { response.FlaggedState = b.flaggedStateFor(vault, holdKindTask, row.item.Name, row.item.ClaudeSessionID) }`
   - goals: same with `holdKindGoal`, `row.item.Name`, `row.item.ClaudeSessionID`
   - topics: same with `holdKindTopic`, `item.Name`, `item.ClaudeSessionID`
   An unflagged row leaves `FlaggedState` nil (serialised as `null`). Do not attach a state to an unflagged row.
4. In `pkg/board/tasks.go`, add `const flaggedStatesSignalName = "\x00flagged-state"` next to `holdsSignalName`, and in `taskSnapshotSignals` append `VaultSignal{Name: flaggedStatesSignalName, Signal: b.flaggedStates.Generation()}` when `b.flaggedStates != nil`, so the task body cache rebuilds when the wrapper's state set changes (the same rule the hold set follows).
5. In `pkg/factory/api.go`, add `func CreateFlaggedStates(manager websocket.ConnectionManager) flaggedstate.States`, mirroring `CreateHolds`: `Client: flaggedstate.NewClient(os.Getenv("CLAUDE_WRAPPER_URL"), nil)` (the blank fallback is `flaggedstate.DefaultBaseURL`, i.e. `http://localhost:18090`) and `Changed: func() { manager.Broadcast(websocket.SourceChangedFrame()) }`. Leave `Interval` zero so the store uses `flaggedstate.DefaultInterval` (the same period as `openable.DefaultInterval`). State in the doc comment that a wrapper that is down yields no states, never an error, and that `Run` must run in main's run group.
6. Add `flaggedStates flaggedstate.Lookup` as a parameter to `CreateAPIHandler` immediately after `holds openable.Lookup`, and pass `FlaggedStates: flaggedStates` into the `board.New(board.Deps{...})` call. Update the doc comment to mention the lookup.
7. In `main.go`'s `execute`, create `flaggedStates := factory.CreateFlaggedStates(manager)` next to `holds`, pass it into `factory.CreateAPIHandler(...)` after `holds`, and add `flaggedStates.Run` to the `run.CancelOnFirstErrorWait(...)` group.
8. Update every `CreateAPIHandler` call site for the new parameter (pass `nil` where the test does not exercise states): `pkg/factory/api_test.go` (`newTestAPIHandlerWithManager`) and `pkg/factory/pane_test.go` (`paneHandler`). There is no `cmd/` binary in this repo; `main.go` is the only production call site.
9. In `pkg/board/board_test.go`, add `flaggedStates flaggedstate.Lookup` to the `harness` struct (next to `holds`) and `FlaggedStates: h.flaggedStates` to `build()`.
10. Add `pkg/board/flaggedstate_test.go` in `board_test` mirroring `holds_test.go`: a `fakeFlaggedStates` implementing `flaggedstate.Lookup`, keyed by the composite key and by session id, with a `Generation` counter. Cover:
    - a flagged task with state `broken` → `FlaggedState` is `{State:"broken", Known:true}`;
    - an unflagged task with a state set in the fake → `FlaggedState` is nil;
    - a flagged task the fake does not know → `FlaggedState` is `{State:"", Known:false}` (unknown), not nil;
    - a flagged task with state `excluded` → `{State:"excluded", Known:false}`;
    - goals and topics each carry their own state and do not join a task's state of the same name;
    - the rendered JSON body carries `"flagged_state":{"state":"broken","known":true}` (use `board.ListTasksBody` and decode `body.Identity`, as `holds_test.go` does for `hold_reason`) — this is the Go-to-JSON boundary test;
    - a nil lookup serialises `flagged_state` as `null`;
    - the task body rebuilds when the fake's `Generation` advances (mirror the hold-set generation test).
11. Run `make types` to regenerate `frontend/src/types.ts` from `pkg/api`. Do not hand-edit `types.ts`. Confirm the regenerated file contains `FlaggedStateResponse` and `flagged_state`.
12. Before finishing, re-run `<verification>` and walk each acceptance criterion this prompt covers against the change.
</requirements>

<constraints>
- The read happens server-side and travels to the browser inside the existing board payload; the browser must not call the wrapper directly.
- Do not widen `api.HoldResponse`; the state is its own `flagged_state` field. The hold chip's wording and suppression rules stay unchanged.
- Do not forward the wrapper's `reason`; only `state` and `known` cross to the browser.
- Do not add a reason-to-wording map anywhere beyond `pkg/openable/reason.go`.
- Do not read `defer_date`, `blocked_by` or a progress-stall threshold to choose a state.
- Unflagged cards, terminal cards and every existing board view keep their current rendering.
- Existing tests must pass unchanged, except the call-site updates in requirement 8.
- Do NOT commit — dark-factory handles git.
</constraints>

<verification>
make types
grep -n 'flagged_state' frontend/src/types.ts
grep -n 'FlaggedStateResponse' frontend/src/types.ts
go test ./pkg/board/ -count=1
go test ./pkg/factory/ -count=1
make precommit
</verification>
