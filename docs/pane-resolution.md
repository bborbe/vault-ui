# Pane resolution

`pkg/pane` resolves a card's Claude session id to the WezTerm pane that session
runs in, so the board's jump control can focus it. The answer comes from
claude-wrapper: `GET /api/1.0/sessions/{id}/pane` resolves the session to a
pane, and `POST /api/1.0/sessions/{id}/jump` activates it. vault-ui runs no
`wezterm` subprocess and reads no registry directory of its own.

The board keeps no per-request pane work: claude-wrapper's batch row-state
answer is refreshed off the request path on a short timer while a board client
is connected (every 15 seconds, with a 60-second overall limit), and a list read
renders the cached pane verbatim. With no board client connected the poller
makes no request. A click jumps by session id, and the running read-back route
reads the page's own state directly from vault-api.

## When a pane is resolved

- `jump_pane` arrives on each list row from the board's cache of claude-wrapper's
  batch `POST /api/1.0/row-states` answers, alongside `session_state` and
  `session_type`. The board renders it verbatim: `/api/tasks`, `/api/goals` and
  `/api/topics` carry `jump_pane` on a live interactive row and `null` otherwise.
  The request path makes no wrapper call; the cache is refreshed on a timer off
  the request path.
- The click path does not resolve a pane at all: the jump is addressed by
  session id and `POST /api/1.0/sessions/{id}/jump` asks claude-wrapper to
  activate the pane it resolves. The route is
  `POST /api/{tasks,goals,topics}/{id}/jump`; all three kinds share one service
  path that passes the session id to the wrapper and never handles a pane id or
  a credential. `pkg/pane`'s `NewWrapperJumper` is the production `JumpClient`.
- **The wrapper's answer is the answer.** A session with no pane is reported by
  the wrapper as a typed `no-pane` 404; vault-ui maps that to "no pane" and
  never reinterprets it. There is no registry read, no `wezterm cli list`, and
  no title matching in vault-ui.
- **The legacy path, for reference only.** Earlier builds read the harness
  session registry to recover a session's name and matched it against
  `wezterm cli list --format json` pane titles. That derivation is gone; the
  wrapper now owns it.
- Failure contract: when the wrapper answers `no-pane`, the jump answers `409`
  with `"no pane resolves for this session"`, and the frontend surfaces it as a
  visible error on the card. Any other jump failure answers `502`. The jump
  control follows pane availability, not session state, so a live session whose
  pane cannot currently be resolved shows no control until the next build.

## Session state freshness

The board owns a thread-safe row-state cache refreshed off the request path.
Each per-vault build or list observes every row of that vault and kind that some
view can show (rows with a non-empty `claude_session_id`, without completed rows
outside the Done window), whatever the request filters. Aborted tasks are the
exception: they are observed only by a list that asks for them, so a list without
them drops their session fields until the next one that does. The poller runs
only while a board client's `/api/events` stream is connected: it calls
claude-wrapper's batch `POST /api/1.0/row-states` every 15 seconds under one
overall 60-second timeout, in batches of at most 2,000 rows that may take
20 seconds each. When the last client disconnects the polled set and cached
answers are dropped, so an unwatched board makes no request; the first read
after a client connects fetches before answering, bounded to a short wait so an
unanswered row stays absent or stale, never current; and a Start, Stop or mode
click (its write and its reconcile nudge) refreshes at once instead of waiting
for the interval. Each batch stands alone: the rows of a
failed batch keep their last answer, marked stale (`session_state_stale: true`)
instead of turned into `unknown` or "not live", and all other rows update. A row the wrapper has never answered
has `null` session fields. The request path reads the cache and makes no wrapper
call and no per-row decision. The attention store, the session snapshot, the
classifier and their timers are gone. The list build's transcript probe for
`activity_date` comes from claude-wrapper's batched `POST /api/1.0/activity`
endpoint.

## Opening and closing the tab

`POST /api/{tasks,goals,topics}/{id}/attach` and `…/detach` open or close the tab of
the session the card's page records, and leave the session running. They are
addressed by session id and forwarded to claude-wrapper's
`POST /api/1.0/sessions/{id}/{attach,detach}`, which owns every decision.

- `204` — done.
- `409` — claude-wrapper declined and changed nothing; the detail is its reason
  (session ended, not held by dtach, open in another terminal, no tab), or the card
  records no session.
- `403` cross-origin, `404` unknown page, `502` any other failure, including a
  claude-wrapper too old to know the routes.

List rows carry `detachable`: `true` when dtach holds the live session.
