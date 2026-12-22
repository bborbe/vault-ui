# Pane resolution

`pkg/pane` resolves a card's Claude session id to the WezTerm pane that session
runs in, so the board's jump control can focus it. The answer comes from
claude-wrapper: `GET /api/1.0/sessions/{id}/pane` resolves the session to a
pane, and `POST /api/1.0/sessions/{id}/jump` activates it. vault-ui runs no
`wezterm` subprocess and reads no registry directory of its own.

There is no background pane work of any interval. A list build renders the
pane claude-wrapper's per-row row-state answer carries, and a click jumps by
session id; both happen on demand, never on a timer.

## When a pane is resolved

- `jump_pane` arrives on each list row from claude-wrapper's per-row
  `GET /api/1.0/row-state` answer, alongside `session_state` and `session_type`.
  The board renders it verbatim: `/api/tasks`, `/api/goals` and `/api/topics`
  carry `jump_pane` on a live interactive row and `null` otherwise. There is no
  separate pane-resolution batch in the board build.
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

Session state no longer has a vault-ui-side freshness loop. Each card's
`session_state`, `session_type` and `jump_pane` are read verbatim from
claude-wrapper's per-row `GET /api/1.0/row-state` endpoint during the board
build; a failed call renders `unknown`, and a row the wrapper cannot address
reads `no session`. The attention store, the session snapshot, the classifier
and their timers are gone. The list build's transcript probe for `activity_date`
comes from claude-wrapper's batched `POST /api/1.0/activity` endpoint.
