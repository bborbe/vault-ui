# `claude_session_started` marker lifecycle

## What the marker is

`claude_session_started` is an ISO-8601 launch instant stored in a task's or
goal's frontmatter (e.g. `2026-09-03T09:30:00+00:00`). Its meaning is "a launch
turn is in flight". Every non-empty value is truthy, so legacy `true` markers
(written before 2026-08-29) still render "Starting…" on the board; the cleanup
sweep treats an unparseable marker as expired, because it cannot belong to a
turn started after this release.

The board uses it to decide whether a card shows "Starting…": a set marker
means the launch turn has not returned, so the card is not resumable.

## Concurrent writers

The task/goal files are shared state written by more than one process. The
writers that matter here:

- **vault-ui** — the server. Writes the marker via `set_field`/`clear_field`
  (task) and `set_goal_field`/`clear_goal_field` (goal), and via the `task
  clear`/`goal clear` vault-cli subprocesses.
- **launched Claude session** — writes `claude_session_id` mid-turn via the
  assistant, so a task can gain a session id while its launch turn is still
  running.
- **obsidian-git** — auto-commit + merge. Commits local changes and pulls
  commits from the remote.
- **git-rest** — a separate writer on the remote (e.g. the same vault edited
  from another machine) whose commits obsidian-git's merge pulls into the
  local file.

## Set and clear paths

- **run_task** — sets the marker before launching the headless turn, clears it
  on return (success or failure alike).
- **run_goal** — sets the marker before minting the goal turn, clears it on
  return.
- **session reset** — `DELETE /api/tasks/{id}/session` and
  `DELETE /api/goals/{id}/session` clear the marker in lockstep with
  `claude_session_id`.
- **take-over of a Starting card** — `POST /api/tasks/{id}/take-over` and
  `POST /api/goals/{id}/take-over` end the in-flight launch turn (a targeted
  termination through claude-wrapper's `POST /api/1.0/terminate`, which resolves
  the card's session id from the harness registry and falls back to the one
  session registered under the card's title) and then clear the marker
  themselves. The board runs no `ps` scan and signals no pid of its own: the
  wrapper owns the registry read and the pid-identity check, and answers
  `terminated`, `already-gone` or a `refused:` token. The launch endpoint's own
  clear runs when its subprocess returns, but that is not
  enough for a take-over: the launch may be hung (vault-cli blocks until the turn
  finishes, capped by its 30m `sessionTurnTimeout`), or the marker may be a
  post-restart orphan whose `run_task` coroutine no longer exists. Clearing here
  is what returns the card to `▶ Resume` immediately instead of leaving it inert
  until the TTL sweep. The registry record is marked FINISHED first, so a marker
  a later obsidian-git merge restores is suppressed by the list endpoints and
  re-cleared by the next sweep — the same convergence a self-returning launch
  gets. When the launch pinned a uuid the frontmatter had not caught up with,
  take-over writes that uuid into `claude_session_id`, so the card and the
  session the operator resumes agree.

  **That write must be the last one to the file.** The take-over SIGTERMs the
  launch, and `vault-cli work-on` answers a failed turn with a compensating
  clear — it re-reads the task and deletes `claude_session_id` plus that run's
  metrics entry ("a failed turn must not leave a resumable-looking id on disk",
  `pkg/ops/workon.go` → `clearSessionAndMetrics`). Two writers with opposite
  intents, and the launcher's can land after ours. When it does, the card falls
  back to `▶ Start` and the id survives only in the modal the operator just
  closed — observed live 2026-09-11 12:30:46, where the take-over returned 200
  with `terminated=True` yet the file kept no id and its uncommitted diff was
  exactly `metrics_sessions: []`.

  `_bind_session_id` therefore runs **unconditionally** — the launcher clears the
  field whether or not the frontmatter already carried the id, so "the ids
  match" is no reason to skip (a take-over whose ids matched returned in 0.099 s
  having written nothing, and the field was gone a second later) — and it
  watches the field for `_BIND_POLLS * _BIND_POLL_SECONDS` (~3 s), re-writing it
  whenever it goes missing. The window is the point: the clear lands ~1 s after
  the SIGTERM (measured live 2026-09-11 12:54 — intact at t+0.5 s, gone at
  t+1.0 s, and it stays gone), so a bind verified sooner reads the field as
  intact and returns before the clobber. Exhaustion logs a WARNING rather than
  failing the take-over (the resume command is already with the operator).
- **cleanup sweep** — the 5-minute cleanup pass clears orphaned markers two
  ways: TTL-based clearing for markers with no registry record (the
  post-restart orphan case), and registry-based re-clearing for markers the
  server knows are finished. The same pass also **writes** `claude_session_id`:
  a task whose binding is EMPTY is re-bound from its title when exactly one
  session is running right now under that title (see below).

  Every clear site re-checks the launch registry **after** its awaited write and
  writes `claude_session_started` back when the record is IN_FLIGHT — the marker
  side of the same race the conditional eviction closes. A relaunch that begins
  during the await records itself and writes a fresh marker, and without the
  restore the in-flight clear would wipe it, leaving the registry saying
  "running" and the file saying nothing. A FINISHED record is never restored
  (at the re-clear passes it is the normal pre-clear state), and a relaunch is
  never marked finished by the startup reconciliation that just restored it.

## Re-binding a wiped `claude_session_id`

Every other cleanup branch operates on tasks that already have a session id, so
an empty `claude_session_id` was invisible to the whole sweep. On a git-synced
shared vault a peer's cleanup can delete the field and nothing puts it back —
the board then offers `▶ Start` for work that is already running, inviting a
duplicate session.

The sweep therefore re-binds an empty field from the task title, under the same
per-`(vault, task_id)` lock the API's `set_task_session` uses, and re-reads the
task inside that lock so a binding that landed since the vault was listed is
never overwritten.

The safety property is the **live-process gate**: only a session running RIGHT
NOW may re-bind an empty field. An empty binding is not always a loss —
`DELETE /api/tasks/{id}/session` (the sanctioned release, `clear_task_session`
in `api/tasks.py`) and `vault-cli work-on`'s failed-turn compensating clear both
empty the field deliberately, and the released session's transcript keeps its
custom title forever. A transcript-scan re-bind would resurrect exactly those
releases and trap the operator behind the PATCH 409 ("already holds session …;
call DELETE first") in a DELETE → sweep → re-bind → 409 loop. A running process
cannot be resurrected from a stale file.

- **exactly one live session under the title** — the field is re-bound to that
  session's uuid.
- **two or more live sessions under the title** — the title is treated as
  unresolvable and nothing is written; the live map omits any name bound to two
  different uuids, so the ambiguity never reaches the resolver.
- **no live session under the title** — nothing is written at all.
- **a non-empty binding** — never touched, so an existing session can never be
  overwritten.
- **a task owned by another user, or mid-launch (any launch-registry record),
  or already `completed`/`aborted`** — skipped.

The guarantee is narrower than "released stays released": `clear_task_session`
only clears frontmatter, it does not signal the process — only take-over does.
A session released while still alive, whose launch record was lost to a server
restart, is still in `ps` and can be re-bound; kill or take over the session to
release it for good. Locally-launched live sessions with an intact registry
record are covered by the registry guard, and peer-machine sessions never appear
in local `ps`.

## The launch registry

The `LaunchRegistry` is process-local and never persisted. The server is
authoritative for "in flight": `run_task`/`run_goal` record `begin()` before
writing the durable marker and `finish()` when the turn returns (success or
failure alike).

- A FINISHED record suppresses the field in the API (list endpoints) and drives
  the sweep to re-clear the file.
- An IN_FLIGHT record means the server knows the turn is still running — the
  sweep never clears that marker, regardless of age.
- The frontmatter marker remains the cross-restart durability fallback: the
  registry dies with the process, so after a restart the marker (and the TTL
  sweep) is all that is left.

## Why an obsidian-git merge can restore a marker

The launch's own clear removes the marker from the local file, but obsidian-git
then auto-commits and pulls from the remote. If the remote file still carries
the marker (the clear was not pushed before the merge, or git-rest rewrote it),
the merge restores it after the launch's clear — the file is back to
"Starting…" while the server knows the launch is finished.

The registry + sweep converge the file within one cleanup interval: the next
sweep pass sees the FINISHED record, re-clears the marker from disk, and evicts
the record once the marker is confirmed gone — so a finished launch can never
re-surface "Starting…" and the in-memory registry stays bounded. Eviction is
conditional: the record is dropped only if it is still FINISHED, so a relaunch
that begins while the clear subprocess is running keeps its fresh record. A
failed re-clear is logged at WARNING and retried on the next pass; the re-clear
fires only from the cleanup sweep, never from a list request.
