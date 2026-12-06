---
status: rejected
originalStatus: approved
spec: [044-flagged-row-state-badge]
created: "2026-12-06T15:00:00Z"
queued: "2026-12-06T15:16:44Z"
branch: dark-factory/flagged-row-state-badge
task: 475421cc-f766-56a0-b0fe-41d56f5e037b
rejected: "2026-12-06T18:42:10Z"
rejectedReason: superseded by the regenerated 2/3/4-flagged-state-* set, which matches the landed pkg/flaggedstate client (State returns state+known); these were written against the earlier client API and would not compile
---

# Carry the flagged-state verdict on every task, goal and topic payload

<summary>
- Each task, goal and topic payload now carries the wrapper's coarse verdict for that row, as a small object with a state and a known flag.
- The verdict is read from the store built in prompt 1, on the server, and travels to the browser inside the existing board payload.
- A card is joined to its verdict by its session id first and its vault/kind/name second, trying both of the vault's names so a renamed vault still joins.
- Only a flagged, non-terminal card is given a verdict; unflagged and finished cards carry none, so nothing new renders for them.
- A row the wrapper excludes, a wrapper that is unreachable, and an unticked family all leave the card without a verdict or with a not-known verdict rather than a guess.
- A change in the wrapper's verdict set wakes the open board and rebuilds the cached task list, so the marker updates on the next refresh.
- The generated frontend types pick up the new field, so the React code can read it without hand-editing generated code.
</summary>

<objective>
Plumb the `pkg/flaggedstate` store into the board: add a `flagged_state` object to `api.TaskResponse`, `api.GoalResponse` and `api.TopicResponse`, join each card to the store's verdict, regenerate `frontend/src/types.ts` with tygo, and wire the store through the factory and `main.go` so it runs in production. This prompt stops at the Go/JSON seam; the card render is prompt 3.
</objective>

<context>
Read `CLAUDE.md` for project conventions.

Read these before changing anything:
- `pkg/flaggedstate/` — the package built by prompt 1: `Lookup`, `States`, `State(sessionID, vault, kind, name string) api.FlaggedStateResponse`, `Generation`, `StateExcluded`, `Key`.
- `pkg/api/api.go` — `HoldResponse` and the three response structs (`TaskResponse`, `GoalResponse`, `TopicResponse`), each already carrying `HoldReason *HoldResponse \`json:"hold_reason"\``. `FlaggedStateResponse` was added here by prompt 1.
- `pkg/board/board.go` — `Deps`, the `board` struct, `New`, `holdFor` (the join-and-vault-fallback pattern to mirror), `holdsSignalName`.
- `pkg/board/tasks.go` — `ListTasks` (the `response.HoldReason = b.holdFor(...)` line), `taskResponse`, `taskSnapshotSignals`.
- `pkg/board/goals.go` — `ListGoals` (the `response.HoldReason = b.holdFor(...)` line) and `goalResponse`.
- `pkg/board/topics.go` — the `api.TopicResponse{...}` literal and its `HoldReason:` field.
- `pkg/board/helpers.go` — `strPtr`, and where a small status helper fits.
- `pkg/factory/api.go` — `CreateHolds`, `CreateAPIHandler` (signature and `board.Deps` construction).
- `main.go` — `holds := factory.CreateHolds(manager)`, the `CreateAPIHandler` call, and the `run.CancelOnFirstErrorWait(...)` group (`holds.Run`).
- `tygo.yaml` and the `Makefile` `types` target.
- `pkg/factory/api_test.go` (`newTestAPIHandlerWithManager`) and `pkg/factory/pane_test.go` — the other `CreateAPIHandler` call sites.

Docs:
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-factory-pattern.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`
- `docs/frontend-card-render.md` — the "Adding an affordance" steps (extend the Go wire struct, run `make types`, never hand-edit `types.ts`).
</context>

<requirements>
1. **Add the field to the three wire structs.** In `pkg/api/api.go`, add to `TaskResponse`, `GoalResponse` and `TopicResponse`, immediately after `HoldReason`:
   ```go
   // FlaggedState is claude-wrapper's coarse verdict for the flagged row, read from
   // the wrapper's flagged-states endpoint. It is Go-only and always emitted: null
   // when the row is unflagged, terminal, excluded, or the wrapper cannot be
   // reached. The board passes the state through verbatim and never derives it.
   FlaggedState *FlaggedStateResponse `json:"flagged_state"`
   ```
   `FlaggedStateResponse` already exists (added by prompt 1); do not redefine it.

2. **Add the dependency to the board.** In `pkg/board/board.go`:
   - import `github.com/bborbe/vault-ui/pkg/flaggedstate`.
   - add to `Deps`: `Flagged flaggedstate.Lookup` with a doc comment stating that a nil value leaves every `flagged_state` null (tests, or the feature off).
   - add `flagged flaggedstate.Lookup` to the `board` struct and set `flagged: deps.Flagged` in `New`.

3. **Add the join helper.** Next to `holdFor` in `pkg/board/board.go`:
   ```go
   // flaggedStateFor joins the wrapper's flagged-state verdict to a card. A nil
   // lookup, an unflagged card or a terminal card yields nil. The wrapper names a
   // vault by its vault-cli name, which the board carries as VaultName; the
   // display name is tried as well so a vault whose two names differ still joins.
   func (b *board) flaggedStateFor(
       vault Vault, kind, name string, sessionID *string, flag bool, status string,
   ) *api.FlaggedStateResponse {
       if b.flagged == nil || !flag || isTerminalStatus(status) {
           return nil
       }
       sid := ""
       if sessionID != nil {
           sid = *sessionID
       }
       verdict := b.flagged.State(sid, vault.VaultName, kind, name)
       if !verdict.Known && verdict.State != flaggedstate.StateExcluded &&
           vault.Name != vault.VaultName {
           if alt := b.flagged.State(sid, vault.Name, kind, name); alt.Known ||
               alt.State == flaggedstate.StateExcluded {
               verdict = alt
           }
       }
       if verdict.State == flaggedstate.StateExcluded {
           return nil
       }
       return &verdict
   }
   ```
   Add to `pkg/board/helpers.go`:
   ```go
   // isTerminalStatus reports whether a row's status closes it.
   func isTerminalStatus(status string) bool {
       return status == "completed" || status == "aborted"
   }
   ```

4. **Attach the verdict on all three paths.**
   - `pkg/board/tasks.go`: immediately after `response.HoldReason = b.holdFor(vault, holdKindTask, row.item.Name)`, set
     `response.FlaggedState = b.flaggedStateFor(vault, holdKindTask, row.item.Name, strPtr(row.item.ClaudeSessionID), row.item.Flag, row.item.Status)`.
   - `pkg/board/goals.go`: immediately after `response.HoldReason = b.holdFor(vault, holdKindGoal, row.item.Name)`, set
     `response.FlaggedState = b.flaggedStateFor(vault, holdKindGoal, row.item.Name, strPtr(row.item.ClaudeSessionID), row.item.Flag, row.item.Status)`.
   - `pkg/board/topics.go`: add to the `api.TopicResponse{...}` literal,
     `FlaggedState: b.flaggedStateFor(vault, holdKindTopic, item.Name, strPtr(item.ClaudeSessionID), item.Flag, item.Status),`.

5. **Make a verdict change rebuild the cached task list.** In `pkg/board/board.go`, add next to `holdsSignalName`:
   ```go
   // flaggedStateSignalName is the pseudo-vault name the flagged-state generation
   // travels under in a task body's signal vector.
   const flaggedStateSignalName = "\x00flaggedstate"
   ```
   In `pkg/board/tasks.go` `taskSnapshotSignals`, after the existing holds block, append the flagged-state generation the same way:
   ```go
   if b.flagged != nil {
       signals = append(signals, VaultSignal{Name: flaggedStateSignalName, Signal: b.flagged.Generation()})
   }
   ```

6. **Factory: create the store.** In `pkg/factory/api.go`, import `pkg/flaggedstate` and add beside `CreateHolds`:
   ```go
   // CreateFlaggedStates returns the claude-wrapper flagged-state store the board
   // badges flagged cards from. The base URL comes from CLAUDE_WRAPPER_URL,
   // defaulting to openable.DefaultBaseURL. A change in the verdict set pushes a
   // source_changed frame so an open board re-reads. Its Run must run in main's
   // run group; a wrapper that is down yields no verdicts, never an error.
   func CreateFlaggedStates(manager websocket.ConnectionManager) flaggedstate.States {
       return flaggedstate.NewStates(flaggedstate.StatesParams{
           Client:  flaggedstate.NewClient(os.Getenv("CLAUDE_WRAPPER_URL"), nil),
           Changed: func() { manager.Broadcast(websocket.SourceChangedFrame()) },
       })
   }
   ```

7. **Thread the store through `CreateAPIHandler`.** Add a parameter `flagged flaggedstate.Lookup` immediately after the existing `holds openable.Lookup` parameter, document it, and pass `Flagged: flagged` into `board.Deps`. Update every caller in the same change (the signature is positional):
   - `main.go` — after `holds := factory.CreateHolds(manager)` add `flaggedStates := factory.CreateFlaggedStates(manager)`; pass `holds, flaggedStates,` into `CreateAPIHandler`; add `flaggedStates.Run,` to the `run.CancelOnFirstErrorWait(...)` group (next to `holds.Run,`).
   - `pkg/factory/api_test.go` (`newTestAPIHandlerWithManager`) — insert a `nil` for the new parameter in the same position (after the existing `nil` that stands for `holds`, before `testDist()`).
   - `pkg/factory/pane_test.go` — insert a `nil` in the same position (after the `nil` that stands for `holds`, before the `fstest.MapFS{...}`).

8. **Regenerate the frontend types.** Run `make types`. Do not hand-edit `frontend/src/types.ts`. The generated file must contain `interface FlaggedStateResponse` with `state` and `known`, and `flagged_state?: FlaggedStateResponse;` on `TaskResponse`, `GoalResponse` and `TopicResponse`.

9. **Board-level tests.** Add `pkg/board/flaggedstate_test.go` (`package board_test`, Ginkgo). Add a `fakeFlagged` implementing `flaggedstate.Lookup` (a map keyed by the arguments plus a generation), add `flagged flaggedstate.Lookup` to the `harness` struct in `pkg/board/board_test.go`, and set `Flagged: h.flagged` in `harness.build()`. Cover, through `ListTasks`/`ListGoals`/`ListTopics`:
   - a flagged, non-terminal task joins by `VaultName`/`kind`/`name` and carries `{Known:true, State:"broken"}`;
   - a task with a session id resolves by that session id;
   - an `excluded` verdict leaves `FlaggedState` nil;
   - a `running` verdict is carried through verbatim;
   - an unflagged task and a terminal (`completed`) task carry nil;
   - a nil lookup leaves every `flagged_state` null;
   - a change to the fake's generation makes the cached task body rebuild (assert the JSON body gains the new state, mirroring `holds_test.go`'s "rebuilds a held task body" case).

10. **JSON shape test.** Assert the serialized task body carries the key as `flagged_state` (not `FlaggedState`) and that an unknown verdict is `{"state":"","known":false}`. This is the Go-to-browser boundary; a struct-field name alone does not prove it.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- The verdict is passed through verbatim: no comparison of thresholds, no `defer_date` or `blocked_by` read to choose it, and no second reason-to-wording map. `reasonLabels` stays only in `pkg/openable/reason.go`.
- Only a flagged, non-terminal card gets a `flagged_state`; the component must not have to re-gate on flag or status.
- Do not change `pkg/openable`'s behaviour, `reasonLabels`, or `api.HoldResponse`. `flagged_state` is a separate field, not a widening of `hold_reason`.
- Unflagged cards, terminal cards and every existing board view keep their current rendering.
- No new dependency; `pkg/flaggedstate` and the existing imports suffice.
- Existing tests must pass unchanged (a new nil-able `Deps` field does not break named-field callers; the positional `CreateAPIHandler` callers must all be updated).
</constraints>

<verification>

```
export PATH=/usr/local/go/bin:$PATH
make types
grep -c "interface FlaggedStateResponse" frontend/src/types.ts
grep -c "flagged_state?: FlaggedStateResponse" frontend/src/types.ts
! grep -rnE "progressStallThreshold|defer_date|blocked_by" pkg/flaggedstate
go test ./pkg/board/ ./pkg/factory/ ./pkg/api/ -count=1
make precommit
```

All commands must exit 0. The `! grep` line is the AC's negative evidence: it exits 0 only when the pattern is absent. `make types` must regenerate `types.ts`; both counts must be `1` or greater (the interface once, the optional field three times). `make precommit` runs format, vet, the Go tests and the frontend checks.
</verification>
