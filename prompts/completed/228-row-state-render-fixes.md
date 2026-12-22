---
status: completed
summary: Rendered closing as a live-style status with its own label and controls, fixed no-session/unknown/stale status texts, and switched the click read-back to the direct running route.
execution_id: vault-ui-row-state-fixes-exec-228-row-state-render-fixes
dark-factory-version: v0.201.6
created: "2026-12-22T18:25:00Z"
queued: "2026-12-22T17:36:06Z"
started: "2026-12-22T18:04:47Z"
completed: "2026-12-22T18:10:50Z"
pr-url: https://github.com/bborbe/vault-ui/pull/453
branch: feat/row-state-fixes
task: a02406c2-8aec-4569-9c19-59ba2f4aa997
---

# Render closing as live and fix the session-state texts and click read-back

<summary>
- A card whose session is closing shows as a live session with its own Closing label
- Force Close, Jump and the Stop toggle stay available on a closing card
- A no-session answer with a recorded session id shows as inactive, not Session unknown
- An unknown state with running wanted no longer says "not live"
- The click read-back calls the direct running route, not the slow list
</summary>

<objective>
Make the frontend render claude-wrapper's five states accurately: `closing` is a
live session with its own label and keeps Force Close and Jump, `no session`
never reads as unknown, an `unknown` state with `running: true` does not claim
"not live", and the click read-back reads the direct running route.
</objective>

<context>
Read `docs/frontend-card-render.md` (the card status and session-control contract), `docs/dod.md`, and `/home/node/.claude/plugins/marketplaces/coding/docs/go-react-web-ui-guide.md` (frontend layout, Vitest, and the single transport seam).
Read `frontend/src/model.ts` (`operationalStatus`, the state branches, `matchesBoardFilters`), `frontend/src/components/Card.tsx` (`sessionLive`, `stops`, Jump, `sessionType`, `visibleHold`, the status tooltip), `frontend/src/components/Menu.tsx` (`isLiveSession`, Force Close), `frontend/src/api.ts` (`fetchRunning`, `sessionURL`, `RUNNING_READ_STATUSES`), `frontend/src/App.tsx` (`toggleSession`, `forceClose`, `setMode`, the `sessionLive: state.liveOnly` query).
The backend prompt on this branch adds `GET /api/{tasks,goals,topics}/{id}/running?vault=<vault>` returning `{"running":bool,"running_set":bool,"mode":string}` and `session_state_stale` on task/goal/topic responses.
</context>

<requirements>
1. `frontend/src/model.ts` `operationalStatus`:
   - `closing` renders as a live session with its own label: key `closing`, label `● Closing…` (with the activity age when present, same suffix shape as the live label), tone `live`. Mirror `live`: mismatch false normally, and mismatch true with exception `Stop requested · session still live` when `runningSet && !running`.
   - `no session` is treated like the absent state (`none`): with or without a recorded `claude_session_id` it takes the idle/Ready/waiting branch, never `Session unknown`. Only `unknown` reads `Session unknown` — drop `|| sessionID` from the final unknown branch and delete the now-unused `const sessionID = (card as { claude_session_id?: string }).claude_session_id;` declaration in `operationalStatus` (line 680); `tsc --noEmit` fails on an unused local.
   - `unknown` with `running: true` must not read `Should be running · not live` — use the exception text `Should be running · state unknown` and keep key `unknown`.
   - `session_state_stale`: when `session_state_stale === true` on a wrapper-answered state (`no session`, `live`, `closing`, `unknown`), keep the state label and set `exception` to `Session state stale` unless a mismatch exception applies (mismatch wins); leave `mismatch` unchanged. Covered in `model.test.ts`.
   - Keep `live` as-is; keep the `Session unknown` label for `unknown` only.
2. `frontend/src/components/Card.tsx` and `frontend/src/components/Menu.tsx`:
   - Treat `closing` as a live session: `Menu.tsx` `isLiveSession` returns true for `live` or `closing` so Force Close stays available; `Card.tsx` shows Jump for `live` or `closing` when `jump_pane` is set; shows `session_type` for `live` or `closing`; includes `closing` in `sessionLive` (so `stops` is true and the button reads Stop); and suppresses a `not-absent` hold in `visibleHold` for `closing` as it does for `live`. Start is not offered for a closing card.
   - `Card.tsx` status tooltip: include `closing` in the `op.key === "live"` branch (`op.key === "live" || op.key === "closing"`).
   - Keep the live-only filter as `session_state === "live"`: do not change `matchesBoardFilters` (`filters.liveOnly && row.session_state !== "live"`) in `frontend/src/model.ts` and do not change the `sessionLive: state.liveOnly` query in `frontend/src/App.tsx` — `README.md` and the backend `session_live` filter define it as live-only, so a closing row stays excluded from that view.
3. `frontend/src/api.ts`: change `fetchRunning` to call `GET /api/{tasks|goals|topics}/{id}/running?vault=<vault>` (reuse `sessionURL(kind, id, "running", vault)`) instead of the list routes, and keep the `RunningRead` return shape (`running`, `running_set`, `mode`). Remove the now-unused `RUNNING_READ_STATUSES` constant, the `writeID` import and the `Card` type import (all three were used only by the list lookup), and rewrite the `fetchRunning` doc comment and the `RunningRead` interface comment for the direct running route. The `status` parameter is no longer read: remove it, update the three `fetchRunning(...)` calls in `frontend/src/App.tsx` (around lines 608, 651, 699) to drop the `status` argument, and delete the three now-unused `const status = (card as { status?: string }).status;` declarations in `toggleSession`, `forceClose` and `setMode` (lines 606, 649, 697) — `frontend/tsconfig.json` sets `noUnusedLocals` and `noUnusedParameters` and `make dist` runs `tsc --noEmit`, so any unused symbol fails the build. `getJSON` throws `ApiError` on non-2xx: catch `ApiError` with status 404 and return `undefined`, rethrow anything else.
4. Update the frontend tests for each changed branch: `frontend/src/model.test.ts` (closing label/state and mismatch, `no session` with a session id, session id with no state — replace the existing `derives Session unknown when only a session id is present` test, `unknown` + running, stale rendering), `frontend/src/components/Card.test.tsx` (closing keeps Jump/Stop/tooltip, no Start; the `states` table's `stops` computation includes `closing`) and `frontend/src/components/Menu.test.tsx` (closing keeps Force Close), `frontend/src/App.test.tsx` (fetchRunning route — in every `fetch` stub used by a click read-back test (the shared stub in the session-controls describe and the inline stubs in the force-close read-back, force-close never-lands, mode read-back and running read-back tests), match a GET `/running` before the `/api/tasks` list branch and return `{running, running_set, mode}` without parsing a request body, keeping the shared stub's PATCH `/running` body-parsing branch; today the `path.includes("/running")` branch parses `init?.body` unconditionally and throws on a GET, and the other stubs fall through to the task-list response. Replace the `readURLs[0]` assertion that expects `status=in_progress` with the direct `/api/tasks/Migrate/running?vault=private-personal` route (the route carries `writeID(card)` = `Migrate`, not the row's `id` `t-1`), update the closing row in the toggle table from `["closing", false, "Start", true]` to `["closing", false, "Stop", false]`, and add a case where the running route answers 404 and `fetchRunning` resolves `undefined`, and a non-404 failure rejects). `frontend/src/types.ts` is regenerated from Go types by prompt 1 (`make types`); never hand-edit it.
5. Update `docs/frontend-card-render.md` (the operational-status table and Session controls section) to match: `closing` is its own live-style status (`● Closing…`) and counts as live for Stop/Jump/Force Close/`session_type`, `no session` with a session id renders Ready/idle (never `Session unknown`), a session id with no state is no longer `Session unknown` (drop `or a session id with no state` from the `unknown` row), `unknown` with `running: true` says `Should be running · state unknown`, the `Session state stale` exception, and the click read-back uses `GET /api/{kind}/{id}/running?vault=…`. Add a `## Unreleased` CHANGELOG bullet (e.g. `fix:`) for the closing/no-session/unknown rendering and the direct running read-back.
6. Before finishing, re-run `<verification>` and walk each acceptance criterion above against the change.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git
- Existing tests must still pass (update them where the behaviour changed as specified)
- Keep the five-state vocabulary strings unchanged: `no session`, `starting`, `live`, `closing`, `unknown`
- Do not add a new backend route in this prompt — it exists from the backend prompt
- No Go or `pkg/api` changes in this prompt; `frontend/src/types.ts` comes from prompt 1's `make types`
</constraints>

<verification>
Run `ROOTDIR=/workspace make dist`, then `GOFLAGS=-buildvcs=false go test ./pkg/...` and `cd frontend && npm ci && npm test` — both must pass. Also run `ROOTDIR=/workspace make precommit` — must pass in the container.
Self-check: `grep -n 'key: "closing"' frontend/src/model.ts` and `grep -n '"closing"' frontend/src/components/Card.tsx frontend/src/components/Menu.tsx` show the closing branch in each; `grep -n 'sessionURL(kind, id, "running", vault)' frontend/src/api.ts` shows the direct running call; `grep -n 'state unknown' frontend/src/model.ts` shows the corrected unknown text.
</verification>
