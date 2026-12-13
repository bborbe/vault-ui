---
status: completed
summary: Start now writes running before the work-on turn blocks and clears it on every failure path for task, goal and topic, with ordering/clear tests and docs/changelog updates
execution_id: vault-ui-exec-212-start-persists-running
dark-factory-version: v0.201.3
created: "2026-12-13T11:40:00Z"
queued: "2026-12-13T17:52:35Z"
started: "2026-12-13T18:08:19Z"
completed: "2026-12-13T18:18:56Z"
branch: dark-factory/212-start-persists-running
---

# Start persists `running` before the work-on turn blocks

<summary>
- Starting a task leaves the row marked as running, even when the launch request dies before the turn ends
- Starting a goal does the same
- Starting a topic does the same, so a topic whose request dies is reopened too
- A launch that fails leaves the row unmarked again, so it is not reopened for a session that never started
- The field is written once, in one place, so a row can never carry a stale duplicate
- The board behaves the same on screen; only when the field lands changes
</summary>

<objective>
A Start that dies mid-turn leaves the row marked running, so the tick reopens it; a Start that fails leaves no `running` behind. The field no longer depends on the request context surviving a ~6-minute headless turn. Reproduced 2026-12-13 on the then-deployed `v0.152.5` build: `POST /api/tasks/{id}/run` returned `curl: (52) Empty reply from server` after 377 s, the row carried a `claude_session_id` mid-flight and neither it nor `running` afterwards.
</objective>

<context>
Read `CLAUDE.md`, `docs/dod.md`, `docs/frontend-card-render.md` (the `running` field's lifecycle and Stop semantics), `docs/liveness-classification.md` (the sibling session-state contract the tick reads), and `docs/starting-marker-lifecycle.md` (the `claude_session_started` compensating-clear precedent, which is the discipline `running` should follow).

Read `pkg/mutations/tasks.go` — `RunTask`. It calls `set.WorkOn.Execute` at ~line 104, which blocks for the whole headless turn, then writes `running` afterwards on `req.Context()` (`tasks.go:131-135`). When the client's connection dies first the context is cancelled and that write never executes; the row is left with no `running`, so the tick never reopens it. `RunTask` does not write `claude_session_id` — the launched session does, mid-turn.

Read `pkg/mutations/goals.go` — `RunGoal`, the same shape through `set.GoalSet` / `set.GoalClear`; it additionally writes `claude_session_id` at ~line 62.

Read `pkg/mutations/topics.go` — `RunTopic` carries the identical shape and the same tail write at ~line 77.

The write verbs are `set.SetField.Execute(ctx, vaultPath, taskID, key, value, reason, gateSuccessor, actor string, force bool)` (`pkg/fieldwrite`) and `set.GoalSet.Execute` / `set.TopicSet.Execute(ctx, vaultPath, id, key, value, reason, gateSuccessor, actor string)`.
</context>

<requirements>
1. In `RunTask` (`pkg/mutations/tasks.go`), write `running: true` immediately after `s.deps.Launch.Begin(vault, taskID, "task")` — before `set.WorkOn.Execute` — using the same `set.SetField.Execute(…, "running", "true", …)` call the function already makes at its tail. A failure to write it returns a 500 before any session is spawned, after calling `s.deps.Launch.Finish(vault, taskID)` (the same cleanup the adjacent `claude_session_started` failure performs at ~line 101), so the launch registry does not stay `InFlight`.
2. Delete the now-duplicate `running` write at the end of `RunTask`. One write, one place.
3. Clear `running` on every error return that follows the requirement-1 write in `RunTask`, using `set.ClearField.Execute(ctx, resolved.Path, taskID, "running")`: (a) the `claude_session_started` write failure at ~line 100; (b) the `workErr != nil` branch, including its `WasTakenOver` 409; (c) the empty-`sessionID` branch. A failed launch must not leave `running: true` behind.
4. Apply 1–3 to `RunGoal` (`pkg/mutations/goals.go`) using `set.GoalSet` / `set.GoalClear`, covering the same three error returns plus the `claude_session_id` write failure at ~line 62.
5. Apply 1–3 to `RunTopic` (`pkg/mutations/topics.go`) using `set.TopicSet` / `set.TopicClear`, covering the same error returns as `RunGoal` — including the `claude_session_id` write failure at ~line 63. It is the same defect: the tick reopens any task, goal or topic row that carries `running`, so a topic whose request dies is equally un-runnable.
6. Add unit tests for `RunTask`, `RunGoal` and `RunTopic` proving the ordering and the clear:
   - a `WorkOn` double that records the row's frontmatter at the moment it is called must observe `running: true` already present;
   - a `WorkOn` double that returns an error must leave no `running` key;
   - the existing happy-path tests must still render `running: true` and record exactly one `running` write (assert via the harness writer's `Calls()`).
   Use the existing counterfeiter fakes `vcmocks.WorkOnOperation` / `vcmocks.GoalWorkOnOperation` / `vcmocks.TopicWorkOnOperation` from `github.com/bborbe/vault-cli/mocks` (already imported as `vcmocks` in `pkg/mutations/service_test.go`), wired into a harness like `newStarterHarness`. `pkg/mutations/mocks` holds only the event-publisher, refresher and write-queue doubles, and `writer_double_test.go` is the vault-api writer double. Do not add a real subprocess, network or Claude API call.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Do NOT change the API shape, the route, or the response body.
- Do NOT touch `pkg/cleanup` — the sweep is not the defect.
- Follow the existing error idiom (`github.com/bborbe/errors`) for every error you wrap: never `fmt.Errorf`. Leave existing bare `return err` returns as they are — do not widen the diff.
- Every exported identifier you add needs a GoDoc comment starting with its name.
- No real subprocess, network or Claude API calls in tests (the temp-vault harness is fine).
- Update `docs/frontend-card-render.md` § the `running` field: a failed Start no longer leaves the field set.
- Add a `## Unreleased` heading above the current top `## v` section in `CHANGELOG.md` with one entry describing this fix.
</constraints>

<verification>
Run `ROOTDIR=/workspace make precommit` — must pass.

Then walk each numbered requirement against the code you wrote and confirm it is satisfied, quoting the line that proves requirement 1 (the `running` write above `WorkOn.Execute`) and requirement 3 (the clear in each error branch).
</verification>
