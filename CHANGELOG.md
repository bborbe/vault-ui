# Changelog

All notable changes to this project will be documented in this file.

## Unreleased

- feat: **a card says which machine created its Claude session.** The status tooltip and the details popover name the page's `claude_session_host`, for example `k8s/nukedev`, or `unknown` when the page names none, so it is clear why a session cannot be resumed here. Replacing or clearing a session id drops the old host at once. Needs a vault-api that serves the field (v0.100.0 or later): an older one refuses the task list. Task: 8f46f9fd-0394-4bc2-9bfd-46078640db6e
- chore: update github.com/bborbe/vault to v0.15.0

## v0.175.1

- fix: **a second press on Stop closes a session the fleet refuses to close.** After a refused stop, for example because the session holds an unanswered question, the button stayed Stop and every press repeated the same refused request. While the page says `running: false` and the session is still live or closing, the button now reads Force stop, once the fleet has answered the first press, and closes the session at once, without a confirm. Change set: `frontend/src/{model.ts,App.tsx,components/{Board,Card}.tsx}` and tests, `e2e/force_stop_test.go`, `docs/frontend-card-render.md`, `CHANGELOG.md`. Task: 54c48ff8-1382-4b38-802e-c11f7172e031

## v0.175.0

- fix: **flagging many cards in a row no longer freezes the board.** Each flag, Start, Stop or mode click held a browser connection until its session had started or ended, and a browser opens only six to one host, so after about five clicks every further one waited, up to minutes. The reconcile route now answers 202 at once when the board sends a `request_id`, and the result message arrives as a `reconcile_result` event; at most five session starts run at the same time. `make e2e` gains a ten-flag scenario, and `VAULT_UI_E2E_BINARY` runs the suite against an installed release. Task: 9f5d6144-d00e-4eaf-b3e2-82f8247efa3a

## v0.174.1

- chore: update github.com/bborbe/errors to v1.7.5, github.com/bborbe/http to v1.29.4, github.com/bborbe/log to v1.7.14, github.com/bborbe/run to v1.13.4, github.com/bborbe/time to v1.27.34, github.com/bborbe/validation to v1.5.16, github.com/bborbe/vault to v0.13.3, github.com/onsi/ginkgo/v2 to v2.41.2, github.com/onsi/gomega to v1.47.8

## v0.174.0

- feat: **the page view lists a page's frontmatter sorted by key.** The table showed the keys in file order, so the same field sat in a different place on every page. `github.com/bborbe/vault-markdown` is updated from v0.1.2 to v0.2.0, which sorts the rows ignoring case; a nested mapping keeps its own order. Change set: `go.mod`, `go.sum`, `pkg/pageview/pageview_test.go`, `CHANGELOG.md`. Task: 41cb0713-5804-4970-8c94-2cb2e8ab3535
- test: **the two defer specs no longer fail from 2027-01-01 on.** They deferred to the fixed date 2026-12-31, which the operation refuses once it is past; the op-set specs now run on a fixed clock. Change set: `pkg/factory/ops_test.go`, `CHANGELOG.md`. Task: 41cb0713-5804-4970-8c94-2cb2e8ab3535

## v0.173.2

- fix: **a card on an open board shows its deferred or upcoming mark as soon as its defer date changes or its time comes.** A live update carried the new date but not the marks, so the card kept its old look and place until the next list load. List rows and `row_changed` items now carry `defer_at`, the defer date as one UTC instant, and the page derives both marks from it with its own Upcoming window and its 30-second clock, for tasks, goals and topics. Change set: `pkg/board/{deferat,tasks,goals,topics}.go`, `pkg/api/api.go`, `pkg/factory/api.go`, `frontend/src/{App.tsx,model.ts,store.ts,types.ts}`, `e2e/live_defer_test.go`, `docs/{event-stream,frontend-card-render}.md`, `CHANGELOG.md`. Task: 9bd7706b-4405-484c-a7c5-2efbcd61c7ae

## v0.173.1

- fix: **the headless/interactive switch works on a live session whose page has no `running` key.** The fleet switches, and retries while the session is busy, only a row that should run, so the click changed `mode` and nothing else. It now writes `running: true` together with `mode` in one page write when the session is live and the page has no `running` key; a page that has the key keeps it, and a card with no live session still gets only `mode`. A click that switched nothing says so in plain words instead of `page carries no running key`. Change set: `pkg/vaultapi/{moderun,pagepatch,unflagstop}.go`, `pkg/ops.go`, `pkg/factory/factory.go`, `pkg/api/mutations.go`, `pkg/mutations/mode.go`, `frontend/src/{App.tsx,api.ts,model.ts,types.ts}`, `docs/frontend-card-render.md`, `CHANGELOG.md`. Task: ca2d7c97-7fb6-4bee-88ec-273a23279de8
- test: **the browser suite no longer loses cards it has just written.** The flag-border scenario waits until the board serves its pages before it opens the page, and the stub event stream holds a burst of row frames instead of dropping all after the eighth. Change set: `e2e/{flagged_border_test.go,harness.go}`, `CHANGELOG.md`. Task: ca2d7c97-7fb6-4bee-88ec-273a23279de8

## v0.173.0

- feat: **a card's switch between headless and interactive is visible and says when it is still pending.** The `⋯` menu gains `Switch to interactive` / `Switch to headless`, and the mode pill has a switch icon, a pointer cursor and hover and focus styles. A live session that still has to move shows `switching to …` on its card until it has, and a session in the middle of a turn toasts that it waits for the turn to end instead of `Fleet refused`. Change set: `frontend/src/{model.ts,App.tsx,styles.css}`, `frontend/src/components/{Card,Menu,Icon}.tsx`, their tests, `e2e/mode_switch_test.go`, `docs/frontend-card-render.md`, `CHANGELOG.md`.

## v0.172.3

- fix: **flagging a card no longer scrolls its lane.** The card still moves up, but the lane keeps its scroll position: the browser's scroll anchoring followed the re-ordered cards and is now off for the lanes. Change set: `frontend/src/styles.css`, `e2e/lane_scroll_test.go`, `docs/frontend-card-render.md`, `CHANGELOG.md`.

## v0.172.2

- chore: **vault-ui depends on `github.com/bborbe/vault` v0.7.0 instead of `github.com/bborbe/vault-cli` v0.216.1.** Imports move from `vault-cli/pkg/...` to `vault/pkg/...`. Adapted to the library's API: `storage.TaskStorage.WriteTask` takes a `vaultPath`, `task.SetStatus` / `goal.SetStatus` take a `ctx`, the `ops.ListOperation.Execute` signature gains the trailing `archived` flag (passed `false` by the board), the library's `TaskListItem` dropped `StopDate` so the stand-down re-flag ordering is applied when the list item is built (`pkg/vaultapi/listop.go`, `pkg/standdown/order.go` takes a `Mark`), `GoalCloseExempt` is read as `GetBool("goal_close_exempt")`, and the unused `EscalationPublisher` parameter is removed from `factory.CreateOpSet` (the library no longer ships its constructor). Change set: `go.mod`, `go.sum`, `pkg/`, `frontend/src/types.ts`, `CHANGELOG.md`.

## v0.172.1

- fix: **an archived task row's Obsidian link points at its archived page.** The board carries each row's own page path on the snapshot row at build time (from the vault-api source task's `path`) and builds `obsidian_url` from it, instead of always `<tasks folder>/<title>.md`; a live row and an archived row sharing a title each keep their own path, and live rows are unchanged. Change set: `pkg/board/tasks.go`, `pkg/board/snapshot.go`, `pkg/board/board_test.go`, `CHANGELOG.md`.

## v0.172.0

- feat: **a vault that vault-api is still indexing is shown in a neutral "Indexing vault" notice instead of the red "cannot read vault" banner.** `/api/source-status` carries `indexing_vaults` from vault-api's `/readiness`; the red banner stays for vaults that failed to build or cannot be read. Needs the vault-api release that reports `indexing_vaults`; an older one keeps the red banner

## v0.171.1

- docs: correct the README: the board is a Go binary that reads from vault-api and starts sessions through claude-wrapper, not a FastAPI wrapper around local files

## v0.171.0

- feat: **the vault page is served over HTTP and `/open` redirects Obsidian links to the in-app page route.** `GET /api/pages/{vault}/{path}` returns the rendered page body JSON, `GET /v/{vault}/page/{path}` serves the SPA shell, and `GET /open?vault=…&file=…` answers `302` to `/v/{vault}/page/{path}`; missing pages and unknown vaults answer `404`, every non-GET request on the page routes answers `405`, and the static catch-all still serves unclaimed paths. Tests: `pkg/handler/page_test.go`.
- test: **the page route's read-only, traversal and symlink-escape guarantees are locked down.** `pkg/handler/page_test.go` proves a traversal request costs zero `Page`/`Backlinks` reads, a vault-service symlink-escape not-found answers `404`, empty/folder/unknown-vault paths answer `404`, the full method matrix is refused on all three routes, a body-level `<script>` is neither executable nor raw, the static tree and existing board routes still answer, and `pkg/pageview/pageview_test.go` maps the symlink-escape not-found to `pageview.NotFoundError`.

## v0.170.0

- test: **the page view's tests now prove the released `github.com/bborbe/vault-markdown` v0.1.2 renderer is the only renderer and that every read goes through the vault-api seam.** `pkg/pageview/pageview_test.go` adds a render-verbatim comparison of `Alpha.md` against `markdown.New(...).Render`, a negative control that omits `WithPages` to prove the embed adapter inlines `Beta body text.`, explicit backlink sets (Alpha names `Links`; Beta names `Alpha` and `Gamma` but not `Delta`; Delta has no backlink for `Nope`), and a live re-walking fixture source that adds `Epsilon.md` after service construction and asserts Alpha's next render lists it, proving nothing is cached.
- fix: **a silent event stream now counts as dropped: a connection that delivers no line for 45 s (three missed 15 s keepalives) is cancelled and reconnects, and the same limit covers the wait for the response headers.** `EventStream` gains `idleLimit` (default `streamIdleLimit`), pauses the watchdog while a frame is applied so a slow resync load is not silence, and names the silence in the drop log. Tests: `pkg/vaultapi/eventstream_internal_test.go`. Docs: `docs/event-stream.md`.
- fix: **the pending-write overlay no longer expires entries while the source is in an outage, and restarts every entry's TTL from the recovery.** `Overlay.SetOutage` (called by `Source.setOutageLocked`, so `Source.mu` is always taken before `Overlay.mu`) suppresses expiry at every site until the outage ends; `NewSource` passes its injected clock to the overlay. `Source.PendingWrites` and `Overlay.PendingWrites` report the unconfirmed overlay entries (pending field differs from the raw cached row, missing row skipped) without consuming them, and `board.PendingWrites` translates the vault-cli name to the display name the cards carry. Tests: `pkg/vaultapi/overlay_internal_test.go`, `pkg/vaultapi/source_internal_test.go`, `pkg/board/read_your_writes_test.go`.
- fix: **an edit that is never confirmed is reported as `unconfirmed` instead of vanishing after the linger, and a caught-up load no longer counts as confirmation.** `GET /api/pending-writes` lists the overlay entries vault-api has not confirmed, named like a `write_failed` frame; the board asks it after a caught-up load and settles only the candidates the server no longer lists, and at the 60 s linger a disagreeing card in view turns amber (`unconfirmed`) with a plain note and a dismiss button while a card that agrees or is out of view asks the same endpoint (present => `unconfirmed`, absent => settles silently, failed request keeps the entry and restarts its linger). A pending-writes request is abandoned after 10 s so a hanging answer cannot block the single-flight chain. The linger restarts on every tick while the source is unavailable, degraded or starting, so recovery gets a full 60 s; a new write drops the card's expired entry and carries its unsettled write fields into the new entry and badge row; a late agreeing `row_changed` settles the entry even after the card left the view. An `unconfirmed` entry ends on a later agreeing row, a new write, or dismissal. Tests: `pkg/handler/pending_writes_test.go`, `pkg/vaultapi/source_internal_test.go`, `frontend/src/syncLog.test.ts`, `frontend/src/pendingWrites.test.ts`, `frontend/src/App.test.tsx`. Docs: `docs/optimistic-writes.md`.

## v0.169.4

- fix: **the red "vault-api unavailable" banner appears only when the event stream has been down for 35 s; a 10 s amber "vault-api slow or reconnecting" banner covers shorter outages and failed loads.** `Source.Unavailable`/`Degraded` (`pkg/vaultapi/source.go`) track separate outage and stream-down windows (`unavailableGrace`, `degradedGrace`); a failed load with a connected stream never turns red, while a booting vault-api and a source that never loaded are red at once. `EventStream.watchOutage` publishes one `board` wake-up per level change, `GET /api/source-status` adds `degraded`, and `frontend/src/App.tsx` shows the amber banner and re-reads the banner state on a `board` wake-up while a write is pending.
- fix: **a board write no longer re-reads all lists from vault-api, so a slow post-write load can no longer raise the unavailable banner; the stream row carries the change.** `pkg/mutations` drops `Refresher` and its post-write `Refresh`, `Source.poll` replays row changes applied while a load was in flight over the stale rows (dropping the record on failure), and `EventStream.resync` reads its cursor before the load so a change published in between is not skipped as a duplicate. Docs: `docs/event-stream.md`, `docs/optimistic-writes.md`.
- fix: **a flagged card keeps its yellow border while it is deferred, dimmed to 45%.** The parked-card rule in `frontend/src/styles.css` replaced the border on every deferred card, so only the small flag icon said it was flagged. On-hold and completed cards are unchanged.

## v0.169.3

- fix: **the row-state poller runs only while a board client is connected, drops the observed set when the last client leaves, and refreshes at once on a connect or a Start / Stop / mode click.** `pkg/board/rowstate_cache.go` gains client presence (`ClientConnected`, `ClientDisconnected`, `RequestRefresh`), keeps the connected refresh interval at 15 s (was 3 s), makes the first read after a connect fetch before answering, and never calls `POST /api/1.0/row-states` with no client connected; `pkg/handler/events.go` reports the `/api/events` stream's open and close, `pkg/handler/api_reconcile.go` and `pkg/mutations/{running,mode}.go` request the immediate refresh, and `pkg/factory` wires the cache to both. Tests: `pkg/board/rowstate_internal_test.go`, `pkg/mutations/rowstate_refresh_test.go`, `pkg/handler/events_test.go`. Docs: `docs/pane-resolution.md`.

## v0.169.2

- fix: **the board no longer shows outdated session states when claude-wrapper is slow.** The board asked for the state of every page that ever had a session (about 21,800 rows, to show about 500) under the client's 5 s default timeout, so on a loaded host every refresh failed and every card kept its last state. It now asks only for rows a view can show (completed pages outside the Done window are left out), and the request has its own 20 s (`wrapperapi.RowStatesTimeout`) inside a 60 s overall limit. One failed batch no longer discards the answers of the others: only its own rows are marked stale. Tests: `pkg/board/rowstate_internal_test.go`, `pkg/wrapperapi/client_test.go`. Docs: `docs/pane-resolution.md`. Task: a02406c2-8aec-4569-9c19-59ba2f4aa997
- fix: **the card no longer shows `◌ Starting…` from a click-pending flag of the board's own; a starting state comes only from claude-wrapper's per-row answer.** `frontend/src/App.tsx` dropped the `starting` set and `markStarting` (`toggleSession` and `writeFlag`/`toggleFlag` no longer mark a row starting on a Start click), `frontend/src/components/Card.tsx` and `Board.tsx` dropped the `starting` prop, and `frontend/src/model.ts` `operationalStatus` takes no `starting` argument and no longer lets the page's `claude_session_started` marker override the wrapper's state (the marker only supplies the elapsed clock). Tests: `frontend/src/model.test.ts`, `frontend/src/App.test.tsx`, `frontend/src/components/Card.test.tsx`, `frontend/src/components/Board.test.tsx`. Docs: `docs/frontend-card-render.md`. Task: a02406c2-8aec-4569-9c19-59ba2f4aa997

## v0.169.1

- docs: name the new code and vault folders in docs and scenarios

## v0.169.0

- feat: **the operator's flag now means "this should run": an operator-flagged card counts as wanted running, and its button reads "Unflag and stop".** Task, goal and topic responses carry `flag_set_by`; `wantedRunning()` in `frontend/src/model.ts` is the one rule (flag set by `operator` or `legacy`, or `running: true`; never on a completed or aborted row). Flagging shows the card as running and nudges the fleet once the page write landed; unflagging changes only the flag. "Unflag and stop" is one request and one vault-api `PATCH {"flag": false, "running": false}`, then the guarded nudge; a refused write restores the card and sends no nudge. Clicks that follow each other before the page is written settle on the last one: pending writes are keyed by file, and the running read-back says `write_pending` while a write to the row is queued, so a nudge follows its own write. An operator-flagged card on hold or deferred shows no `Should be running` line. Agent-flagged cards keep Start / Stop, and Force Close never clears the flag. Needs a vault-api that writes `running: true` with the flag. Docs: `docs/frontend-card-render.md`.
- feat: a card can close its session's terminal tab (**Detach**) and open a new one on a running session that has none (**Reattach**), without ending the session. Detach shows only when claude-wrapper reports that dtach holds the session (`detachable` on every task, goal and topic row). New routes `POST /api/{tasks,goals,topics}/{id}/{attach,detach}` forward to claude-wrapper, whose reason is shown when it declines. Needs a claude-wrapper with the attach and detach routes

- fix: **the card renders `closing` as a live-style session and stops treating a recorded session id as `Session unknown`.** `frontend/src/model.ts` `operationalStatus` gives `closing` its own `● Closing…` key with tone `live`, keeps the stop-requested mismatch, treats `no session` (with or without `claude_session_id`) as Ready/idle, shows `Session unknown` only for `unknown`, words an `unknown` session with `running: true` as `Should be running · state unknown`, and adds the `Session state stale` exception for a stale wrapper answer unless a mismatch wins; `frontend/src/components/Card.tsx` and `Menu.tsx` treat `closing` as live for Stop, Jump, `session_type`, the live tooltip and Force Close, and suppress the `not-absent` hold; `frontend/src/api.ts` `fetchRunning` reads `GET /api/{tasks,goals,topics}/{id}/running?vault=…` directly (404 resolves undefined) and drops the list-route lookup and its `status` argument, with the three `frontend/src/App.tsx` call sites updated; tests, `docs/frontend-card-render.md` and `CHANGELOG.md` updated.
- fix: **the board reads every card's session state from one batch row-state cache refreshed off the request path, and adds a direct running read-back route.** `pkg/wrapperapi` adds `RowStateQuery` and `Client.RowStates` (`POST /api/1.0/row-states`); `pkg/board/rowstate_cache.go` replaces the per-row `resolveRowState` with a thread-safe `RowStateCache` refreshed every 3 s under one 10 s timeout in batches of at most 2,000 rows, keeping the last answer and marking `session_state_stale` true on a failed refresh instead of synthesizing `no session`/`unknown`; task, goal and topic builds/lists observe their complete per-vault row set and overlay the cached fields at request time, the cache generation joins the task body signals, and `pkg/factory`/`main.go` own and run the cache; `GET /api/{tasks,goals,topics}/{id}/running` (`pkg/board/running.go`, `pkg/handler/api_running.go`) reads one row's `running`/`running_set`/`mode` directly from the vault-api source with `RowNotFoundError` mapped to 404; `api.TaskResponse`, `api.GoalResponse` and `api.TopicResponse` add `session_state_stale`, `frontend/src/types.ts` is regenerated with `make types`, and the README and pane-resolution/page-index/card-render docs describe the cache and the new route.

## v0.168.1

- fix: `make build` and `make run` install to `~/code/go/bin`, where the repos now live
- fix: **the sync badge no longer sticks on `waiting` when a write's `row_changed` arrives after the overlay's 30 s TTL.** `frontend/src/App.tsx` dropped the `expired` entry on that frame without settling its badge row, and the 60 s linger settles only from that entry, so the row stayed until a page reload. An agreeing late frame now ends the row with the entry; a disagreeing one keeps the entry so the linger ends it. Tests: `frontend/src/App.test.tsx`. Docs: `docs/optimistic-writes.md`.

## v0.168.0

- test: **the session-toggle e2e stub lands the stubbed running PATCH on the fixture page on disk**, rewriting the page's frontmatter `running:` value atomically and restoring the original bytes after each spec, so the click's page-write read-back sees the write and the reconcile nudge fires. Change set: `e2e/task_mutations_test.go`, `CHANGELOG.md`.
- chore: **precommit now fails when a removed session-state surface returns.** `session_state_grep_guard_test.go` walks the tree (no git, so it works with `hideGit`) over `*.go`, `*.ts` and `*.tsx`, failing with `path:line` on the removed session-state patterns or on any of the removed files and packages, with a planted-violation case per pattern, removed path, extension and excluded prefix; `make lint-session-state` runs it and is part of `make precommit`. Change set: `session_state_grep_guard_test.go`, `Makefile`, `CHANGELOG.md`.
- refactor: **vault-ui no longer makes session decisions of its own: it renders claude-wrapper's per-row state and makes only the page write and the reconcile nudge.** Delete `pkg/session`, `pkg/sessionsnapshot`, `pkg/sessionstate`, `pkg/heartbeat`, `pkg/cleanup`, `pkg/stop` and `pkg/terminate`; drop the board's `Signals`/`Sessions` plumbing and rewire `activity_date` to claude-wrapper's batched activity endpoint through `Deps.TranscriptProbe`; remove the `/run`, `/take-over` and `/stop` routes and their handlers, `RunTask`/`RunGoal`/`RunTopic`/`TakeOver*`, `pkg/vaultuiops` work-on ops and `SessionAdapter`, `wrapperapi` spawn/terminate/liveness/evidence calls and `sessionresolver.ResolveSessionID`; rewrite `/force-stop` to call the reconcile client with `now: true`; retire the liveness/cleanup/starting-marker docs and update the README, card-render, page-index, pane-resolution and scenario docs; remove the dead frontend `runSession`/`takeOverSession`/`stopSession` helpers and `StopControl`.
- refactor: **the board reads each card's session state, session type and pane verbatim from claude-wrapper's per-row `GET /api/1.0/row-state` endpoint instead of classifying from the attention store, transcript probes and liveness sets.** `pkg/wrapperapi` adds `RowState` and `Client.RowState`; `pkg/board` wires a `RowStateSource` and sets `session_state` to the wrapper's `no session`/`starting`/`live`/`closing`/`unknown`, `unknown` on a failed call, and the literal `no session` for a gated row, dropping the old batch pane/type stamping and `SessionReason`/`Location` derivation; the frontend card renders the same five-state vocabulary (`starting` in the starting branch, `closing`/`unknown` in Session unknown, retiring `quiet`, `transcript_missing` and `indeterminate`). Change set: `pkg/wrapperapi/client.go`, `pkg/board/rowstate.go`, `pkg/board/board.go`, `pkg/board/tasks.go`, `pkg/board/goals.go`, `pkg/board/topics.go`, `pkg/factory/api.go`, `main.go`, `pkg/api/api.go`, `frontend/src/model.ts`, `frontend/src/components/Card.tsx`, `frontend/src/types.ts`, their tests, `CHANGELOG.md`.
- test: the ownership guard's clean-tree specs skip with an explicit message when git metadata is masked (dark-factory `hideGit`), while the planted-match, read-only and excluded-path specs keep running against temporary git fixtures. Change set: `ownership_grep_guard_test.go`, `CHANGELOG.md`.

## v0.167.2

- fix: **Start/Stop and mode clicks wait for the queued page write to land before nudging the reconcile, bounded to 60 s because a mode write was measured taking ~48 s.** `frontend/src/pageWriteWait.ts` (renamed from `forceCloseWait.ts`) generalises the read-back into `waitForPageWrite(read, matcher, options)` with `runningIs` / `modeIs` matchers, `waitForRunning` and `waitForMode` using `PAGE_WRITE_WAIT_MS = 60000` (the 8 s Force stop bound would have expired before the 16:03 write landed and nudged against the old value), while Force stop keeps `waitForRunningFalse` at `FORCE_CLOSE_WAIT_MS = 8000`; `frontend/src/api.ts` `fetchRunning` returns the row's `mode` as well; `frontend/src/App.tsx` `toggleSession` and `setMode` wait for the written field before calling `api.reconcileSession`, and `forceClose` keeps its 8 s wait. Tests: `frontend/src/pageWriteWait.test.ts`, `frontend/src/App.test.tsx`. Docs: `docs/frontend-card-render.md`. Task: 8a71a08f-52f4-4bc1-be37-a055506dac2c

## v0.167.1

- fix: **a Force stop click waits for the queued `running: false` page write to land before sending the reconcile nudge, so the first click closes the session instead of no-oping with "already live".** `frontend/src/forceCloseWait.ts` adds `waitForRunningFalse` — it reads the page back every 200 ms until it shows `running: false` (`running_set: true`), bounded to 8 s so the click still completes inside the 10 s close budget, and each read is aborted at the bound (an `AbortSignal` passed to the read) so a stalled request cannot hold the click past it; `frontend/src/api.ts` adds `fetchRunning`, which reads one row from the board's list route (the same read the cards render), asking for the row's own status so a live session on an `aborted` or `backlog` row is still found; `frontend/src/App.tsx` `forceClose` waits for the page to show the write before calling `api.reconcileSession(..., { now: true })`, and when the write failed or the bound expires it still sends the nudge and toasts that the page may reopen the session. The reconcile decision is unchanged: `now: true` on a `running: true` page still answers noop. Tests: `frontend/src/forceCloseWait.test.ts`, `frontend/src/App.test.tsx`. Docs: `docs/frontend-card-render.md`. Change set: `frontend/src/forceCloseWait.ts`, `frontend/src/forceCloseWait.test.ts`, `frontend/src/api.ts`, `frontend/src/App.tsx`, `frontend/src/App.test.tsx`, `docs/frontend-card-render.md`, `CHANGELOG.md`. Task: 1a60e5d2-3369-40a7-8f4c-0be70560eda8

## v0.167.0

- feat: **the card's mode pill is the mode control: a click writes only `mode` through vault-api and nudges claude-wrapper, and the board-ordered take-over is gone.** `PATCH /api/{tasks,goals,topics}/{id}/mode` (`pkg/handler/api_mutations.go` `NewModeHandler`, `pkg/mutations/mode.go` `UpdateMode`, `pkg/api/mutations.go` `UpdateModeRequest`/`ModeUpdateResponse`) queues a `mode` write of `headless` or `interactive` (other values 400), answers 202, and publishes the same update events as the running route. `frontend/src/api.ts` gains `updateMode`; `frontend/src/App.tsx` `setMode` writes `mode`, optimistically updates the card, then calls `api.reconcileSession` — two calls, no take-over — and `reconcileToast` names `switched`. `frontend/src/components/Card.tsx` renders the mode badge as a `.mode-control` button that sets the opposite mode, and the status button always opens the details popover (the `takeOver` handler, its confirm dialog wiring and `onTakeOver` are removed). Tests: `pkg/handler/mode_test.go`, `pkg/mutations/mode_test.go`, `frontend/src/App.test.tsx`, `frontend/src/components/Card.test.tsx`. Docs: `docs/frontend-card-render.md`. Change set: `pkg/api/mutations.go`, `pkg/mutations/mutations.go`, `pkg/mutations/mode.go`, `pkg/mutations/mode_test.go`, `pkg/handler/api_mutations.go`, `pkg/handler/router.go`, `pkg/handler/mode_test.go`, `pkg/handler/fake_mutations_test.go`, `frontend/src/api.ts`, `frontend/src/App.tsx`, `frontend/src/App.test.tsx`, `frontend/src/components/Card.tsx`, `frontend/src/components/Card.test.tsx`, `frontend/src/components/Board.test.tsx`, `docs/frontend-card-render.md`, `CHANGELOG.md`. Task: 8a71a08f-52f4-4bc1-be37-a055506dac2c

## v0.166.0

- feat: **Force stop goes through the page-write-plus-nudge path: the card menu's `Force Close Session…` item writes `running: false` through vault-api and sends the reconcile nudge with a one-shot `now` flag instead of calling the `force-stop` route.** `frontend/src/api.ts` `reconcileSession` takes `{ now: true }` and posts `{"now": true}` to `POST /api/{tasks,goals,topics}/{id}/reconcile`; `forceStopSession` is removed. `pkg/handler/api_reconcile.go` reads the optional JSON body `{"now": true}` (absent or empty body means false; a malformed body is 422) and `pkg/reconcile/reconcile.go` forwards `now` to claude-wrapper's `POST /api/1.0/reconcile`; `Response` gains `forced`. `frontend/src/App.tsx` `forceClose` writes `running: false` and then nudges the reconcile with `now`, and `Menu.tsx`/`Dialogs.tsx` carry the single `Force Close Session…` menu item and its confirm; no card button is added and the rest of the card is unchanged. Tests: `pkg/handler/api_reconcile_test.go`, `frontend/src/App.test.tsx`. Docs: `docs/frontend-card-render.md`. Change set: `pkg/reconcile/reconcile.go`, `pkg/handler/api_reconcile.go`, `pkg/handler/api_reconcile_test.go`, `frontend/src/api.ts`, `frontend/src/App.tsx`, `frontend/src/App.test.tsx`, `frontend/src/components/Menu.tsx`, `frontend/src/components/Menu.test.tsx`, `frontend/src/components/Dialogs.tsx`, `frontend/src/styles.css`, `docs/frontend-card-render.md`, `CHANGELOG.md`. Task: 33d553b8-987e-445c-9343-fa0899a352ea

## v0.165.0

- fix: due and planned dates take today from the local clock instead of UTC, so a card due today no longer reads as due tomorrow in the first hours after midnight. Change set: `frontend/src/model.ts`, `frontend/src/model.test.ts`. Task: af2b69bb-347d-4417-9b19-bc078dd220a6
- feat: the header, its filters and the columns use the cards' palette, button shape and icon set, so the board reads as one surface; every control keeps its place and behaviour. Refresh is only its icon and More the cards' three dots, each with its name as the tooltip. The icon set moves to its own file. Change set: `frontend/src/components/Icon.tsx`, `frontend/src/components/Card.tsx`, `frontend/src/components/Toolbar.tsx`, `frontend/src/styles.css`, `docs/frontend-card-render.md`. Task: af2b69bb-347d-4417-9b19-bc078dd220a6

## v0.164.0

- fix: **the board card has its session controls back as they were before v0.163.3, inside the new layout.** Every open card shows the one Start / Stop button; a live or starting session always offers Stop, also when the page never asked for the run (before, such a card offered Start); a click on the Live or Starting status takes the session over after a confirm; Inspect, Review, Manage, Resume, the separate Take over button and the session entries of the card menu (Force Close included) are gone. Live now outranks Broken, Needs input and Blocked in `operationalStatus`, and the blocker line shows on every open blocked card, so a live session stays reachable and still says why it waits. Change set: `frontend/src/model.ts`, `frontend/src/components/Card.tsx`, `frontend/src/components/Menu.tsx`, `frontend/src/components/Dialogs.tsx`, `frontend/src/App.tsx`, `frontend/src/styles.css`, their tests, `docs/frontend-card-render.md`. Task: af2b69bb-347d-4417-9b19-bc078dd220a6
- feat: live board cards show whether their session is headless or interactive, whatever the page's `mode` says, and running rows stand out. `/api/tasks`, `/api/goals` and `/api/topics` carry a new `session_type` (`headless`, `interactive`, or null), read from claude-wrapper's session list in one call per read; the pill reads `interactive · no tab` when no terminal tab shows the session. Jump is a labelled button, a live status is a filled green pill and Stop is red. Change set: `pkg/api/api.go`, `pkg/session/live.go`, `pkg/board/`, `pkg/factory/api.go`, `frontend/src/types.ts`, `frontend/src/components/Card.tsx`, `frontend/src/styles.css`, their tests, `docs/frontend-card-render.md`. Task: af2b69bb-347d-4417-9b19-bc078dd220a6
- feat: task cards write their due and planned dates in words, and dates, flag and hold each have their own look. Overdue is red, due today orange and planned blue, each as a chip and a left edge, a flagged card has its yellow border back and no date uses yellow, a held card is dimmed except for its HOLD badge and flag, and a deferred card likewise around its `Until Tue 22 Dec` label. Show Metadata moved from the card into its menu, and the `human` label is neutral. Change set: `frontend/src/model.ts`, `frontend/src/App.tsx`, `frontend/src/components/Card.tsx`, `frontend/src/components/Board.tsx`, `frontend/src/components/Menu.tsx`, `frontend/src/styles.css`, their tests, `docs/frontend-card-render.md`. Task: af2b69bb-347d-4417-9b19-bc078dd220a6
- fix: upgrade the test dependency `jsdom` to 29.1.1, which pulls in `parse5` 8.1.1 and clears GHSA-wp8c-jm64-5g84, so the frontend audit passes again. Change set: `frontend/package.json`, `frontend/package-lock.json`.

## v0.163.3

- fix: **each board card now shows one derived operational status with one primary action, one fixed region layout and a restrained semantic palette instead of the scattered session badge cluster.** `frontend/src/model.ts` adds `operationalStatus(card, now, starting)` (precedence Starting › Broken › Needs input › Blocked › mismatch › Live › Waiting › Idle › Ready; mismatch written in words, Resume only on explicit `quiet`, a hold only on a flagged card); `frontend/src/components/Card.tsx` renders the fixed title → context → exception → status regions, a click-open six-row diagnostic popover (Requested / Observed / Last activity / Mode / Wait reason / Transcript) portaled to `document.body` so the scrolling column cannot clip it, progressive-disclosure metadata behind a Show metadata toggle, neutral P2–P4 with P1 emphasised, urgency as a narrow left accent (no yellow outline), Lucide-style inline-SVG icons (14px, 1.6px stroke) and dark-theme buttons (no native white Start/Stop, no cyan Resume, no emoji in controls or badges), and a manage-state Stop that writes `running: false` and reconciles instead of flipping `running` back to true; `frontend/src/App.tsx` adds `stopSession` for that path; Resume is offered on a quiet session the page still wants running, and the card menu gains keyboard-usable Take Over, Jump, Resume, Start, Stop and a confirmed Force Close Session (`Menu.tsx`, `Dialogs.tsx`), so a Needs input, Blocked, Broken or Starting status never hides the session's controls; `frontend/src/styles.css` adds the semantic tokens and fixes the menu position, completed/on-hold/deferred accents and popover placement, and drops the rules of the removed badges. Change set: `frontend/src/model.ts`, `frontend/src/model.test.ts`, `frontend/src/components/Card.tsx`, `frontend/src/components/Card.test.tsx`, `frontend/src/components/Board.test.tsx`, `frontend/src/components/Menu.tsx`, `frontend/src/components/Menu.test.tsx`, `frontend/src/components/Dialogs.tsx`, `frontend/src/App.tsx`, `frontend/src/App.test.tsx`, `frontend/src/styles.css`, `e2e/running_state_test.go`, `e2e/nonprimary_write_test.go` (awaits the 202 instead of reading it once), `e2e/task_mutations_test.go`, `docs/frontend-card-render.md`, `CHANGELOG.md`. Task: af2b69bb-347d-4417-9b19-bc078dd220a6

## v0.163.2

- test: **ownership grep CI guard for PW, PS and PF.** `ownership_grep_guard_test.go` fails `make precommit` / CI when a non-exempt tracked file matches the canonical `wezterm cli` (PW) pattern, writes to the shared state root (PS write-primitive probe) or matches the frontmatter (PF) pattern; `Makefile` adds a `test-ownership-guard` target with `-count=1` and `.github/workflows/ci.yml` runs the Go test step with `-count=1` because the guard shells out to `git grep`, which Go's test cache cannot see. Change set: `ownership_grep_guard_test.go`, `Makefile`, `.github/workflows/ci.yml`, `CHANGELOG.md`. Task: a2615f02-52fa-42ab-bd72-802ca0d7d02a

## v0.163.1

- feat: **the card's session button is a pure `running` toggle that writes only the page's `running` field and nudges claude-wrapper to reconcile that row, and the toggle is never disabled.** `PATCH /api/{tasks,goals,topics}/{id}/running` (`pkg/mutations/running.go`, `NewRunningHandler`, queued frontmatter write, 202) sets `running: true|false` through the task/goal/topic set operations; `POST /api/{tasks,goals,topics}/{id}/reconcile` (`pkg/reconcile/reconcile.go`, `NewReconcileHandler`) proxies claude-wrapper's `POST /api/1.0/reconcile` and returns its answer verbatim (200; 502 when unreachable). `frontend/src/components/Card.tsx` `SessionControl` renders `.session-toggle` from `running` (always enabled — an indeterminate session no longer disables the control), a separate liveness badge (`.live-badge` / `.starting-badge` / `.session-state`), the wanted state and the pending marker; the click (`toggleSession` in `App.tsx`) writes `running` optimistically and then calls reconcile, toasting the fleet's answer or refusal. `StopControl` and the stop routes remain for other callers but the card no longer renders them; `onRun`/`onStop`/`onForceStop` are gone from `CardActions`. Tests: `pkg/handler/running_test.go`, `pkg/handler/api_reconcile_test.go`, `pkg/mutations/running_test.go`, `frontend/src/components/Card.test.tsx`, `e2e/task_mutations_test.go`. Docs: `docs/frontend-card-render.md`, `docs/optimistic-writes.md`.
- fix: **the Goals and Topics views render their cards again while the Human filter is on, and the chip is hidden where it cannot apply.** `frontend/src/model.ts` `matchesBoardFilters` now applies `matchesRole` only when `filters.view === "tasks"` — goals and topics carry no `role` on the board, so an active `role=human` (a stale URL or a switch from Tasks) excluded every row and left both views empty. `frontend/src/components/Toolbar.tsx` renders `#human-filter` on the Tasks view only. Change set: `frontend/src/model.ts`, `frontend/src/model.test.ts`, `frontend/src/components/Toolbar.tsx`, `e2e/role_badge_test.go`, `CHANGELOG.md`. Task: adbbd15d-c8fb-4170-a032-53571a00a6d2

## v0.163.0

- feat: **each board card now shows what its page wants to run (`running`, with `running_set` distinguishing an explicit false from an absent key) beside what its session is actually doing (`session_state`), plus a `⏳ pending` marker when the two disagree.** The task, goal and topic card payloads carry `running` and `running_set` always (no `omitempty`), read from the vault-api source rows; `frontend/src/components/Card.tsx` `SessionControl` renders `.wanted-state`, `.session-state` and `.pending-marker` before the existing control on every non-terminal card, and a terminal card keeps its `✓ Done` chip only. Start, Resume, Stop and every click handler are unchanged — the new elements are display only. The real-API e2e pins vault-api `v0.93.3` (`e2e/real_vaultapi.go`) — the first release whose TaskItem serves `running_set`, which the task poll's `fields=` projection now names (v0.81.1 refused the poll with 400 `unknown_field`). Change set: `pkg/vaultapi/client.go`, `pkg/vaultapi/client_internal_test.go`, `pkg/vaultapi/source.go`, `pkg/vaultapi/task_fields_internal_test.go`, `pkg/board/tasks.go`, `pkg/board/goals.go`, `pkg/board/topics.go`, `pkg/board/snapshot.go`, `pkg/board/running_state_test.go`, `pkg/board/parity_test.go`, `pkg/board/board_test.go`, `pkg/api/api.go`, `frontend/src/types.ts`, `frontend/src/components/Card.tsx`, `frontend/src/components/Card.test.tsx`, `frontend/src/styles.css`, `e2e/harness.go`, `e2e/harness_test.go`, `e2e/running_state_test.go`, `e2e/real_vaultapi.go`, `docs/frontend-card-render.md`, `README.md`, `CHANGELOG.md`. Task: 0127a05a-e776-46f6-b983-06067278df85

## v0.162.0

- refactor: **the board reads task, goal and topic frontmatter from vault-api's typed content endpoints instead of parsing it locally, so vault-api is the only frontmatter parser.** `pkg/vaultapi/document.go` adds `DocumentReader.Document`, reading `GET /api/v1/tasks/{id}`, `/api/v1/goals/{id}/content` and `/api/v1/topics/{id}/content`; `pkg/vaultapi/storage.go`, `pkg/vaultapiread/{read,entity,task}.go`, `pkg/vaultuiops/closure_gate.go` and `pkg/entitywrite/entitywrite.go` consume the returned frontmatter map and markdown body — `storage.ParseFrontmatterMap`, `parseFrontmatter`, `frontmatterBody` and the direct `domain.FrontmatterMap` access are gone, and the `e2e/harness.go` stub serves the three content routes. Change set: `pkg/vaultapi/document.go`, `pkg/vaultapi/client.go`, `pkg/vaultapi/storage.go`, `pkg/vaultapiread/read.go`, `pkg/vaultapiread/entity.go`, `pkg/vaultapiread/task.go`, `pkg/vaultuiops/closure_gate.go`, `pkg/vaultuiops/goal_complete.go`, `pkg/vaultuiops/topic_complete.go`, `pkg/entitywrite/entitywrite.go`, `pkg/factory/factory.go`, `pkg/factory/mutations.go`, `pkg/factory/cleanup.go`, `e2e/harness.go`, `CHANGELOG.md`. Task: 4039ec06-a9ed-41c1-af04-eaaf4a2b309b

## v0.161.1

- fix: **the board now receives claude-wrapper's resume evidence, so a dead local session with no transcript reads `transcript_missing` and one with a transcript reads `quiet`.** `pkg/sessionsnapshot` prefetches evidence only for the registry, resume and board row ids instead of every store-seen id — the 853-id batch took ~9 s and exceeded the wrapper client's 5 s timeout — and a failed evidence batch (nil answer) no longer caches a negative verdict for every id in the window, leaving the per-id lazy lookup to recover.

## v0.161.0

- feat: **a card whose recorded session is proven local and stopped with no transcript renders `transcript missing` instead of a disabled Resume, and every non-live card names its specific `session_reason`.** `pkg/wrapperapi` `ActivityEvidence` posts `include_resume_evidence` to claude-wrapper's batched activity route; `pkg/activity` `NewWrapperEvidenceProbe` and `pkg/sessionsnapshot` carry the typed evidence (transcript found/missing/ambiguous/unknown, local_process, origin) into `pkg/session.ClassifySession`, which adds the `transcript_missing` state and a `Reason` (pod, location_unknown, process_unknown, transcript_ambiguous, transcript_search_failed, transcript_not_found, transcript_missing, store_unreachable, malformed_id, evidence_unrecognised). `pkg/board` and `pkg/api` carry `session_reason` on task, goal and topic responses; the card disables Resume with the reason as its title and fails closed on an unrecognised state.

## v0.160.5

- fix: **the vault-ui launchd agent no longer publishes a quarantined `.signed` copy, so Gatekeeper's "Not Opened" dialog can no longer block the board after a cask install.** The cask-written agent script now removes `com.apple.quarantine` from its copy of the binary explicitly (macOS re-applies the attribute to any copy of a quarantined file, `cp -X` included), refuses to publish a copy that still carries it, verifies the signature with `codesign --verify --strict`, and uses a per-process temp name (`vault-ui.signed.tmp.$$`). Change set: `.goreleaser.yaml`, `docs/release-process.md`, `CHANGELOG.md`. Task: 2a64e7f4-bbc4-438f-bf2d-4c31f399593f

## v0.160.4

- fix: **the board never offers an enabled Resume on a store-seen `pod` or absent-location session, and a card whose session state is missing or unrecognised fails closed.** `pkg/session/classify.go` refuses `quiet` for a store-seen row the store reports not live when its location is not `local`, whatever the transcript says — previously a `pod` row carrying any transcript mtime fell through to `quiet`; `frontend/src/components/Card.tsx` `SessionControl` enables Resume only on an explicit `quiet` state. Change set: `pkg/session/classify.go`, `pkg/session/classify_test.go`, `pkg/board/board_test.go`, `pkg/factory/sessionstate_test.go`, `frontend/src/components/Card.tsx`, `frontend/src/components/Card.test.tsx`, `docs/liveness-classification.md`, `CHANGELOG.md`. Task: bfc0b232-3569-441a-ad77-69d267e81c40

## v0.160.3

- fix: **switching the board from Tasks to Goals shows a loading state instead of the previous view's task cards until the Goals fetch lands, and a live `board` wake-up no longer discards an in-flight load.** `frontend/src/App.tsx` tags the fetched card list with the view it belongs to, so task cards are no longer re-classed as goal cards (and their actions routed to `/api/goals/…`) while the slow `/api/goals` read is in flight; a `board` wake-up arriving during an in-flight load queues one follow-up reload instead of superseding it via the `loadSeq` guard. `pkg/pane/resolver.go` caches resolved pane answers for `DefaultPaneCacheTTL` (30 s; successes and definite `no-pane`/`not_found` answers, not transport failures) and resolves the batch of live-session misses with `run.All` under a semaphore bounded at `DefaultResolveConcurrency` (8), keeping `DefaultBatchTimeout` and partial results — claude-wrapper serializes pane lookups, so a board with a dozen live goals spent ~2 s on every `/api/goals` request and now pays it only on a cold cache (~11 ms warm). Change set: `frontend/src/App.tsx`, `frontend/src/App.test.tsx`, `pkg/pane/resolver.go`, `pkg/pane/wrapper_test.go`, `e2e/harness.go`, `e2e/e2e_suite_test.go`, `e2e/board_views_test.go`, `docs/pane-resolution.md`, `CHANGELOG.md`. Task: ad4f0747-7301-4430-9505-fa30f0c78ea8

## v0.160.2

- fix: **the vault-ui cask stages into `Caskroom/vault-ui/<version>` again instead of `Caskroom/vault-ui/unknown`.** GoReleaser emits `custom_block` before the `version` stanza, so evaluating `staged_path` at cask load (the `generated_script` artifact and the `installer script` args did) memoized `unknown`, and Homebrew staged the whole cask there (`brew info` reported the versioned path as missing). The post-install script is now written by a `preflight_steps` `write_file` step — which resolves its path at install time — and derives its own directory from `__dir__`; no stanza in the block touches `staged_path` at load. Change set: `.goreleaser.yaml`, `CHANGELOG.md`. Task: fe02229d-d25a-4265-96cd-d75c46e7c384

## v0.160.1

- fix: **the vault-ui cask no longer uses Homebrew's deprecated `postflight` / `uninstall_postflight` hooks, so `brew upgrade` stops printing deprecation warnings, while its launchd bootstrap keeps working.** The post-install work (quarantine strip, config generation, plist write, `launchctl` bootout/bootstrap/kickstart) now lives in a `generated_script` run by the `installer script` artifact, which Homebrew executes in-process and unsandboxed — unlike `postflight_steps`, which runs in the seatbelt sandbox where `launchctl bootstrap` fails with exit 5. The script runs before the `binary` artifact links the shim, so it creates `/opt/homebrew/bin/vault-ui` itself, and `launchctl bootout` now uses the service-target form `gui/<uid>/<label>` (the domain-plus-label form fails `Input/output error` and leaves the job loaded). `uninstall launchctl:` plus `uninstall_postflight_steps` replace `uninstall_postflight`. Change set: `.goreleaser.yaml`, `CHANGELOG.md`. Task: fe02229d-d25a-4265-96cd-d75c46e7c384

## v0.160.0

- feat: **the card Stop button is a two-step control — Stop, then Force Close on the same card.** First press runs the guarded stop as before; while the close is in flight (`⏹ closing…`) and after a refusal (`⏹ not closed: …`), the button is Force Close, and a second press calls the new `POST /api/{tasks,goals,topics}/{id}/force-stop` route, which posts the wrapper's stop with `force: true` and kills the session without waiting for it to be idle (headless and interactive alike). `pkg/stop.Client` gains `StopForce`; `frontend/src/components/StopControl.tsx` gains the closing/forcing phases, a Force Close button, and labels for the force-path refusals. Change set: `pkg/stop/stop.go`, `pkg/stop/stop_test.go`, `pkg/handler/api_stop.go`, `pkg/handler/api_stop_test.go`, `pkg/handler/router.go`, `frontend/src/api.ts`, `frontend/src/App.tsx`, `frontend/src/components/Card.tsx`, `frontend/src/components/StopControl.tsx`, `frontend/src/components/StopControl.test.tsx`, `frontend/src/components/Card.test.tsx`, `frontend/src/components/Board.test.tsx`, `frontend/src/styles.css`, `CHANGELOG.md`. Task: 2405a703-03f1-4af4-aa13-bca0b2b40c2e

## v0.159.1

- fix: **the cask postflight waits for the old launchd job to be unloaded and retries `bootstrap`, so an upgrade loads the new plist instead of restarting the old in-memory job.** `bootout` returns before launchd drops the job; `bootstrap` in that window failed silently and `kickstart -k` restarted the old definition — observed on the 0.158.2 to 0.159.0 upgrade, where the new plist was on disk while launchd still ran `/opt/homebrew/bin/vault-ui` and no signed copy was created. `kickstart` now runs only after `bootstrap` succeeded; a failed reload prints the manual `bootout`/`bootstrap` commands instead of restarting the stale job. Change set: `.goreleaser.yaml`, `CHANGELOG.md`.

## v0.159.0

- feat: **the launchd agent runs a signed copy at a fixed path when a signing identity exists, so a Full Disk Access grant can survive `brew upgrade`.** macOS keys the grant on the resolved executable path, and `bin/vault-ui` resolves into the versioned Caskroom. The cask-written plist now starts through a small script: with a `bborbe local codesign` identity in the login keychain it copies the binary to `bin/vault-ui.signed`, signs it and runs it; without one it runs `bin/vault-ui` as before and creates no copy. Uninstall removes the copy. Change set: `.goreleaser.yaml`, `docs/release-process.md`, `CHANGELOG.md`.

## v0.158.2

- test: **the e2e suite drives a goal and a topic flag/unflag in a non-primary vault through the real vault-api.** The stub-backed board has no goal/topic write route, so the 2026-12-16 `501 vault_write_unsupported` shipped green; `e2e/real_vaultapi.go` adds a launcher that builds a pinned vault-api release tag (`VAULT_API_VERSION`, default `v0.81.1`; never the installed cask), seeds a primary `fixture` vault and an attached `second` vault with same-id goal and topic pages, and starts a second board pointed at it, and `e2e/nonprimary_write_test.go` flags and unflags both through the board UI with `?vault=second`, asserting the 202 board answer, the write in the second vault's file, the byte-identical same-id primary page and no refusal toast. Red against `VAULT_API_VERSION=v0.81.0`, green against `v0.81.1`. Change set: `e2e/real_vaultapi.go`, `e2e/real_vaultapi_test.go`, `e2e/nonprimary_write_test.go`, `CHANGELOG.md`. Task: 7b377792-a962-4e07-9194-82f09ef0dec5
- test: **the refusal e2e spec uses its own fixture task, so the suite is order-independent.** The read-path hold spec flags `Sessionless Fixture Task` and leaves it flagged in the pending overlay for its TTL; when it ran before the refusal spec, that spec's click toggled the card off and sent a clear write — a no-op against the unflagged file, so the stub's armed refusal never fired and the toast timed out. `seedFixture` now seeds `Refusal Fixture Task` and the refusal spec drives it. Change set: `e2e/harness.go`, `e2e/harness_test.go`, `e2e/write_path_test.go`, `CHANGELOG.md`. Task: 7b377792-a962-4e07-9194-82f09ef0dec5

## v0.158.1

- fix: **a page with no priority no longer renders as `P0` after a `row_changed` event.** vault-api's raw row item serialises its Go `int` priority as `0` when absent; `pickItem` now maps that sentinel to `null` for tasks, goals and topics, `hasPriority` gates the chip, and `priorityValue` treats `0` as absent so an unprioritised row sorts after every set priority. Change set: `frontend/src/store.ts`, `frontend/src/model.ts`, `frontend/src/components/Card.tsx`, `frontend/src/store.test.ts`, `frontend/src/model.test.ts`, `frontend/src/components/Card.test.tsx`, `CHANGELOG.md`. Task: 511c83f9-b9fb-4f3c-ad54-4697ebdce705

## v0.158.0

- feat: **the board starts and resumes Claude sessions through the claude-wrapper daemon instead of spawning vault-cli's starter/resumer.** `wrapperapi.Client` gains `StartSession` (`POST /api/1.0/sessions`, 409 mapped to `ErrSessionLive`) and `SendMessage` (`POST /api/1.0/sessions/{id}/message`); `vaultuiops.SessionAdapter` (with `NewWrapperSessionAdapter`) resolves the launcher (bare names via `exec.LookPath`, `~` expanded) and sends it only when its basename starts with `cc-` — a non-`cc-*` launcher value now runs bare `claude`, a deliberate non-goal. `NewTaskWorkOn`/`NewGoalWorkOn`/`NewTopicWorkOn`, `dailynote.Deps`, `CreateOpSet` and the factory wiring take the single adapter; the run routes persist the wrapper-minted session id before messaging, keep it on post-spawn failure, return after the wrapper accepts the spawn and opening message, and map `ErrSessionLive` to HTTP 409. Change set: `pkg/wrapperapi/client.go`, `pkg/wrapperapi/session_test.go`, `pkg/vaultuiops/session_adapter.go`, `pkg/vaultuiops/session_adapter_test.go`, `pkg/vaultuiops/mocks/session_adapter.go`, `pkg/vaultuiops/workon.go`, `pkg/vaultuiops/goal_workon.go`, `pkg/vaultuiops/topic_workon.go`, `pkg/dailynote/ops.go`, `pkg/factory/factory.go`, `pkg/factory/mutations.go`, `pkg/factory/cleanup.go`, `pkg/mutations/tasks.go`, `pkg/mutations/goals.go`, `pkg/mutations/topics.go`, `pkg/factory/{wrapper_stub_test.go,ops_test.go,opset_reads_test.go,cleanup_internal_test.go}`, `pkg/mutations/{service_test.go,wrapper_run_test.go}`, `docs/starting-marker-lifecycle.md`, `docs/optimistic-writes.md`, `README.md`, `CHANGELOG.md`.

## v0.157.0

- fix: **goal and topic slug lookups resolve against vault-api's goal/topic lists instead of listing the vault directory.** `vaultapi.ResolveSluggedFilename` now takes a supplied slice of page titles rather than a vault path and directory, dropping the `os.ReadDir` call; `goalStorage` gains a `*Source` (mirroring `NewTopicStorage`) and both `FindGoalByName` and `FindTopicByName` read the cached `Source.Goals`/`Source.Topics` rows to resolve a slug, so the board's server-side storage wrapper makes no vault filesystem read. Change set: `pkg/vaultapi/slug.go`, `pkg/vaultapi/storage.go`, `pkg/vaultapi/slug_internal_test.go`, `pkg/vaultapi/storage_slug_internal_test.go`, `pkg/vaultapi/storage_topic_slug_internal_test.go`, `pkg/factory/factory.go`, `pkg/factory/adapter_internal_test.go`, `pkg/mutations/service_test.go`, `CHANGELOG.md`.

## v0.156.11

- fix: **the two boot-gate hold e2e specs use separate fixture tasks, so the suite passes in any spec order.** Both specs clicked the flag button on `Sessionless Fixture Task`, and the read-path spec's landed write left that card flagged in the board's pending overlay for its TTL — the PATCH-path spec then started flagged and its click toggled the flag off. `seedFixture` now seeds `Second Hold Fixture Task` as a second unflagged execution-phase task and the PATCH-path spec drives it. Change set: `e2e/harness.go`, `e2e/write_path_test.go`, `e2e/harness_test.go`, `CHANGELOG.md`.
- fix: **the refusal e2e spec exercises the refusal path again instead of the boot gate.** Its stub write failure answered `503 {"status":"starting"}`, vault-api's boot answer, which the queue now holds and retries until the write lands, so no refusal was raised. `e2e/harness.go` adds `armStubWriteRefusals(n)`, a separate counter the PATCH stub checks first and answers with a plain `503 {"error":"vault-api unavailable"}` — a refusal, never retried — while `armStubWriteFailures(n)` keeps the boot-gate body for the hold specs; the refusal spec arms the new knob and its comments say the write fails on its first attempt, and a browser-free harness test pins both knobs through the real writer. Change set: `e2e/harness.go`, `e2e/write_path_test.go`, `e2e/harness_test.go`, `CHANGELOG.md`.
- fix: **a queued write that meets vault-api's boot gate on its first read is now held instead of failed end to end.** `HTTPError` carried only `Status` and `Detail`, so every mutation write closure flattened the underlying ops error into `newHTTPError(500, err.Error())` and `queue.isStarting` never saw the `vaultapi.StatusError{Code:503, Starting:true}` (or `WriteError.Starting`) — the hold branch never ran. `HTTPError` now keeps an optional `cause` with `Unwrap`, `newHTTPErrorFrom` preserves it at all 45 error-text call sites with the same 500 status and detail text, and the e2e hold specs pass against the real error chain. Change set: `pkg/mutations/mutations.go`, `pkg/mutations/{tasks,goals,topics,phases,maintenance}.go`, `pkg/mutations/http_error_internal_test.go`, `pkg/mutations/readiness_test.go`, `docs/optimistic-writes.md`, `CHANGELOG.md`.
- fix: **a queued write whose first read meets vault-api's boot gate is now held instead of failed.** A mutation's first step is a read (`find task`) that answers `StatusError{Code:503, Starting:true}`, while `queue.isStarting` matched only the write path's `WriteError{Starting:true}` — so the write was classified as a refusal and lost. `isStarting` now recognises the boot answer on both error types (wrapping preserved via `errors.As`), and both are held until `/readiness` reports ready then re-applied once; ordinary refusals still never retry. Change set: `pkg/queue/queue.go`, `pkg/queue/retry_test.go`, `e2e/harness.go`, `e2e/write_path_test.go`, `docs/optimistic-writes.md`, `CHANGELOG.md`.

## v0.156.10

- perf: **every vault-api task-list call now requests only the fields its caller reads.** The poll's open-status and completed queries, the on-demand `aborted` query and the cleanup sweep's task list set vault-api's `fields=` projection: the poll and aborted queries request the 25-field `pollTaskFields` set (every field the board renders; `task_type`, `stage` and `cluster` excluded as unread), and cleanup requests only `title,status,assignee,claude_session_id`; `ApplyRowChange` zeroes the three excluded fields so event-cached rows equal projected polled rows and session-only events still bump only the session revision. The open-status load drops from 3,775,028 B to 3,007,195 B. Change set: `pkg/vaultapi/source.go`, `pkg/vaultapi/source_filter_internal_test.go`, `pkg/vaultapi/source_internal_test.go`, `pkg/vaultapi/client_internal_test.go`, `pkg/vaultapi/apply_internal_test.go`, `pkg/vaultapi/task_fields_internal_test.go`, `pkg/factory/cleanup.go`, `pkg/factory/cleanup_internal_test.go`, `e2e/harness.go`, `docs/filtered-task-fetch.md`, `CHANGELOG.md`. Task: 94f87362-1f6b-4868-b164-90a6ec709d23

## v0.156.9

- chore: **releases build in GitHub Actions again and nothing is signed in the repo.** `.github/workflows/release.yml` is restored (fires on `release: published`, sets up Go and Node 22, runs GoReleaser, pushes the cask to `bborbe/homebrew-tap` with `HOMEBREW_TAP_TOKEN`), and `scripts/release.sh`, `scripts/sign-darwin.sh`, the GoReleaser `hooks.post` signing entry and the `make release` / `make release-check` targets are removed. The installed binary is signed post-install by the centralized `de.bborbe.local-autosign`. Change set: `.github/workflows/release.yml`, `.goreleaser.yaml`, `Makefile`, `docs/release-process.md`, `scripts/release.sh`, `scripts/sign-darwin.sh`, `CHANGELOG.md`. Task: 5e9f8211-a3e2-41f6-bd4c-bf8a2383d590

## v0.156.8

- fix: **a snapshot refresh no longer invalidates its cache before the batch lands, so the board makes one `[activity] batch` request per refresh instead of one per session.** `RefreshOnce` published `refreshedAt` before `prefetch` ran, so while the batch was in flight every lookup missed the cache and fell through to the `LazyGetter` single-id request — measured on the live board: 898 `served 1 session(s)` lines against 3 refresh lines in a 3-minute window. The window start is now stamped before the batch and published (with the prefetched entries) only after it lands, so lookups during the batch keep hitting the previous window's cache. Change set: `pkg/sessionsnapshot/snapshot.go`, `pkg/sessionsnapshot/snapshot_test.go`, `CHANGELOG.md`. Task: be048a2e-e9b7-46c2-bfe0-f214c03316c7

## v0.156.7

- fix: **the board's session activity is one batched POST per refresh, not one request per session.** `pkg/wrapperapi.ActivityBatch` now posts `{"sessions":[…]}` to `POST /api/1.0/activity` instead of a GET query string (whose URL exceeded the handler's 500-id ceiling for the board's whole set), and the board hands its deduplicated non-finished row session ids to `sessionsnapshot` via `SetRowSessionIDs` so the next refresh prefetches them in the same single batch as the registry, live and store-seen ids — a lookup for a row id is a cache hit instead of the `LazyGetter` single-id fallback. Change set: `pkg/wrapperapi/client.go`, `pkg/wrapperapi/client_test.go`, `pkg/sessionsnapshot/snapshot.go`, `pkg/sessionsnapshot/mocks/session-snapshot.go`, `pkg/sessionsnapshot/snapshot_test.go`, `pkg/board/board.go`, `pkg/board/tasks.go`, `pkg/board/goals.go`, `pkg/board/topics.go`, `CHANGELOG.md`. Task: be048a2e-e9b7-46c2-bfe0-f214c03316c7

## v0.156.6

- fix: **a queued frontmatter write issued while vault-api is cold-starting is no longer lost.** vault-api answers `503 {"status":"starting"}` while it builds its first index; `applyOne` classified that as a refusal, retried zero times and published `write_failed` after the route had already answered `202`. `WriteError` now carries `Starting`, set by `writeInto` only for a 503 whose body is the boot answer (a `400` with the same body stays a refusal), and `queue.IsTransient` treats it as transient. A write that meets the gate while a `Ready` hook is wired is held, polling `/readiness` every 2 s until ready and re-applying once; the hold is bounded at 15 minutes (the cold start is unmeasured — ~8 minutes asserted, a 12-minute stub window pinned) because a held write blocks that vault's FIFO, and its expiry publishes `reason: starting-timeout`. An ordinary refusal never waits and is never retried. Change set: `pkg/vaultapi/write.go`, `pkg/vaultapi/client.go`, `pkg/queue/queue.go`, `pkg/mutations/mutations.go`, `pkg/factory/mutations.go`, `docs/optimistic-writes.md`.

## v0.156.5

- fix: **a task card with no `phase` key can be dragged from Todo to Planning again.** The board renders such a card in Todo, but every approval gate keyed on the literal string `todo`, so the drop skipped the approval modal and sent a plain phase write — which vault-api answered with `409 invalid_transition "" -> "planning": allowed from "" is []`. The inbox test is now one predicate per layer (`isInboxPhase` in `frontend/src/model.ts` and in `pkg/mutations/phases.go`), reading an absent phase as the inbox for a non-terminal **task**, and the same predicate guards `Start` and the answers check. It is task-only on purpose: a goal or topic with no phase is written by the plain set path — vault-cli's entity setter exempts a missing phase key — and its approve operation still requires a literal `todo`, so widening the inbox there would turn a working drag into a refused approval. A finished card is excluded: approving it would pair a terminal status with a planning phase. Bumps `vault-cli` to `v0.216.1`, whose `task approve` accepts a phase-less row — without that bump the drag would reach the approve endpoint and be refused there instead. Tests: `pkg/mutations/service_test.go` (a phase-less card's `UpdatePhase(planning)` approves and writes `phase: planning` with `approved_by`) and `frontend/src/model.test.ts` (the predicate's four cases). Task: 7d3f0c52-4b8e-4a1d-9c6a-2e5b81f4a9d7

## v0.156.4

- fix: **the e2e stub serves list items with a vault-relative page path, so the write path's find reaches vault-api's refusal instead of a local not-found.** `stubItemFor` set `Path` to `filepath.Join(stubRoot, dir, name)` — an absolute path — while vault-api's contract, `pageURL`/`escapeSegments` and every production caller use a vault-relative one; `stubPage` re-joined it under `stubRoot`, doubling the prefix and 404ing. The board still rendered because it is fed by the event stream's relative paths, so only the write-refusal spec failed, and only `make e2e` — which is deliberately outside CI — caught it. A guard test now asserts the item path is vault-relative. Change set: `e2e/harness.go`, `e2e/harness_test.go`, `CHANGELOG.md`. Task: 3da64835-670d-4a4a-b70c-c25edc89ca22

## v0.156.3

- docs: **`docs/release-process.md` now says how to tell a finished release from a started one.** `make release` reports success when goreleaser exits, which is not the same thing: the three checks it documents are the tag's asset list, the tap cask's `version`, and the installed binary's designated requirement — plus the two traps the first signed release hit, that the tap clone only advances on `brew update` (without it `brew upgrade --cask` reports "already up to date" and installs nothing) and that the tap push prints `Bypassed rule violations`, which is the established path rather than a failure. Change set: `docs/release-process.md`, `CHANGELOG.md`. Task: e5b3c918-6f27-4a4d-b0c2-3d81f7a94e56

## v0.156.2

- fix: **the board keeps its hold-reason badges when the wrapper is slow or down.** The openable client aborted after 3 s against an endpoint measured at 5.6–14.3 s, and a failed refresh replaced the hold index with an empty set, so no card showed why it was held (0 of 2,564 tasks carried `hold_reason` on 2026-12-13). The client bound is now 20 s, a failed refresh keeps the last good set, and the failure is logged at default verbosity. Change set: `pkg/openable/openable.go`, `pkg/openable/holds.go`, `pkg/openable/openable_test.go`, `CHANGELOG.md`.

## v0.156.1

- fix: **a Start that dies mid-turn no longer leaves the row unmarked, so the tick reopens the session it should.** `RunTask`, `RunGoal` and `RunTopic` wrote `running: true` only after the headless work-on turn returned, on the request context — a client whose connection dropped during the ~6-minute turn cancelled that write, leaving no `running` behind and the row un-runnable. The write now lands immediately after the launch registry records the in-flight launch and before the turn blocks, and every error path that follows (failed launch marker, failed work-on, failed `claude_session_id` write, missing session id) clears it again, so a failed Start leaves no field behind. The duplicate tail write is gone: the field is written once, in one place. Change set: `pkg/mutations/{tasks,goals,topics}.go`, `pkg/mutations/service_test.go`, `docs/frontend-card-render.md`, `CHANGELOG.md`.

## v0.156.0

- feat: **the Darwin binary is signed with the local `bborbe local codesign` identity before GoReleaser archives it, so a cask upgrade installs bytes whose designated requirement still matches the daemon's TCC grant.** An ad-hoc binary's requirement is its `cdhash`, which changes with every build, so every `brew upgrade --cask` handed the launchd job a new identity and a fresh privacy grant; signing with a fixed identifier makes the requirement `identifier "de.bborbe.vault-ui" and certificate leaf = H"…"`, which survives an upgrade. The release now runs on the Mac that holds the key — `make release` → `scripts/release.sh`, with `scripts/sign-darwin.sh` as a build hook — because this repo is public and the signing key is never a GitHub secret; the CI release workflow is deleted, and `make release-check` builds and signs every target without publishing. Change set: `.goreleaser.yaml`, `Makefile`, `scripts/release.sh`, `scripts/sign-darwin.sh`, `.github/workflows/release.yml` (deleted), `docs/release-process.md`, `CHANGELOG.md`. Task: e5b3c918-6f27-4a4d-b0c2-3d81f7a94e56

## v0.155.1

- fix: **a read issued right after a board write no longer reverts the card to its pre-write value, so the board stops flickering a flag for a few seconds.** The pending-write overlay was applied only when a task-list row was built (`vaultapi.TaskListItem`), never when a warm snapshot served held rows, and the body cache was keyed on the snapshot publish signal rather than the overlay — so a read during the rebuild window returned pre-write bytes. The client's 30 s overlay bridged it until the write's `row_changed` echo cleared it, and the write's own wake-up (published only after a synchronous `refreshSource`) then reloaded the stale body: the flag dropped, then reappeared when the rebuild published. `Overlay.PendingValues` is a non-consuming read (unlike `Apply`, whose drop-on-match is the build path's settle step), `Source.OverlayTaskItem` applies it on the read path in `board.ListTasks` before the filters, and `Source.PendingVersion` is folded into `taskSnapshotSignals` so a recorded write drops a held body. Change set: `pkg/vaultapi/{overlay,source,listop}.go`, `pkg/board/tasks.go`, their tests, `docs/{task-list-rebuild-cost,page-index}.md`, `CHANGELOG.md`. Task: 9384e87b-eb8a-4c73-8bbd-8de6d408e4a0
## v0.155.0


- perf: **the board's activity read is one request per refresh instead of one per session.** `pkg/activity.NewWrapperProbe` called `GET /api/1.0/sessions/{id}/activity` once per session; `pkg/sessionsnapshot` reached it lazily from `TranscriptMtime`, so a window in which the board rendered N sessions cost N HTTP requests on the request path. `pkg/wrapperapi` now carries `ActivityBatch` (`GET /api/1.0/activity` with repeated `?session=`) and the per-session `Activity` method is gone — the per-session route has no consumer left. The snapshot prefetches the deduplicated union of its registry, live and store-seen ids once per `RefreshOnce`, outside the lock, filling the window's transcript cache so a lookup is a memory read; an id outside that set still falls back to a single lazy call through the same batched route. An id the batch does not answer is cached as nil for the window — "no activity" is the answer, not a reason to ask again per session — and a failed batch leaves the cache untouched and the lazy path in charge, so a wrapper outage degrades exactly as before. `docs/liveness-classification.md` now names the batched route as the activity source. Task: 5858be70-bf31-4bf0-8c0b-40612a56ebe9

## v0.154.0

- feat: **the board names a vault vault-api cannot index, instead of showing an empty board that reads like an empty vault.** vault-api's `/readiness.unavailable_vaults` names every attached vault whose index has not built — a denied scan, say — while `Ready` stays true and a list query for that vault answers exactly as an empty vault does, so nothing on the board distinguished the two. vault-ui now reads readiness on a 10 s loop (`EventStream.watchReadiness`), stores the set on the source (`Source.RefreshReadiness` / `Source.UnavailableVaults`), reports it as `unavailable_vaults` on `GET /api/source-status`, and renders a banner naming the vault that clears when it drops out of the set. A change in the set publishes the existing `board` wake-up, so an open board shows and clears the banner without waiting for a row event — a denied scan pushes none. The readiness read is its own `vaultapi.ReadinessClient` interface, so the list-only test fakes keep compiling and a Source without it simply carries no per-vault signal. Change set: `pkg/vaultapi/{client,source,eventstream}.go`, `pkg/board/board.go`, `pkg/handler/api_vaults.go`, `frontend/src/{api.ts,App.tsx}`, their tests, `CHANGELOG.md`. Task: 6786e3ad-7d9d-4d68-bc99-70f1bfad21f6

## v0.153.0

- feat: **the board's three single-row reads answer from vault-api instead of a local file read.** `Show`, `GoalShow` and `TopicShow` were vault-cli operations reading the page in-process; they are now `pkg/vaultapiread` operations over the vault-api page client. A task already in the source cache costs no HTTP, a cache miss falls back to one by-name page request, and a goal/topic read resolves the route's slug against the cache before parsing `claude_session_id` / `claude_session_started` out of the page's raw content. A missing page still answers 404 through `pageerr.ErrNotFound`, and the task read normalizes the legacy `todo` status to `next`, which the approval's promotion depends on. `pkg/factory/show_adapter.go` is gone - the adapter maps the client's not-found itself. Change set: `pkg/vaultapiread/`, `pkg/factory/{factory,mutations,api,cleanup}.go`, `pkg/factory/show_adapter.go` (deleted), their tests, `CHANGELOG.md`. Task: a85f5bc7-0ab6-4182-8b57-eb78490c39e1

## v0.152.5

- fix: **the board's daily-note read path resolves the vault's configured `daily_dir` instead of the vault-cli default `Daily Notes`, so a work-on reads and writes the same page.** `pkg/factory/vaultCLIConfig` built the `config.Vault` the op set is constructed from without `DailyDir`, so `storage.NewConfigFromVault` → `GetDailyDir()` fell back to `Daily Notes` while the daily-note *write* goes to vault-api, which resolves its own `DAILY_DIR` (`60 Periodic Notes/Daily` on the live vault) — one operation with two directories. A work-on on a line that already exists in the configured page therefore found nothing there and appended a duplicate instead of flipping it. `vaultconfig.Vault` now carries `DailyFolder`, filled from `cliVault.GetDailyDir()` (mirroring `GoalsFolder`), and `vaultCLIConfig` sets `DailyDir` from it; a vault that declares no `daily_dir` still resolves to `Daily Notes`, unchanged. Change set: `pkg/vaultconfig/vaultconfig.go`, `pkg/factory/mutations.go`, `pkg/factory/mutations_internal_test.go`, `CHANGELOG.md`. Task: fbc73c07-0e10-4769-a96a-73056df15c60
- fix: **a queued write is no longer lost after a single timeout, and the board stops going quiet while one is still in flight.** One `http.Client` carried `requestTimeout` (5 s) for every call, so a mutating request issued while vault-api was slow was abandoned at the read deadline — the request had already been answered `202`, the queue logged the failure at WARNING into a burn file, and the click vanished. The write path now has its own client with a 20 s ceiling (`writeTimeout`), and the queue retries a transient failure three times with a 1 s / 2 s backoff (`queue.Write.Retryable`, `queue.IsTransient`). A refusal is never retried: vault-api answered, and repeating the request cannot change its decision. A failed write is reported once, after its last attempt (`queue.Write.Failed`), never per attempt. On the board, an overlay whose 30 s TTL lapses no longer settles its sync row — the row keeps claiming the write until the write's own `row_changed`, a `write_failed` frame, or the linger ends it, so a lost write cannot look like a finished one. Two env knobs (`VAULT_UI_WRITE_TIMEOUT`, `VAULT_UI_WRITE_FAULT_DELAY`) let a scratch instance make one apply overshoot deterministically, so the retry path is exercisable without waiting for a loaded machine. Change set: `pkg/vaultapi/client.go`, `pkg/vaultapi/write.go`, `pkg/queue/queue.go`, `pkg/queue/retry_test.go`, `pkg/mutations/mutations.go`, `frontend/src/pendingWrites.ts`, `frontend/src/pendingWrites.test.ts`, `frontend/src/App.tsx`, `CHANGELOG.md`. Task: e0623d40-518b-4053-a72d-a0432a5c28eb

## v0.152.4

- fix: **a refused synchronous write now shows the server's reason in the toast, not just the status code.** A write the board refuses on the request path answers `{"detail": "..."}` (`writeDetail`, `pkg/handler/api_common.go`), and the frontend discarded it: `ApiError` carried only the status and `App.tsx` toasted `(err as Error).message`, so the operator saw `PATCH /api/tasks/<id>/flag?vault=<v> failed: 409` and never the `approval_required: refusing status transition … use POST /api/v1/tasks/{id}/approve` the body carries. `ApiError` now carries the parsed `detail` and both throw sites (`getJSON`, `sendJSON`) read it; the new `errorText` helper returns the detail when present and falls back to the transport message, and every synchronous failure site in `App.tsx` renders through it — so an absent or unparseable body still shows the status-code message instead of blanking the toast. Change set: `frontend/src/api.ts`, `frontend/src/App.tsx`, `frontend/src/App.test.tsx`, `CHANGELOG.md`. Task: bb40c7a8-fe45-4845-ac5e-cdac9201c2a6

## v0.152.3

- fix: **a task flag write on a row whose phase is still `todo` is refused on the request path instead of being accepted and failing later.** Setting the flag composes a `next → in_progress` status promotion, which vault-api refuses while the phase is not past todo — so the board answered `202` and the queued write failed seconds later with `approval_required` buried in a WARNING burn file. `UpdateFlag` now reads the row's phase through `opsForVault(...).Show` (the read the phase route's own guard already makes) and answers the same `409 approval_required` with the approve route, for `kind: task` + `flag: true` only, and only when the row's status is one the promotion composes from (`next`, `backlog`, or the legacy `todo` alias) — so a phase-todo row already past those statuses composes nothing and is not refused. An unset phase is refused too, matching vault-api's `phasePastTodo`, and a failed read is fail-open. Clear writes and the goal/topic kinds are untouched. Change set: `pkg/mutations/flagguard.go`, `pkg/mutations/tasks.go`, `pkg/handler/queued_writes_test.go`, `pkg/factory/api_test.go`, `docs/optimistic-writes.md`, `CHANGELOG.md`. Task: 0a52bb8e-e693-4201-bb54-83b0accd9aa9

## v0.152.2

- refactor: **the board's three daily-note writes go through vault-api's `PUT /api/v1/daily-notes/{date}`, so no board write path rewrites a daily note on this host.** `WorkOn`, `Defer` and `Complete` were handed `storage.NewDailyNoteStorage`, the last `storage.New*` in `pkg/factory` not already wrapped by a `vaultapi` adapter, and each rewrote the whole page in-process. `vaultapi.NewDailyNoteStorage` now wraps the disk store exactly as `NewTaskStorage` does — reads stay local, and `WriteDailyNote` diffs the page it just read against the page the op handed it and sends the one line that moved as `{section, entry, remove}`, refusing a change that is not one line rather than approximating a whole-page overwrite. The section is the heading the changed line sits under; a page with no heading sends the non-empty sentinel `-`, which matches none and leaves the route appending at end of file. The three ops and their conditional cases are unchanged: they return without calling the store when the page is empty, when the line is absent, and when a work-on finds it already `[/]`/`[x]`. The constructors move to `pkg/dailynote`, so `pkg/factory` keeps only `dailynote.NewOps(...)`. Change set: `pkg/vaultapi/dailynote.go`, `pkg/vaultapi/write.go`, `pkg/dailynote/ops.go`, `pkg/factory/factory.go`, their tests, `CHANGELOG.md`. Task: 452cb8e5-6857-4474-87d7-b540d624c8a0

## v0.152.1

- refactor: **`pkg/mutations` no longer imports vault-cli's storage package.** The 404 mapping classified vault-cli's `storage.ErrNotFound`, so the route layer could not answer "this page does not exist" without importing the package the page is read through. vault-ui now carries its own sentinel in `pkg/pageerr`, and every operation a route calls translates the read error at its boundary: `pkg/fieldwrite`'s clear and the goal/topic show adapters in `pkg/factory` (`NewGoalShow` / `NewTopicShow`). Behaviour is unchanged — a missing page still answers 404 — but the identity of the error no longer ties the route layer to vault-cli. Change set: `pkg/pageerr/`, `pkg/factory/show_adapter.go`, `pkg/factory/factory.go`, `pkg/fieldwrite/fieldwrite.go`, `pkg/mutations/{mutations,tasks}.go`, their tests, `CHANGELOG.md`. Task: 5e87a02c-1809-451b-a6d6-ce28e7c83d0a

## v0.152.0

- fix: **a goal or topic mutation the board addresses by slug now resolves to the page title before vault-cli looks it up, and answers 404 when nothing matches instead of a silent 202 that drops the write.** The board sends the slug (`a-flag-starts-the-work-it-names`) while the file is named by its title; vault-cli resolves by filename, so a slug lookup missed and the queued write failed with a `write_failed` frame after the route had already answered 202. The goal half already had a slug fallback in `goalStorage.FindGoalByName`; `topicStorage.FindTopicByName` now mirrors it, both using the one exported `vaultapi.ResolveSluggedFilename`. `NewTopicStorage` gains a `topicsDir` parameter (wired from `vault.GetTopicsDir()`), `showByName` accepts a row whose title slugs to the id, and `UpdateFlag`, `UpdatePhase`, `UpdateGoalStatus`, `UpdateTopicStatus`, `ExecuteGoalCommand`, `ExecuteTopicCommand`, `AssignGoalToMe`, `AssignTopicToMe`, `ClearGoalSession` and `ClearTopicSession` resolve the target first and answer the same 404 `RunGoal`/`RunTopic` do. Task mutations are unchanged. Change set: `pkg/vaultapi/slug.go`, `pkg/vaultapi/storage.go`, `pkg/factory/factory.go`, `pkg/mutations/{mutations,goals,topics,tasks,phases}.go`, their tests, `CHANGELOG.md`.

## v0.151.2

- fix: **a goal or topic flag write no longer sends `flag_set_by`/`flag_set_at` to vault-api.** vault-api's goal/topic PATCH writes the provenance itself from the flag value and refuses both keys as named fields (`entityAllowedFields` excludes them), so the wrapper's diff — which includes them because vault-cli's operation composes them onto the page — was answered `400 unknown_field` and the toggle never landed. `WriteGoal` and `WriteTopic` now drop the two keys exactly as `WriteTask` already did. Change set: `pkg/vaultapi/storage.go`, `CHANGELOG.md`. Task: 5e87a02c-1809-451b-a6d6-ce28e7c83d0a
- refactor: **goal and topic set/clear are vault-ui's own, over vault-api.** `GoalSet`, `TopicSet`, `GoalClear` and `TopicClear` were built from `ops.New*Operation`, which computed the write in this process. They now live in `pkg/entitywrite`, a faithful port of vault-cli's goal and topic frontmatter writes over the vault-api storage wrapper: the same three refusals, the same goal one-step close-out fields, the same displaced-session append, the same flag provenance and status promotion, and the same single `WriteGoal`/`WriteTopic`. Part of removing vault-ui's remaining vault-cli `ops`/`storage` imports. Change set: `pkg/entitywrite/`, `pkg/factory/factory.go`, `CHANGELOG.md`. Task: 5e87a02c-1809-451b-a6d6-ce28e7c83d0a
- refactor: **the three approve verbs are vault-ui's own, over vault-api.** `Approve`, `GoalApprove` and `TopicApprove` were built from `ops.New*ApproveOperation`, which computed the write in this process. They are now adapters in `pkg/factory` that read the page through the vault-api storage wrapper and call `ApproveTask`/`ApproveGoal`/`ApproveTopic`. The task approve still resolves the owner by precedence (`--assignee`, then the row's assignee, then `currentUser`) and patches it afterwards, because vault-api's approve route has only the approver to write when the row is unowned; an unresolvable owner is refused before the approve. Part of removing vault-ui's remaining vault-cli `ops`/`storage` imports. Change set: `pkg/factory/approve_adapter.go`, `pkg/factory/factory.go`, `CHANGELOG.md`. Task: 5e87a02c-1809-451b-a6d6-ce28e7c83d0a
- refactor: **`pkg/handler` no longer imports vault-cli's storage package.** `storage.AnswerDelimiter` is copied into the handler as `answerDelimiter` — the separator the answer operation writes between an item's question and its answer — so the file's one value use is gone and its import with it. Part of removing vault-ui's remaining vault-cli `ops`/`storage` imports. Change set: `pkg/handler/api_mutations.go`, `CHANGELOG.md`. Task: 5e87a02c-1809-451b-a6d6-ce28e7c83d0a

## v0.151.1

- fix: **a task take-over clears the page's `claude_session_started` marker, so the card returns to `▶ Resume`.** `TakeOverTask` passed `""` as `startingMarker`'s file-marker argument, and `startingMarker` returns that argument unless the launch registry reports `Finished` — so the guard read false on every call, the `terminateLaunch` / `clearStartingMarker` branch was unreachable, and each take-over fell through to `terminateResumed`, leaving the marker on disk and the card rendering as a resumed session. The route now reads the task's own `claude_session_started` and passes it, the shape the topic take-over already uses. `pkg/mutations/service_test.go` gains a `TakeOverTask starting path` spec that fails on the pre-fix tree with the marker still present and passes after. Change set: `pkg/mutations/tasks.go`, `pkg/mutations/service_test.go`, `CHANGELOG.md`. Task: f95ecab1-eec5-41db-a599-c53f7f6e4b9d

## v0.151.0

- feat: **a board write names the vault its row belongs to, so tasks outside the primary vault can be edited.** vault-ui wraps one `vaultapi.Writer` per vault's op set, but the writer carried no vault name, and vault-api resolved every write through its primary index — so a flag toggle on a `private-trading`, `private-family` or `seibert-*` row answered `404 not_found` and never landed. Every `Writer` method now takes the vault (the registered vault-cli name, the same identity the list queries and the cleanup sweep already send) and the client adds it to the request as `?vault=`; the three page storages carry the vault they were built for and pass it on, so the write follows the same vault as the read that preceded it. An empty name keeps the primary — the single-vault deployment is unchanged. Change set: `pkg/vaultapi/write.go`, `pkg/vaultapi/storage.go`, `pkg/factory/factory.go`, `pkg/factory/mutations.go`, their tests, `CHANGELOG.md`. Task: 24501c35-8d8e-46d7-a802-ac04ff923d89

## v0.150.10

- refactor: **the op set no longer carries a list operation nothing reads.** `vaultui.OpSet.List` was built from a `storage.PageStorage` and never executed in production — the board's list reads go through `vaultapi` (`board.OpsProvider.List`), and the mutation path passed a fresh disk page storage that no route used. Removing the field, the `listStore` parameter and the `storage.NewPageStorage` construction takes `pkg/factory/mutations.go`'s last functional vault-cli `storage` import; `factory.CreateOpSet` keeps its remaining operations unchanged. The three list specs in `pkg/factory/ops_test.go` now drive `ops.NewListOperation` directly, so the list semantics stay covered. Change set: `pkg/ops.go`, `pkg/factory/{factory,mutations,cleanup}.go`, `pkg/factory/ops_test.go`, `pkg/mutations/service_test.go`, `pkg/handler/queued_writes_test.go`, `CHANGELOG.md`.
- refactor: **launcher resolution moves out of vault-cli into `pkg/launcher`.** `pkg/mutations/tasks.go` called `ops.ResolveTaskLauncher`, which read goal files through vault-cli's `storage.GoalStorage`; the resolver now lives in vault-ui and takes a local `GoalFinder` interface, so the task route imports vault-cli `ops` no longer and reads goals through the same store it already holds. The precedence (task > goals > vault), the launcher shape check, the stale-goal warning and the conflicting-goal refusal are ported unchanged, with `pkg/launcher/launcher_test.go` covering each. Change set: `pkg/launcher/`, `pkg/mutations/tasks.go`, `pkg/ops.go`, `CHANGELOG.md`.
- refactor: **the board's ops provider no longer builds a disk-backed topic show nobody calls.** `board.OpsProvider.TopicShow` was declared and implemented as `ops.NewTopicShowOperation(storage.NewTopicStorage(...))`, but no production call site ever invoked it — the board's own `Ops` field is used only for `List`, and the op set's `TopicShow` is a separate field built in `factory.CreateOpSet`. Removing the dead method drops `pkg/factory/api.go`'s last functional vault-cli import: the file now imports `ops` for types only (`ListOperation`, `WatchEvent`), which the thin-board criterion explicitly allows, and no longer imports `storage` at all. No behaviour change. Change set: `pkg/board/board.go`, `pkg/factory/api.go`, `CHANGELOG.md`.

## v0.150.9

- test: **the board's 100,000-task speed guard is calibrated to the machine it runs on instead of to one laptop's speed.** `guardBound` was a hard-coded `time.Second`, and under `-race` (how CI runs the suite) the same commit measures `ListTasks` at 293–396 ms on an Apple M5 Max and 1.04–1.21 s on the GitHub `ubuntu-latest` runner — the constant sat below the runner's own floor, so the required `test` check failed on commits that touch no guarded code. On 2026-12-11 the merge `1922e4b4` passed while the next one `eb915012` failed inside the same minute, and five of master's last twelve runs were red on this guard alone. The ceiling is now `guardHeadroom` (12) times a fixed CPU/allocation/GC calibration workload measured in the same run: a slower runner raises the calibration and the ceiling together, while a regression in the board raises only the board's time. The multiple comes from the runner, not the laptop — the measured `ListTasks`-to-calibration ratio is 2.0–2.2 locally and 4.5–5.3 on the runner (calibration 229.9 ms, `ListTasks` 1.1903 s), so 12 leaves 2.3x margin over the worst observed runner ratio and still fails a ~2.3x slowdown on CI. The calibration is a separate workload on purpose, so a slowdown injected into `ListTasks` cannot raise its own ceiling: a `time.Sleep(3*time.Second)` at the top of `ListTasks` fails the guard at 3.285 s against a 2.041 s bound with the calibration unmoved (reverted). Chosen over relaxing the constant, which would have kept the defect and only moved the threshold. Change set: `pkg/board/speed_guard_test.go`, `CHANGELOG.md`.

## v0.150.8

- refactor: **vault-ui no longer imports vault-cli's task frontmatter set/clear operations.** The board's task field writes move into `pkg/fieldwrite`, a faithful port of vault-cli's set/clear: the same blocked_by/metrics_sessions/todo-planning/provenance refusals, flag provenance and status promotion, displaced-session append, one-step close-out fields, phase-regression guard and single `WriteTask`. The write still lands through the vault-api storage wrapper, so vault-api stays the single writer. `pkg/vaultconfig`'s own config parser aliases its yaml import so the frontmatter-access grep no longer matches the board's config. Change set: `pkg/fieldwrite/`, `pkg/ops.go`, `pkg/factory/factory.go`, `pkg/factory/cleanup.go`, `pkg/mutations/{flags,phases,tasks}.go`, `pkg/vaultconfig/vaultconfig.go`, their tests, `CHANGELOG.md`. Task: D54A18AF-6C43-4644-BFED-CBD203931949
- test: **the goal slug fallback is pinned at its call site, not only at the helper.** `slug_internal_test.go` proved `resolveSluggedFilename` maps `a-flag-starts-the-work-it-names` to the title-named page, but nothing proved `goalStorage.FindGoalByName` calls it — deleting the fallback from `storage.go` would have left that test green while every board goal write failed again on `find goal file: <slug>: file not found`. The new storage-level test asserts the sequence (the first lookup carries the slug and fails, the second carries the resolved title and succeeds), with a double that answers only for the title so a stub succeeding for any input cannot pass; the unknown-slug path keeps a single lookup and no fallback. Change set: `pkg/vaultapi/storage_slug_internal_test.go`, `CHANGELOG.md`. Task: 4b6d8f0a-e6ff-4913-8e12-5abd26ee67f7

## v0.150.7

- perf: **the board's refresh path and its goal and topic builders share one memoised transcript probe per build, and skip it entirely for finished rows.** The refresh path called the wrapper twice per row (once for the session badge, once for the activity date) with no memo, and the goal and topic builders did the same. Each now selects one probe per row exactly as the full build does — the per-build memo for an open bound row, `noTranscriptProbe` for a finished or unbound one — so a rebuild costs one wrapper activity call per distinct session rather than two per row, and no finished row pays one at all. Finished rows now classify from the in-memory live sets alone on every path, so the refresh path agrees with the full build instead of diverging. Change set: `pkg/board/tasks.go`, `pkg/board/goals.go`, `pkg/board/topics.go`, `pkg/board/refresh_internal_test.go`, `pkg/board/board_test.go`, `docs/liveness-classification.md`, `CHANGELOG.md`.
- docs: **the pane resolver's comments no longer quote the removed `wezterm` command, so the ownership grep is a clean regression gate again.** Resolution has gone through claude-wrapper's pane endpoint since `155a89e`, but two comments still named the retired subprocess — and the ownership check is a line-based `git grep` that cannot tell a comment from a call, so a real second implementation would have been invisible in a count that already read non-zero. The rationale is unchanged; only the quoted command is replaced by what the legacy resolver did (one pane-listing subprocess for the whole batch). No behaviour change. Change set: `pkg/pane/resolver.go`, `CHANGELOG.md`.

## v0.150.6

- test: **the `pkg/mutations` suite asserts the writer, not the vault file.** The suite built its op set from the raw disk storages, so every "the write landed" assertion read the file back off disk — a suite that cannot tell a vault-api write from a disk write, and the exact assumption the vault-api write path removes. A recording `vaultapi.Writer` double now sits on the persistence boundary: it applies each write to the temp vault through vault-cli's storage (so the operations' diff reads stay coherent) and mirrors the rendered page into its own cache, which is the only state the specs assert on — a write that never reaches the writer cannot change it, and a write that only touches the file cannot pass as one that went through vault-api. It can be told to fail with a `vaultapi.WriteError` (502 `git_rest_failed`, 401 `unauthorized`) or a plain storage error, so a config/transport refusal is distinguishable from a storage failure, and it models the local working tree as a second writer so a board write can be shown surviving a divergent local copy until that copy is pushed. The wired approve records the approver as the owner when the row has none (vault-api's approve knows only the approver identity), so the one spec that asserted the configured `current_user` as the owner now asserts the wired path's `operator`; restoring `current_user` ownership is a change to the write path, not to this suite. Change set: `pkg/mutations/service_test.go`, `pkg/mutations/writer_double_test.go`, `CHANGELOG.md`. Task: 45bcbd1e-92f6-4e4d-aaae-e47d093a6720

## v0.150.5

- fix: **unflagging a task from the board no longer races vault-api's provenance cascade and answers `400 field_not_clearable`.** vault-cli's `ClearFlag` removes `flag`, `flag_set_by` and `flag_set_at`, and `changedFields` reported all three as clears, so `WriteTask` sent three back-to-back `DELETE …/fields/{key}` requests. vault-api's `DELETE flag` already removes both provenance keys in that one write, and the guard that admits a provenance clear re-reads the vault working tree — which only learns of the git-rest commit when git-ai-sync pulls it, seconds to minutes later. The second and third requests therefore read a `flag: true` the first request had already cleared and were refused. `dropCascadedFlagProvenance` now removes the two provenance keys from the clear list when the flag itself is cleared, in all three storages (task, goal, topic), so one `flag` clear carries the whole act. Live probe: vault-api v0.60.4, pid 88188 — `DELETE …/fields/flag_set_at` on a flagged task answered `400 field_not_clearable`; `DELETE …/fields/flag` is the board's first request, so the guard's stale read is the race, not a missing `flag` in the sequence. Change set: `pkg/vaultapi/storage.go`, `pkg/vaultapi/storage_internal_test.go`, `CHANGELOG.md`. Task: d1e436b0-53b1-4baa-a478-a110d0c0162f

## v0.150.4

- fix: **a dead session that ran on this host reads `quiet` again, so Resume is no longer disabled on every idle card.** v0.150.0 made claude-wrapper's `GET /api/1.0/sessions/{id}/activity` the only transcript signal, and that endpoint answers 404 for any id without a harness-registry entry — which exists only while the process runs. `ClassifySessionState` turned the resulting nil probe into `indeterminate` before the attention store's own answer was used, so every store-seen session the wrapper never ran read `indeterminate` and its card rendered Resume disabled. Measured 2026-12-11 on the live board: 43 of the 52 session-bearing goals `indeterminate`, 0 `quiet`; 178 of 320 indeterminate tasks had their transcript on disk. The store's `seen + not live` answer now decides when the row carries `location: local` — a session that ran here is provably dead and a local resume can reach it — while a `pod` row (or one with no location) keeps `indeterminate`, because a local `claude --resume` cannot honour it. The store's per-row location is carried through `heartbeat.Listing.SeenLocations`, `sessionstate.State.SeenLocations`, `sessionsnapshot.Snapshot.SeenLocalSessionIDs` and `session.ClassifyParams.SeenLocalSessionIDs`. ⚠️ The production `Registry` provider in `pkg/factory/api.go` rebuilds the listing from the state, so it forwards `SeenLocations` as well — without that line the new branch never fires in production while its unit tests still pass (caught in review on #361). The seen-local set is a `map[string]struct{}` rather than a slice, so the per-row test is O(1): a `slices.Contains` over the seen set made the 100k-row board build quadratic and the repo's speed guard failed on it. Change set: `pkg/heartbeat/heartbeat.go`, `pkg/sessionstate/sessionstate.go`, `pkg/sessionsnapshot/snapshot.go`, `pkg/sessionsnapshot/mocks/session-snapshot.go`, `pkg/session/classify.go`, `pkg/factory/api.go`, `pkg/board/board.go`, `pkg/board/goals.go`, `pkg/board/tasks.go`, `pkg/board/topics.go`, their tests, `docs/liveness-classification.md`, `CHANGELOG.md`. Task: 34c6f27e-f6ae-482f-8f76-84e5408e41bb

## v0.150.3

- perf: **the board bounds its rendered rows, so a broad filter no longer builds a 47,000-node DOM.** Every row was rendered for every filter: the default five-vault filter (492 rows) cost 9,481 DOM nodes, and adding `next` + `backlog` cost 2,798 rows / 47,709 nodes. The board now renders every row while the filter matches at most 600 cards, and above that renders at most 80 per column with a `Show N more (M hidden)` control that reveals the next 200 on each activation. The default view is unchanged (it stays under the budget), and every matched row stays reachable. `Board.tsx` exports `ROW_BUDGET`, `COLUMN_CAP` and `REVEAL_PAGE`; `docs/frontend-card-render.md` § Row bound records the contract. Task: 8ae355b0-262f-4afe-96ef-68c0c43219a3

## v0.150.2

- fix: **the board writes through vault-api again — the wiring is re-enabled.** v0.149.0 shipped `pkg/vaultapi`'s write client and storage wrappers but deliberately did not wire them: `factory.CreateOpSet` discarded the writer (`_ = writer`) and built the plain disk storages, because vault-api's `DELETE …/fields/{key}` refused every key except the two session fields, so completing a running row would have failed on `400 field_not_clearable`. vault-api **v0.60.1** accepts `running` and removes cleared keys instead of writing null, so the three page storages are now `vaultapi.NewTaskStorage`/`NewGoalStorage`/`NewTopicStorage`: every vault-cli write operation persists through vault-api while its reads stay on disk. Change set: `pkg/factory/factory.go`, `CHANGELOG.md`. Task: 66d2552b-a71b-4702-a2f4-359d3d01d864

## v0.150.1

- fix: **the header sync badge counts a board write from its 202 until its own echo, instead of appearing only for a refused write.** `7432c1c` made the 202 the confirmation and stopped creating `waiting` entries, so the `⟳ N` badge never showed in normal use — the live v0.149.0 bundle carried no `waiting` entry at all. `optimistic()` now records the write in the sync log again, and the entry leaves on the agreeing `row_changed`, a caught-up load, or the overlay's 30 s TTL, which drops it silently rather than marking it `timed_out`: the echo was measured 0.8–14.9 s and twice past 60 s, so a timeout verdict was a false red. The `timed_out` state, `timeOut()` and its CSS rule and list label are removed; a refused write still shows `failed` with the server's reason for 60 s. Change set: `frontend/src/App.tsx`, `frontend/src/syncLog.ts`, `frontend/src/pendingWrites.ts`, `frontend/src/components/SyncIndicator.tsx`, `frontend/src/styles.css`, `frontend/src/App.test.tsx`, `frontend/src/syncLog.test.ts`, `frontend/src/pendingWrites.test.ts`, `docs/optimistic-writes.md`, `CHANGELOG.md`. Task: 3ca9d496-214a-4492-9c40-8bb0ecf94400

## v0.150.0

- feat: **vault-ui resolves a session's display name through claude-wrapper and holds no `~/.claude` path at all.** `sessionresolver.ResolveSessionID` now looks the name up in the wrapper's live name map (`GET /api/1.0/liveness`) instead of scanning every transcript's last `custom-title` line, and the whole transcript cache, byte prefilter and incremental scan are deleted. `cleanup.DeriveClaudeProjectDir`, `expandUser` and the `projectDir` plumbing in `pkg/board`, `pkg/cleanup` and `pkg/mutations` are gone; the sweep's clear gate now retains a session claude-wrapper lists (live or exited) and clears only a launch this instance recorded whose id the wrapper has never seen, and the empty-id re-bind uses the wrapper's reported `cwd` as the per-vault evidence. `pkg/activity` loses the local transcript scan (`TranscriptMtime`, `DefaultProjectsRoot`, `NewFallbackProbe`) — the wrapper's activity endpoint is the only transcript signal — and `activity.TranscriptMtimeGetter`, `sessionsnapshot.Snapshot.TranscriptMtime` and `session.ClassifyParams` drop `projectDir`/`projectsRoot`. ⚠️ Names that become unresolvable: any session the wrapper's registry does not list live — an exited session, a session launched outside the wrapper, and one renamed with `/rename` (which writes the transcript title, not the registry name); a card bound to such a name keeps it verbatim on the task path and is cleared on the goal path, as before. SC1 probe: `grep -rnE 'exec\.Command|"\.claude"|~/\.claude' --include='*.go' --exclude='*_test.go' --exclude-dir=e2e .` returns zero lines. An unanswered live-name read is "cannot tell", not "no session carries that name": every display name is retained on both the task and the goal path, so a wrapper liveness outage never clears a goal binding while the UUID path on the same outage retains. Task: 079e98ef-138f-49e3-8abd-7fce313ab964
- fix: **a finished row no longer probes its session transcript, and a row costs at most one probe instead of two.** `deriveTaskRow` asked the transcript probe twice per row (`ClassifySessionState` for the session badge, `ComputeActivityDateWith` for the activity date) for every row carrying a `claude_session_id`, and the probe is one claude-wrapper `GET /api/1.0/sessions/{id}/activity` call per distinct session id. A vault that keeps its whole history paid that per historical row: `private-agent` holds 34,274 rows (34,006 finished) with 8,480 distinct session ids, and `GET /api/tasks` with it selected ran 8,480 wrapper calls, overran the build bound and dropped the connection (`Empty reply from server` at 169.7 s; the same request without that vault answered in 0.8 s). A completed or aborted row's session cannot move the board, so it is now classified against the in-memory live sets with a no-I/O probe — a finished row whose session id is registered live still renders live — and a per-build memo answers one probe per distinct session id, so a row's second question and every row sharing that session cost nothing. An unbound row takes the same no-I/O branch, which keeps the 100,000-row speed guard's build allocation-free: a per-row wrapper closure there cost it 200 ms and failed the one-second bound in CI. Tests: `pkg/board/board_test.go` asserts zero probes for completed and aborted rows, one per open row, and that a finished row still renders `live` from the registry. Task: ba8e36cc-ba36-4899-aef1-6681e9acd6b3

## v0.149.0

- feat: **the board shows a card's defer date whenever the defer is still in the future, not only when it is beyond the Upcoming window.** `frontend/src/components/Card.tsx` gated the `⏰ <date>` badge on `deferred` alone, so a defer inside the 8-hour window (marked `upcoming`) rendered no date — a topic parked until 18:00 showed as sleeping with no date. The badge now renders on `(upcoming || deferred) && defer_date`, so every visible card with a future defer shows its date; a past defer still shows nothing. A defer landing today reads `⏰ HH:MM` (the time is the useful part); any other future day reads `⏰ YYYY-MM-DD`; the full timestamp stays in the tooltip. The server owns the "future" flag (`upcoming` and `deferred` are both future; neither is past or absent), so the frontend does not re-derive "past" from the date string. `e2e/deferred_visibility_test.go` gains the inside-window-shows and past-hides assertions across Tasks, Goals and Topics, and `frontend/src/model.test.ts` pins the HH:MM / YYYY-MM-DD format. Change set: `frontend/src/components/Card.tsx`, `frontend/src/model.ts`, `frontend/src/model.test.ts`, `e2e/deferred_visibility_test.go`, `CHANGELOG.md`. Task: 73267ff2-e0f1-4562-913a-7a4e6788d84b

## v0.148.0

- feat: **a take-over terminates the session it replaces through claude-wrapper's `POST /api/1.0/terminate`, so the board runs no `exec.Command` at all.** `pkg/terminate` no longer resolves a pid from a fresh `ps` scan and signals it: it asks the wrapper, which owns the harness session registry and the pid-identity check that makes a signal safe, and reports `terminated` / `already-gone` / a `refused:` token. Resolution is still two-step — the card's session id, else the one session registered under the card's title — so a launch that pinned a fresh uuid still resolves and its id is still bound back to the card. `pkg/session/process.go` (`NewPSScanner`, `ParseLiveProcesses`, `ParseLaunchProcesses`, `ParseLaunchNames`, `ProcessTable`) and `pkg/sigterm` are deleted; `pkg/session/live.go` already replaced their live-id read. ⚠️ The launch-vs-resume distinction is gone on purpose: the retired scan signalled only a `--session-id` launch row and left an interactive `--resume` row alone, while the registry is keyed by session id and cannot tell the two apart — so a take-over can now stop a resume of the same id. That is the price of the wrapper owning the resolution, and it is the last residual `exec.Command` in non-test code. Tests: `pkg/terminate/terminate_test.go` drives the real client against a fake wrapper and asserts the POST, `pkg/wrapperapi/terminate_test.go` pins the request shape and every result token. Task: e4af39fb-16a1-4cdf-9920-a8bad2bf34d0

## v0.147.0

- feat: **the flagged Stop warning is the Stop button's tooltip, not a line beside it.** A flagged card's Stop button carries "Stop reopens this flagged row on the next tick" as its `title`; the visible `.stop-reopen-hint` span and its CSS rule are gone, and an unflagged card keeps the plain "Stop this session and close it" tooltip. Change set: `frontend/src/components/StopControl.tsx`, `frontend/src/components/StopControl.test.tsx`, `frontend/src/styles.css`, `docs/frontend-card-render.md`, `CHANGELOG.md`. Task: 8ad3e98e-e0df-44d2-a3d1-fb90b7b4b2b2

## v0.146.0

- fix: **a failed session clear reports its real cause instead of `Task not found`.** `ClearTaskSession` mapped every `FrontmatterClear` error to a 404 with the missing-task text, which hid a live clear failure behind a message that names the wrong thing. `clearFailure` now keeps the 404 only for a genuine `storage.ErrNotFound` and answers 500 with the underlying error otherwise, on both the `claude_session_id` and `claude_session_started` clears. Change set: `pkg/mutations/tasks.go`, `pkg/mutations/clear_failure_internal_test.go`, `CHANGELOG.md`. Task: 4f788872-ef97-43c6-a9b2-31ff67adeb6f
- fix (deferred with the write path): **a goal addressed by slug resolves to its title-named file.** The board sends a goal's slug (`a-flag-starts-the-work-it-names`) while the page is named by its title (`A Flag Starts the Work It Names.md`), and vault-cli resolves by filename — so every goal mutation failed at the find, before any write. `NewGoalStorage` takes the goals directory and retries a failed lookup by matching each page's slugified name. Change set: `pkg/vaultapi/slug.go`, `pkg/vaultapi/storage.go`, `pkg/vaultapi/slug_internal_test.go`, `pkg/factory/factory.go`, `CHANGELOG.md`. Task: 4b6d8f0a-e6ff-4913-8e12-5abd26ee67f7 Ships with the write-path wrappers, which are unwired (see the bullet above): the board still builds the disk goal storage, so this does not change live behaviour yet.
- feat: **every vault-api call carries `X-Gateway-Secret` when `GATEWAY_SECRET` is set.** `vaultapi.Config` gains `GatewaySecret` (read from the environment by `ConfigFromEnv`), and one `authorize` step on the shared HTTP client attaches it to both the read calls behind `/api/source-status` and the task list and the `Writer`'s mutation calls. Empty stays a no-op, so a vault-api running without the secret behaves exactly as before. Change set: `pkg/vaultapi/client.go`, `pkg/vaultapi/write.go`, `pkg/vaultapi/write_internal_test.go`, `CHANGELOG.md`. Task: 66d2552b-a71b-4702-a2f4-359d3d01d864
- feat: **the vault-api write path ships unwired, and the read path plus `X-Gateway-Secret` ship live.** `pkg/factory` keeps the board writing to disk: a write through vault-api cannot faithfully complete or abort a running row, because the completion clears `running` (and on a recurring row `phase`, `planned_date`, `metrics_*`) while vault-api's `DELETE …/fields/{key}` accepts only `claude_session_id` and `claude_session_started` (`clearableField`), so those keys would be refused after an earlier delete had landed. The write client, the storage wrappers and their tests are added and stay unused until vault-api widens the clearable set. What ships live is the secret support on every read call and on the event stream.
- fix: **the event stream carries `X-Gateway-Secret` too.** `EventStream` builds its own `/api/v1/events` and `/api/v1/events/seq` requests, so it did not go through the client's `authorize` step and every reconnect was answered `401` — which marks the source unavailable and leaves the board on the red banner with no rows while the task poll behind it succeeds. `EventStream` now takes `Config.GatewaySecret` and attaches the header to both requests. Tests: `eventstream_internal_test.go`.
- feat: **add `pkg/vaultapi`'s write surface, the first half of routing every board write through vault-api.** `Writer` wraps the typed mutation endpoints (`PATCH /api/v1/{tasks,goals,topics}/{id}`, `POST …/approve`, `DELETE …/fields/{key}` with the `?reset=true` marker on `claude_session_id`) and turns a non-2xx into a `WriteError` carrying vault-api's own refusal body. `NewTaskStorage`/`NewGoalStorage`/`NewTopicStorage` wrap the disk storages so a `WriteTask`/`WriteGoal`/`WriteTopic` sends only the changed frontmatter (and the body, when it moved) to vault-api while reads keep delegating to disk. Added and tested only — no existing package is rewired yet, so the board still writes to disk. Change set: `pkg/vaultapi/write.go`, `pkg/vaultapi/storage.go`, `pkg/vaultapi/client.go`, `pkg/vaultapi/write_internal_test.go`, `CHANGELOG.md`. Task: 66d2552b-a71b-4702-a2f4-359d3d01d864

## v0.145.0

- feat: **the board says "vault-api starting" while vault-api builds its first index, instead of "unavailable".** vault-api now answers `503 {"status":"starting"}` during boot; the client records it on `StatusError.Starting`, the source exposes `Starting()`, `GET /api/source-status` adds `starting`, and the frontend shows an amber `vault-api-starting` banner in place of the red outage banner. Any other failure still reads as unavailable. Tests: `starting_internal_test.go`, `App.test.tsx`. Task: 0c7ad531-c67a-4003-bf28-f56b11ca70d1

## v0.144.1

- fix: **a live session no longer renders a disabled Resume because its transcript is unresolvable.** `ClassifySessionState` now consults claude-wrapper's live session set before the transcript probe, so a session the wrapper reports `live` reads `live` even when `GET /api/1.0/sessions/{id}/activity` answers `transcript_mtime: null` — the answer the wrapper gives for a session whose transcript sits in a project directory other than its own cwd. Measured 2026-12-10: a running session (`liveness: live`, pid 54761) read `indeterminate`, and 474 of 490 session-bearing rows across all vaults read `indeterminate` on a board serving v0.144.0.
- fix: the transcript probe falls back to a local scan when claude-wrapper cannot resolve the session. `activity.TranscriptMtime` (stat the project directory, then glob every project directory under the harness projects root) is restored and composed through the new `activity.NewFallbackProbe`, wired in `pkg/factory` as wrapper-probe-then-local-fallback, so a session the wrapper cannot resolve classifies `quiet`/`live` instead of `indeterminate`. The local lookup refuses a session id carrying a path separator or `..`, so a path-shaped id cannot walk out of the projects root.
- docs: `docs/liveness-classification.md` signal order updated — the wrapper liveness read is signal #3, ahead of the transcript probe.

## v0.144.0

- refactor: **the board, the mutation service and the cleanup sweep now read session state from claude-wrapper.** The board's transcript probe is `activity.NewWrapperProbe`, its live ids come from `session.NewWrapperLiveIDs`, the pane resolver is `pane.NewWrapperResolver`, and the mutation service jumps by session id through `pane.NewWrapperJumper` (a `no-pane` answer maps to `409`, any other failure to `502`); the cleanup sweep's live-name source is the wrapper's liveness endpoint. The legacy direct reads are deleted — `activity.TranscriptMtime`/`TranscriptIndex`, the pane registry/`wezterm` resolver and jump token, and `session.ParseLiveSessionIDs`/`ParseLiveSessionNames`/`ProcessTable`/`NewProcessTable`. A nil transcript probe now means "no transcript signal" and classifies `indeterminate`. `session.NewPSScanner` and the `ParseLiveProcesses`/`ParseLaunch*` parsers stay because process termination still uses them.
- feat: add `session.LiveIDs` and `session.NewWrapperLiveIDs`, a claude-wrapper-backed live-session source that returns the wrapper's `live` ids with a `known` flag, so the board can stop running `ps` to decide whether a session is live; an unreachable or non-2xx wrapper reports "cannot tell" with an empty non-nil slice rather than "nothing is live"; the source and its `httptest` tests are added only, no caller is rewired yet
- feat: add `pane.NewWrapperResolver` and `pane.NewWrapperJumper`, claude-wrapper-backed implementations of pane resolution and the jump, so the board can stop running `wezterm` and stop holding the fleet-jump credential; `ResolveAll` makes one request per session and a `no-pane` jump answer surfaces as the `pane.ErrNoPane` sentinel; the implementations and their `httptest` tests are added only, no caller is rewired yet
- feat: add `activity.NewWrapperProbe`, a transcript-mtime probe backed by claude-wrapper's activity endpoint that ignores `projectDir`/`projectsRoot` and answers "no activity" for an empty session id, an unknown session, a null or empty `transcript_mtime`, an unparseable timestamp, and any other wrapper failure, so a wrapper outage never breaks the board; the probe is added and tested only, no caller is rewired yet

## v0.143.0

- feat: add `pkg/wrapperapi`, the client for claude-wrapper's session endpoints (`GET /api/1.0/sessions`, a single session, its activity, its pane and its jump, plus the liveness set), with a typed `no-pane` 404 reason so a caller can tell a session with no pane apart from an unknown session; the package is added and tested only, no existing package is rewired yet

## v0.142.0

- feat: **Stop on a flagged card says it will reopen.** The Stop control carries "Stop reopens this flagged row on the next tick" whenever the card is flagged; an unflagged card keeps the plain Stop. Goal design point 3. Change set: `frontend/src/components/Card.tsx`, `frontend/src/components/StopControl.tsx`, `frontend/src/components/StopControl.test.tsx`, `frontend/src/styles.css`, `CHANGELOG.md`. Task: eec846de-6c55-426e-8a89-603230833fdc

## v0.141.0

- feat: **Start sets the page's `running` field on tasks, goals and topics.** `RunTask`, `RunGoal` and `RunTopic` write `running: true` once the session is minted and never touch the flag, so the tick reopens the session after a crash or daemon restart. `github.com/bborbe/vault-cli` is bumped to v0.211.0: the field becomes settable, and the board's `stopped` read (`isStopped`) includes an explicit `running: false`, so the `⏹ stopped` chip follows the same field the Stop endpoint clears. Change set: `pkg/mutations/tasks.go`, `pkg/mutations/goals.go`, `pkg/mutations/topics.go`, `pkg/mutations/service_test.go`, `go.mod`, `go.sum`, `docs/frontend-card-render.md`, `CHANGELOG.md`. Task: eec846de-6c55-426e-8a89-603230833fdc

## v0.140.1

- refactor: **the topic-detail read goes through vault-api too.** `ShowTopic` now reads the topic page with `GET /api/v1/pages/{path}` and takes the goal/task name sets from the source the board already holds, instead of resolving the page and both folder lists through vault-cli ops. That was the last vault-path read on the topic-detail path, so the board no longer opens a vault file for it. Tests: `board_test.go` `ShowTopic` specs drive a real client against an httptest vault-api. Task: 03586e67-7d76-4976-892c-b3e227468f82

## v0.140.0

- refactor: **drop vault-ui's own page index and hierarchy scan; the cleanup sweep and the Goals folder name now read from vault-api.** The process no longer builds a `vault-cli` page index (`main.go`), runs its rescan, or exports `vault_ui_page_index_files_read_total`; the cleanup sweep's task, goal and topic lists come from `GET /api/v1/tasks|goals|topics`, and the board's Goals folder name comes from `GET /api/v1/folders`. `pkg/hierarchy` and `pkg/factory/pageindex.go` are deleted. One process now indexes the vault instead of two, which is what the goal's SC5 asks for. Tests: `pkg/factory/cleanup_internal_test.go` (lists go through the client, the query carries the vault's vault-api name rather than its config key, other vaults' goals and topics filtered out). Task: 03586e67-7d76-4976-892c-b3e227468f82

## v0.139.1

- fix: a board write now confirms on its own 202 instead of waiting for vault-api's echo, and every mutation route carries the page's file name rather than the id the row happens to hold. The 202 already means "accepted and queued", so the card renders the value and the sync badge clears at once; the optimistic overlay survives only as a value guard until a read or an agreeing `row_changed` ends it, and a `row_changed` that disagrees with an unsettled write no longer reverts what the operator just set. A `row_changed` patch overwrites a row's `id` (the file name the fetch sets) with vault-api's `task_identifier` UUID, so from the first echo onwards every write missed vault-cli's one-stat lookup and read every file in the folder — 1.3 s over the 15 000-file tasks dir, measured 2026-12-09. `writeID` derives the name from the card's own `obsidian_url`, so a write resolves with one stat whatever id space the row carries, and a `write_failed` frame is resolved back against both.

## v0.139.0

- feat: task, goal and topic cards gain a `flagged_state` object carrying claude-wrapper's coarse `state` and whether it is a `known` verdict, read server-side from the flagged-states lookup and attached only to flagged rows; an unresolved flagged row carries an empty state with `known:false` (unknown), an excluded row carries `state:"excluded"` with `known:false`, and an unflagged row carries `null`; the task-list body cache invalidates when the wrapper's state set changes
- feat: add `pkg/flaggedstate`, a fail-open, briefly cached client and store for claude-wrapper's `GET /api/1.0/flagged-states`; `States.State(sessionID, vault, kind, name)` returns a row's coarse `state` and whether it is a known verdict, resolving a `vault/kind/name` key or a session-id key without parsing; an unreachable, non-200 or unparseable wrapper yields no verdicts and never an error, only families the wrapper has ticked are indexed, an `excluded` row carries `state:"excluded"` with `known:false`, and an unrecognised state reads as unknown
- feat: flagged, non-terminal cards render a `flagged-state` marker from the wrapper's `flagged_state` — `broken`, `waiting` and `waiting-on-operator` each get their own glyph and colour, a missing verdict reads `state unknown`, and `running`, `excluded` and unflagged cards show nothing; the marker sits inside the hold chip when one renders and in its own `.card-flagged-state` row otherwise
- test: add the Scenario 003 Playwright board spec that drives the real binary with a stubbed claude-wrapper `flagged-states` endpoint, proving each flagged card renders its own marker, running/excluded/unflagged cards render none, and a `503` or unticked family falls back to `state unknown`; the e2e harness seeds one fixture page per state, points `CLAUDE_WRAPPER_URL` at the stub, and restores the stub defaults after each spec

## v0.138.0

- feat: gate the admin server's `/debug/pprof/` endpoints on the request remote address, so they answer 200 on loopback and 404 to every other caller instead of publishing the process argv to any interface

## v0.137.4

- fix: a restart no longer re-reads every vault file. The page index was built with vault-cli's `NewPageIndex`, which passes a nil store and so disables persistence, leaving the on-disk cache in `pkg/index/store.go` unused. It now builds through `NewPageIndexWithStore` over a Bolt store at `~/.cache/vault-ui/page-index.bolt`, so a restart hydrates each key instead of re-parsing. Measured 2026-12-08 on the live service: the first pass after a restart read **91 553** files over **6 h 08 m**, while every later pass read 22–134. The store is a cache by contract — vault-cli discards one that is missing, damaged or written by a different parser and falls back to a full parse, so a store failure costs a cold start and never a wrong answer. Task: 878f9eec-17cb-4fd8-9ec2-8a16d6662088

## v0.137.3

- fix: Jump, Resume, Close and Take over on a **stopped goal or topic card** no longer fail with 404 `Goal not found` / `Topic not found`. `findGoal` / `findTopic` scanned vault-cli's list, which omits a row stopped after its flag even with showAll, while the board still rendered the card. They now read the row by exact name through the single-row `GoalShow` / `TopicShow` op (a substring fallback match or a name with a path separator is still not found). Tasks already resolved by name and are unchanged. Task: 95a97dbe-92c8-4836-b056-d36db947b8ba

## v0.137.2

- fix: the cleanup sweep no longer writes one log line per retained item. On a populated vault a pass retains tens of thousands of items and logged each one, which dominated the glog file — 1 938 967 lines and 469 MB in ten hours (≈1.1 GB/day) for passes that read only 22–134 files. The per-item reason is now `V(2)` and the pass logs a single `[Cleanup] Retained N item(s) this pass` total. Clearing decisions and the `cleared` count are unchanged. Task: 878f9eec-17cb-4fd8-9ec2-8a16d6662088

## v0.137.1

- fix: a failed full load is retried while the event stream stays connected, so the "vault-api unavailable" banner clears once vault-api recovers instead of sticking until the stream drops Task: FB29AD4E-3636-430A-B5E7-F2B1B7984E73

## v0.137.0

- fix: a just-resumed headless worker now shows `● Live` with `⏹ Stop` within about 45 s of its resume, instead of `▶ Resume` for up to two minutes (or for its whole life when its turn was short). The session-state watcher now syncs the store's live set into the session snapshot (`SyncRegistry`, no `ps` scan) before it pushes the refresh frame, so the read the frame triggers no longer classifies from a snapshot up to 60 s older — where a resumed id the store had seen not-live read `quiet` and the snapshot's later catch-up pushed no frame. The store poll (`DefaultRescanInterval`) drops from 60 s to 15 s (one localhost GET); the cleanup sweep's `ps` cache keeps the 60 s `ps` cadence. Task: 514cf790-2e9c-48be-aaef-7fe7c41a3cc7

- feat: **a live card whose page is stopped shows "⏹ stopped" and Close after a page reload.** Task and goal cards now carry `stopped`, read from the page's `stopped:` / `stop_date:` and applying claude-supervisor's stand-down ordering (an operator flag strictly newer than the stop lifts it; an agent-set or unattributed flag, or a missing stamp, does not). The refusal chip from vault-ui#324 lived only in browser memory, so after a reload a stopped-but-still-live card looked like any other live one. Bumps `github.com/bborbe/vault-cli` to v0.207.0 for `ops.TaskListItem.Stopped`/`StopDate`, and reads `stopped`, `stop_date`, `flag_set_by` and `flag_set_at` from vault-api (needs bborbe/vault-api#115 deployed; an older vault-api serves none of them and every card reads not stopped). Topics are unchanged (their stop is a marker file, not a page field). Task: 086e1553-ca6f-4c92-892f-749c0fc0513d

## v0.136.2

- fix: bump `github.com/bborbe/vault-cli` to v0.206.2 so a Start whose request is cancelled (browser tab closed or reloaded mid-turn) no longer clears the live session's `claude_session_id` — the detached session keeps its id and the flagged-tick opens no second session. Task: b1dfd4a5-2a78-470a-bec5-c41f1ea9fc4d

## v0.136.1

- fix: a refused Stop's chip and its Close button now wrap inside the card instead of running past its right edge — the live card's action row (`.card-actions`) wraps, and `.stop-refused` wraps its text rather than clipping it with an ellipsis, so the whole refusal reason (e.g. "a gate is held") and the Close button stay visible. Task: 0624d737-b301-4fc9-8cca-727e99f5dda1
- fix: a refused Stop no longer vanishes a second after it arrives — Stop writes the page (`stopped`, `flag`), the board re-renders the card, and that remount reset the control to a plain Stop. The refusal is now kept in a board-level store keyed by vault, kind and title, so the chip and its Close button survive the refresh (until a page reload); a row that closes and later goes live again gets a fresh Stop. Task: 0624d737-b301-4fc9-8cca-727e99f5dda1

## v0.136.0

- feat: Stop button on live task, goal and topic cards — `POST /api/{tasks,goals,topics}/{id}/stop?vault=` proxies claude-wrapper's `POST /api/1.0/stop` (same `CLAUDE_WRAPPER_URL` as the openable read) and returns its JSON; an unreachable wrapper answers 502 `{"detail"}`. `closed` / `stopped` drops the live state and refreshes the card; `refused:<token>` leaves a stopped chip with the token in words and a Close button that asks again (the wrapper's stop is idempotent). The openable `stopped` hold reason now badges as `⏹ stopped`. Task: 0624d737-b301-4fc9-8cca-727e99f5dda1

## v0.135.1

- fix: the cleanup sweep now reloads the vault config on every pass, so a `session_project_dir` edit takes effect on the next pass instead of at the next restart — the stale copy cleared a live goal's `claude_session_id` 3m46s after the config had been corrected

## v0.135.0

- feat: remove the manager resolver and the board's manager requirement from approvals — a `todo` → `planning` move no longer consults `require_manager_on_approve` and writes no `manager_at_approval`, only `approved_by` and `approved_at`

## v0.134.0

- fix: **completed goals and topics leave the Done column like completed tasks, instead of staying forever.** Goals and topics had no completed bound at all — measured 2026-12-07, the board served 207 completed goals and 9 completed topics, every one older than the window. Tasks, goals and topics now share one rule, `completedInWindow` (`pkg/board/helpers.go`): a bare date stays for its whole local calendar day, a timestamp stays `LookbackHours` (8h), and a row with no parseable date is hidden (still no `ModifiedDate` fallback). The date/timestamp split follows `libtime.DateOrDateTime`'s convention (midnight UTC is a date) — without it, the bare date `vault-cli goal complete` stamps parses to midnight UTC and a goal closed in the afternoon would leave Done the moment it closed. Goals and topics are windowed on their `completed:` key, read from vault-api's new `completed` field and carried as the item's `CompletedDate`; `TopicResponse` now serves `completed_date`. The completed-task poll reaches back to local midnight when that is earlier than now−8h, so a date-only task is not dropped before the board would. Requires vault-api with goal/topic `completed`; on an older vault-api every completed goal and topic is hidden. Tests: `completedwindow_internal_test.go`, `board_test.go`, `source_filter_internal_test.go`.

## v0.133.0

- fix: board writes (flag, status, phase, assign) on a card addressed by its `task_identifier` no longer fail with `find task file: <uuid>: file not found` — bump `github.com/bborbe/vault-cli` v0.203.1 → v0.205.1, whose task lookup falls back to an exact `task_identifier` match when no filename matches
- fix: approving a task with no parent goal from the board no longer requires a live manager (vault-cli v0.204.1 applies the approve manager gate only to a task that names a goal); the gate specs now use goal-backed fixtures and a new spec covers the goal-less approval
- feat: flagging a `next`/`backlog` task or goal from the board now also moves it to `in_progress` in the same write (vault-cli v0.205.0); a closed or held row keeps its status, and topics keep theirs

## v0.132.0

- feat: topic cards get the same controls as task and goal cards — a `⋮` menu (Complete / Defer / Abort / Hold-or-Resume Topic, plus Reset Session when a session is recorded) and the "+ Assign to me" link. New routes `PATCH /api/topics/{id}/status`, `POST /api/topics/{id}/execute-command` (`complete-topic` via vault-cli's topic closure gate, `defer-topic` to tomorrow), `PATCH /api/topics/{id}/assign-to-me` and `DELETE /api/topics/{id}/session` mirror the goal routes

## v0.131.4

- fix: the vault-api row cache replaces a task's row when the event's id changes shape instead of appending a second row — `ApplyRowChange` now matches a task by its vault-relative path (falling back to the envelope id, the item id and the title), because vault-api reports the same file under the page slug at create and under its `task_identifier` UUID once stamped, so `/api/tasks` served two rows for one file and the board rendered two cards

## v0.131.3

- docs: refresh the cask's legacy-`postflight` rationale with the 2026-12-06 sandbox re-measurement on Homebrew 7.0.19-65-gba41f89 (`launchctl bootstrap` exits 5 sandboxed, 0 unsandboxed)

## v0.131.2

- fix: the sync badge no longer reports a write as timed out when it landed after the 30 s overlay expired — a lapse re-reads the board, and a row whose card shows the written value settles instead of staying `⚠ timed out`; only a write the re-read still shows unapplied remains timed out
- fix: a `row_changed` now replaces its row instead of appending a duplicate card — the row is resolved by the note's vault-relative path (with the event id as a fallback), because vault-api's id space (a `task_identifier` UUID, or a slug before one exists) is not the board's `item.Name`

## v0.131.1

- fix: board approvals now obey vault-cli's `require_manager_on_approve` config — a task dragged to planning is refused when its goal resolves no live manager, a successful approval records `manager_at_approval`, and the gate is resolved once at startup so a config change takes effect on restart

## v0.131.0

- feat: the board header shows a sync badge counting operator writes (flag, assignee, status, phase) the server has not yet confirmed — hidden at zero, amber after 10 s, red once a write fails or times out; hover or click lists each write with card title, field → value, age and state. A refused write keeps its reason on screen for 60 s, and a write whose 30 s overlay expires unconfirmed is shown as timed out instead of being dropped silently.

## v0.130.0

- feat: vault-ui now publishes darwin/linux amd64+arm64 binary archives through a GoReleaser pipeline and installs from a GoReleaser-generated `brew install --cask vault-ui` cask, replacing the retired Python-wheel cask; the cask's `postflight` keeps generating `~/.config/vault-ui/config.yaml` and the launchd agent, but now points `ProgramArguments` at the stable `$(brew --prefix)/bin/vault-ui` shim so `brew upgrade` no longer breaks the `KeepAlive` service

## v0.129.1

- fix: the e2e fixture vault-api's watcher and broadcaster are started on a suite-lifetime context, so a fixture write after `BeforeSuite` actually emits a `row_changed` frame — Ginkgo cancels the `SpecContext` a setup node is handed when that node ends, which killed both goroutines and left the two live-update specs and the outage recovery assertion red; the outage spec's baseline is now read from the row set the server serves for the board's own query instead of a two-poll DOM plateau. Origin: the e2e stream harness shipped with the poll removal. The production path is unchanged.

## v0.129.0

- fix: **the Done column bounds on the page's `completed_date` instead of the index stamp.** `visibleRow` fell back to `modified_date` whenever a completed row carried no completion date, and `modified_date` is vault-api's `updated_at`, which moves whenever a page is re-indexed rather than when it was completed. Measured before the change: 3,873 completed rows rendered for a four-vault board whose `LookbackHours` window is 8, all of them stamped inside one 14-minute window. The projection now carries `completed_date` end to end (vault-api → `Task` → `TaskListItem`), and a row whose page carries none is hidden rather than guessed at — 426 of the 1,182 completed files in `seibert-brogrammers` have no date and leave the board. ⚠️ **Consequence worth knowing:** the board now trusts the page's own `completed_date`, so a completion written *without* stamping that field — a hand frontmatter edit, a script flipping `status` alone — is invisible in Done until the date is added. There is no fallback that can separate a five-minute-old unstamped completion from a two-year-old one, and inventing one is the defect this removes. Backfilling the field, or making every writer stamp it, is the follow-up.

## v0.128.1

- test: the board's row store is covered for a delete and a rename as well as an in-place patch — the App tests drive both through the `row_changed` event and assert the old card leaves, the new name appears, and neither costs a `/api/tasks` re-read

## v0.128.0

- feat: `vault-ui --version` prints the build's release tag and exits 0 without creating a listener, so a running process can be checked against its release; `make build` stamps `git describe --tags --exact-match` on a clean tagged checkout and `devel` everywhere else, and the documented `git archive` upgrade flow passes the tag explicitly because the archive has no `.git` — the upgrade guide's install and verify steps now name `~/.local/bin/vault-ui` (the path launchd actually runs) and read the version back from the live process

## v0.127.0

- test: the e2e fixture vault-api now serves `GET /api/v1/events/seq` and the `GET /api/v1/events` SSE stream, emits a `row_changed` frame when a fixture page changes, and can block/close the stream to simulate a stream-only outage; the outage spec is re-driven by a closed stream instead of a failed poll, and a plain-Go harness test pins the stream's serialization contract
- perf: the periodic vault-api poll is removed — freshness now comes from the pushed `/api/v1/events` stream, startup reads the sequence cursor then runs one full load before streaming, and REST is only the first view load and a resync catch-up
- feat: the board renders from one browser store keyed by `(kind, vault, id)` and patches a single row per `row_changed` event instead of reloading the view, so a row change keeps every other card's DOM node and issues no `/api/tasks` read; the pending optimistic overlay clears on the row's own applied frame, and a `board` wake-up reloads only when no write is pending

## v0.126.0

- feat: vault-ui now consumes vault-api's sequence-numbered `GET /api/v1/events` stream, applies each row to its cache and forwards it as a typed `row_changed` event with a `since` cursor, gap detection and `resync` handling

## v0.125.9

- fix: one parser now reads every date field on the board. `parseVaultDate` delegates the standard shapes to `github.com/bborbe/time` and adds the zone-less `T`-separated form an Obsidian date-time property writes (`2026-12-03T18:00:00`, read as local time); `defer_date`, `completed_date` and `modified_date` all go through it, so a new shape is accepted everywhere at once. Previously a zone-less `defer_date` 500'd the whole `/api/topics` view, and a zone-less `completed_date` was silently ignored
- fix: an unparseable `defer_date` no longer fails the list at all — its row renders as ordinary active work and a warning names the value, so no single scalar can blank the Tasks, Goals or Topics board

## v0.125.8

- test: Add a board list speed guard at 100,000 tasks — `pkg/board/speed_guard_test.go` builds an in-memory corpus of 100,000 `in_progress` tasks, 5,000 recently completed tasks, 200 goals and 200 topics, times the median of five `-race` runs for `ListTasks`, `ListGoals`, `ListTopics` and the served `ListTasksBody` wrapper, and fails `make test` when any median exceeds 1 s; it also asserts the status-filtered list returns exactly the 100,000 `in_progress` rows. Measured baseline recorded in `docs/task-list-rebuild-cost.md`

## v0.125.7

- fix: The assignee dropdown now reads vault-api's vault-scoped `GET /api/v1/assignees` instead of walking the shrinking task snapshot, so an assignee who appears only on a completed or aborted row is no longer silently dropped; a 4xx vault-filter rejection retries unfiltered, and the pending-write overlay is merged in so an optimistic assignee write still shows before the poll catches up

## v0.125.6

- perf: The board's vault-api poll now downloads only the default-status tasks plus tasks completed in the last 8 hours, in two filtered queries, instead of the 35 MB full corpus; `aborted` is fetched on demand when that status is selected. The poll logs each request URL, the last-good cache survives a failed query, and the done column, blocked-by badge and per-status counts are unchanged
- fix: A blocker absent from the polled task set is treated as resolved, so a task completed before the 8 h window no longer renders a blocked-by badge

## v0.125.5

- fix: a warm task snapshot now serves its held rows while a rebuild runs instead of blocking the reader. A full rebuild takes 5–8 s and `/api/tasks` samples hit 4.74 s and 7.88 s, which is the board's "Loading…" stall. A key that already has a published snapshot returns it immediately and the rebuild completes in the background; a cold key still blocks and returns the rows it built. A warm read may therefore be up to one rebuild stale, a cold read never is. Builds are still serialised one per key, every `fullReason` label is unchanged, and a failed background rebuild keeps the previous rows and leaves the key dirty for the next read to retry
- fix: a background task-snapshot rebuild now wakes the board when it publishes different rows. The warm read moved the moment a client learns about new rows from the request to the publication, and nothing told the SSE hub a rebuild had finished, so an external task-file change left the board stale until an unrelated event. The store takes an `OnPublish` callback, fired only for a publication that advances the content signal, wired through the same broadcast as the vault-api source-change callback
- fix: a panic in a background task-snapshot build is recovered and takes the ordinary failure path instead of unwinding a bare goroutine and exiting the process; the previous rows keep serving and the key stays dirty for a retry. A failing rebuild also increments the new `vault_ui_board_task_snapshot_rebuild_failures_total{kind}` counter so a permanently failing key is observable, and the spec-only `WaitForBuilds` seam is bounded so a hung build fails the spec rather than CI
- fix: a write landing during an in-flight rebuild can no longer strand the board. The rebuild published the revision it started from, so a second write that arrived mid-build was not in its rows; when those rows were identical to the held ones no publish fired, so no client refetched and nothing started the rebuild that would pick the write up. A build that finishes behind the current revision or generation now schedules its own follow-up rebuild instead of waiting for a reader. The chain is bounded — one build in flight per key, the follow-up on its own goroutine, at most `maxSnapshotFollowUps` consecutive rebuilds without a reader — and at that bound the key stays dirty for the next read. The publish also runs before the build's `done` closes, so `WaitForBuilds` returning means the publish has happened

## v0.125.4

- fix: the Goals and Topics views no longer fetch twice on open — the client skips the server's connect-time `board` wake-up (the initial load already fetched, and a reconnect still re-reads in the `open` handler) and waits for the persisted vault selection to hydrate before the first load, instead of fetching once with an empty selection and again once the restore lands

## v0.125.3

- fix: the board no longer rebuilds every selected vault whenever a single task file is touched. The task-snapshot revision was global and `hashLists` hashed every task, goal and topic of every vault, so one file's `updated_at` bump forced a full rebuild of all five selected vaults (626 full rebuilds in 80 minutes, `patch_not_wired` 450 of them, stalling readers for 3–8 s). The revision is now per vault and split: a page counter over every field except `updated_at` and `claude_session_id`, and a session counter over exactly those two, which feeds the store's existing `refreshOnly` path. Measured on the live board: `patch_not_wired` 450 → 0, `kind="refresh"` 0 → 6, full rebuilds ~18 per 2 min → 5. The session snapshot's own refresh count stays global, so a snapshot refresh still refreshes every selected vault
- perf: build the task-status map once per request in the Goals and Topics views instead of once per row — `goalsForVault` and the per-vault Topics loop hoist `taskStatuses(vault.VaultName)` out of their row loops and pass it into `goalResponse`, so a 428-goal view no longer scans the whole cached task list 428 times

## v0.125.2

- fix: a checkout without a built frontend now fails to compile instead of installing a binary that answers `/api/*` and 404s every page — `assets.go` embeds `frontend/dist` without the `all:` prefix, so the `.gitkeep` placeholder alone no longer satisfies the directive, and a new `dist` Makefile target (prerequisite of `vet` and `test`) runs `make frontend` only when `frontend/dist/index.html` is absent
- fix: the page view's hold banner renders as a callout instead of a giant pill. `.page-hold` overrode only `white-space: normal` on top of the card-oriented `.hold-reason`, so a long hold reason inherited `border-radius: 999px` and `overflow: hidden` and its flex child kept `text-overflow: ellipsis` — a paragraph-shaped reason rendered as a rounded blob clipped mid-word. The page variant now resets every shape property it inherited (block display, 8px radius, left accent border, visible overflow) and un-ellipsises the summary; the card pill is unchanged.

## v0.125.1

- chore: bump `github.com/bborbe/vault-cli` to `v0.203.1`, which raises the page-index rebuild cap from 2 to 10 minutes so a 31,003-file folder can finish building. Approve and resume behaviour are unchanged — both new optional dependencies take the flag-off `nil` path

## v0.125.0

- feat: Serve the cleanup sweep's task, goal and topic lists from the process-wide page index instead of re-parsing every vault file on each five-minute pass — `factory.CreatePageIndex` builds one `index.PageIndex` in `main.go`'s composition, `CreateOpSet` takes an explicit `listStore` (the mutation path keeps a disk-backed `storage.NewPageStorage`, the cleanup path passes the index), `index.PageIndex.Rescan` joins the run group, and `factory.PageIndexMetrics` counts file reads so each pass logs `[Cleanup] files read=N`. List semantics are unchanged: the index serves metadata-only pages and neither `ops.TaskListItem` nor `cleanup.Item` carries content

## v0.124.1

- fix: a `defer_date` projected in Go's nameless-zone time form (`2026-12-31 00:00:00 +0100 +0100` — what an unquoted YAML timestamp carrying an offset decodes to) no longer fails the whole list. `parseDeferDate` gained a layout for it beside the existing unquoted-YAML form, so one such page is served instead of answering 500 for every row in its view

## v0.124.0

- feat: A row deferred beyond the upcoming window is no longer dropped — the Tasks, Goals and Topics list paths share one `deferVisibility` rule that now emits such a row with a new always-emitted `deferred` boolean (`upcoming` and `deferred` are never both true), so the board can park it at the bottom of its column instead of hiding it; `TopicResponse` also gains the `defer_date` the task and goal responses already carry
- feat: The board parks a deferred card at the bottom of its column — `bucketCards` groups it between `upcoming` and held (never in Done: a deferred Done-phase card falls back to Todo), the card renders greyed like an upcoming card with its own `defer_date` as a `⏰ YYYY-MM-DD` row, and the e2e far-future fixture now asserts the card is present, marked `deferred` and shows its date instead of asserting it absent

## v0.123.0

- feat: **goal and topic cards drag between phase columns.** The board's drop gesture was task-only because the client hardcoded `/api/tasks/<id>/phase` and the server served no other phase route; a goal or topic card did not even start a drag. All three kinds now share one drag/drop path: `CARD_CONFIG.draggable` is `true` for every kind, `updatePhase` takes the kind the way `updateFlag` already does, and one `NewPhaseHandler(m, kind)` serves `PATCH /api/{tasks,goals,topics}/{id}/phase`. The todo → planning drop still runs the operator's approval rather than writing the phase by hand — now through `GoalApproveOperation` / `TopicApproveOperation`, which the pinned `vault-cli v0.200.7` already ships. A goal or topic request carrying `answers` is refused, since only a task has open questions

## v0.122.0

- feat: **the board shows who a row is for, and filters on it.** A card carries a `role` badge — `👤 human`, `🤖 agent`, `🧭 manager` — rendered from the page's own `role:` value and silent when the page declares none. The filter bar becomes two quick chips (`● Live`, `👤 Human`) with `Upcoming` and `Sort` moved into a `More` popover; the Human chip filters to `role: human` and is carried in the URL as `?role=human`. Rows that declare no role are excluded while the chip is on, which its tooltip states. This is the split `assignee` could never make: a headless worker keeps the operator's name on the task it holds — measured 2026-11-30, 240 open rows carried `assignee: bborbe`, 113 of them held by a fleet session and only 23 declaring `role: human`.

## v0.121.0

- feat: serve the React page view on the page route — `GET /v/{vault}/page/{path}` now returns the SPA shell and the client renders the page from the new `GET /api/pages/{vault}/{path}` (`{title, body, obsidian_url, backlinks, hold}`, the vault-markdown renderer's trusted HTML), replacing the server-rendered document that linked a 404ing `/style.css`. `pageview.Service` gains `RenderBody` and the document-wrapper path (`Render`, `buildDocument`, `NewPageHandler`) is removed; the hold badge is carried in the response, so the React page view keeps the server render's parity

## v0.120.3

- fix: keep held cards out of the Done column — a held card is parked work awaiting a start, not finished work, so `bucketCards` never places one in Done: a held card whose phase is `done` falls back to Todo. Held cards also sink to the last group in every other column, below the `recently_completed` cards that previously sorted under them, and flag-first ordering still applies inside the held group

## v0.120.2

- fix: stop the root TestSuite racing on `time.Local` — `TestSuite` assigned `time.Local = time.UTC`, a write to a package-level variable that the runtime's timer goroutines read through `time.Now()` (via `time.sendTime`), so a timer landing during suite setup produced `WARNING: DATA RACE` with that write as the culprit and `time.Now`/`time.sendTime` as the victim. The root suite's only spec compiles the binary and asserts nothing about local time, so the assignment is dropped; suites that do need a fixed zone should pin `TZ=UTC` in the test environment instead of writing the variable at runtime

## v0.120.1

- fix: report a refused queued write to the board over SSE again — a backward phase drop no longer shows a false success for 30 s. `factory.CreateMutationPublisher` sends each `write_failed` frame to `/api/events` as a typed `event: write_failed` (the frame JSON as `data`; `board` stays a payload-free wake-up), and the React board drops that item's pending overlay, re-reads and shows an error toast with the reason; a refusal that arrives before its own 202 is handled cancels that 202's optimistic value

## v0.120.0

- feat: Serve the board from the React build and remove the old frontend — `factory.CreateStaticFS` takes the embedded `frontend/dist` that `main.go` roots from `assets.go`, so `GET /` is the Vite build; `src/vault_ui/` (page, `app.js`, `static_embed.go`) and `pkg/board/jsasset` (28 tests that parsed `app.js`) are deleted, `/ws` and the 60 s poll loop go with them, and the stylesheet moves to `frontend/src/styles.css` unchanged apart from the toast rules. Live updates are SSE-only; the Go/Playwright suite stays the parity oracle and keeps its class hooks
- feat: Wire the board together in `App` — the per-view fetch (a Goals deep link never loads `/api/tasks`), URL and `localStorage` state with the legacy `selectedVault` migration, drag-to-phase with the Planning approval dialog, the lifecycle menu and its confirmations, optimistic writes with a pending overlay that reconciles against each read, the topic detail modal, the source banners and the toasts
- feat: Port the toolbar and the modal set to React — the vault/status/assignee dropdowns (built from `ALL_STATUSES`, with the "All" no-op guard and the 30-character label truncation), the upcoming-window, sort and live-session controls, the view toggle, and the session/reason/approve/take-over/topic/loading dialogs with their backdrop close, Escape on the session modal, and the per-question approve textareas
- feat: Port the board's card, column and lifecycle menu to React — one config-driven `Card` renders all three kinds (the per-kind differences live in `CARD_CONFIG`, not in the component), the session control runs terminal → starting → live → resume → start with the jump button only when `jump_pane` is set, and `Board` renders the columns with their `data-phase` contract. The class hooks (`.task-card`, `.goal-card`, `.menu-btn`, `.live-badge`, …) are the e2e suite's contract and are carried over verbatim
- feat: Port the board's model, filter state and transport seam to TypeScript — `model.ts` carries the column vocabulary (a phase-less goal or topic falls to the unknown column), flag-first sorting, priority normalisation, urgency tiers, Jira extraction, the Obsidian→in-app page URL conversion and per-bucket card distribution; `state.ts` parses and rebuilds the URL and persists the vault selection; `api.ts` becomes the single transport seam over all 20 routes, with `ApiError` carrying the HTTP status and `subscribeBoard` wrapping the SSE stream. Pure logic only — nothing renders yet

## v0.119.0

- feat: Serve board live updates over SSE at `GET /api/events` — `pkg/events` is a non-blocking wake-up hub, and `factory.CreateNotifyingManager` decorates the websocket manager so its existing `Broadcast` choke point also wakes the hub, so an event fires on exactly the changes the WebSocket carried with no interface or mock change. The handler emits an initial `board` event and a `: ping` heartbeat every 15 s, and clears its own write deadline (`http.ResponseController.SetWriteDeadline`) because the server's 30 s `WriteTimeout` is an absolute per-request deadline and truncated the stream mid-response. `/ws` stays until the old frontend goes
- feat: Add the React frontend scaffold — `frontend/` (React 18, TypeScript strict, Vite 6, Vitest 5), `tygo.yaml` with `make types` generating `frontend/src/types.ts` from `pkg/api`, `assets.go` embedding `frontend/dist` via `go:embed`, and `make precommit` now running `test-frontend`. Nothing is served from it yet: `CreateStaticFS` still returns the old static tree, so the board is unchanged

## v0.118.0

- feat: A flagged card claude-wrapper's flagged tick holds now says why — the board polls the wrapper's `GET /api/1.0/openable` (base URL from `CLAUDE_WRAPPER_URL`, default `http://localhost:18090`, every 20 s, fail-open: a wrapper that is down shows nothing extra), joins held rows to tasks, goals and topics by (vault, kind, name), and serves them as a new always-emitted `hold_reason` field (`reason`, `label`, plus the optional `waiting_on` detail: `summary`, `since`, `until`, `card_id`, `pr_url`, `blockers`, `session_id`); the card renders a compact badge row (`⏸ stalled`, `⏰ parked until 14:00`, `⛔ blocked`, `🔗 waiting on PR`, `● live elsewhere`, …) with the summary as second text and tooltip and a PR link when present, suppressed when the card already shows its own Live or blocked badge; the page view (`/v/<vault>/page/...`) shows the same badge under the title. A held-set change bumps the task-body cache and pushes a `source_changed` frame

## v0.117.1

- chore: Bump vault-cli to v0.200.7 — topic flags set in the UI now record operator provenance (`flag_set_by` / `flag_set_at`)

## v0.117.0

- feat: Mark a configured vault the board cannot serve — `GET /api/vaults` now carries a per-vault `source` (`true` served, `false` known-unserved, `null` unknown) read from the `vaults` coverage set vault-api returns on the list envelope, and the tasks view renders a `vault-no-source` marker for a selected unserved vault, so a listed vault with no source no longer reads as a healthy empty board

## v0.116.0

- feat: The in-app page view shows the page's own title as a heading above its properties, as Obsidian does — the wrapper emitted only a toolbar and the rendered body, so every page opened at its properties table and read as an untitled fragment; the "Open in Obsidian" button becomes an icon beside the title, and `.page-toolbar` is replaced by `.page-header` / `.page-title`

## v0.115.5

- fix: Switching between the tasks, goals and topics views no longer rewrites the operator's status filter — `setView()` reset `currentStatuses` to a per-view default on every tab switch and `updateURL()` persisted that reset, so a filter excluding `next` gained it back on the way to Goals and re-admitted rows the operator had filtered out; the filter now belongs to the operator, and a view-specific default applies only on first load with no `status` parameter

## v0.115.4

- fix: The page view's frontmatter metadata table now renders a wikilink value as a link to its target page, including the unquoted `[[A]] [[B]]` form that previously failed the whole page render with a YAML parse error — `github.com/bborbe/vault-markdown` moves to v0.1.2, which resolves frontmatter wikilinks through the page view's own resolver and quotes an all-wikilink value before parsing

## v0.115.3

- fix: The goals and topics boards grey out a finished card exactly as the tasks board does — a terminal card (`completed` / `aborted`, the same status that renders the `✓ Done` chip) now carries the shared `recently-completed` class and its dimmed treatment, chosen per kind by a new `CARD_CONFIG.greyWhenTerminal` field (`true` for goal and topic, `false` for task, which keeps its server-side 8-hour `recently_completed` window); the rule the old goal board was supposed to use (`[data-status="completed"] .goal-card`) never matched anything and is deleted

## v0.115.2

- fix: Goal cards badge their linked Jira issue from the page's `jira:` frontmatter instead of guessing it from the title — `/api/goals` now carries `jira` (null when the page declares none), and `mapGoalCard` prefers it with the title's key as fallback, mirroring the task card. 29 goal pages in `seibert-brogrammers` carry a `jira:` their card could never show, and one of them (`Self-Serve Drop Zone for Plan Data` → BRO-22521) had no key in its title at all. The heading still comes from the title. Topic cards get the same field carried end to end; no topic page declares one today, so their badge stays invisible until a topic tracks an issue.

## v0.115.1

- perf: The page view reads the vault service instead of walking the vault — a render now costs two small reads (`GET /api/v1/pages/{path}` and `.../backlinks`) instead of parsing all 22k markdown files, taking the same page from 14–27 s with 3 of 20 requests failing to about a millisecond against the service endpoints; the temporary index, its 30 s refresh timer, the whole-vault directory scan and the per-request backlink scan are deleted, and the page view keeps no index, reads no file and holds no lock. The rendered backlink set is unchanged (ten real pages, 1149 entries). This supersedes spec 040's AC3 (exactly one `ReadPage` per page) and AC7 (the symlink-escape guard): both the file read and its guard now live in the vault service.

## v0.115.0

- feat: The Topics view applies the same `defer_date` visibility rule as the Tasks and Goals views — one shared `deferVisibility` helper now serves all three list paths (the goals copy of the inline switch is gone), `TopicQuery` carries `upcoming_hours` and `TopicResponse` carries `upcoming`, and the frontend sends the window and reads the flag instead of hardcoding it
- fix: The Goals view's defer rule fires again — `vaultapi.Goal` and `vaultapi.Topic` now carry `defer_date` and the `listop` mapper sets it, so `/api/goals` returns the value it had been dropping (0 of 414 goals carried one); `parseDeferDate` also accepts the vault-api's Go-time string form, which previously failed to parse and turned the endpoint into a 500 on unquoted YAML dates

## v0.114.2

- fix: The page view is styled — a `.page-view` block gives the rendered page prose typography, heading hierarchy, table and code treatment, and a wikilink colour that is visible on the dark board surface (the renderer was already emitting 21 resolved links and 8 headings on a real goal page, but the sheet carried no page-view rule at all, so links took the browser's default anchor colour on `#1a1a1a` and were invisible)

## v0.114.1

- fix: The page view renders a page that carries no frontmatter (previously a 500 `parse frontmatter: no frontmatter found`) and resolves wikilinks and backlinks across the whole vault rather than only the page's own folder, so a goal linking a task now resolves and backlists; the vault-wide page index is cached for 30s
- fix: The page view's vault-wide index is immutable once built, so concurrent page views cannot race on it (writing the requested page back into the cached map was a fatal `concurrent map writes`); a concurrent-render test guards it

## v0.114.0

- feat: Read vault pages inside vault-ui — `GET /v/{vault}/page/{path}` renders a page with the pinned `github.com/bborbe/vault-markdown` v0.1.0 renderer (tables, callouts, embeds, resolving wikilinks and a backlinks section) through the existing on-demand `ReadPage` read and symlink guard, and `GET /open?vault=&file=` answers Obsidian's parameters with a `302` to that route so existing links keep working; both routes are GET-only (other verbs get `405`) and are registered ahead of the static catch-all, an unknown vault or missing page is a `404`, and the page body is served as `text/html`
- feat: A card title opens the page inside vault-ui at `/v/{vault}/page/{path}` instead of handing it to Obsidian — a small ↗ beside the title keeps the `obsidian://` hand-off one click away, and a card whose link carries no vault or file keeps the old behaviour
- fix: The page view resolves a vault by its display name as well as its config key and renders the "Open in Obsidian" link unescaped (html/template was emitting `#ZgotmplZ` for the `obsidian://` href), and `make e2e` binds its own API and admin ports (`VAULT_UI_ADMIN_LISTEN`) so it runs alongside the live board instead of stopping it

## v0.113.2

- fix: A board write (flag/unflag, assign to me, phase, status, session set/clear) stays visible until vault-api catches up — `pkg/vaultapi.Overlay` records the written fields per (vault, kind, item) on success and the list path lays them over vault-api's stale rows, dropping a field once vault-api reports it or after a 3-minute TTL, so the card no longer reverts on the refetch after the update frame
- fix: A pending board write now advances `Source.Revision` (overlay version added to the poll revision, bumped on record, catch-up and expiry), so the board's cached task snapshot rebuilds and shows the overlaid value instead of serving the pre-write rows
- fix: Goal cards carry `assignee` and `priority` from vault-api's goal projection (and topics carry `priority`), so the goals assignee filter matches again and cards show their assignee and priority; `pkg/vaultapi/listop.go` threads the assignee filter into the goal list like topics
- fix: Clicking a flag (or any other board write) no longer reverts until the next poll — the mutation service now calls `Source.Refresh` (a synchronous vault-api poll, safe alongside the 10s ticker) before publishing the task/goal/topic update frame, so the UI's refetch reads post-write rows; a refresh error is logged and the frame still goes out

## v0.113.1

- fix: **the board's vault-api read path carries a goal's and a topic's `phase` through to the list item, so the Goals and Topics views group cards into phase columns instead of piling every card into `—`.** `pkg/vaultapi/listop.go`'s `goals()`/`topics()` mapped vault-api rows onto `ops.TaskListItem` without a `Phase` (the code assumed vault-api served none), and the `Goal`/`Topic` client structs had no `phase` key to decode. Both now carry it, on the same terms as the task list, so `pkg/board/goals.go`'s `Phase: strPtr(item.Phase)` receives a value.

## v0.113.0

- feat: Read the board from the local vault-api instead of a page index of vault-ui's own — tasks, goals and topics come from vault-api's list endpoints, a 10s poll replaces the in-process fsnotify watcher (a poll that sees new content broadcasts a `source_changed` frame, so an open board refreshes without a reload), `pkg/pageindex`, `pkg/statuscache`, the `ops.NewWatchOperation` wiring and the dead `pkg/watcher` package are deleted, and a `vault-api unavailable` banner shows while the source's last poll failed (the board keeps its last-known rows); goal cards lose their assignee until vault-api's goal projection carries one, so the goals assignee filter matches nothing

## v0.112.6

- fix: The `↗` jump control now renders on live goal and topic cards, not only task cards — `GoalResponse` and `TopicResponse` carry `jump_pane` resolved once per list build (the same batch `ResolveAll` the task path uses), `POST /api/goals/{id}/jump` and `POST /api/topics/{id}/jump` activate the pane through the shared server-side jump credential, and `jumpToPane` routes by kind with the topic cache's vault-qualified key; a live topic card also gains the `● Live·<location>` label goals and tasks already carry, since `TopicResponse` now emits `location`

## v0.112.5

- fix: Approving a task from the board no longer demotes an active row — a todo→planning drag writes `phase: planning` plus `approved_by`/`approved_at`, promotes only a legacy `todo`/`backlog` status to `next` (the spec-035 ready-to-start contract), and leaves every other status byte-identical, so an `in_progress` row stays active instead of being demoted to `next`; `vault-cli task approve` stopped rewriting status itself in v0.167.1

## v0.112.4

- fix: A completed or aborted card no longer offers **Resume** or **Live** — the terminal gate now sits first in `sessionButtonHtml`, so a closed row renders the **Done** chip only and never a session control, even when it still carries a `claude_session_id`; open cards are unchanged

## v0.112.3

- fix: A completed card with no recorded session no longer offers **Start** (which read as "begin this work" on delivered work) — the shared session button now renders a **Done** chip for a terminal card with no session, across tasks, goals and topics; a terminal card that still carries a session id keeps **Resume** (many completed goals do), and only the sessionless ones previously showed Start

## v0.112.2

- fix: Sort topics by priority (then id) in the default board view, matching goals — the default sort's topic branch sorted by title under a stale assumption that topics carry no priority, while the backend emits `Priority` and the card renders the P-chip, so the view now orders P1 first and flagged topics still sort above all

## v0.112.1

- perf: Cut the board snapshot rebuild and copy churn that drove GC CPU — `taskSnapshotRows` now returns the store's published per-vault row slices instead of concatenating every row of every selected vault on every body-cache miss (the board's largest per-request allocation), a page with no held row is derived from the page the index already holds and spliced in instead of re-listing the whole vault, a key whose page revision and session generation move together takes the bounded row patch and then the session refresh instead of a full rebuild, and the assignee sort precomputes its lowercase keys so the comparator allocates nothing; unit tests assert both the spliced and the patched-and-refreshed snapshots equal a full rebuild, and the assignee sort benchmark reports 0 allocs/op

## v0.112.0

- perf: Serve the page index from vault-cli's `pkg/index` (vault-cli bumped to v0.197.0) so no page body is held in RAM or in the on-disk cache — listed pages carry empty `Content`, the board's `open_questions` come from the index's pre-parsed entries, `pkg/pageindex` becomes a thin adapter keeping the prometheus metric names and the store path, and a pre-upgrade cache file holding bodies is discarded on first start with a `store format mismatch` warning; the vault-cli bump also records `flag_set_by: operator` on goal flags (vault-cli now refuses an unattributed goal flag)

## v0.111.0

- feat: Mount Go pprof on the admin listener — `/debug/pprof/` (index, cmdline, profile, symbol, trace) plus the heap, goroutine, allocs, block, mutex and threadcreate profiles are served on the admin port only, never on the public UI listener, so a heap profile can be taken from a running vault-ui to diagnose the large page-index heap; the admin server's write timeout is raised to two minutes so a default 30 second CPU profile or trace completes

## v0.110.0

- feat: Give topic cards Start, Resume and take-over — a topic is the last kind without a session control, so it now gets the same one a goal card has: `POST /api/topics/{topic_id}/run` starts a session through vault-cli's `TopicWorkOnOperation` (already in the pinned dependency, no bump), `POST /api/topics/{topic_id}/take-over` ends a live or in-flight launch and hands back the resume command, `GET /api/topics` carries the page's own `claude_session_id` and the durable `claude_session_started` marker — read from the topic page, since the status cache indexes Themes/Objectives/Goals/Tasks only and never holds a topic's marker — and `CARD_CONFIG.topic.slots.session` turns on — the take-over helpers now switch on the item kind instead of a goal-vs-task boolean, the frontend resolves route family, cache, starting set and the vault-keyed topic cache entry per kind, and the resume command is built from the vault's `claude_script` exactly as a goal's is; the display-only `live` slot is removed, since a live topic now renders the same clickable take-over badge a task or goal does and the second pill only duplicated it; the two topic session routes mark the topics page-index key (the only place a topic's session fields are served from, the status cache not indexing topics) so a launch or a take-over is visible to every client at once instead of after the background rescan, and the cleanup sweep gains a topic pass that clears an orphaned `claude_session_started` from the topic page — a marker no task- or goal-shaped pass could see

## v0.109.2

- docs: record why goal and topic cards are not draggable — `vault-cli` owns their phase, so the reason now sits inline in `CARD_CONFIG` and in `docs/frontend-card-render.md`

## v0.109.1

- test: pin the card-config slot parity across task, goal and topic — a slot added to one kind alone now fails CI instead of drifting silently, and the four deliberate topic-only divergences are pinned with their reasons in `CARD_CONFIG` and `docs/frontend-card-render.md`

## v0.109.0

- feat(ci): add a `check-task-link` gate that fails a PR whose body carries no `Task: <task_identifier>` line

## v0.108.0

- feat: show a card's interactive or headless mode as a pill on the task, goal and topic boards

## v0.107.0

- feat: Run the board scenarios in a real browser — `make e2e` builds the binary, serves it on a free port against a throwaway vault, and drives both scenarios with Playwright, so the release gate `docs/release-process.md` describes is a command instead of a manual walk; the suite lives in `e2e/` outside `precommit` and CI because it needs Chromium and a free `:9090`, while its browser-free half (port reservation, fixture seeding, config writing) runs under `precommit` so a broken harness fails fast. The two scenarios now name `make e2e` as their runner, and the release doc states the real precondition — the live board must be stopped, because the admin port is fixed.

## v0.106.2

- docs: Add the board's first scenarios and the release gate that runs them — `docs/release-process.md` puts the gate at the PR rather than at an install step, because vault-ui is `autoRelease: true` and nothing human sits between merge and tag; `scenarios/001-board-views-and-filters.md` walks the three views, their filters and the URL that encodes them, and `scenarios/002-task-mutations.md` walks run and jump together with what each actually offers — the goal card's ⋮ menu, the assignee filter reaching the Topics view, and the jump control existing only for a live pane. Both are walked by hand in a browser for now: the repo has no browser harness, and building one is the follow-up that retires the manual walk.

## v0.106.1

- fix: Stop a killed session rendering `● Live` for the transcript-recency window — the attention store's read now carries every session id it has seen alongside the live set, and the classifier skips only the recency half of the transcript signal for a session the store has reported not live, so the card falls through to the `ps` cross-check and reads `quiet` instead of staying live for five more minutes. A never-seen session keeps recency, the missing-transcript `indeterminate` return and the `ps` cross-check stay unconditional, and an unreachable store still reads "cannot tell" rather than "dead".

## v0.106.0

- feat: Render the six data slots on the topic card — `CARD_CONFIG.topic` enables `hold`, `assignee`, `priority`, `activityAge`, `blocked` and `jira` while keeping `noteLink`, `flag`, `live` and `detail`, `mapTopicCard` reads each from the topic payload instead of returning a constant (`hold` from `status === 'hold'`, the Jira badge through the same `extractJiraIssue` helper a task card uses), the "+ Assign to me" control is emitted only in the empty-assignee branch and only when `assignCall` is non-null so an unassigned topic shows none, `navigateToBlocker` resolves a topic blocker against the `topicId` dataset, and `pkg/board/jsasset` gains structural tests over the embedded asset
- test: Lock the task and goal card definitions to `pkg/board/testdata/card-vectors-pre-change.json` — `TestTaskAndGoalCardDefinitionsMatchBaseline` asserts each kind's enabled slot set and each mapper's full key-to-source-expression map (naming the entry, mapper and key on divergence), excluding the `topic` entry and `mapTopicCard` because the topic-card change alters both by design
- feat: Serve the six data fields the topic card needs on `GET /api/topics` — `assignee`, `priority`, `activity_date`, `jira`, `blockers` and `blocked` are read from each topic page's own frontmatter and session exactly as a task's are (blockers filtered through the status cache, the activity date from the newer of the page mtime and its transcript), the existing eight keys keep their names and meanings, and an unset value stays `null` rather than a fabricated default; `pkg/board/jsasset` locates named constructs in the embedded `app.js` by parsing structure rather than grepping, and `pkg/board/testdata/card-vectors-pre-change.json` captures the pre-change task and goal card vectors as the non-regression baseline

## v0.105.0

- chore: remove the retired Python backend — the Go binary is the only implementation now, so `src/vault_ui/*.py`, `tests/`, `pyproject.toml`, `uv.lock` and the Go↔Python parity harness are deleted while `src/vault_ui/static/` and its `static_embed.go` stay (the binary embeds them); `make` becomes Go-only (build/format/vet/test/precommit/run), CI runs gofmt + `go vet` + `go test -race` instead of pytest/ruff/mypy, the wheel-release workflow is dropped, and the README plus the launchd, cutover, frontend-render and optimistic-write docs describe the binary instead of `uv tool install`

## v0.104.3

- chore: restate the do-not-merge contract in the gate workflow

## v0.104.2

- fix: session resolver caches transcript titles per file and reads only appended bytes, so the cleanup sweep no longer re-reads every transcript each pass

## v0.104.1

- docs: the two remaining mentions of the retired `manager_session_id` are gone — `pkg/board/goals.go` explained the one-id classification by contrast with a field that no longer exists, and `src/vault_ui/api/models.py` described the superseded harness the same way. Both now name `claude_session_id` alone. Comment-only: no behaviour change, and the SC4 probe over `pkg`/`src` (excluding `_test.go`) now matches nothing.

## v0.104.0

- fix: **the board classifies the one session id a goal or topic page records.** `manager_session_id` is retired — goals and topics write `claude_session_id`, the field the Resume button already keys on — so `pkg/board/goals.go` and `pkg/board/topics.go` classify `item.ClaudeSessionID` instead of combining it with a second id. `strongestSessionState` and `sessionStateRank` go with the combination they served, and `classifyManagerSessionID` becomes `classifySessionID`; it still guards the UUID, so a malformed id reads `indeterminate` rather than being probed and read live. A page that has not been migrated yet reads `none` — the fleet-wide migration is what guarantees every page carries the surviving field.

## v0.103.2

- fix: Make the goal card's assignee badge a filter control — `CARD_CONFIG.goal.assigneeClickable` flips to `true`, so clicking a goal's assignee narrows the board through the same `filterByAssignee` path a task card already uses, closing the last card difference the operator wanted removed (the topic card stays as shipped by the 2026-10-31 decision); `tests/test_card_render_unify.py` pins the flag for all three kinds and `tests/test_card_parity.py` asserts the rendered badge carries the `clickable` class and the `filterByAssignee` handler on both a task and a goal card, then clicks a goal badge and asserts the board narrows and the toolbar label follows — `loadGoals` now refreshes the assignee dropdown and label the way `loadTasks` always has, so the header no longer reads "All" over a filtered board.

## v0.103.1

- fix: Filter the topic board by assignee in the browser — `GET /api/topics` has no `assignee` parameter and no topic carries the field, so `renderBoard` applies `matchesAssigneeSelection` on the same client-side path as the status filter, where an empty selection matches everything and the empty-string "unassigned" token matches an item without an assignee exactly as the server treats a missing value; the toolbar control now narrows the topic board instead of only changing its own label, and a static guard in `tests/test_card_render_unify.py` covers the wiring because the Playwright parity suite is marked `integration` and `pyproject.toml` deselects it.

## v0.103.0

- refactor: Collapse the three board renderers and three card builders into one config-driven unified card template and one board renderer, with each kind contributing only a `CARD_CONFIG` entry and a data mapper, so the topic board gains the shared status filter, the flag-first sort and the active → upcoming → hold bucketing it never had while keeping only the affordances its API supports (flag, open note, detail and a display-only live indicator), task and goal cards are unchanged, and the `app.js` cache-bust token is bumped so already-open boards fetch the new script.

## v0.102.1

- refactor: Render all three boards through one `renderBoard(kind, items)` in `src/vault_ui/static/app.js`, with `renderTasks()`, `renderGoals()` and `renderTopics()` reduced to a single delegation call each — the renderer clears the columns, applies the kind's `statusFilter` and `fallbackColumn` from `CARD_CONFIG`, sorts through `sortBoardItems`, and buckets active → upcoming → hold with `recently_completed` pinned to the bottom of Done; the topic kind gains a `defaultSortCompare` branch (title, then id) so it inherits the flag-first sort pipeline and the hold/upcoming ordering the other two boards already had, and the inline `localeCompare` sort in `renderTopics()` is gone.

## v0.102.0

- feat: Apply the "Live session" toolbar filter to the Goals and Topics views as well as Tasks — `GET /api/goals` and `GET /api/topics` now accept the same `session_live` query parameter the task endpoint already accepted, and both loaders send it, so one control filters all three boards instead of only Tasks.

## v0.101.2

- fix: Badge a task card from the task page's own `jira:` frontmatter instead of guessing the ticket from the card title — `GET /api/tasks` now carries a Go-only `jira` field (the value verbatim, `null` when the page has none), read off the same single per-vault `ListPages` snapshot that already serves `open_questions` and recomputed on the incremental row patch, so a task carrying `jira: BRO-22339` under a title naming a different ticket badges the right issue and a task whose title carries no key can still show one; the card's heading stays title-derived, and the parity harness strips `jira` from both sides like the other Go-only fields.

## v0.101.1

- docs: Pin the cutover regression guard's baseline to `v0.100.0` — § 6 claimed `v0.82.0` printed nothing, but that tag stopped being a fixed point as soon as later frontend work merged on top of it. The baseline is now defined as the release at which parity was last re-established, the triage for a non-empty diff is written down beside the command, and the rule for moving it forward requires a fresh `make parity` first.

## v0.101.0

- fix: Stop the topic card rendering a status badge that contradicts its phase column, and surface topic liveness — the card's column is its `phase`, while the badge printed the different `status` axis, so a page carrying `phase: todo` + `status: in_progress` sat in TODO while its subtitle said `in_progress`; the badge is gone (task and goal cards render none for the same reason) and the topic's own status stays visible in the detail modal and still drives the status filter. `GET /api/topics` now carries `session_state` (always emitted, null when the page records no `manager_session_id`), classified through the shared `classifyManagerSessionID` helper, and a topic card renders a display-only `topic-live-badge` when and only when it is `live` — no take-over control, no `onclick`/`role`/`tabindex`, and its own CSS class so it cannot inherit `.live-badge`'s pointer and hover affordances.

## v0.100.0

- feat: Gate the card's jump control on pane availability instead of live session state — `GET /api/tasks` carries a Go-only `jump_pane` again, resolved once per snapshot build (and once per session-generation refresh) through a new batch `pane.Resolver.ResolveAll` that reads the registry and runs a single `wezterm cli list` for the whole live set rather than one shell-out per session; a live card whose session has no WezTerm pane (a headless worker) now renders the Live badge with no jump control, so the operator no longer clicks into a guaranteed `409 no pane resolves for this session`, while the click path keeps resolving fresh so a recycled pane id cannot jump to the wrong tab. `/api/goals` still carries no pane-bearing key, and the parity harness keeps stripping `jump_pane` from both sides because the two backends resolve it differently.

## v0.99.1

- fix: Hide the "—" column on the Goals and Topics boards while it holds no cards — the lane exists only for pages that carry no `phase`, so once a vault's goals and topics all have one it rendered as a permanently empty sixth column. `syncUnknownColumn()` toggles a `hidden` class (new `.kanban-column.hidden` rule) at the end of `renderGoals()`, `renderTopics()` and `renderColumnHeaders()`, and from `removeGoalCard()` — the one path that drops a card without re-rendering, so a websocket `deleted` frame cannot leave the lane visible-but-empty — so the lane still appears the moment a card lands in it. The Tasks view is unchanged — it never builds the column.

## v0.99.0

- feat: Carry the "picked for today" flag on goal and topic cards, not just tasks — the flag path is now one `kind`-parameterized mutation (`UpdateFlag`) behind a shared `PATCH /api/{tasks,goals,topics}/{id}/flag` handler, writing through the kind's own frontmatter operations with a single set call and a single clear call in the write body; `GoalResponse` and `TopicResponse` gained the `flag` field (always emitted, no `omitempty`), `pkg/board/goals.go` and `pkg/board/topics.go` map `item.Flag` from the row they already read, and a new `topicWritten` side-effect publishes a `topic_updated` frame so a topic card refreshes after its write. In the UI one `flagButtonHtml(kind, item)` helper is called by all three card builders and `toggleFlag` derives its route and optimistic cache from `kind`, so the control no longer hardcodes `/api/tasks`. The task flag behaves exactly as before.

## v0.98.1
- chore: bump Go toolchain directive to 1.27.3

## v0.98.0

- feat: Group goals and topics by phase, exactly as tasks are — `GoalResponse` and `TopicResponse` now carry `phase` (read from the page's own frontmatter, null when it carries none), and the board no longer groups by status at all: `currentGroupBy` is gone, `setView()` and `parseURLParams()` no longer derive a grouping, and `renderGoals()` / `renderTopics()` bucket on `displayPhase(...)` like `renderTasks()`. A goal or topic with no phase lands in the "—" column instead of being guessed into a workflow stage, so the 21-of-313 phased goals and 2-of-18 phased topics in private-personal sit in their own columns while the rest stay visibly unphased. The superseded Python backend's response models carry the same field, so its integration harness renders the same board. Goal cards are no longer draggable: their column is now a phase the board does not write (`vault-cli goal approve` owns todo → planning), and status changes stay on the card menu.

## v0.97.3

- fix: Classify a goal card against both session ids its page records, so a goal armed by a live manager session no longer offers Resume — `goalResponse` now classifies `claude_session_id` and `manager_session_id` independently and combines the outcomes strongest-first (`live` > `indeterminate` > `quiet` > `none`); a malformed manager id reads `indeterminate` rather than being probed, and `location` comes from the first live id in the fixed order own-then-manager with no fall-through when that id has no store location. The four-outcome contract, task-card classification and the goal's starting marker and activity date are unchanged.

## v0.97.2

- fix: Gate the session-snapshot refresh on demand so an idle board spawns no `ps` child — the refresh loop keeps its 60 s cadence ceiling but skips a tick when the snapshot has not been read since the previous refresh, so a board serving no requests spawns no `ps -axww -o args=` process and does no refresh work, while a board being read stays current at the same cadence; the demand gate lives inside the concrete snapshot type, the `Snapshot` interface and the liveness classification contract are unchanged, and no request path spawns a process.

## v0.97.1

- fix: Drop the per-request row copy on the served task-list path — `ListTasksBody` read the snapshot for the query's selected vaults and discarded the concatenated rows before consulting the body cache, copying every row of every selected vault on every request, hit or miss; the read itself is load-bearing, because a vault's published-rows signal advances only when a read publishes rows and a cache hit makes no other read, so it is kept and driven per selected vault with each vault's rows dropped rather than concatenated. `taskSnapshotRows` is unchanged and still serves the body cache's clock-boundary seam on a miss. On the 2,500-item bench fixture a warm `ListTasksBody` falls from 196,337 ns/op and 1,328,394 B/op to ~320 ns/op and 177 B/op; no response bytes change.

## v0.97.0

- feat: Instrument the task-list rebuild path so the board can say which rebuild ran and why — `pkg/board` gains `vault_ui_board_task_snapshot_rebuilds_total{kind}` (`full`, `patch`, `refresh`) and `vault_ui_board_task_snapshot_full_rebuilds_total{reason}` (`cold_key`, `both_moved`, `patch_not_wired`, `changed_set_unbounded`, `new_page_no_held_row`, `patch_page_not_listed`), with every full rebuild attributed to its cause including the two in-patch fallback sites (`patchTaskRows` records its own kind, so a patch that fell back is counted as a full rebuild and never as a patch); `pkg/pageindex` gains `vault_ui_page_index_changed_pages_unbounded_total{reason}` (`unknown_key`, `revision_ahead`, `window_not_retained`, `forced_reload`, `first_publication`, `folder_mark_explicit` and the four `folder_mark_widened_*` sub-causes), so a refused bound reports exactly one reason — the earliest unbounded advance in the window — and a folder-level mark a write route issued outright is told apart from a `MarkFileDirty` widening; every series is pre-initialised at boot and incremented once per rebuild off the request path, and no behaviour changes.

## v0.96.1

- fix: Discard a held `GET /api/tasks` body only when the content it was rendered from actually changes — the task-list store now advances a key's published-rows signal only when that key's rebuild produces rows that differ from the rows it last published, and the body cache gates on the published-rows signals of the vaults its query selects instead of one process-wide rebuild counter, so an identical-row rebuild or a session refresh that reclassifies nothing no longer drops a correct body and a change in a vault a query does not select no longer invalidates it; the number of held bodies is capped with least-recently-used eviction, replacing the incidental bound the blanket generation drop provided.

## v0.96.0

- feat: Show the live session's location on the board's live badge (`● Live·local`), so an operator scanning the wall can tell a local session from a cluster/pod one without opening anything — the attention store's session-heartbeat read decodes the `location` it already carries (`heartbeat.LiveSessions` replaces `LiveSessionIDs`), `pkg/sessionstate` holds the id/location pairs in memory (`State.Sessions`/`Replace`), `pkg/sessionsnapshot` publishes them through `RegistryLocation`, and `pkg/board` carries the location through the precomputed task-snapshot row and the goal response onto a new nullable `location` field on both `GET /api/tasks` and `GET /api/goals`; a live session the store reports no location for — and a session classified live by transcript recency or a live resume process rather than by the store — keeps the plain `● Live` with no dangling separator, non-live cards are untouched, and the badge keeps its take-over affordance.

## v0.95.0

- feat: Cache the `GET /api/tasks` response body in the board — the board builds one body per (task-list snapshot generation, query) and holds both the identity JSON and its gzip form, so a request whose query matches a held entry is served the stored bytes with no row walk, no projection and no marshal instead of re-walking the published rows and re-marshalling the ~2.3 MB body on every warm read; an entry is dropped when a snapshot rebuild moves the generation or the clock crosses the next instant at which `upcoming`, `recently_completed` or the recently-completed phase override can change, derived from the request's `now` and `upcoming_hours` rather than a timer; the gzip form is served with `Content-Encoding: gzip` when the client negotiates gzip and every task-list response carries `Vary: Accept-Encoding`, while the decoded JSON is byte-identical to what the board produced before.

## v0.94.0

- fix: Invalidate the changed item in the status cache from the watcher handler (`watchrefresh.NewHandler` now takes the cache; `factory.CreateWatcher` and `main.go` thread the existing cache through), so the Tasks board's blocked-by badge no longer keeps a stale blocker status after the blocker is completed outside the board via the vault CLI — the chip clears without a restart.

## v0.93.1

- fix: Wire the five-minute cleanup sweep into the running service (`factory.CreateCleanupSweep` runs the startup orphan reconciliation once — after the status cache it reads has loaded — then `RunLoop` until shutdown), so stale session ids are cleared, orphaned starting markers expire, resurrected markers are re-cleared and an empty session id is re-bound again instead of the cards offering Start for work already running; the sweep reads the marker from the status cache at startup reconciliation (the vault-cli list never emitted it, so that pass cleared nothing) and its clock is now read at each consumer rather than frozen at construction, so a marker written after startup can still pass the TTL.
- fix: Close the cleanup sweep's marker race — every clear site re-checks the launch registry after its awaited vault write and restores `claude_session_started` when the record is IN_FLIGHT, so a relaunch that begins during the await no longer has its fresh marker erased (the registry said "running" while the file said nothing, and the card rendered Start on a running turn); a FINISHED record is never restored, and the startup reconciliation skips its `Finish` when it restored, so the relaunch is not immediately marked done.

## v0.93.0

- feat: Start and Open honour the task/goal `launcher:` frontmatter via vault-cli `ops.ResolveTaskLauncher` (vault-cli bumped to v0.167.0); new `GET /api/tasks/{task_id}/resume-command`

## v0.92.1

- docs: Scope the page-index rescan's K-proportional claim to the fingerprint set, and correct the 029 spec's AC8 and AC10 evidence checks

## v0.92.0

- feat: Decide a card's Live/Resume from the attention-controller's session-heartbeat endpoint instead of the harness session registry under `~/.claude/sessions`, so vault-ui's liveness signal comes from the same store every other reader uses — that directory only sees sessions started on this host, while the store also carries the heartbeats a cluster session posts, and it computes the liveness window itself (`live`) rather than leaving each reader to recompute it from `age_seconds`; the classification contract is unchanged (the four outcomes, the signal order, the five-minute window, the `ps` cross-check as signal #4), only the source moves. `pkg/heartbeat` is the new client (`GET /api/1.0/session-heartbeat`, base URL from `ATTENTION_STORE_URL`, default `http://localhost:18080`); `pkg/sessionstate` polls it on the existing rescan interval and pushes the same two refresh frames per change, replacing the directory watch it used to run; `pkg/sessionsnapshot`, `pkg/board` and `pkg/session` carry the ids through unchanged apart from one addition — an unreachable store is "cannot tell", never "nothing is live", so the read reports whether the store answered and a session that would otherwise read `quiet` reads `indeterminate` instead, because a Resume must never be offered for a session the store might have listed live; a 404 from the single-session form is the opposite case and stays "never posted", so it is not live. The pane resolver deliberately keeps reading the registry directory: it needs the session's NAME to match a WezTerm pane title and the store carries no name, which is an identity lookup and not a liveness decision.
- fix: Read the superseded Python backend's liveness signal from the same attention store, so the rollback window's board agrees with the Go one — `activity.read_registry_session_ids` becomes `activity.read_live_session_ids`, returning `(ids, known)` with `known=False` when the store could not be reached, and `classify_session_state` reads that flag as `indeterminate` rather than `quiet` for the same reason; the request path in `api/tasks.py` reads the store once per request and threads the flag down.

## v0.91.0

- fix: Recompute the cross-row `blockers`/`blocked` of every task row whose `BlockedBy` names a page a row patch re-derived, and recompute the session-started marker for the changed row, so completing a blocking task clears its dependents' badges on the next `GET /api/tasks` and a cleared marker stops being republished — the patch re-derived only the changed page's own row, but `blockers`/`blocked` are derived from the status cache across rows and the marker from the launch registry and the status cache, so a per-file write mark left dependents showing as blocked and a `ClearTaskSession` marker live until the next session refresh; the added walk reads only the `BlockedBy` lists the held rows already carry and re-runs the same in-memory cache lookups, so the patch still performs no vault list, no page scan and no process spawn.

- feat: Re-derive only the task rows whose pages changed when a write mark or a single-file watcher read moves a key's page revision, so a UI write is visible to the next `GET /api/tasks` without a vault-wide rebuild — `taskSnapshotStore` gains a third rebuild kind beside the full build and the session-only refresh that splices the changed rows into a copy of the published list and swaps it in atomically; the patch reads the pages the index already holds — its one page-index read resolving any pending write mark — reuses the session-derived fields of the rows already published, and does no vault list, no vault-wide page scan and no process spawn; a key whose page revision and session generation both moved, a folder-level mark (the eight synchronous sites keep theirs) and a page with no row already published all still rebuild in full.

## v0.90.1

- fix: Make a page-index stat-diff allocate only what changed — an unchanged rescan pass now publishes nothing and leaves the key's published snapshot and recorded fingerprint set exactly in place, so it allocates no per-page structure beyond the one directory listing it performs to detect change, while a pass that finds K changed, added or removed files updates the recorded fingerprints in place and allocates in proportion to K instead of copying the whole folder's fingerprint set and rebuilding the published pages slice on every 50 s pass.

## v0.90.0

- feat: `pageindex.PageIndex` gains `ChangedPagesSince(key, revision)`, which reports the pages a key's revision move can be attributed to — the names a publication re-read and the names it dropped — and answers `ok == false` for a folder-level mark, a forced reload, an unknown key, or a revision the key has since advanced past, so a caller that already holds a snapshot can bound which pages moved instead of assuming the whole folder did.
- fix: Record a key's first page-index publication as unbounded whatever the path it was reached by, so `ChangedPagesSince(key, 0)` answers `ok == false` after a store-backed hydrate publishes its whole snapshot instead of naming only the files the hydrate re-read against its stored baseline — the pages it carried forward from the store are part of that first snapshot and were never in the reported set; the cold path already refused a bound for the identical first publication, so the two paths now agree, and `ok` keeps its contract of being false whenever the key cannot bound the set.

## v0.89.1

- test: Redirect both the user-cache environment variables in the page-index store spec that opens the default store, so the spec no longer assumes Linux's `XDG_CACHE_HOME` redirect and stops failing `make precommit` on darwin, where `os.UserCacheDir()` reads `HOME` and the spec compared the store path against the temp directory it had set; the expected path now comes from a fresh `os.UserCacheDir()` call taken after the redirect.

## v0.89.0

- feat: Persist the board's parsed page index on local disk at a fixed user-cache path (`<user cache directory>/vault-ui/page-index.bolt`), so a restart loads it and re-checks each file's size and timestamps, re-parsing only the files that actually changed instead of every indexed file — the on-disk copy is a cache that is discarded on any mismatch (missing, empty, damaged, unreadable, or written under a different store format or vault-cli parser version) and never changes what the board serves; the store is opened with the process-wide index at startup, written through on each publication in one transaction off the read path, and adds no configuration surface.

## v0.88.0

- feat: Serve `GET /api/assignees` from the precomputed task-list snapshot that `GET /api/tasks` already reads, so an assignees request no longer walks the vault per selected vault — it projects the distinct assignee names and the unassigned flag from the rows the task-list store has already published, so whichever endpoint is asked first pays for the build and the other reuses it, a write or watcher event that makes `/api/tasks` rebuild makes `/api/assignees` see the new rows too, and a slow vault read is bounded by the store's existing `snapshotBuildTimeout`; the response JSON is unchanged, and a failed rebuild with a snapshot already published now serves the previous rows with a 200 instead of the vault walk's 500, inheriting `/api/tasks`'s stale-on-error contract.

## v0.87.3

- fix: Resolve a session transcript through one listing of the projects root instead of a `filepath.Glob` per session — the glob re-reads that root, and every project directory under it, on every call, so a board resolving hundreds of sessions paid for the same listing hundreds of times per refresh; a 90 s CPU profile of the deployed board measured `path/filepath.Glob` at **5.63 s of 6.95 s total samples (81 %)**, its only caller `activity.TranscriptMtime`, which is the per-tick cost that held board CPU above the 5 % bar in this task's AC3 probe; `pkg/sessionsnapshot` now builds an `activity.TranscriptIndex` once per refresh epoch and resolves each session with a map hit and a single stat, `projectDir` is still checked first, and the index keeps `Glob`'s sorted first-match order so a session present in two project directories resolves to the same file it did before; the index is dropped with the epoch rather than cached long-term, so a transcript that appears or disappears is picked up at the next listing instead of being kept alive by a stale entry; `CreateSessionSnapshot` no longer injects `Probe: activity.TranscriptMtime`, because a non-nil probe takes precedence over the index and injecting one would leave the whole change dead code on the deployed board — the factory is where the fix is reached from, and the first version of this change missed it; the listing also reports whether it completed, and an incomplete one is never cached — a request cancelled mid-listing would otherwise truncate the listing for every session sharing the epoch, which is reachable because `/api/goals` passes a cancellable per-request context straight down to the probe while `/api/tasks` detaches cancellation, and the snapshot is process-wide so one disconnect would degrade both endpoints.

## v0.87.2

- refactor: Read the page index's single page files through vault-cli's `storage.PageStorage.ReadPage` instead of a local re-implementation, so one parse path and one symlink-out-of-vault guard serve both the index and vault-cli's folder listing; the per-file fingerprint the stat-diff uses is still taken here before the read.

## v0.87.1

- fix: Re-derive only the session-dependent fields when the session snapshot refreshes, instead of rebuilding every task row from the vault — the task-list store invalidated its whole published list on either of its two input axes, so a session-generation move (once per 60 s `SessionRefreshInterval`) re-listed the vault and re-parsed every page's Open Questions section even though neither can move with a session snapshot (measured on the deployed board: ~26 % CPU sustained across a 42 s window, a full ~800-row rebuild per minute on an idle vault, which is what kept board CPU above the 5 % bar in 2–3 of every 6 ten-second windows); a generation-only move now recomputes the classified session state, the activity date and the session-started marker against the rows already held and publishes a new slice, while a page-index revision move still rebuilds from the vault, so the board keeps its freshness guarantee — `session.ClassifySessionState` reads `live` while a transcript is inside the five-minute window, so the session state is time-dependent and must keep being re-derived on the 60 s tick — and drops the per-row page work nothing invalidated.

## v0.87.0

- feat: Read the board's session-derived fields from a new process-wide `pkg/sessionsnapshot.Snapshot` refreshed on a fixed `SessionRefreshInterval` of 60 s, so no `/api/tasks` or `/api/goals` request spawns `ps` or probes a session transcript more than once per refresh — the registry ids come from the existing session-state store and the `--resume`/`--session-id` ids from one `ps -axww` scan per refresh, the transcript probe is cached per `(session, projectDir, projectsRoot)` with the instant it was probed so a cached verdict never outlives its refresh window and a nil result (an absent transcript) is cached too, a failed refresh logs the interval and the cause at error level and keeps serving the previous values until the next tick retries, and `board.Deps` gains a `Sessions` probe seam while `activity.ComputeActivityDateWith` and `session.ClassifyParams.TranscriptMtime` let the board pass the cached probe through to the unchanged classification contract.
- fix: Assert the deferred task's served values instead of its absence in the synchronous execute-command invalidation spec, so the assertion stops flipping with the wall clock — `defer-task` writes a date-only "tomorrow" that `parseDeferDate` reads as midnight UTC, so the deferred task falls inside the default 8h upcoming window (and is therefore listed, flagged `upcoming`) only before 16:00 UTC, which made `pkg/factory`'s suite fail every evening and left `make precommit` red on master across v0.84.0 and v0.84.1; the spec now reads with a one-week `upcoming_hours` window and asserts the row's `defer_date` and `upcoming` flag, which hold at any hour, while the mark and per-file re-read assertions are unchanged.
- feat: Serve `GET /api/tasks` from a precomputed, atomically published task-list snapshot rebuilt only when its inputs change (a page-index revision move or a session refresh), so a warm request does no vault read, no transcript probe and no `ps` spawn — the board keeps one immutable row list per page-index key, a cold read shares a single build, a failed rebuild keeps serving the previous list and retries on the next dirty read, and the session-derived fields (`session_state` and the activity date) refresh on the ≥ 60 s `SessionRefreshInterval` instead of the page-index bounds; the JSON contract, the frame-ordering contract and the write-visibility guarantee are unchanged.

## v0.86.0

- feat: Carry the approve modal's answers through the board's todo → planning phase route — `UpdatePhaseRequest` gains an optional Go-only `answers` array of `{index, answer}` pairs and `OpSet` gains `Answer ops.TaskAnswerOperation`, and `approveTask` records them through `set.Answer.Execute` **before** `set.Approve.Execute`, so a failed approval leaves the task at `todo` with its answers recorded (the operation replaces an answer rather than duplicating it, so dragging again converges) instead of approved with its questions unanswered; the handler refuses a malformed answer — a non-positive or repeated index, an empty answer, or one containing a line break, the ` → **` delimiter or `**` — with the FastAPI 422 shape before the request is accepted, and `approveOwnerGuard` refuses with 400 any request carrying answers that only the todo → planning move can record (any non-`planning` phase, and a `planning` request against a task not at `todo`), while an empty or absent `answers` keeps today's behaviour exactly; `README.md` documents the new key and `docs/optimistic-writes.md` records both new request-path checks.
- feat: Open an approve modal when a task card is dragged from Todo into Planning — the modal reuses the Abort modal's styling, renders one labelled field per item in the task's `Open Questions` section (and none at all for a task without one), and sends the filled answers with the same phase request; Cancel returns before any request is sent, so the task file stays byte-identical.

## v0.85.0

- feat: Route the board's todo → planning phase move through vault-cli's approval command — `UpdateTaskPhase` reads the task's current phase and, when a `planning` request names a task waiting at `todo`, calls `set.Approve.Execute` instead of writing `phase` and `status` itself, so the move records `phase: planning`, `status: next`, `approved_by` and `approved_at` in the one write the Start button already uses (writing `in_progress` there would have removed a freshly approved row from the manager sweep's ready-to-start bucket), while a request-path owner check answers 400 for an ownerless todo task before the request is accepted and every other transition keeps the existing `FrontmatterSet` path; `TaskResponse` gains a Go-only `open_questions` field carrying the task's `Open Questions` section items (parsed by vault-cli's `storage.ParseOpenQuestions` from one `PageIndex.ListPages` per vault, answered items included, `[]` rather than `null` when absent) for a UI to ask for answers to whatever a task is waiting on, `board.Deps` gains the `PageIndex`, `github.com/bborbe/vault-cli` is bumped to v0.163.0 (whose widened `storage.PageStorage` the new `pageindex.PageIndex.ReadPage` satisfies: it serves a page from the in-memory snapshot and otherwise falls through to the `PageReader` seam with `name+".md"`, failing rather than skipping a missing page), `scripts/parity/parity.sh`'s `normalize()` deletes `open_questions` from both sides as it already does `jump_pane`, and `README.md` documents the new field.
- fix: Stop the board's Open Questions scan as soon as the request is cancelled, rather than parsing every remaining page and logging a warning for each — a cancelled board read now returns the partial map instead of walking the rest of the vault.

## v0.84.2

- chore: Skip counterfeiter-generated `mocks/` in the PR reviewer's size gate, so machine-written fakes stop counting toward the park threshold — 50 of the 58 sibling repos already exclude them.

## v0.84.1

- fix: Run WezTerm by its absolute app-bundle path when the pane resolver lists panes, so a jump finds the session's pane when the board runs under launchd — Go's exec looks a bare `wezterm` up on the board's own PATH, which launchd leaves without the bundle dir, so prepending the bundle to the child's PATH alone never found the binary and every jump from the deployed board answered 409 "no pane resolves for this session".

## v0.84.0

- feat: Turn the page index's folder-level work into stat-diff work — `PageIndex.Refresh` and the rescan loop list each folder, compare every file's size, modification-time and status-change-time fingerprint with the one recorded at its last read, and re-read only the files that changed, appeared or disappeared, so a rescan of an unchanged folder reads nothing, keeps the identical snapshot slice and warns about an unchanged unparsable file once instead of on every pass (the status-change time still catches a rewrite whose size and modification time were restored); `MarkDirty` now marks a folder stale whose next read resolves by that same stat-diff rather than a full re-read, the new `MarkFileDirty(key, id)` marks a single file when vault-cli's lookup could only have written that exact file (the id stripped of its `[[`/`]]` wrapper, a plain base name with no path separator and no `..`, a byte-for-byte match in the current snapshot and an existing `<name>.md`) and otherwise widens to a folder-level mark, a per-file mark makes the next list read re-read exactly those files and blocks every concurrent reader until it has while `RefreshFile` events and `Refresh` rescans never block a reader, and `MarkAllDirty` is replaced by `ForceReload` — the only path that ignores fingerprints, behind `POST /api/cache/reload`, so the next read of every key re-reads every file; `pkg/pageindex/equivalence_test.go` now walks a create/modify/delete/rename sequence including a symlink target rewritten with no event through per-file updates and stat-diffs, asserting the snapshot `reflect.DeepEqual`s vault-cli's own `storage.PageStorage.ListPages` after every step.
- refactor: Read the page index's pages one file at a time through new injectable `pageindex.PageReader` and `pageindex.DirectoryLister` seams composed from vault-cli's exported `storage.ParseFrontmatterMap` and `domain.NewPage`, recording a size/modification-time/status-change-time fingerprint per file (platform stat fields, linux and darwin) that follows symlinks; the cold build now lists the folder and reads each entry through those seams instead of calling a folder-wide `storage.PageStorage`, still skipping a symlink out of the vault, a file without frontmatter and a file with invalid YAML with the same capped per-file warnings as vault-cli, and a new `pkg/pageindex/equivalence_test.go` proves the built snapshot `reflect.DeepEqual`s vault-cli's own `storage.PageStorage.ListPages` over a fixture holding awkward files (bare wikilink, no frontmatter, invalid YAML, non-markdown file, subdirectory, outside symlink, broken symlink, inside symlink, non-ASCII filename).
- feat: Update the page index one file at a time through a new `pageindex.PageIndex.RefreshFile(ctx, key, filename)`, which re-reads exactly one file and splices its page into a new copy-on-write snapshot at its filename-ordered position — the untouched pages keep the previous snapshot's pointers, a published snapshot is never mutated, and the file's current on-disk state decides the outcome (present and readable inserts or replaces, absent or unreadable removes) rather than the caller's reason for calling; every single-file read takes a per-index sequence at its start, so the most recently started read of a file wins and a read an older one already superseded is discarded, while reads of different files never drop each other's results, a `ListPages` on the key is never blocked by a file read, and the folder build merges its per-file reads into the snapshot in one pass so it never publishes a page a later-started read has replaced; a new `vault_ui_page_index_files_read_total{reason}` counter counts single-file reads with `reason` in `build`, `event`, `write`, `rescan` and `reload`, of which `build` (the folder build) and `event` (`RefreshFile`) are incremented today.
- feat: Update the board's page index per-file end to end — `pkg/watchrefresh` hands each task/goal watcher event's own file to the new `PageIndex.RefreshFile` (falling back to the folder stat-diff when the event's path is not a single plain filename directly inside the key's folder) and still broadcasts the event's frame only after a snapshot containing a read that started after that event has been published, while `pkg/mutations` applies the spec's write-mark table: the three queued post-write callbacks (task publishing, goal publishing, task session silent) mark only the written item's own file through the new `IndexInvalidator.MarkFileDirty` — which the index widens to a folder-level mark whenever the id does not name an existing file byte-for-byte, so vault-cli's case-insensitive substring fallback is still picked up — and the eight synchronous sites (`Run*`, `TakeOver*` and both `execute-command` routes) keep their folder-level marks of the vault's tasks and goals keys, so a queued single-item write costs one file read instead of a folder rebuild; `docs/page-index.md` gains an `Incremental updates` section and rewrites its staleness and frame-ordering rules for the stat-diff rescan, per-file write marks and the forced `POST /api/cache/reload`, and `docs/optimistic-writes.md` records the per-file frame timing.

## v0.83.1

- fix: Consume the board's own write's watcher echo once per item instead of suppressing watcher frames for a fixed 3 s window, so an echo arriving later than 3 s (~3.9 s observed on v0.83.0) no longer triggers an extra refetch; the next frame for the item is dispatched normally, and the expectation lapses after a 30 s ceiling when no echo arrives.

## v0.83.0

- feat: Apply the board's frontmatter writes optimistically through an in-memory per-vault queue (`pkg/queue`): the nine frontmatter-writing routes (task phase/status/flag/assign-to-me/session set/session clear, goal status/assign-to-me/session clear) validate synchronously, enqueue one write and answer 202 with today's body; each vault's consumer applies its writes one at a time in submission order without blocking other vaults, and only after the file is written invalidates the status cache, marks the page index dirty and publishes the `task_updated`/`goal_updated` frame; a failed write publishes a new `write_failed` frame (`task_id`, `item_kind`, `vault`, `reason`) and nothing else. The process-spawning, jump and reload routes are unchanged.

## v0.82.0

- feat: Keep the board's live-session state current from harness session-registry file events in a new `pkg/sessionstate` package — the registry ids are read once at startup, re-read on every fsnotify event under `~/.claude/sessions`, and re-read every `DefaultRescanInterval` (60 s) as the safety net for a missed event — so the Live badge and the jump control's availability follow file events instead of a timer; a real change pushes the existing watcher frame (two per configured vault, `task` and `goal`) to connected browsers so an idle board updates in under a second instead of waiting for its 60 s poll, `sessionSignals` reads the ids from that state instead of opening the registry directory per request while the per-request `ps` scan stays on the request path, and a failing or panicking event source is logged at `glog.V(2)` and swallowed so the rescan keeps the state current and the board keeps serving; `factory.CreateSessionStateWatcher` wires it into `main.go` and `docs/pane-resolution.md` records when a pane is resolved and how fresh session state is.
- feat: Resolve a live Claude session's WezTerm pane in Go in a new `pkg/pane.Resolver`, which reads the harness session registry's current name for the session (`~/.claude/sessions/<pid>.json`) and matches it against the `wezterm cli list --format json` pane titles after stripping each side's leading status glyph, replacing the `python3 who-needs-me.py --pane-for <sid8>` shell-out and deleting `pane.ResolvePaneID` and `pane.WhoNeedsMePath`; the process boundary is an injected `ExecFunc` so no test spawns a subprocess, and an ambiguous, missing or unparsable match answers "no pane" rather than guessing. `factory.CreatePaneResolver` wires it into both the jump route and the pane refresher, so the seam's `Resolve(ctx, sessionID) (string, bool)` shape is unchanged for `pkg/board`, `pkg/panecache` and `pkg/mutations`.
- refactor: Delete `pkg/panecache` and the three-second background pane refresher, removing the ~95 % CPU burn it caused and with it every Go-to-Python shell-out; `factory.CreatePaneCache`, `factory.CreatePaneRefresher` and `liveSessionIDs` are gone, and `CreateAPIHandler` now takes a `mutations.PaneResolver` in place of the pane cache and hands it to `CreateMutationService`.
- refactor: Drop the pane id from the board's read model — `api.TaskResponse.JumpPane` (the `jump_pane` JSON field) is deleted rather than emitted empty, `board.Deps.Pane`, the board's `PaneResolver` interface and its `resolvePanes` pass are removed, so a task list read carries no pane id and makes zero pane-resolver calls; `POST /api/tasks/{task_id}/jump` resolves the pane on demand through the Go resolver at the moment it is clicked, keeping its 409/503/502 error contract.
- feat: Offer a task card's jump control from live session state alone instead of the removed `jump_pane` field, so a live task whose pane cannot currently be resolved still shows the control and the failure is reported by the toast when it is clicked; a goal card never renders the control because `/api/goals/{id}/jump` does not exist, the badge keeps its take-over onclick, the stale `style.css` comment is reconciled, and both `index.html` cache-bust tokens move to `2026-10-06-lazy-pane-jump` so no warm browser keeps the pre-change `app.js`.

- feat: Re-baseline the Go↔Python parity harness for lazy pane resolution, in which a task's WezTerm pane is resolved in Go when the card's jump control is clicked instead of by a three-second background refresher that shelled out to `who-needs-me.py` per live session — `pkg/panecache` and every Go→Python shell-out are deleted and the pane id is gone from the task list response, the live badge and the jump control follow session state kept current by the new `pkg/sessionstate` watcher over `~/.claude/sessions/*.json` (an initial read, file events, and a 60 s rescan as the safety net) so neither depends on a timer or on pane data while the `docs/liveness-classification.md` contract is unchanged, and the harness itself is re-baselined for the intentionally dropped field: `normalize()` in `scripts/parity/parity.sh` removes `jump_pane` from both sides of the `/api/tasks` body comparison behind a type guard that leaves the single-key error bodies and the non-object mutation fallback intact, the static-asset check stays a live byte comparison of the two backends' served `src/vault_ui/static/` tree, and `docs/go-cutover.md`'s § 6 regression guard derives its baseline from the commit that removed the frontend's `jump_pane` read instead of the pinned `798d901`, so `make parity` passes with every ratio full while every other route's body, status codes and WebSocket frames stay byte-identical to the Python reference.

## v0.81.0

- feat: Add `pkg/pageindex`, a process-wide in-memory snapshot store of each vault folder's parsed pages that implements vault-cli's `storage.PageStorage`, with one immutable snapshot per `(vaultPath, pagesDir)` key, per-key shared builds so concurrent cold or dirty readers wait on a single `ListPages` call, dirty marks for write invalidation, event-triggered rebuilds that coalesce into one in-flight build plus one follow-up and signal completion only after a post-event swap, a clock-driven rescan loop bounded by `RescanInterval` (50 s), and retention of the previous snapshot on a failed rebuild; the staleness, frame-ordering and key-derivation rules are written down in `docs/page-index.md`.
- feat: Serve the board's list reads (`/api/tasks`, `/api/assignees`, `/api/goals`, `/api/topics`, and the goal/task lists inside `/api/topics/{id}`) from a single process-wide `pageindex.PageIndex` built concurrently over every configured vault's tasks, goals and topics folders at startup and rescanned at least every 50 s, so a warm request answers from memory instead of re-parsing every vault file; `ShowTopic`'s own topic-file read and the mutation paths still read disk.
- feat: Refresh the page index from watcher events in a new `pkg/watchrefresh` handler wired through an injectable watch operation in `factory.CreateWatcher`, so a task or goal edit made outside vault-ui rebuilds only that event's `(vault path, folder)` key and its WebSocket frame is broadcast only after a rebuild that started after the event has been swapped in — a client that re-fetches on the frame sees fresh data; theme and objective frames, and frames for an unknown vault, are broadcast unchanged without touching the index.
- feat: Mark the page index dirty on every vault-ui write and on `POST /api/cache/reload`, so the board reads its own writes: the mutation service takes a narrow `IndexInvalidator` dependency, every task and goal mutation marks its vault's tasks and goals keys before returning (and before any `Publish*Updated` frame, so a client reacting to the frame never re-fetches stale data), and the cache reload marks every key dirty; `JumpTask` and `ReloadConfig` write nothing and mark nothing.

## v0.80.0

- feat: Resolve WezTerm pane links in a new `pkg/panecache` background refresher instead of on the request path, so `GET /api/tasks` reads pane ids from an in-memory cache and no longer spawns one `who-needs-me.py` helper subprocess per live session per request (measured 7.7s on 2026-10-05); the board's `Deps.Pane` is now the cache, which a `run.Func` refreshes every three seconds, leaving the jump route's on-demand resolution unchanged.

## v0.79.5

- fix: Render an empty goal status as an empty string rather than null, matching the Python backend's JSON type for that field.

## v0.79.4

- docs: Point `docs/go-cutover.md` and `docs/launchd-service.md` at the log path the service actually writes (`~/Library/Logs/vault-ui.log`, or `/Users/YOUR_USER/…` in the plist template) instead of `/tmp/vault-ui.log`, which nothing writes. The cost landed at the worst moment: the runbook's own STOP messages, read when a cutover or rollback has *already* failed, named a file that does not exist. Adds the `mkdir -p ~/Library/Logs` step the doc was missing — launchd does not create the parent directory of `StandardOutPath`, and `/tmp` always existed.

## v0.79.3

- fix: Render Go board JSON date-time fields with Python's microsecond precision (six fractional digits, omitted when the microsecond component is zero) so the parity harness compares them literally.

## v0.79.2

- fix: Bind the factory test suite's HTTP server to a run-time free port instead of the fixed admin port, so the suite passes on a machine where the shipped service already holds that port.

## v0.79.1

- docs: Record in `docs/go-cutover.md` § Known limits that `go` is not on `PATH` inside `bborbe/claude-yolo:v0.15.1` — it lives at `/usr/local/go/bin`, so the runbook's `make parity` step dies in `build_vault_cli` with `make: *** Error 127` before any comparison runs, which reads as a harness bug and is not one. The section now shows the invocation that works, and notes that `-e PATH=…` on `docker run` does not survive `bash -lc`.

## v0.79.0

- feat: Raise the process's own file-descriptor limit at startup via the new `pkg/fdlimit` package (`TargetLimit`/`Raise`), so the in-process vault watcher can hold roughly one descriptor per watched file across every configured vault regardless of how the service was launched; a limit that cannot be raised is logged as a warning naming the applied limit and the possible incomplete vault watching, and never aborts startup.

## v0.78.2

- docs: Add `docs/go-cutover.md`, the operator runbook for the final cutover — repointing the launchd LaunchAgent from the uv-installed Python tool to the Go binary, covering the pre-flight in-flight-launch check, `make build`, the plist edit, restart, the verification probes (including the running-process check that distinguishes a real cutover from an unapplied plist edit), board exercise, the static-tree regression guard, and rollback.

## v0.78.1

- docs: Mark the Python backend superseded in `src/vault_ui/README.md` (kept in-tree for one rollback window, frontend and tests frozen) and file its removal as `specs/ideas/remove-superseded-python-backend.md`.

## v0.78.0

- feat: Serve the Go `:8000` API surface — the six read routes (vaults, assignees, tasks, goals, topics, topic detail) with byte-identical embedded static serving, and the eighteen mutating routes (task/goal session lifecycle, execute-command, phase/flag/status/assign-to-me, session set/clear, the jump proxy, and cache/config reload) — reproducing the Python backend's status codes, bodies, guards, and vault-file side effects.
- feat: Call vault-cli in-process through its exported Go library for every read and write; no vault-cli subprocess is spawned on any route.
- feat: Inject a board-event publisher into the mutating handlers and publish exactly the mutations the Python backend broadcasts, so the WebSocket layer can plug in without touching the handlers.
- test: Extend the parity harness with a mutation-parity section that resets the fixture vault, runs each write route against the Python backend and then against the Go backend, and diffs the status, the normalized body, and the resulting vault-file tree; add a third injected-divergence build tag that skips a vault write and prove the harness rejects it.
- feat: Serve the live-update WebSocket at `/ws` from the Go backend — a bounded, non-blocking connection manager (concurrent-client cap, per-client buffered send queue that drops a slow client rather than stalling the broadcast) fed by vault-cli's in-process file watcher and by the mutating routes' event publisher, answering a client `ping` with `pong` and emitting the same watcher and mutation frames as the Python backend.
- test: Extend the parity harness with a ws-parity section that connects a client to each backend, drives the same watcher change and route-originated broadcast, and compares the normalized frame sequences (asserting a non-empty result); add a fourth injected-divergence build tag that corrupts a WebSocket frame and prove the harness rejects it.

## v0.77.0

- feat: Serve the six read-only vault-ui routes (`/api/vaults`, `/api/assignees`, `/api/tasks`, `/api/goals`, `/api/topics`, `/api/topics/{topic_id}`) from the Go backend at the frozen paths and query-parameter names, reproducing the Python response shapes, filters, and derived fields (blocked, upcoming, recently_completed, session_state, activity_date, obsidian_url).
- feat: Serve the frozen frontend from `src/vault_ui/static/` byte-identically at `/`, with explicit path canonicalization that refuses traversal with the same 404 the Python backend returns.
- feat: Add the `make parity` harness, which boots the Go and Python backends against a disposable fixture vault and compares route sets, normalized bodies, error shapes, static hashes, and a traversal probe; `make parity-selftest` proves the harness rejects an injected route rename and an injected response-body divergence.
- feat: Retarget `make build` to write the binary to `~/Documents/workspaces/go/bin/vault-ui` and make the API listen address settable via `VAULT_UI_LISTEN` (default `:8000`), leaving the fixed `:9090` admin block unchanged.

## v0.76.0

- feat: Port the session liveness, activity-date, and display-name resolution logic to Go packages, reproducing the Python classifications and refusals.
- feat: Port the process-termination guards to Go, issuing SIGTERM only for a matched claude launch row and treating a vanished process and a permission failure as non-fatal.
- feat: Port the process-local launch registry and session-lock registry to Go, preserving their state machines, holder-count eviction, and single-process assumption.
- feat: Port vault hierarchy discovery, the vault-ui/vault-cli config merge, and the status cache to Go, preserving folder ordering, the absent-tasks-folder skip, and YAML marker normalisation.
- feat: Port the vault-cli watcher supervisor and the WezTerm pane resolver to Go, with the restart/stop lifecycle, the bounded helper, and the jump-credential handling preserved.
- feat: Port the cleanup sweep policy to Go — the session-id retention invariant plus the empty-id re-bind, orphaned-marker TTL, and resurrected-marker re-clear passes — and capture the retention invariant in docs/.
- fix: Repair the pane resolver and watcher supervisor tests — realistic subprocess timeouts, and arming the watcher helper's SIGTERM trap before it signals readiness — removing load-dependent flakes that made `go test ./...` and `make test` fail intermittently.
- fix: Guard the watcher supervisor's subprocess handle with the existing mutex, removing a data race between Stop and the subprocess start that surfaced under `make test`'s -race run.

## v0.75.1

- fix: The board's Start button now approves a task still in the `todo` phase before opening its session, so starting a todo card no longer fails with `vault-cli work-on ... task is at phase "todo"`. The Start click is the operator's own approval surface; cards past approval take the unchanged path with no extra write.

## v0.75.0

- feat: Add the Go module foundation for vault-ui — composition root serving the canonical admin block on :9090 (healthz, readiness, metrics, setloglevel, gc).
- feat: Depend on vault-cli as a pinned library and discover configured vaults through its config loader; readiness now reports ready only after discovery succeeds.
- feat: Wire every vault-cli operation (list, show, set/clear field, work-on, defer, complete, and the goal/topic variants) through its exported ops constructors, assembled into a single op set by the composition root.
- chore: Run the Go suite (build, format, vet, test) from the Makefile alongside the Python suite; add a make build target producing the Go binary on the host toolchain.

## v0.74.2

- fix: The `↗` jump on a live task card reaches the running session again when the board runs as a launchd service. launchd starts the service with no `WEZTERM_UNIX_SOCKET`, so the pane-resolution helper's `wezterm cli` talked to `~/.local/share/wezterm/sock` — a separate mux server holding almost none of the operator's panes — and the route answered 409 "no pane resolves for this session". The helper is now spawned with the newest `~/.local/share/wezterm/gui-sock-<pid>` whose process is still alive (the GUI socket name changes on every WezTerm restart, so it cannot be pinned in the plist); a stale socket from an exited GUI is never chosen, and an explicitly set `WEZTERM_UNIX_SOCKET` still wins.

- fix: The WezTerm GUI-socket scan now ignores a `gui-sock-<suffix>` name whose suffix is not made only of ASCII digits, instead of raising. `str.isdigit()` accepts Unicode digits such as `²`, which `int()` then rejects with `ValueError`, so a stray file like `gui-sock-²` in `~/.local/share/wezterm` crashed pane resolution rather than being skipped like every other non-matching name; such names are now filtered out before the pid is parsed.

## v0.74.1

- fix: The `↗` jump control now renders on live task cards on the deployed board. The launchd service runs with a fixed, minimal `PATH` that does not include the WezTerm application bundle, so the pane-resolution helper could not list panes and every live task resolved to no pane — the board showed no jump control anywhere, while the identical code run from a terminal resolved a pane for every live task. The helper is now spawned with an environment whose `PATH` begins at the WezTerm bundle, so the board carries its own dependency resolution rather than depending on the service's `PATH`.

## v0.74.0

- feat: A live task card now carries a `↗` jump control beside its `● Live` badge, so the operator can move from the board to the running session in one click. The control is deliberately a separate element rather than a second action on the badge: the badge's click takes the session over and ends the running turn, so folding navigation into it would make a click meant to jump kill the session. It renders if and only if the payload carries a `jump_pane`, so a live card whose session resolves to no reachable pane shows no control at all rather than a dead one; the pane id itself is never written into the DOM, since the client does not need it and the server owns it. Clicking it POSTs to the jump route and does not navigate, reload or re-render — the operator's focus has already moved and the board must stay exactly where it was. Both `app.js` and `style.css` cachebust tokens are bumped with it.

## v0.73.0

- feat: A live task can now hand the operator straight to the session it belongs to. The board already said a session was running but gave no way to reach it, because reaching it needs the fleet-jump credential and that credential cannot be published in the served page. The jump is therefore proxied by the server, which reads the credential and never returns it: `POST /api/tasks/{task_id}/jump` activates the session's WezTerm pane and answers `204` with no body, and every task response now carries a derived `jump_pane` for live sessions so a card whose session resolves to no pane offers no control rather than a dead link. The pane is resolved fresh on each request, never cached, because a pane id is recycled across tab moves and WezTerm restarts. The route accepts only same-origin requests, so a page the operator merely visits cannot POST to it and move their focus.

## v0.72.0

- fix: The session chip is removed, and the `app.js` cachebust token bumped with it. The chip duplicated what the card's action area already says — `● Live`, `⏳ Starting…`, `▶ Resume` and `▶ Start` encode the same four states — and the one state it alone conveyed (`indeterminate`, 2 cards) did not justify a chip on the rest. `quiet` was the weakest case: it appeared on roughly half the board and does not mean "orphan", since a task whose session ended because the work finished is `quiet` too, so it could not be scanned for. The liveness work this series was for is unaffected — the `● Live` badge now correctly marks a session the registry lists, which is what the board was missing.

## v0.71.3

- fix: The `app.js` cachebust token is bumped again, because v0.71.2 changed `app.js` and left it byte-identical to v0.71.1 — so the chip fixes would not have reached a browser that had the board open across the previous deploy, exactly as happened with v0.71.0. This is the second occurrence; nothing in the repo currently enforces the bump, so it stays a thing a human has to remember.

## v0.71.2

- fix: A card whose launch turn is in flight no longer shows a session chip beside its `⏳ Starting…` badge. A session that started seconds ago has no transcript yet, so it classified `indeterminate` — leaving the card asserting both that it was starting and that its liveness could not be determined. The chip now defers to the Starting badge on exactly the condition the button helper uses, so the two cannot disagree.
- fix: The session chip no longer renders for `none`. That state is the default — the absence of a session rather than a finding about one — and it is the majority of the board, so the chip was appearing on most cards to say nothing. The chip now covers only `quiet` (a session id is set but nothing is running, i.e. an orphan) and `indeterminate`: the two states the board cannot otherwise show.

## v0.71.1

- fix: The board's `app.js` cachebust token is bumped, so the session chip and "Live session" filter added in v0.71.0 actually reach a browser that had the board open across the deploy. That release changed `app.js` but left the token byte-identical, and the token is what the browser keys its cache on — so a normal reload kept serving the pre-change script and only a hard refresh picked the change up.

## v0.71.0

- feat: A task or goal whose Claude session is alive but idle now renders `● Live` instead of `quiet`. Liveness was derived from transcript recency (a five-minute window) plus a `--resume`/`--session-id` process scan, so a worker that had not written its transcript in five minutes and had not been launched with a resume flag looked identical to an orphan whose session had exited — measured against the deployed board on 2026-09-30, of 147 open tasks carrying a `claude_session_id` only 14 were present in `~/.claude/sessions/` and just 6 rendered live. The harness's own session registry is now merged in as a third, authoritative signal: a session the registry lists is running, so it reads live even when its transcript has gone stale, and even when no transcript exists on this host at all (previously `indeterminate`). The four states, the `● Live` badge and every other endpoint are unchanged — this adds a signal to `session_state`, never a field beside it. `GET /api/tasks` also gains a `session_live` query parameter that restricts the list to live rows, composing with the existing `vault`/`status`/`phase`/`assignee`/`goal` filters.
- feat: The board surfaces that signal. Every task card now carries a session chip for the states the board could not previously show at all — `quiet` (a session id is set but nothing is running, i.e. an orphan), `indeterminate`, and `none` — with `live` left to the existing `● Live` badge so that a card never carries the state twice. The toolbar gains a "Live session" filter that narrows the board to tasks with a running session. The filter is applied **server-side** through the same `session_live` parameter, so the rows the board renders and the rows the API returns come from one query and cannot drift — the control narrows the list rather than merely rendering.

## v0.70.0

- fix: A topic card's **title** now opens the topic in Obsidian, and a footer button opens the tracked-work detail — the same two affordances a task or goal card carries. Shipped the other way round first: the title opened the detail and the 📝 icon opened Obsidian, the reverse of the board's established pattern (a task card's title in `cardShellHtml` and a goal card's title both carry the Obsidian URL). Operator-reported in review, on a topic in a different vault, after the view had already been deployed.

## v0.69.1

- fix: Opening a topic now shows that topic's own status in the detail view, not only the work it tracks. The Topics card carried the status, but the modal — where the operator lands after clicking through — did not, so the one screen dedicated to a single topic was the one screen that omitted its status. Rendered from the topic's own frontmatter, the same value the card uses; a topic declaring no status renders no badge rather than an empty pill. Found by driving the deployed build with Playwright, which the hermetic suite structurally cannot do: it mocks `vault-cli` and asserts against a fixture, so it proves the view renders given data but never what the live board actually shows.

## v0.69.0

- feat: Topics are now served over the API — `GET /api/topics` lists a vault's topics and `GET /api/topics/{topic_id}?vault=<v>` returns one topic plus the work it tracks, so the board can render the vault hierarchy's one remaining unserved layer. `list_topics` always passes `--all` (the bare `vault-cli topic list` filters to `in_progress` and would silently hide every completed topic) and each topic carries the status read from its own file. The detail endpoint parses the `## Goals` section of the `content` `topic show` already returns — never vault markdown from disk, and never the tasks' `goals:` frontmatter, which both floods and empties (measured 2026-09-30 on private-personal, the 12 topic pages hold 178 entries of which 28 are goals and 150 are tasks, while Manager Layer's 5 member goals are named in 111 tasks' frontmatter and Work Approval's 10 entries carry `goals: []`) — and classifies each entry as a goal, a task, or unresolved, resolving against the vault's *unfiltered* goals and tasks so a deferred or filtered-out goal is not misreported as unresolved. `vault` is a required parameter on the detail route because a topic name is a filename inside a per-vault `23 Topics/` folder; an unknown vault or an unresolvable topic id is a 404, not a 500. The new `VaultConfig.topics_folder` comes from vault-cli's optional `topics_dir` and never gates the vault: 12 of 14 vaults have none and still serve their tasks and goals, contributing an empty topic list. No cache — `vault-cli watch` emits no `topic` kind, so no watcher event could ever invalidate one. `HIERARCHY_SUFFIXES` is unchanged; the topics folder is read from config, not discovered by suffix.
- feat: A **Topics** view joins Tasks and Goals on the board. Topics are the containers every manager loop is scoped to, and they were the last layer of the vault hierarchy with no view — reaching one meant opening Obsidian and reading its `## Goals` section by hand. Each topic card renders the status from that topic's own file, so a topic reads `in_progress` or `completed` as it actually is and never as a placeholder; opening one lists the work it tracks, split into goals, tasks and unresolved names, each linking straight into the existing Goals or Tasks view rather than duplicating it. Topics group by status like Goals, and a vault with no topics folder renders an empty view instead of an error. Verified in a real browser by `tests/test_topics_view.py` — five Playwright cases run by `make test-integration`, covering the differing per-topic statuses, the goal/task/unresolved split, the entry links, and the empty-vault case.

## v0.68.0

- feat: A flag set from the board now records the operator as its writer. The flag toggle's `PATCH /tasks/{id}/flag` set path passes `--by operator` to `vault-cli task set`, so the flag carries `flag_set_by: operator` instead of reading as an unattributed write; clearing the flag is unchanged (`task clear` takes no `--by`), as is every other `set_field` caller. Requires vault-cli >= 0.156.0 — below that floor the toggle returns HTTP 500 on `unknown flag: --by`.

## v0.67.6

- fix: The `vaults:` block in config.yaml is now optional. An absent or empty block serves every vault-cli vault that has a tasks folder — meaning `tasks_dir` is set *and* that folder exists on disk — so vault-ui no longer needs a hand-maintained second copy of vault-cli's vault list, which is what took the board down on 2026-09-18 when vault-cli's config was cleaned up and vault-ui's stale copy still named the removed vaults (`KeyError: 'tasks_dir'` at startup, crash-looping the launchd service). A vault-cli entry with no `tasks_dir`, no `path`, or whose tasks folder is missing on disk is now skipped with a warning naming the vault instead of raising, on the explicit path as well as the fallback, so a block naming a task-less vault degrades rather than crashes. An explicit non-empty block keeps its role unchanged: it still filters (a vault-cli vault not named there stays off the board) and still overrides `vault_name`, and a vault it names that vault-cli does not know is still skipped with the existing warning. The "No vaults configured after merging with vault-cli output" startup failure is preserved for the misconfiguration it was written for — nothing survived the merge — with a message that now names the two real skip reasons. Note that removing the block *widens* the board: vaults that were never listed (e.g. `boss`, `starcitzen`) now appear, and the resulting vault list follows vault-cli's order rather than the block's YAML order.

## v0.67.5

- fix: Renaming a vault in vault-cli no longer takes the whole board down until someone restarts vault-ui. A vault that vault-cli no longer knows is now skipped with a `Vault '%s' not found in vault-cli output, skipping` warning on `/api/tasks`, `/api/goals` and `/api/assignees` — each renders the surviving vaults instead of returning HTTP 500 — while every other vault-cli failure (timeout, disk error, non-JSON output) still fails loudly, because the new `vault_cli_client.VaultNotFoundError` is raised only when vault-cli's stderr carries the `vault not found` marker. The vault list is also re-read automatically every 30 seconds by a new `factory.run_config_reload_loop`, so a rename is picked up without a restart; the loop calls `load_config()` off the event loop via `asyncio.to_thread`, survives a `load_config()` that raises, and calls `reload_config()` only when the vault set actually changed so the `vault-cli watch` subprocess is not churned (and live updates not dropped) on every tick. `↻ Refresh` and `POST /api/config/reload` are unchanged.

## v0.67.4

- fix: The 5-minute cleanup sweep can no longer be stalled indefinitely by a single task, and a task is never re-bound to a session belonging to a different vault that happens to share its title. The re-bind pass's per-task lock acquisition is now bounded by a new `_LOCK_ACQUIRE_TIMEOUT_SECONDS` (10s, separate from the `_SET_FIELD_TIMEOUT_SECONDS` that bounds the calls made while holding the lock), so a stuck acquisition skips that task and the sweep moves on instead of halting every later pass in every vault; the candidate uuid must additionally have its `<uuid>.jsonl` transcript in *this* vault's Claude project dir, since `-n <name>` carries no vault component and the live map is host-global; and the under-lock re-read now also abandons the write when the task's assignee changed since the list was snapshotted, which is the only place that invariant can be closed because `set_task_session` performs no assignee check. The pass is extracted to `_rebind_empty_session_ids` so these properties are testable directly, a non-zero `task set` return code is logged at WARNING like the sibling display-name repair, and an unexpected failure there now reports a traceback instead of a bare one-line warning. `vault_ui.activity._cached_live_session_names` is promoted to `cached_live_session_names` — it already had two foreign consumers.
- fix: A task whose `claude_session_id` was wiped — e.g. by a peer's cleanup on a git-synced shared vault — is now re-bound from its title by the 5-minute cleanup sweep, so the board offers `▶ Resume` for work already in progress instead of `▶ Start`. The pass only fires when exactly one session is running right now under that title: an ambiguous title (two live sessions share it) or an absent one writes nothing, a non-empty binding is never overwritten, a task owned by another user or mid-launch is skipped, and a deliberately released binding is not resurrected because a released session is no longer running. The write re-reads the task under the same per-task lock the API's `set_task_session` uses, so a binding that landed since the sweep listed the vault is kept.
- test: The three re-bind timeout tests now pin each assertion to the lead phrase of the clause it means to exercise, so a timeout attributed to the wrong clause fails the suite instead of passing. `test_rebind_lock_acquire_timeout_skips_the_task_and_continues`, `test_rebind_reread_timeout_logs_warning_and_writes_nothing` and the subprocess-timeout test previously matched on substrings (`task id` + `timed out`, `task id` + vault) that the re-read, write and lock-acquisition warnings all satisfy; each now additionally requires its own clause's lead phrase. The write clause's message in `vault_ui.cleanup._rebind_empty_session_ids` gains the `Re-bind write` lead phrase so the three timeout warnings are mutually distinguishable — wording only, no change to the clauses, their ordering, their timeouts, or the kill-and-reap.

## v0.67.3

- refactor: Vault UI now runs a single `vault-cli watch` subprocess covering every configured vault (one comma-joined `--vault` value) instead of one subprocess per vault, so the watcher process count no longer scales with the number of displayed vaults. `VaultCLIWatcher` takes `vault_names: list[str]`, `start_task_watchers` builds one watcher and logs one `Started vault-cli watcher for vaults: …` line, and the watcher callback resolves each event's `vault` back to its `VaultConfig` via the new `factory.resolve_vault_for_event` (an event naming an unconfigured vault is logged at debug and ignored rather than raising). Cache invalidation, WebSocket payload shape and session resolution are unchanged.

## v0.67.2

- fix(ui): Task and goal card footers no longer shred into four ragged rows. `.card-footer` was a single non-wrapping flex row, so a wide action (e.g. `⏳ Starting... 0:00`) claimed its intrinsic width first and squeezed `.card-footer-left` into a narrow column — the flag, Jira badge, assignee+priority and activity age each wrapped onto a row of their own while the action sat vertically centred against all four (observed on a 258px card: badges needed 245px, 238px available). Four changes: `.card-footer` now wraps with `.card-footer-left` on `flex: 1 1 auto` + `min-width: 0` and `.card-actions` on `margin-left: auto`, so the action drops to its own right-aligned row instead of squeezing the badges; the activity age moved into `.card-actions` so it wraps with the button rather than being orphaned as the smallest trailing badge; the Jira key moved out of the badge row onto its own `.card-jira` line above it, since at ~84px it was the single widest badge and the reason every Jira-backed card overflowed; and the width-critical row was tightened (flag padding `0.25rem`→`0.125rem`, priority chip `7px`→`6px`, actions gap `0.5rem`→`0.375rem`). Measured across 296 task cards and 292 goal cards at a 258px card width: single-row footers 90 → 220, and cards showing three or more footer rows 208 → 0.
- fix(ui): The Obsidian `↗` arrow can no longer be orphaned onto a line of its own below the card title. The template placed it after a whitespace-producing newline, so a title that filled its last line let the browser break before the arrow (19 of 298 live cards). New `titleWithIconHtml()` splits the title and wraps the final word plus the arrow in a `white-space: nowrap` span, so the two wrap together or not at all; both halves of the split still go through `escapeHtml`, guarded by a new test. Measured 19 → 0 orphaned arrows.

## v0.67.1

- fix(ui): The "blocked by" badge no longer pushes a card's ▶ Start button past the card edge. It rendered inside `.card-footer-left`, which shares a `flex` + `nowrap` row with `.card-actions` and had no `min-width: 0`, so a long blocker name pinned the row at its max-content width and the button was clipped (observed on a 298px card: badge 246px + actions 90px, button 22px outside the card). The badge now takes its own `.card-blocked` row between the title and the footer, so the full blocker name fits on a normal-width card and the action button stays inside; `max-width: 100%` with `nowrap` + ellipsis is the backstop for labels naming several blockers, with the full text kept in the `title`.

## v0.67.0

- feat: A task or goal whose `blocked_by` blocker is still open now stays visible on the board instead of silently disappearing, and the API reports which blockers are still open — `GET /api/tasks` and `GET /api/goals` derive a `blocked` flag and a `blockers` list naming the not-completed blockers (in `blocked_by` order) from the status cache, treating an unknown or unreadable blocker status as blocked; goals now parse `blocked_by` from frontmatter with the same normalization tasks already had.
- feat(ui): Blocked task and goal cards now carry a clickable "blocked by X" badge naming their still-open blockers (rendered as escaped plain text), and clicking it scrolls to and marks the blocker's own card on the same board — with an error toast instead when the blocker is not shown by the current filters; unblocked cards are unchanged.

## v0.66.3

- fix: A take-over no longer answers the abandoned Start request with a 500 carrying vault-cli's raw `exit status 143`. v0.66.2's bind watch takes seconds and ran *before* `_clear_starting_marker` — the call that sets the taken-over flag the still-pending Start's handler checks. The launcher exits ~1s after the SIGTERM, so that handler found the flag unset and the neutral 409 regressed to a 500. The marker clear (and with it the flag) now runs first, then the watch. Caught by driving the take-over on the deployed board, which is the only place the pending Start and the take-over are both live.

## v0.66.2

- fix: A take-over now keeps the session id for the whole window the killed launcher can clear it. v0.66.1 bound only when the ps-resolved uuid differed from the frontmatter, and verified once after a 0.4s settle — both wrong, and a driven take-over on the deployed board showed it: `work-on` persists the id *before* spawning, so the ids usually already match and no bind ran at all (that take-over returned in 0.099s having written nothing), while the launcher's compensating clear lands ~1s after the SIGTERM (measured live: the field was intact at t+0.5s and gone at t+1.0s), so a verify that finishes sooner reads the field as fine and returns before the clobber. The bind now runs unconditionally whenever a session id is known and watches the field for ~3s, re-writing it whenever it goes missing; exhaustion is logged at WARNING rather than failing the take-over.

## v0.66.1

- fix: A take-over no longer loses the session id to the launcher it just killed. The take-over binds the ps-resolved uuid into `claude_session_id` so the card can resume it, but its own SIGTERM makes `vault-cli work-on` answer the failed turn with a compensating clear — re-read the task, delete `claude_session_id` plus that run's metrics entry, "a failed turn must not leave a resumable-looking id on disk" — and that write can land after ours. When it did, the card fell back to `▶ Start` and the id survived only in the modal the operator had just closed (observed live 2026-09-11 12:30:46: the take-over returned 200 with `terminated=True`, yet the file kept no id and its uncommitted diff was exactly `metrics_sessions: []`). The bind now waits for the launcher to settle, re-reads, and re-binds if the id was clobbered — bounded at 3 attempts, then logged at WARNING rather than failing the take-over.

## v0.66.0

- fix: Taking over a Starting card no longer leaves the card on `⏳ Starting...`. The badge renders when *either* the server marker or the browser-side `startingTasks` / `startingGoals` set says starting, and only the Start path ever removed the id from that set — so a take-over cleared the marker server-side while the stale client flag put the badge straight back on the next render, making the click read as a no-op (observed live 2026-09-11: three take-overs returned 200 and cleared their markers, yet the cards stayed on Starting). `takeOverSession` now clears the client flag and the cached marker on both the success and the error path, whose "refresh so the stale badge does not stay" intent the same flag had been defeating.

## v0.65.2

- fix: A restart no longer strands cards on `⏳ Starting...` for 45 minutes. Restarting the service kills the launches vault-ui spawned — they are its subprocesses — and the coroutines that would have cleared their `claude_session_started` markers die with it, so nothing flipped the cards back and they waited for the TTL sweep (observed live 2026-09-11: a deploy killed two in-flight launches). The server now reconciles those markers at startup: a marker is cleared when the registry has no record for the item, it is past a 2-minute grace period, and no `--session-id` launch process for the item exists on this host — a restart recovers the board in seconds. A marker written by a peer machine in a shared vault also has no local launch process and can be cleared early (the TTL sweep would clear it at 45 minutes); only the display is affected, `claude_session_id` is untouched.
- fix: Taking over a Starting card can no longer end a session someone is working in. The take-over resolved its target from every live claude process, so a card whose session id was pinned by an *interactive* `--resume` — the shape a card takes after its launch died and the operator reopened the session in a terminal — would have SIGTERMed that session. Only a launch (`--session-id`) process is a take-over target now: when the pinned process is an interactive resume, take-over clears the marker and hands back the resume command without killing anything.

## v0.65.1

- fix: Taking over a Starting card no longer paints a red "vault-cli work-on failed … exit status 143" error across the board. The take-over SIGTERMs the launch while the original Start request is still pending, so vault-cli exits 143 — which is the take-over working, not a launch failure. The launch registry now flags a taken-over launch, and the launch endpoints answer that abandoned request with HTTP 409 "Launch ended by take-over from the wall — resume the session from the take-over modal"; the wall renders a 409 on the Start path as a neutral toast (no error styling) and reloads the card. Task and goal cards alike; the marker is still cleared, and the resume command still comes from the take-over modal.

## v0.65.0

- feat: `↻ Refresh` now re-reads the server config (`~/.config/vault-ui/config.yaml` + `vault-cli config list`) and reconciles the per-vault watchers (`POST /api/config/reload`) before reloading the view, the vault selector and the assignee options — registering or removing a vault is a config edit plus this click, with no launchd restart. A config that fails to load raises before anything is torn down, so a broken edit leaves the running board untouched.
- fix: The WebSocket live-update channel now works under the uvicorn CLI entry point (`uvicorn vault_ui.__main__:app` — what `make watch` and the documented worktree-on-:8001 recipe run): the connection manager is wired in `create_app()` instead of only in `main()`, so those invocations no longer reject every `/ws` connection with "Connection manager not initialized" and silently fall back to the 60s poll.

## v0.64.0

- feat: A card stuck on `⏳ Starting...` can be taken over from the wall — the badge itself is the affordance (the same discreet model as the live `● Live` badge): click → confirm → the in-flight launch process is SIGTERMed, the `claude_session_started` marker is cleared (so the card leaves "Starting…" at once instead of waiting for the 45-minute TTL sweep), and the resume command for the ended session is shown. The launch is resolved from `ps`: the card's own session id when a live process pins it, else the `-n <title>` launch row — which is what catches a relaunch whose fresh uuid the frontmatter never caught up with (observed live 2026-09-11: frontmatter `769563ff…` vs launch `--session-id 7e486b43…`); that uuid is written back so the card and the resumed session agree. Take-over reports whether a process was actually found (`terminated`), and the badge tooltip carries the elapsed time plus the card's last-activity age, because a launch's transcript goes quiet for minutes while one of its subagents works. Task and goal cards share the flow; live and quiet cards stay unchanged.

## v0.63.7

- fix: Task and goal card buttons (Resume, take-over, ⋮ menu, assignee filter, assign-to-me, flag) now escape titles/ids/vaults/assignees for the single-quoted-JS-string-inside-HTML-attribute context (`escapeJsAttr`). A title containing an apostrophe — e.g. "…Peer Machines' Session Bindings…" — previously terminated the inline onclick handler, producing a silent SyntaxError on click: the Resume button and card menu did nothing (no modal, no toast). `escapeHtml` alone was insufficient because it decodes `&#39;` back to `'` before the JS parser runs.

## v0.63.6

- fix: A task or goal whose session runs on another machine no longer loses its `claude_session_id` to a peer's cleanup sweep — the sweep now clears a valid UUID only when THIS instance launched the session (a `LaunchRegistry` record exists for the item) AND its transcript file is gone, so a binding assigned to another user or one with no local transcript and no registry record (a peer's session) is retained instead of cleared and published by the vault autocommit, and the board stops offering "Start" for work already running elsewhere.

## v0.63.5

- fix: A session whose `-n <name>` is the final command-line argument now binds to its session id — the `cc-*` launcher scripts put `-n <task name>` last (after `--resume <uuid>`), and the ps-row name matcher's terminator required a flag after the name, so such a session never mapped and the board kept the task's display-name `claude_session_id`, unable to resolve it to a UUID or show Live. The matcher now also terminates at the end of the line (trailing whitespace tolerated), so launcher-started sessions resolve instead of keeping a display name forever; mid-argv `-n` shapes are unchanged, and a bare `-n` or a `-n` directly followed by a flag still produces no mapping.

## v0.63.4

- fix: The background cleanup pass can no longer be frozen by a stuck `vault-cli task set` helper — the display-name repair now times out after 10s, kills and reaps the helper, logs a warning naming the task and vault, and leaves `claude_session_id` on disk untouched for the next sweep to retry — and two concurrent `PATCH /api/tasks/{id}/session` requests for the same task can no longer both slip past the UUID-overwrite guard: the read-check-write is serialised by a per-task lock, so exactly one write lands and the other is refused with HTTP 409 (a best-effort guard against vault-ui's own handlers, since the launched Claude session, obsidian-git and git-rest also write the field — see `docs/starting-marker-lifecycle.md`).
- fix: A task's recorded session is no longer discarded when its name cannot be resolved — the cleanup sweep now repairs a resolvable display-name `claude_session_id` to its UUID and leaves an unresolvable one on disk untouched (previously it cleared every non-UUID within five minutes), and `PATCH /api/tasks/{id}/session` refuses with HTTP 409 to overwrite a task's existing valid session UUID, naming both ids and pointing the caller at `DELETE /api/tasks/{id}/session` to release it first — so a task whose session name collides with another keeps its binding and the board no longer offers "Start" for a task that already has a session running.

## v0.63.3

- fix: The board now recognises sessions it started itself and binds a task to the right session even when several sessions share its name — a headless `--session-id <uuid>` launch counts as live (previously read as idle and offered a duplicate Start), and a task whose display name is shared by 2+ transcripts resolves to the running process's uuid from the process table instead of refusing as ambiguous; take-over can signal those headless processes too.

## v0.63.2

- fix: The Start-button admission gate now counts only launches in flight (cards showing "Starting…"), not open sessions — a task counts only when its durable `claude_session_started` marker is set and the `LaunchRegistry` does not record the launch as finished (a resurrected marker no longer counts), so `max_concurrent_sessions` limits simultaneous Start-button launches instead of the total number of running sessions

## v0.63.1

- fix: A relaunch that starts while the cleanup sweep is clearing a resurrected `claude_session_started` marker for the same `(vault, item_id)` keeps its `LaunchRegistry` record — the post-clear eviction now drops the record only if it is still FINISHED (`evict_if_finished`), so a `begin()` that lands during the awaited `task clear`/`goal clear` subprocess is not undone by the sweep and the relaunch stays protected against a resurrected marker.
- fix: The cleanup sweep now re-clears a `claude_session_started` marker that a concurrent git merge (obsidian-git pulling a `git-rest` commit) restored after the launch's own clear — at most once per finished `LaunchRegistry` record, re-clearing via the existing `task clear`/`goal clear` subprocess form, evicting the record only once the marker is confirmed gone from the file (successful clear or already absent), and logging a failed re-clear at WARNING with vault + id + error so the next pass retries — so a finished launch can never re-surface "Starting…" and the in-memory registry stays bounded.
- fix: `GET /api/tasks` and `GET /api/goals` now suppress `claude_session_started` for any task/goal whose launch the server's in-memory `LaunchRegistry` records as finished, so a concurrent writer restoring the marker (e.g. an obsidian-git merge) can no longer leave a card stuck on "Starting…"; the frontmatter marker remains the fallback across a server restart (and an in-flight launch still reports it), and the list endpoints never re-clear — disk convergence stays with the cleanup sweep.
- fix: `run_task`/`run_goal` now record in-flight/finished launches in a process-local `LaunchRegistry` — the server-authoritative "Starting…" signal for the follow-up list-endpoint fix — begun before the durable `claude_session_started` marker is written and finished exactly once per launch on success or failure; a marker clear that fails is logged at WARNING with vault + id + error instead of being swallowed by `suppress(Exception)`.

## v0.63.0

- feat: Cap Start-button session launches at the configurable `max_concurrent_sessions` limit (default 20, set in config.yaml); excess clicks are refused with HTTP 429 (hard refuse, no queue) naming the current count and cap, surfaced as a toast by the existing error path

## v0.61.1
- Fix two ruff errors in `api/tasks.py` flag endpoint (unused `vault_config` assignment, `raise` in `except` without `from`) that broke `make lint` on master and failed CI for three consecutive runs including the v0.61.0 release

## v0.61.0

- feat: tasks carry a frontmatter `flag` field ("picked for today"). Flagged cards sort to the top of every column under all sort modes (default / priority / last modified) and render with an amber ring; the card-footer toggle sets/clears the flag via `PATCH /api/tasks/{id}/flag`, writing through `vault-cli task set/clear flag`. Needs a vault-cli release exposing `flag` in `task list`/`show` JSON.

## v0.60.1

- fix(ui): A page reload during a session launch no longer shows the `● Live` take-over badge on a task/goal that is still booting. `isStarting` is now gated on the durable `claude_session_started` marker alone (not `!claude_session_id`), because the assistant's session-connect writes `claude_session_id` mid-turn — before the headless turn finishes — so an id present under a set marker is the launch, not a resumable session. To keep the marker meaning exactly "launch turn in flight", `run_task`/`run_goal` now also clear it on success (previously only on failure/reset), and the stale-marker cleanup sweep now clears expired markers on id-bearing tasks too (migrates launches that predate the clear-on-success change). Cache-bust token bumped to `2026-09-01-starting-marker-wins` so the fixed gate reaches the wall.

## v0.60.0

- fix: `resolve_session_id` now matches a display name only against a session's **current** title (the last `custom-title` entry in its transcript), never a title the session used to have, and an ambiguous name — two or more sessions currently sharing the same title — resolves to `None` instead of whichever file the filesystem listed first, so Resume can no longer be pointed at a conversation that worked a different task. The ambiguity is logged at warning level with all tied session ids; callers keep the display name in frontmatter for a human to resolve.

## v0.59.0

- feat(ui): Make the live card's `● Live` badge itself the take-over affordance — the separate `⚡ Take Over` button is removed for a more discreet card. The badge (now `role="button"`, pointer cursor, hover outline) opens the same confirm dialog ("End the running turn and resume this session? In-flight work is lost unless already saved"); Cancel still performs no action, confirming still SIGTERMs the matched `claude --resume <uuid>` process and returns the resume command. Cache-bust token bumped to `2026-08-31-live-badge-click` so the new badge reaches the wall.

## v0.58.1

- fix(ui): Bump the `app.js`/`style.css` cache-bust token to `2026-08-31-goal-take-over`. v0.58.0 removed the task-only gate on the goal take-over button without bumping the token, so browsers that cached the v0.57.0 `app.js` (which carried the gate) under the unchanged `?v=2026-08-31-take-over` URL never refetched and kept hiding the goal button. This token change forces the refetch so the goal take-over affordance actually reaches the wall.

## v0.58.0

- feat(ui): Live **goal** cards now carry the same `⚡ Take Over` affordance as task cards — the follow-up half of the take-over feature (v0.57.0 shipped the task side). A live goal's `● Live` badge previously had no button; now clicking it shows the same confirm dialog ("End the running turn and resume this session? In-flight work is lost unless already saved"), Cancel performs no action, and confirming calls the goal take-over endpoint that SIGTERMs the matched `claude --resume <uuid>` process and returns the normal resume command. Covered by API tests (terminate, no-session, 404) and Playwright integration tests (goal affordance + confirm flow).

## v0.57.0

- feat(ui): A live task card now offers a `⚡ Take Over` affordance instead of being untouchable — previously the `● Live` badge had no button and a live session could not be resumed from the wall at all (a plain resume is flock-refused on the vault-cli path, or starts a second claude on the same transcript on the launcher path). Clicking it shows a confirm dialog ("End the running turn and resume this session? In-flight work is lost unless already saved") whose Cancel performs no action; confirming calls a new take-over endpoint that SIGTERMs the matched `claude --resume <uuid>` process (reusing v0.56.1's narrow `ps` matcher, now also resolving the PID), releasing the per-session flock, and returns the normal resume command. A quiet session keeps its `▶ Resume` unchanged; live goal cards keep the bare badge (goal take-over ships in a follow-up). Covered by unit tests for the PID parser + terminate helper, API tests for the task take-over endpoint (terminate, no-match, no-session, 404, leading-dash), and Playwright integration tests for the affordance + cancel path + confirm flow.

## v0.56.1

- fix(liveness): The wall no longer wrongly offers Resume on an open-but-idle session. `classify_session_state` cross-checks a stale transcript against `ps` for an exact `claude --resume <uuid>` process (the narrow matcher from `~/.claude/scripts/fleet-sessions.py`): a session whose process is alive but paused (e.g. launched via `cc-personal --resume <id>`) stays `live` instead of flipping to `quiet` after 5 min, so the wall keeps Resume hidden and is not invited to start a second claude on the same transcript. Recency remains the signal for everything else (fresh headless turns, remote/container sessions); the `ps` scan is cached ~30s, not per-request-per-card. Covered by unit tests for the ps matcher.

## v0.56.0

- feat(ui): The wall now hides Resume on a card whose session is live (transcript written within ~5 min) — a green `● Live` badge holds the spot — and disables it when the session state is indeterminate (session id set but no transcript found, e.g. a manual terminal `/resume` in another cwd or a cloud/container session). A quiet session keeps the normal Resume. The classification is transcript-recency-only, surfaced as a new `session_state` field on task/goal responses (see `activity.py`), and agrees with vault-cli's per-session flock (v0.118.1): a session the wall shows as live is the same one the launch path refuses to start. Covered by unit tests for the classifier plus a new Playwright integration test (`make test-integration`).

## v0.55.2

- fix(cleanup): Sweep orphaned "Starting" markers on **goals** too. The goal loop filtered on `claude_session_id`, so a goal whose marker was orphaned by a mid-launch server restart was never examined — the same defect the task sweep fixed in v0.55.1, left in the sibling code path. `run_goal` writes the marker via `set_goal_field`, so goals orphan exactly like tasks do. Reads from `StatusCache` for the same reason the task sweep does: `vault-cli goal list --output json` does not emit the field. Its cache handle is resolved independently of the task block's, which is a separate `try`, so an early failure there cannot turn the goal sweep into a `NameError`.

## v0.55.1

- fix(cleanup): The orphaned-"Starting"-marker sweep added in v0.55.0 never matched anything. It read `claude_session_started` off the `Task` objects returned by `VaultCLIClient.list_tasks()`, but `vault-cli task list --output json` does not emit that field at all — the key is absent, so every task carried `None` and the sweep skipped all of them. The API endpoint only sees the field because it enriches from the `StatusCache` after listing; the sweep now reads the same source. Verified against the live vault: v0.55.0 logged `cleared 0` with 6 orphaned markers present.
- test: Lock the sweep's data source. The v0.55.0 tests exercised `_marker_age_seconds` in isolation and never ran `cleanup_stale_sessions`, so a sweep that matched nothing still passed them. The new tests build the task the way the CLI really does (marker `None`) with the marker only in the cache, and assert the clear happens — mutation-checked to fail against the v0.55.0 code.

## v0.55.0

- fix(ui): A card no longer sits on `⏳ Starting...` after its `claude_session_id` has landed. The websocket reconnects after a drop but never replayed the events missed during the gap, and `ws.onopen` did not re-fetch — so the tab rendered its stale copy until manually refreshed. It now calls `loadCurrentView()` on reconnect (guarded so the first connect does not duplicate the page load's fetch). The window this exposes grew from ~10s to the full 2-5 min turn when vault-cli v0.117.1 began persisting the session id only after the headless turn finishes, which is what made it visible.
- fix(cleanup): Restore crash-recovery for orphaned "Starting" markers. The launch endpoint clears `claude_session_started` in its own `except` when a launch fails, but cannot cover the server restarting mid-launch; the existing sweep only inspected tasks that already had a `claude_session_id`, so an orphan was never examined and the card stuck on `⏳ Starting...` indefinitely (17 such tasks were live when this was found, several 11h and 6d old). A new sweep clears a marker with no session id once it exceeds a 45-minute TTL. The TTL is deliberately **not** the 15 minutes that shipped in July: vault-cli now blocks up to its own 30m `sessionTurnTimeout`, so any TTL at or below 30m would clear the marker out from under a live turn and bounce the card to Start mid-work. A test locks the TTL above 30m.
- feat(ui): `⏳ Starting...` now shows elapsed time (`⏳ Starting... 1:46`), so a running turn is distinguishable from a dead one at a glance. `claude_session_started` carries an ISO-8601 launch instant instead of the literal `"true"` — any non-empty value stays truthy, so the Start/Starting/Resume gate is unchanged, while the sweep gains an age to expire and the badge a number to render. Legacy `"true"` markers degrade to the bare label and are treated as expired by the sweep, which clears the already-stuck cards on the first pass. Bumps the `app.js` cache-bust token.
- test: Assert the `app.js` cache-bust token by shape rather than by literal value in all three tests that checked it. Pinning the literal made every legitimate bump fail, training the bump to be skipped — and an un-bumped token is how this repo previously shipped a fix that browsers never received.

## v0.54.0

- feat(ui): Stop prompting for a close-out reason on Complete — completing a task or goal (Complete menu action, and dragging a card into Done / Completed) now closes out directly with no reason modal, and the request bodies carry no `reason` / `gate_successor` fields. This matches the abort-only backend contract: the API accepts a reason-free completion and drops any supplied `reason`/`gate_successor`, no `--reason`/`--gate-successor` flag reaches vault-cli, and completed task/goal files stay free of `aborted_reason`/`gate_successor`. Abort is unchanged — it still opens the reason modal (reason mandatory, HTTP 400 on blank, gate-successor defaulting to `none`) and sends both fields through `patchStatus`. Frontend half of the abort-only close-out change, matching the sibling vault-cli fix; bumps the `app.js` cache-buster token so already-open boards fetch the new script.
- feat(api): Restrict the close-out reason gate to `aborted` — `completed` task/goal close-outs (complete-task, complete-goal, status → completed, phase done auto-status) now proceed without a reason and pass no `--reason`/`--gate-successor` flags to vault-cli, which no longer requires `aborted_reason`/`gate_successor` for completion (sibling vault-cli fix). Supplied close-out fields on a completed request are dropped deterministically. The `aborted` contract is unchanged: a missing/blank/whitespace reason still fails fast with HTTP 400 naming `reason` before any write starts, and the abort argv still carries both flag pairs. Backend half of the abort-only close-out change; the frontend (stop prompting on Complete) ships in a follow-up.

## v0.53.0

- feat(ui): Closing out a task or goal — Abort and Complete via the card menu, and dragging a card into Done (tasks) / Completed (goals) — now prompts for a free-text reason before the UI sends the change, and asks where any trigger / gate / threshold / recurring check the item owns moves (gate successor, `none` if nothing is inherited). Both fields are passed to vault-cli as `--reason` and `--gate-successor`, restoring close-outs against vault-cli v0.116.0+, which rejects aborted/completed writes without `aborted_reason` and `gate_successor` frontmatter. A blank or whitespace-only reason is blocked in the browser (Confirm stays disabled) and by the API (HTTP 400 naming the missing field); a missing gate-successor defaults to `none` on both sides. Non-close-out actions (Hold/Resume/defer and phase moves other than done) are unchanged. Bumps the `app.js` and `style.css` cache-bust tokens.

## v0.52.1

- fix(api): Add a 30-second time-to-live to the per-vault task and goal list caches. The cache key is the directory (or vault-root) mtime, which POSIX does not bump on in-place frontmatter edits, so a task or goal flipped to `status: next` could keep surfacing under stale in_progress/hold/completed filters until the vault-cli watcher callback happened to fire (or the server restarted). Cache entries are now `(dir_mtime, cached_at_epoch, items)` and any entry older than `_CACHE_TTL_SECONDS` (30s) is treated as a miss and re-fetched from vault-cli on the next request — a missed or delayed watcher event self-heals instead of persisting indefinitely. The watcher-callback invalidation and the synchronous cache pops on status/execute-command writes are preserved unchanged. Both `/api/tasks` and `/api/goals` share the TTL bound.

## v0.52.0

- feat(ui): Add a Sort control to the board header with three within-column orderings — Default (unchanged: urgency tier → priority for tasks, priority → id for goals), Priority (highest first), and Last modified (most-recent activity first, via the card's `activity_date` — the small grey duration each card shows). The choice persists in the URL as `?sort=` so reloads and shared links keep the order; an unknown value falls back to Default. Applies to both Tasks and Goals views through a shared comparator, with the active → upcoming → hold bucketing and recently-completed pinning preserved. Shipped as a frontend-only direct-flow change (no dark-factory — the YOLO container cannot run a browser) and verified by a new integration-marked Playwright E2E suite (`make test-integration`, `tests/test_board_sort.py`) that starts the app in-process on a random port with a mocked vault-cli and asserts reorder + URL persistence in a real browser. Adds `pytest-playwright` as a dev dependency; the decision tables (`vault-ui/CLAUDE.md`, `dark-factory/docs/choosing-a-flow.md`, vault KB) gain a frontend-only → direct carve-out. Bumps the `app.js` and `style.css` cache-bust tokens.
- feat(ui): Task and goal cards show how long it has been since anything last happened on them — a small grey duration (`<1m`, `47m`, `2h`, `4d`, `3w`) in the card footer, with the full timestamp on hover. The timestamp is the newer of the file's mtime and the mtime of the Claude session transcript named by the card's `claude_session_id` (new `activity.py`, surfaced as `activity_date` on `TaskResponse` and `GoalResponse`). Neither signal works alone: the file only changes when something is written to it, so an agent mid-turn looks stale for hours, while the transcript keeps a dead session's timestamp once that session ends. Cards with no `claude_session_id` (human tasks) and sessions whose transcript is not on this machine (cloud/container) fall back to the file mtime. `Goal` gained a `modified_date` field to make that fallback possible. Bumps the `app.js` and `style.css` cache-bust tokens.

## v0.51.2

- fix(goals): Deferred goals now disappear from the board like deferred tasks. `GET /api/goals` gained the `defer_date` filter + `upcoming_hours` window the tasks endpoint already had (future-deferred goals are hidden; in-window ones return `upcoming: true`), `loadGoals()` sends the upcoming-window value, and goal cards grey out when upcoming. In-window (upcoming) and hold goals now also sink to the bottom of their column (`active → upcoming → hold` bucketing) instead of holding their priority slot — mirroring the task ordering. Previously deferring a goal wrote `defer_date` but left the card on the board in place.

## v0.51.1

- fix(ui): Goal drag-and-drop survives a Tasks → Goals → back navigation. The Goals view rebuilds its status columns from scratch on every view switch (`renderColumnHeaders` in `app.js` removes and recreates them), but drop-target listeners were only attached once at page load, so the freshly-built columns had no `drop`/`dragover`/`dragleave` handlers and goal cards could no longer be moved between statuses. `renderColumnHeaders` now re-wires drop handlers on all columns after every rebuild (idempotent for the surviving static Tasks phase columns). Direct `?view=goals` loads and Tasks-view drag-and-drop were and remain unaffected. Bumps the `app.js` cache-bust token so already-open boards fetch the fixed script.

## v0.51.0

- feat(ui): Declutter the header on narrow viewports (laptops). Below a 1500px viewport width, hide the "Vault UI" title (pure branding) and the "Upcoming" window `<select>` (a rarely-toggled setting) via a CSS media query, so the vault/status/assignee selectors and the board columns get the reclaimed width. Full-width monitors are unchanged; the elements stay in the DOM (hidden by CSS only). Bumps the `style.css` cache-bust token.

## v0.50.1

- refactor(ui): Collapse the forked task/goal card code paths in `app.js` into one kind-parameterized path. The run (Start/Resume), dropdown-build, dropdown-action dispatch, and clear-session functions each become a single function taking `kind` and routing to `/api/${base}/…` (`task`→`tasks`, `goal`→`goals`), extending the existing `patchStatus(kind, …)` precedent. Card render is extracted into shared helpers (`sessionButtonHtml`, `cardShellHtml`) with thin kind wrappers that keep the genuinely divergent parts (task urgency tiers + Jira badge; goal on-hold styling + goal-kind dataset) — not a monolithic `createCard`. The id arg-injection guard now lives once on the merged run and clear paths and covers both kinds. Pure refactor: both boards, drag-and-drop routing, every dropdown action, Start/Resume/Reset, and the durable `claude_session_started` starting-state behave identically to before. Bumps the `app.js` cache-bust token so already-open boards fetch the collapsed script.

## v0.50.0

- feat(api): Surface durable `claude_session_started` flag for goals end-to-end: `GET /api/goals` reads it from the status cache (mirroring the task path), `POST /goals/{id}/run` sets it before mint and clears it on mint failure, `DELETE /goals/{id}/session` clears it in lockstep with `claude_session_id`, and stale-session cleanup clears it alongside the id. The flag is an invariant of the goal session lifecycle, mirroring the existing task behavior exactly. No new config or tunable — the frontend already consumes `goal.claude_session_started` (shipped v0.49.0).

## v0.49.0

- fix(ui): Goal ▶ Start button holds "⏳ Starting…" through the multi-second Claude mint instead of flashing back to Start. Adds a `startingGoals` set (mirroring `startingTasks`) that survives mid-mint re-renders (WebSocket/poll) within the tab; `createGoalCard` computes an `isStarting` state like `createTaskCard`. (Full durable/cross-tab `claude_session_started` flag for goals is a follow-up.) Bumps the `app.js` cache-bust token.
- feat(ui): Include `hold` in the default status filter (no `?status=` param) for both tasks and goals, so parked/blocked work isn't silently hidden. Goals default is now `backlog, next, in_progress, hold, completed` (adds the Hold column by default); the Tasks view-toggle default is `in_progress, hold, completed` (previously dropped `hold`, inconsistent with initial load).

## v0.48.0

- feat(ui): Render card priority as a compact `P<N>` chip in the footer meta row (next to the assignee) on both task and goal cards, replacing the standalone `Priority: N` line that wasted a full row on goal cards. No chip when priority is unset. Muted slate pill styling (`.priority-chip`), distinct from the violet hold badge. Bumps the `app.js` cache-bust token.

## v0.47.0

- feat(ui): Add Start / Resume / Reset session controls to goal cards, reaching session parity with task cards. A session-less goal shows ▶ Start; clicking it mints a real Claude session via `POST /api/goals/{id}/run` (`vault-cli goal work-on <goal> --mode headless --output json`), stores `claude_session_id` on the goal, and opens the existing Session Ready modal with a resume command — the card then flips to ▶ Resume. A goal that already has a session shows ▶ Resume and short-circuits to the modal without minting a new session. The goal dropdown lists **Reset Session** only when the goal has a session; choosing it clears `claude_session_id` via `DELETE /api/goals/{id}/session` and the card reverts to ▶ Start. Reuses the existing `showModal` / `positionAndBindMenu` / `patchStatus` / `parseErrorResponse` helpers and the existing stale-session cleanup. Bumps the `app.js` cache-bust token so already-open boards fetch the new script.
- feat(api): Add `POST /api/goals/{goal_id}/run` endpoint that mints a Claude session for a goal via `vault-cli goal work-on`, stores `claude_session_id` on the goal, and returns a `SessionResponse` with a ready-to-run resume command. Goal IDs beginning with `-` are rejected before any subprocess (argument-injection guard). Failures surface as HTTP 500 with diagnostics naming the goal id and vault.
- feat(api): Add `DELETE /api/goals/{goal_id}/session` endpoint that clears `claude_session_id` from goal frontmatter via `vault-cli goal clear` with a bounded 10s timeout. A wedged process is killed and returns HTTP 504; non-zero exit returns HTTP 500. Goal IDs beginning with `-` are rejected before any subprocess.
- test(api): Add regression tests for both goal-session endpoints covering: happy-path mint + store + resume command, goal-not-found 404, dash-prefix rejection, three diagnosable-500 cases (non-zero exit, non-JSON, no session), clear-session happy path, timeout → 504 + kill, non-zero → 500, and `GET /api/goals` continuing to surface each goal's `claude_session_id`.

## v0.46.0

- feat(ui): Add a lifecycle dropdown to goal cards and a Hold/Resume toggle to both goal and task cards. Goal cards gain a `⋮` menu (Complete / Defer / Abort / Hold Goal) mirroring the task-card menu — Complete/Defer route to a new `POST /api/goals/{id}/execute-command` fast path (`vault-cli goal complete` / `goal defer <tomorrow>`, no AI session); Abort/Hold go through the existing `PATCH /api/goals/{id}/status`. Hold is a toggle: a held item's menu instead reads **Resume** and returns it to `in_progress`. Held goals show a `⏸ HOLD` badge like held tasks. Shared `positionAndBindMenu` + `patchStatus` frontend helpers back both menus (abort refactored onto them).
- fix(ui): Render the Hold (and Aborted) status column on the Goals board whenever that status is in the active filter. Previously the board built only four fixed columns (Backlog/Next/In Progress/Completed), so a held goal was fetched but had no column to render into and silently vanished — its card and Resume action unreachable. Columns now rebuild on status-filter changes too, not just on view toggle.
- fix(api): Invalidate the per-vault goal/task list cache synchronously on a status or goal execute-command write. The cache key is the vault-root mtime, which does not change on an in-place frontmatter edit (POSIX), so an operator's own Hold/Resume/Abort change did not surface until the async watcher happened to fire — forcing a manual reload. `update_goal_status`, `execute_goal_command`, and `update_task_status` now pop their cache entry before returning.

- fix(ui): Surface `claude_session_started` to the board so the durable "Starting" state actually reaches the UI. Root cause of the flag never showing: `vault-cli task list` emits a fixed schema (status, phase, `claude_session_id`, …) and drops the custom `claude_session_started` field, so `/api/tasks` always returned `null` for it — the flag was written to frontmatter but invisible to the frontend. The `StatusCache` (the sanctioned direct-frontmatter-read path) now also caches `claude_session_started`, and `/api/tasks` enriches each task from it. For a real multi-minute task (`work-on --mode headless` only returns the session id when the skill finishes — minutes, not the ~1s a trivial task takes), the card now shows ⏳ Starting for the whole run and survives reload / second tab, flipping to Resume only when `claude_session_id` lands.

- fix(ui): Replace the transient `claude_session_starting` timestamp marker with a durable `claude_session_started` boolean flag. `vault-cli task work-on --mode headless` returns the session id in ~1s (it does not block for the whole session), so the old marker was set and cleared within the same second and never actually showed "Starting". The flag is now set to `true` before launch and left set — it is cleared only when `claude_session_id` is cleared (the clear-session endpoint and the stale-session cleanup sweep both clear it), or if the launch itself fails. Button state: `claude_session_id` → Resume; else flag set → Starting; else Start. This makes the indicator durable across reload, modal dismiss, and phase change, and stops the card reverting to "Start" while a session exists. The `claude_session_starting` TTL sweep is removed. Also bumps the `app.js` cache-bust token.

- fix(ui): Bump the `app.js` cache-bust token (`?v=`) so the v0.45.1 durable-"Starting" fix actually reaches browsers. The static mount sends no `Cache-Control`, so with the token unchanged an already-open board kept serving the pre-fix cached `app.js` and the Start button still reverted — the fix shipped server-side but never loaded client-side. Bumping the token forces a fresh fetch on the next normal page load (no hard-refresh needed).

## v0.45.1

- fix(ui): Make task card's "Starting…" state durable and server-owned. The v0.34.4 fix deleted the browser-side starting marker on modal close, so the card silently reverted to "Start" during the 30s–5min window before `claude_session_id` landed. Now the backend writes a `claude_session_starting` ISO-8601 timestamp frontmatter field before launching; the frontend derives "Starting…" from this durable field instead of ephemeral browser state. The marker is cleared in `finally` when the session starts successfully or on failure. A background cleanup sweep clears orphaned markers older than ~15 min (TTL) so crashed mid-launch processes do not leave stale indicators. Existing Start → Starting → Resume behaviour and all current tests keep working.
- fix(ui): Preserve `hold` status when dragging a card between phase columns. `update_task_phase` hardcoded `status = in_progress` for any non-`done` phase move, so dragging a held card to Execution silently cleared its hold status (regression against the v0.45.0 hold feature). Now the handler reads the current status first and leaves `hold` untouched on non-`done` moves (`done` → `completed` unchanged, everything else → `in_progress` as before). New `test_update_task_phase_preserves_hold_status` guards it.

## v0.45.0

- feat(ui): Surface `hold` tasks on the Kanban board. Held cards now render with a violet left border, 60% opacity ("parked"), and a `⏸ HOLD` chip so they're distinguishable from active work while sitting in their own phase column. `hold` is included in the default status filter (frontend `currentStatuses` + backend `/api/tasks` default) so blocked/parked work stays visible without opting in via the dropdown, and held cards sink to the bottom of each column (order: active → upcoming → hold) since they're not actionable now. New `test_list_tasks_default_filter_includes_hold` covers the backend default including `hold` and still excluding `aborted`.

## v0.44.2

- fix: Start/Run button was broken for **every** task — `vault-cli task work-on --output json` emits its result as a **pretty-printed multi-line** JSON object, but `start_vault_cli_session` parsed only the last non-empty line (`}`), so `json.loads("}")` raised `Expecting value: line 1 column 1 (char 0)` (the recurring red toast; 0 successful sessions in the logs). Replace the last-line heuristic with `_last_json_value`, which parses the whole output as one value (pretty or single-line object) and falls back to last-parseable-line for JSONL. The v0.44.1 diagnostic wrapper made this legible; this restores the button. New `tests/test_workon_json_parse.py` covers the pretty-printed regression, JSONL fallback, and empty/blank/`null` inputs.

## v0.44.1

- fix: Replace the opaque `Expecting value: line 1 column 1 (char 0)` toast with a diagnosable error. Every `vault-cli` JSON-parse site (`vault_cli_client.list_tasks`/`show_task`/`list_goals`, `tasks.start_vault_cli_session` work-on, `config.discover_vaults_from_cli`) now wraps `json.loads` — on empty/blank subprocess output it raises a `RuntimeError` naming the command, return code, stdout length + snippet, and stderr, instead of the context-free `json.JSONDecodeError`. The new `RuntimeError` is deliberately not a `ValueError` subclass, so `/api/tasks` and `/api/goals` no longer silently swallow the failure (previously a transiently-empty vault vanished from the board with no signal). Root cause was unguarded `json.loads(stdout.decode())` — guarded only `returncode != 0`, never empty output. Object-expecting parse sites (`show_task`, work-on) also guard against `null`/non-object JSON (which would otherwise crash with a context-free `AttributeError` on `result.get(...)`); list sites keep `null → []` since empty vaults legitimately emit `null`.

## v0.44.0

- feat: Resolve config file XDG-first (`~/.config/vault-ui/config.yaml`), falling back to legacy repo-root `config.yaml` — matches vault-cli convention and enables `uv tool install`-based bare `vault-ui` invocations.

## v0.43.0

- feat(ui): Replace the task-card menu's 5 "Move to" phase shortcuts with a single "Abort Task" action — drag-and-drop already covers phase moves; abort sets task status to `aborted` via new `PATCH /api/tasks/{id}/status` (mirrors the goal status endpoint). Complete/Defer unchanged.

## v0.42.1

- perf: parallelize `/api/assignees` endpoint with `asyncio.gather` — 4 vaults drop from 2.65s to 0.17s (15× faster)

## v0.42.0

- refactor: Rename project end-to-end `task-orchestrator` → `vault-ui` — pairs with `vault-cli` (two surfaces over the same vault). Python package `src/task_orchestrator/` → `src/vault_ui/`, all imports + tests + `pyproject.toml` (`[project.scripts] vault-ui = "vault_ui.__main__:main"`, `[tool.hatch.build.targets.wheel] packages = ["src/vault_ui"]`) updated. GitHub repo `bborbe/task-orchestrator` → `bborbe/vault-ui` (redirect intact). Mechanical diff: 116 files renamed (933 ins / 933 del), no behavior changes. Operators must update launchd plist `ProgramArguments` from `uv run task-orchestrator` to `uv run vault-ui` after pulling — old entry-point name no longer registered.

## v0.41.1

- fix(goals): match goal card layout to task cards — Jira badge + assignee badge render side-by-side in `card-footer-left` (was: Jira badge inline with title; assignee alone in footer). Priority meta text now uses `.goal-meta` rule (12px / `#96999e`) matching the assignee-badge visual weight instead of inheriting paragraph-default size. Goal cards with frontmatter `jira: BRO-NNNN` (or BRO-NNNN prefix in title) now render the same 🔖 issue-key link tasks already had — `extractJiraIssue()` destructure was dropping `issueKey` / `issueUrl` on the goal-card path.

## v0.41.0

- feat: Add `groupBy` selector to the kanban header — switches columns between the phase taxonomy (TODO / PLANNING / EXECUTION / AI_REVIEW / HUMAN_REVIEW / DONE, default for Tasks view) and the canonical status taxonomy (IN_PROGRESS / NEXT / BACKLOG / COMPLETED / HOLD / ABORTED, default for Goals view). Active value round-trips through the URL as `?groupBy=phase` / `?groupBy=status` and survives reload; defaults are kind-aware (tasks→phase, goals→status) and unknown values fall back to the kind default with the URL rewritten. The hard-coded `statusToColumn` aliasing map in `loadGoals` is removed in favor of a `currentGroupBy` dispatch; the `in_progress → execution` aliasing rule in `loadTasks` now applies only under `groupBy=phase`. Under `?view=goals&groupBy=phase`, goals without a `phase` field land in a single `—` column. New `tests/test_groupby_selector.py` covers selector markup, URL plumbing, kind-aware default, and the unknown-fallback rewrite.
- fix: Eliminate cross-view leak on Tasks/Goals toggle — every sidebar interaction (vault switch, status filter, assignee filter, refresh button, periodic poll, WebSocket task event, drag-drop, slash command, clear session, assign-to-me) now routes through the `loadCurrentView()` dispatcher that fires only the active view's fetch. `handleTaskUpdate`'s task-event branch early-returns when `currentView === 'goals'` so a task event arriving while on Goals view does NOT mutate the goals DOM (spec AC#3). Regression test `tests/test_cross_view_leak.py` covers all migrated call sites.
- fix: Remove redundant 'Open in Obsidian →' link from goal cards below the title — the title `<a>` is the only link on the card now (spec AC#9). Clicking the title still opens the goal file in Obsidian (spec AC#10). No new `innerHTML` write site introduced (spec Security row 1).
- fix: Drop silently-ignored `goal=` query param from `loadGoals()` requests to `/api/goals` — the endpoint accepts only `vault`, `status`, `assignee`; the param was a no-op. Network panel now shows a clean URL. The `goal=` append in `loadTasks()` is untouched (`/api/tasks` accepts it as a valid filter).

## v0.40.0

- feat: WebSocket payload now carries `item_kind: "task" | "goal"` on every broadcast — vault-cli watcher callback (which already received the kind from `vault_cli watch --types`) propagates it into the message dict, and the three explicit `broadcast` call sites in `api/tasks.py` (defer/complete fast path, assign-to-me, update phase) carry `"task"`. The frontend `handleTaskUpdate` reads the field and routes to the active view's cache only. Cache invalidation in the watcher callback is now kind-scoped: task events touch only `vault_task_cache`; goal events touch only `vault_goal_cache` — the inactive view does NOT re-fetch on every event (spec AC#9 invariant).

## v0.39.0

- feat: Add Tasks/Goals view toggle to the board — top-of-board control switches between the existing Tasks view and a new Goals view that renders goal cards in the same status columns. Active view encoded in URL as `?view=tasks` / `?view=goals`; deep-linking to `?view=goals` lands in the Goals view without first firing `/api/tasks` (single in-flight fetch). Goal cards are read-only (no Start/Resume button, no drag), reusing the existing task-card rendering path and the same `obsidian://` URL encoding. Per-view caches ensure editing a goal does NOT re-fetch tasks and vice versa.

## v0.38.0

- feat: Add `GET /api/goals` endpoint mirroring `/api/tasks` (same `vault` / `status` / `assignee` query params; new `GoalResponse` shape with `status`, `priority`, `defer_date`, `target_date`, `completed_date`, `obsidian_url`, `vault`, `claude_session_id`, `assignee`; missing frontmatter fields surface as `null` per spec Failure Mode row 1). Per-vault mtime-keyed goal cache on `app.state.vault_goal_cache`, invalidated alongside the existing task cache by the vault-cli watcher. `Goal` dataclass gains the new fields with `None` defaults — backwards-compatible. `/api/tasks` and `TaskResponse` byte-identical to pre-spec.

## v0.37.0

- feat: Add `LOG_LEVEL` env var (`DEBUG | INFO | WARNING | ERROR`, case-insensitive; default `INFO`) read at startup and applied to both Python's root logger and uvicorn — bump to `DEBUG` to trace HTTP requests and the long-running headless `vault-cli task work-on` subprocess live. Stream the headless subprocess's stdout/stderr line-by-line at DEBUG (1 MiB per-line buffer, non-UTF8 tolerated) instead of buffering in `communicate()` — operator no longer waits 60–180s in the dark when starting a session from the UI. Other short-running vault-cli call sites are unchanged.

## v0.36.0

- feat: Embed task title as `-n <title>` in the resume command emitted by the orchestrator, so the launched Claude Code session shows the task title in its prompt box, `/resume` picker, and terminal title from the first turn — eliminates the per-session manual `/rename`. Empty / missing titles omit the flag, leaving the command byte-identical to before. Affects both the Start button (`POST /api/tasks/{id}/run`) and the `work-on-task` / `create-task` slash commands; fast-path `defer-task` / `complete-task` are unchanged.

## v0.35.0

- feat: Add upcoming-window dropdown to kanban header (Off · 2h · 4h · 8h · 12h · 24h) so the operator picks how far ahead deferred tasks should appear as greyed-out upcoming cards. Setting persists in localStorage. New `upcoming_hours` query param on `/api/tasks` (int, 0–168, default 8 preserves current behavior). `upcoming_hours=0` hides all deferred tasks regardless of how soon they are due — fixes the cross-midnight asymmetry where deferring to tomorrow only hid the card if you did it before 16:00 local

## v0.34.6

- fix: Click on the loading-modal or session-modal backdrop now closes the modal — previously only the small × button worked

## v0.34.5

- fix: Wrap Session Ready modal's task title in `<code>` so it gets the same dark-box styling as the other code boxes (visual consistency)
- fix: Add `user-select: all` to Session Ready modal's code boxes so a single click selects only the boxed content (task title, session ID, executed command, handoff command) — previously double-click extended selection into surrounding labels like "Session ID:"

## v0.34.4

- fix: Clear stale `startingTasks` Set entry on Executing-Command modal close + treat the Set as a hint rather than ground truth in the render guard so the Start button transitions to Resume once the backend's `claude_session_id` lands, even when the user dismisses the modal early

## v0.34.3

- fix: Invalidate per-vault task cache from the vault-cli watcher callback so in-place frontmatter edits (drag-and-drop phase/status changes) appear in the UI on the next refresh; directory mtime alone does not detect such writes under POSIX semantics

## v0.34.2

- perf: Replace serial per-vault loop in GET /api/tasks with asyncio.gather concurrent fan-out; warm p50 drops from 270-330 ms to single-vault dominated latency
- perf: Add per-vault mtime-keyed in-process cache to GET /api/tasks; cache hit skips the vault-cli subprocess and invalidates automatically when a task file is created, modified, or deleted
- refactor: Move per-vault task cache from module global to FastAPI app.state for constructor-injection; tests no longer reach into module private names
- fix: Drop status_filter kwarg from cache-miss list_tasks call to make the cache contract explicit (stores unfiltered raw list); closes pr-reviewer cache-key-missing-status-filter finding on PR #6
- fix: Narrow asyncio.gather result re-raise from BaseException to RuntimeError so KeyboardInterrupt / SystemExit / CancelledError do not accidentally surface through GET /api/tasks

## v0.34.1

- fix: `derive_claude_project_dir` now encodes `session_project_dir` to `~/.claude/projects/<encoded>` instead of returning it as-is. Previous behavior treated the obsidian vault path (e.g. `~/Documents/Obsidian/Personal`) as the claude project dir, so every cleanup pass cleared valid UUIDs in family/openclaw/trading tasks and the watcher resolver could never find a matching session.
- fix: vault-cli `work-on` success-without-session now surfaces the underlying warnings (e.g. "claude session starter unavailable — claude script not found in PATH") instead of the opaque "returned no session_id" UI toast.

## v0.34.0

- feat: Flip Kanban board to canonical vocabulary — status dropdown shows `next`/`backlog` in place of `todo`; EXECUTION column replaces "In Progress"; right-click "Move to" emits `phase=execution`; old on-disk `in_progress` phase aliases to EXECUTION on display; status filter URL always emits explicit `?status=` params

## v0.33.0

- feat: Accept status alias `next` alongside `todo` in default filter and `?status=next` queries; accept phase alias `execution` alongside `in_progress` in `?phase=execution` queries and valid-phase list — both old and new canonical values are first-class forever

## v0.32.0

- fix: Assignee dropdown now lists all assignees from the selected vault(s), not just those visible in the current filter — new GET /api/assignees endpoint sources the option set independently of `/api/tasks`. Fixes collapse to "All + Unassigned" when the Unassigned filter was active.

## v0.31.0

- feat: Assignee filter dropdown in the Kanban header — multi-select with one row per distinct assignee in the loaded task set, plus an "Unassigned" row for the empty-token filter; fixes the UX dead-end where `?assignee=` could not be cleared from the UI

## v0.30.0

- feat: Migrate vault-cli watcher subprocess from `task watch` to `watch` — dispatches events on the new `type` field; goal frontmatter changes now resolve display-name `claude_session_id` to UUID instantly via the watcher path instead of waiting up to 5 minutes for the cleanup loop. The cleanup loop stays as a backstop for events that arrive while the watcher is offline.

## v0.29.0

- feat: Frontend reads goal filter from URL — ?goal= param round-trips end-to-end (parse on load, forward to /api/tasks, preserve through updateURL writebacks); URL-driven only, no new UI controls

## v0.28.0

- feat: Add goal filter to GET /tasks — new goals field on TaskResponse (wiki-link brackets stripped at parse time), goal query param accepts repeated and comma-separated forms, filters by set membership with OR semantics

## v0.27.0

- feat: Status filter dropdown in the Kanban header — mirrors the vault dropdown UX, multi-select checkboxes for todo/in_progress/completed/hold/aborted, no need to hand-edit URL

## v0.26.0

- feat: Frontend reads multi-value status from URL — supports `?status=todo,in_progress` and `?status=todo&status=in_progress`; default behavior (`in_progress,completed`) unchanged when no status param present

## v0.25.0

- fix: Replace blocking alert() dialogs with non-blocking error toasts; drop redundant "Failed to X:" prefixes — backend stderr is now surfaced directly via showToast(message, true)

## v0.24.0

- fix: Surface real backend error messages in UI alerts — adds `parseErrorResponse()` helper, replaces generic "Failed to execute command" with actual stderr (e.g. "Error: incomplete subtasks: 11 pending" from vault-cli refusals); also replaces raw `{"detail": "..."}` JSON envelopes shown verbatim at four other fetch callsites

## v0.23.0

- feat: One-click "Assign to me" on unassigned task cards — adds `PATCH /tasks/{id}/assign-to-me` endpoint and inline link rendered in the assignee badge slot when a card has no assignee; clicking sets `assignee` to the configured `current_user` via vault-cli and re-renders the board

## v0.22.0

- feat: Support multi-value assignee URL params in Kanban board — repeated `?assignee=a&assignee=b` form is now read, stored, forwarded to the API, and written back to the URL; empty-token (`?assignee=`) unassigned marker round-trips correctly

## v0.21.0

- feat: Unify GET /tasks filter syntax — status, phase, and assignee now accept both repeated (?x=a&x=b) and comma-separated (?x=a,b) forms; assignee empty-string token matches unassigned tasks; vault gains comma-split support alongside existing repeated-param support

## v0.20.1

- fix: Suppress noisy traceback when a vault has no `Goals/` directory; downgraded to a debug log per cleanup cycle. Other `vault-cli goal list` failures still log at error level with traceback.

## v0.20.0

- feat: Extend cleanup loop to resolve and clear stale `claude_session_id` values on goals, matching task parity — display names are resolved to UUIDs on each cleanup pass (up to one cleanup-cycle latency); unresolved names and stale UUIDs are cleared

## v0.19.0

- feat: Add `Goal` dataclass to models and extend `VaultCLIClient` with `list_goals`, `set_goal_field`, `clear_goal_field` methods for vault-cli goal subcommand integration

## v0.18.6

- fix(test): replace hardcoded `defer_date="2026-05-01"` in `test_list_tasks_filters_deferred` with a dynamic future date (`date.today() + 30 days`). The hardcoded date was in the past as of 2026-05-05, so the deferred task was correctly returned by the API and the assertion failed.

## v0.18.5
- fix: Handle null response from vault-cli task list for vaults with no tasks
- chore: Add uv cache mount to dark-factory config
- chore: Use hatch-vcs for dynamic versioning from git tags
- chore: Add autoRelease to dark-factory config

## v0.18.4
- fix: Prefix resume command with `cd <session_project_dir>` when set so Claude finds the session file

## v0.18.3
- fix: Use `session_project_dir` from vault-cli config to resolve Claude session files when the vault's sessions land in a non-default project directory

## v0.18.2
- fix: Default `/api/tasks` status filter to include completed tasks so the Done column is populated when no `?status=` param is given
- fix: Use `completed_date` field (with `modified_date` fallback) for the 8-hour recency cutoff on completed tasks
- fix: Replace multi-status `--all`+Python-filter approach with repeated `--status` flags so vault-cli handles filtering natively

## v0.18.1
- fix: Update status when dragging tasks — moving to done sets status=completed, moving elsewhere sets status=in_progress

## v0.18.0
- feat: Show recently completed tasks (completed within last 8h) at bottom of Done lane with green border and reduced opacity

## v0.17.0
- feat: Add "Only" button to vault selector items that selects a single vault on hover-click, and make "All" checkbox a true toggle that unchecks all vaults when all are selected
- feat: Show tasks deferred within the next 8 hours at the bottom of their Kanban lane with grey border and reduced opacity; tasks deferred beyond 8 hours remain hidden

## v0.16.0
- feat: Replace single-select vault dropdown with multi-select checkbox dropdown supporting multiple vault filtering, URL persistence via repeated `?vault=` params, and localStorage migration from old `selectedVault` key

## v0.15.0
- feat: Add `PATCH /tasks/{task_id}/session` endpoint that stores a `claude_session_id`, resolving display names to UUIDs via `session_resolver` before persisting
- feat: Wire eager session ID resolution into vault-cli watcher callback so display-name session IDs are resolved to UUIDs after each file change event

## v0.14.1
- fix: Clear non-UUID (display-name) `claude_session_id` values immediately in cleanup loop without checking file existence

## v0.14.0
- feat: Add `session_resolver` module with `is_uuid()` and `resolve_session_id()` for resolving Claude session display names to UUIDs by scanning `.jsonl` files in the project directory

## v0.13.0
- feat: Add date-urgency colored left-border indicators on Kanban task cards (red=overdue, amber=due today, blue=scheduled) with urgency-first sort within each column

## v0.12.6
- fix: Show loading spinner modal during session creation in Start button flow
- fix: Keep Start button in "Starting..." state across card re-renders

## v0.12.5
- fix: Map vault-cli `name` field to task `id` and `title` in VaultCLIClient parser

## v0.12.4
- refactor: Replace watchdog-based `TaskWatcher` with `VaultCLIWatcher` subprocess wrapper around `vault-cli task watch`; remove `watchdog` dependency and `obsidian/` package

## v0.12.3
- refactor: Replace `ObsidianTaskReader` direct file access with `VaultCLIClient` async subprocess wrapper for all task list/read/update operations; remove `task_reader.py`

Please choose versions by [Semantic Versioning](http://semver.org/).

* MAJOR version when you make incompatible API changes,
* MINOR version when you add functionality in a backwards-compatible manner, and
* PATCH version when you make backwards-compatible bug fixes.

## v0.12.2
- refactor: Replace `claude-agent-sdk` session management with `vault-cli task work-on --mode headless` subprocess calls; remove `SessionManager`, `claude/` package, and `claude-agent-sdk` dependency

## v0.12.1
- refactor: Inherit `claude_script` from vault-cli registry instead of duplicating it in `config.yaml`; the key is now read from `vault-cli config list` JSON output with `"claude"` as fallback

## v0.12.0
- feat: Add assignee-aware stale session cleanup — sessions belonging to other users are always cleared; current user's sessions are only cleared when the `.jsonl` file is missing
- feat: Add `discover_current_user` to config and populate `Config.current_user` from `vault-cli config current-user` at startup

## v0.11.0
- feat: Discover vault `path`, `tasks_dir` from `vault-cli config list --output json` at startup instead of duplicating them in `config.yaml`; task-orch config now only holds orch-specific overrides (`claude_script`, `vault_name`)
- refactor: Remove dead `claude_cli` field from `Config` dataclass

## v0.10.1
- refactor: Remove duplicate `stale_session_cleaner.py` module and its wiring from `factory.py`
- fix: Use exact vault name (no `.lower()`) in `cleanup.py` vault-cli args to support mixed-case vault names like "Family"

## v0.10.0
- feat: Wire `StaleSessionCleaner` into `lifespan` context manager in `factory.py` as a tracked `asyncio.Task` that runs on startup and is cancelled gracefully on shutdown

## v0.9.0
- feat: Add `StaleSessionCleaner` class with `run_once()` and `run_loop()` async methods to detect and clear stale `claude_session_id` values whose `.jsonl` session files no longer exist under `~/.claude/projects/`

## v0.8.0
- feat: Add background cleanup loop that detects and clears stale `claude_session_id` values from task frontmatter when the corresponding Claude session `.jsonl` file no longer exists

## v0.7.12
- chore: Migrate from deprecated `claude-code-sdk` to `claude-agent-sdk`, rename `ClaudeCodeOptions` to `ClaudeAgentOptions`, replace direct `__aenter__`/`__aexit__` calls with `AsyncExitStack` in `Session` and `SessionManager`, and update model alias `"sonnet"` to explicit `"claude-sonnet-4-5"`

## v0.7.11
- docs: Update README with Prerequisites section, correct `make sync` target, and config.yaml-based configuration documentation

## v0.7.10
- refactor: Extract `_read_file` helper in `ObsidianTaskReader` and delegate `update_task_phase` to `_update_task_frontmatter`, eliminating duplicated UTF-8/latin-1 fallback read logic

## v0.7.9
- refactor: Add `StatusCache.count()` public method and replace `cache._cache` private access in `reload_cache()` with it

## v0.7.8
- refactor: Remove dead `create_claude_client_factory()` from `factory.py` and update integration tests to construct `ClaudeSDKClient` directly
- fix: Add `exc_info=True` to `stop_task_watchers()` error log for full stack traces on watcher shutdown failures

## v0.7.7
- refactor: Delete dead `executor.py` module (`ClaudeExecutor`, `ClaudeCodeExecutor`) and remove `get_executor()` from factory; `SessionManager` is the sole session management mechanism

## v0.7.6
- fix: Snapshot `active_connections` before iteration in `broadcast()` to prevent `RuntimeError` on concurrent mutation; add `exc_info=True` to failed-send warnings in `broadcast()` and `send_personal()`

## v0.7.5
- refactor: Replace `sys.exit(1)` in `load_config()` with `FileNotFoundError`, move wiring into `main()` so the error is catchable at the composition root

## v0.7.4
- refactor: Move all function-body imports in `tasks.py` to module level and add `get_status_cache` to factory import block

## v0.7.3
- refactor: Add command routing comment and 400 guard for unknown commands in `execute_slash_command`; replace generic else prompt with explicit `work-on-task` branch

## v0.7.2
- refactor: Replace `reader.update_task_phase()` in PATCH `/tasks/{id}/phase` with `vault-cli task set <task> phase <value>` subprocess call, making vault-cli the single source of truth for all task mutations

## v0.7.1
- refactor: Remove dead defer-task and complete-task branches from Claude session path in execute_slash_command

## v0.7.0
- feat: Show success toast and refresh task list instead of session modal when vault-cli fast path returns empty session_id

## v0.6.0
- feat: Replace Claude Code session path for defer-task and complete-task with direct vault-cli subprocess calls for millisecond-speed execution
- feat: Add `vault_cli_path` field to `VaultConfig` (default `"vault-cli"`) for configurable binary path
- feat: Broadcast `task_updated` WebSocket event after successful vault-cli defer/complete so the UI refreshes automatically

## v0.5.4
- fix: Accept full ISO datetime strings in defer_date frontmatter field (e.g. `2026-03-08T21:35:32.742132+01:00`)

## v0.5.3
- Add external config.yaml support with hard exit and helpful error if missing
- Add config.yaml.example with all configurable fields documented
- Remove hardcoded vault defaults in favour of config.yaml
- Add tests for config loading, vault parsing, and missing file error

## v0.5.2
- Fix slow task session creation by returning session_id immediately without waiting for Claude response
- Add session status tracking (initializing/ready) to task frontmatter for better UI feedback
- Fix resource leak by properly cleaning up Claude SDK client in background tasks
- Fix race condition by combining session_id + status updates into single frontmatter write
- Make all file I/O operations async using asyncio.to_thread() to prevent event loop blocking

## v0.5.1
- Add priority-based sorting for tasks within each Kanban column
- Fix mypy type annotation for cache reload endpoint

## v0.5.0
- Add in-memory status cache for fast blocker resolution across all hierarchy levels
- Extend file watchers to monitor 21-24 folders (Themes, Objectives, Goals, Tasks)
- Add POST /api/cache/reload endpoint for manual cache refresh
- Replace disk I/O with O(1) cache lookups for blocked_by field validation

## v0.4.4
- Fix task menu dropdown positioning to flip upward when near viewport bottom
- Fix menu positioning to stay within viewport bounds horizontally

## v0.4.3
- Use `--tool` flag for slash commands (machine-readable JSON output)
- Set phase to `human_review` on command failure
- Add create-task command support
- Migrate from deprecated on_event to lifespan context manager
- Fix loading modal dismiss not preventing session modal popup

## v0.4.2
- Add fallback polling every 60 seconds in case WebSocket misses updates

## v0.4.1
- Fix phase filtering to include tasks with invalid phase values (defaults to todo)
- Add test for tasks with defer_date=today inclusion
- Add test for invalid phase handling (phase: banana)
- Add test documenting status/phase mismatch behavior

## v0.4.0
- Add multi-vault support with "All" option in dropdown
- Add URL parameter filtering for vault (supports multiple `?vault=X&vault=Y`)
- Add assignee URL parameter filtering (`?assignee=name`)
- Add clickable assignee badges to filter tasks by assignee
- Add vault field to TaskResponse model for proper task identification
- Add 5 comprehensive tests for vault and assignee filtering
- Fix phase filtering to only show tasks without phase in todo column
- Improve WebSocket updates to handle multi-vault filtering

## v0.3.0
- Add slash command execution API endpoint with success/failure parsing
- Add loading modal with spinner and close button for command execution
- Add status message display in session modal (success/failure feedback)
- Add absolute date calculation for defer-task (tomorrow = YYYY-MM-DD)
- Fix defer_date field reading in task reader
- Improve slash command UX (non-blocking close, background execution)

## v0.2.0

- Add assignee display with 👤 icon badge in task cards
- Add Jira issue extraction from task titles with clickable 🔖 badges
- Add project domain mapping (BRO→seibertgroup.atlassian.net, TRADE→borbe.atlassian.net)
- Add configurable claude_script per vault (defaults to "claude")
- Add clickable task titles that link to Obsidian (entire title, not just icon)
- Add "Complete Task" and "Defer Task" slash command actions to dropdown menu
- Add status normalization (in-progress/inprogress/current → in_progress)
- Add executed command display in session modal
- Improve UI spacing for compact Jira-style layout
- Move menu button (⋮) to top-right corner of cards
- Replace 📝 icon with subtle ↗ arrow icon

## v0.1.0

- Add FastAPI web UI for viewing and managing Obsidian tasks
- Add vault configuration with support for multiple Obsidian vaults
- Add task filtering by status, phase, and defer dates
- Add Obsidian task reader with frontmatter parsing (status, phase, priority, dates)
- Add "Run Task" button to launch Claude Code sessions via Claude SDK
- Add persistent session UUIDs in task frontmatter (claude_session_id field)
- Add "Resume" buttons for continuing existing Claude sessions
- Add file watching with watchdog for real-time task directory monitoring
- Add WebSocket support for live UI updates without manual refresh
- Add connection status indicator (green/red dot) for WebSocket
- Add asyncio.run_coroutine_threadsafe for thread-safe event broadcasting
- Add comprehensive type hints and mypy type checking
- Add pytest test suite with task reader and API tests
- Add GitHub Actions workflow for CI/CD
