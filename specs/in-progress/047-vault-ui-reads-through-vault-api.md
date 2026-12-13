---
status: verifying
approved: "2026-12-13T17:58:38Z"
generating: "2026-12-13T18:23:52Z"
prompted: "2026-12-13T18:42:53Z"
verifying: "2026-12-13T21:46:50Z"
branch: dark-factory/vault-ui-reads-through-vault-api
---

## Summary

- The board's write and operation layer still reads vault pages from disk inside its own process.
- This spec moves those reads onto vault-api's page endpoint, so vault-api is the only reader of a vault file.
- The board's observable behaviour does not change; only where the read happens.
- It succeeds specs 045 (writes) and 046 (single-row shows), which left this read surface local.

## Problem

The board builds its write and operation layer from a local library that reads vault files from disk inside the board's process. While that path exists, the board can read a vault file without vault-api ever seeing the request — the capability the parent goal forbids.

## Goal

Every vault-page read the board performs — the four families (task, goal, topic, daily note), including the read each write does to diff the page it is about to change — goes through vault-api's page endpoint as a live request. No non-test code reads a vault page from disk.

## Non-goals

- The write endpoints' requests and semantics — only the source of the diff read changes.
- Adding any vault-api endpoint; a reader with no endpoint is a stop-and-escalate.
- Moving shared vault-cli types into a third package (type-only imports stay allowed).
- Any change to what the board renders or to write semantics.
- The board's *rendering* list path (the `GET /api/v1/{tasks,goals,topics}` endpoints) — it already serves from vault-api's source cache. The storage-wrapper list methods (`ListTasks`/`ListTasksStrict`/`ListTasksTolerant`/`ListTopics`) **are** in scope: vault-cli's `complete-goal` reads them through the wrapper interfaces, so they must read through the page endpoint once the disk store is removed.
- Re-deriving the daily-note port, the Show/GoalShow/TopicShow move, or the `storage.ErrNotFound` re-home.

## Assumptions

- `Client.Page` returns the full page content (frontmatter + body) the write-diff reads need; the `Source` cache does not (it carries no `Content`/`RawMap`) — see `docs/page-index.md`.
- The four probe baselines below are accurate at the current `origin/master`; the executor runs `git fetch origin` and confirms them before relying on the zero result.
- vault-api's `LinkIndex.Page` reads the body from disk inside vault-api, so a just-edited page renders fresh.

## Acceptance Criteria

- [ ] **AC1 — no constructor value uses.** Four probes, each returning 0 lines in the **working tree** (pre-merge; the pre-change baselines, which sum to 21, are historical):
  - `git grep -nE 'New(WorkOn|Defer|Complete|TopicComplete|GoalComplete|TaskAnswer|GoalWorkOn|GoalDefer|TopicWorkOn|TopicDefer)Operation\(' -- '*.go' ':!*_test.go' ':!e2e/*'` → 0 (baseline 10)
  - `git grep -nE 'storage\.New[A-Za-z]*Storage\(' -- '*.go' ':!*_test.go' ':!e2e/*'` → 0 (baseline 4)
  - `git grep -nE '^[[:space:]]+disk[[:space:]]+storage\.' -- 'pkg/vaultapi/*.go' ':!*_test.go'` → 0 (baseline 7)
  - `git grep -nE 'os\.(ReadFile|Open)\(' -- 'pkg/vaultapi/*.go' ':!*_test.go'` → 0 (baseline 0; a disk re-implementation makes it non-zero)
- [ ] **AC2 — alias-proof config probe.** `git grep -nE 'NewConfigFromVault\(' -- '*.go' ':!*_test.go' ':!e2e/*'` → 0 (baseline 1).
- [ ] **AC3 — daily-note read via the page endpoint (unit).** A `pkg/vaultapi` test constructs the **production** daily-note wrapper with only a fake `PageReader` (no disk dependency): `ReadDailyNote` returns the page content, and a `PageReader` 404 returns empty previous content — so the first write of a day does not break.
- [ ] **Post-Deploy (Rung-2):** (AC4) with vault-api stopped and vault-ui up (`http://127.0.0.1:9090/healthz` → OK), `PATCH /api/tasks/{id}/assign-to-me`, `PATCH /api/goals/{id}/assign-to-me` and `PATCH /api/topics/{id}/assign-to-me` each answer 202 and publish a `write_failed` event on `GET /api/events` whose `reason` names `find task:` / `find goal:` / `find topic:` respectively.
  - `deploy_check:` `/opt/homebrew/bin/vault-ui --version`
  - `deploy_target:` `$(git describe --tags --abbrev=0 origin/master)`
- [ ] **Post-Deploy (Rung-2):** (AC5) the `GET /api/{tasks,goals,topics}` payloads, over `del(.modified_date, .activity_date, .session_state, .claude_session_id, .claude_session_started, .location, .jump_pane, .hold_reason, .flagged_state, .upcoming, .deferred, .recently_completed)` and excluding the fixture row by id, are byte-identical between the pre-change binary and the post-merge binary, and the two recorded version strings differ; a per-verb daily-note line delta (work-on adds, defer moves, complete removes).
  - `deploy_check:` `/opt/homebrew/bin/vault-ui --version`
  - `deploy_target:` `$(git describe --tags --abbrev=0 origin/master)`
- [ ] **AC6 — `make test`, `make precommit`, `make e2e` exit 0**; a `git diff origin/master -- '*_test.go'` review confirms no existing assertion was weakened.

## Verification

### Container-executable
- `make test`, `make precommit`
- the four AC1 probes + the AC2 probe

### Operator-executable
- `make e2e`
- the AC4/AC5 captures on the released binary, after the agent-run `brew upgrade --cask vault-ui` (one `attention-controller-approve-run` card per gated command)

## Desired Behavior

1. The factory builds no disk-backed storage wrapper; the read wrappers take a page reader and read through vault-api.
2. No vault-cli operation constructor is reachable from the board's non-test code; `Answer`'s Open Questions parse is re-homed locally.
3. A stopped vault-api makes every read family fail at its read leg; a running one serves normally.
4. The board's list payloads are byte-identical across the pre- and post-change binaries (minus the named volatile fields).

## Constraints

- Frozen wire contract: routes, status codes, bodies, SSE frames.
- `Find*ByName` must be a live page request, never a `Source` row (a `Source` row carries no `Content`/`RawMap`). See `docs/page-index.md`.
- The daily-note read's 404 maps to empty previous content.
- `pkg/vaultapiread` already imports `pkg/vaultapi`; the daily-note wrapper's `PageReader` interface must be defined locally in `pkg/vaultapi` (Go structural typing) — importing it from `pkg/vaultapiread` creates a `vaultapi → vaultapiread → vaultapi` cycle.
- Every test edit named and justified non-behavioural.

## Failure Modes

| Trigger | Expected | Recovery |
|---|---|---|
| vault-api down | every read family fails at its read leg | restart vault-api; retry |
| a page read 404s | empty previous content (daily note) / not-found (page) | create the page |
| a `Source` row used for a diff | `Content`/`RawMap` empty → whole-map write | read via the page endpoint |
| a write-diff read races a concurrent write to the same file | the diff sees the pre-write page (vault-api serialises) | none — the queue is per-vault |

## Security / Abuse Cases

No new surface: the reads reuse the existing page endpoint; the wire contract is frozen. The vault-api stop in verification is fleet-wide — run it in a quiet window and restart before other work.

## Suggested Decomposition

| # | Prompt focus | Covers DBs | Covers ACs | Depends on |
|---|---|---|---|---|
| 1 | Read wrappers onto the page endpoint (task/goal/topic/daily-note, incl. diff reads + 404→empty) | 1, 3 | AC1–AC3 | — |
| 2 | Reimplement the 10 ops + `Answer` re-home | 2 | AC1, AC2 | 1 |
| 3 | Parity + evidence (payload diff, daily-note delta, `make e2e`) | 4 | AC4, AC5, AC6 | 1, 2 |

## Do-Nothing Option

The board keeps a second, in-process read path to every vault file; the parent goal's SC1 stays false; a write's diff read can diverge from vault-api's view.
