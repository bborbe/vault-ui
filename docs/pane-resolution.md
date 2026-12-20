# Pane resolution

`pkg/pane` resolves a card's Claude session id to the WezTerm pane that session
runs in, so the board's jump control can focus it. The answer comes from
claude-wrapper: `GET /api/1.0/sessions/{id}/pane` resolves the session to a
pane, and `POST /api/1.0/sessions/{id}/jump` activates it. vault-ui runs no
`wezterm` subprocess and reads no registry directory of its own.

There is no background pane work of any interval. A list build resolves the
panes of the rows it is about to publish, and a click resolves fresh; both
happen on demand, never on a timer. Resolved answers are cached for
`DefaultPaneCacheTTL` (30 s) in `pkg/pane` keyed by session id: claude-wrapper
answers pane lookups one at a time (~170 ms each), so resolving every live row
on every list request cost ~2 s for a board with a dozen live goals. A
successful answer and a definite `no-pane` / `not_found` answer are cached; a
transport failure is not.

## When a pane is resolved

- A list response now carries pane availability, so the board offers a jump
  control only on a card whose session actually has a terminal. The list path
  resolves the panes of its live sessions once per snapshot build (and once per
  session-generation refresh) with one `ResolveAll` batch: a cached session id
  costs no request, and each miss issues one `GET /api/1.0/sessions/{id}/pane`
  with at most `DefaultResolveConcurrency` (8) lookups in flight at once, under
  the `DefaultBatchTimeout` (10 s) batch budget. `/api/tasks`, `/api/goals` and
  `/api/topics` each carry the resulting `jump_pane` on a live row and `null`
  otherwise.
- The click path does not resolve a pane at all: the jump is addressed by
  session id and `POST /api/1.0/sessions/{id}/jump` asks claude-wrapper to
  activate the pane it resolves. The route is
  `POST /api/{tasks,goals,topics}/{id}/jump`; all three kinds share one service
  path that passes the session id to the wrapper and never handles a pane id or
  a credential.
- The resolver's seam is:

  ```go
  Resolve(ctx context.Context, sessionID string) (string, bool)
  ResolveAll(ctx context.Context, sessionIDs []string) map[string]string
  ```

  `Resolve` returns `("", false)` for every failure and `(paneID, true)` on a
  pane answer. `ResolveAll` is the batch form the list path uses: one
  `GET /api/1.0/sessions/{id}/pane` per uncached live session, keyed by the
  caller's own session id, with an unresolved id simply absent.
- **The wrapper's answer is the answer.** A session with no pane is reported by
  the wrapper as a typed `no-pane` 404; vault-ui maps that to "no pane" and
  never reinterprets it. There is no registry read, no `wezterm cli list`, and
  no title matching in vault-ui.
- **The legacy path, for reference only.** Earlier builds read the harness
  session registry to recover a session's name and matched it against
  `wezterm cli list --format json` pane titles. That derivation is gone; the
  wrapper now owns it.
- The composition root wires it in `pkg/factory`: `factory.CreatePaneResolver`
  builds the resolver from the shared claude-wrapper client. It is handed to
  `CreateAPIHandler` as the `paneResolver` parameter for the board's
  `jump_pane` stamping. The mutation service receives a separate wrapper-backed
  `JumpClient` that is addressed by session id.
- Failure contract: when the wrapper answers `no-pane`, the jump answers `409`
  with `"no pane resolves for this session"`, and the frontend surfaces it as a
  visible error on the card. Any other jump failure answers `502`. The jump
  control follows pane availability, not session state, so a live session whose
  pane cannot currently be resolved shows no control until the next build.

## Session state freshness

- The live session ids are held in memory in `pkg/sessionstate`. They come from
  the attention store (`pkg/heartbeat`, `GET /api/1.0/session-heartbeat`, base
  URL from `ATTENTION_STORE_URL`), **not** from the harness registry directory:
  the store is the single source every liveness reader shares and also carries
  the heartbeats a cluster session posts. The state is read once at startup and
  re-read every 15 seconds (`DefaultRescanInterval`). The poll is one localhost
  GET; the wrapper's liveness read (`GET /api/1.0/liveness`) keeps its own 60 s
  cadence (`sessionsnapshot.SessionRefreshInterval`). Nothing is persisted to
  disk.
- Staleness bounds:
  - A change in the store is visible after at most one poll interval
    (`DefaultRescanInterval`, 15 s). An HTTP source cannot beat a poll, so the
    watcher polls rather than watching a directory.
  - On a change the watcher first syncs the store listing into the session
    snapshot (`SyncRegistry`, no liveness read), then pushes the refresh frame. The
    read the frame triggers is therefore classified from the new live set. Before
    this, the frame was served from a snapshot up to 60 s older: a just-resumed
    headless worker the store had seen not-live read `quiet` (`▶ Resume`, no
    `⏹ Stop`), and the snapshot's later catch-up pushed no frame of its own.
  - A read that cannot reach the store is not fatal and never clears the ids:
    the state keeps the last known set, marks it non-authoritative, and the next
    poll retries. The board reads that flag so an unreachable store renders
    "cannot tell" rather than a Resume
    ([`liveness-classification.md`](liveness-classification.md) § An unreachable
    store is "cannot tell", not "dead").
  - A store that is unreachable at startup starts the state empty-but-unknown,
    and a later successful poll fills it.
- The Live badge reads from this state. The jump control's availability follows
  pane availability instead (see § When a pane is resolved); losing a pane never
  changes the badge. When the live set — or its authoritative flag — actually changes, the watcher
  pushes a refresh frame to connected browsers — two frames per configured vault
  (`task` and `goal`), each of which triggers one list reload in a browser
  viewing that kind. Both kinds are needed because the frontend dispatches a
  frame by `item_kind` and ignores the other kind. The frame reuses the existing
  watcher-frame shape, so no new protocol is introduced. The initial read pushes
  nothing: only a later change is worth a frame.
- The classification contract is unchanged and is documented in
  [`liveness-classification.md`](liveness-classification.md): the same four
  outcomes, the same signal order, the same five-minute window. Only where the
  live ids are read from moved — `ClassifySessionState` takes them as a
  parameter either way, so it is unaffected.
- The `ps` scan stays only for process termination; it is no longer a liveness
  source and is not part of this state.
