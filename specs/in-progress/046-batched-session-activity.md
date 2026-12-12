---
status: draft
---

## Summary

- The board issues **one activity HTTP request per session** on every refresh window.
- claude-wrapper now serves `GET /api/1.0/activity?session=…&session=…`, which answers the whole set in one request.
- This spec moves `pkg/activity` onto that route and deletes the per-session probe.

## Problem

`pkg/activity.NewWrapperProbe` returns a `TranscriptMtimeGetter` that calls `client.Activity(ctx, sessionID)` — one `GET /api/1.0/sessions/{id}/activity` per session. `pkg/board` calls that getter once per rendered session per build (`pkg/board/tasks.go`, `goals.go`, `topics.go`), memoised per build by `transcriptMemo`, so a board rendering N sessions issues N requests every refresh window. That is an N+1 on the board's own refresh path.

claude-wrapper `v0.465.0` serves the collection sibling: `GET /api/1.0/activity` with repeated `?session=`, answering one row per requested id with the same definition of activity (the later of the transcript mtime and the registry file's mtime). It is deliberately a filtered read rather than a field on `/api/1.0/liveness`, because that response is unbounded over the daemon's lifetime (1 542 rows measured) and computing activity per row would cost ~47× the work the board needs.

## Goal

The board's activity values come from **exactly one** `GET /api/1.0/activity` request per build, whatever the session count, and no non-test code calls the per-session activity endpoint.

## Non-goals

- **How transcripts are read.** `pkg/transcript*`, the transcript source, and the wrapper's own mtime computation are untouched.
- **The liveness classification.** `docs/liveness-classification.md`'s four outcomes, its signal order and its 5-minute window are unchanged. Activity remains signal #4 and never creates a liveness verdict.
- **`pkg/sessionsnapshot`'s refresh contract.** The batch is fetched on the build path it already serves; the snapshot's timer, its publish semantics and its staleness rule are not modified.
- **Any other claude-wrapper endpoint.** `Sessions`, `Session`, `Pane`, `Jump`, `Terminate` and `Liveness` keep their current shape.
- **The wrapper side.** The route is released in `v0.465.0`; no change is proposed to `bborbe/claude-supervisor`.
- **Adding a request-count metric.** The evidence for the request count is a counting double in a test, not a new production metric.

## Acceptance Criteria

- [ ] **No per-session activity call remains in non-test code.** `grep -rn 'client\.Activity(' pkg/ --include='*.go' | grep -v '_test.go'` returns **0 lines**, and `grep -n 'Activity(ctx context.Context, sessionID string)' pkg/wrapperapi/client.go` returns **0 lines**. Evidence: both commands' stdout pasted into the PR body.
- [ ] **The batched route is the only activity source.** `grep -rn 'api/1\.0/activity' pkg/wrapperapi/ --include='*.go' | grep -v '_test.go'` returns exactly **one** line, the batch request, and it carries the repeated `session=` form. Evidence: the command's stdout.
- [ ] **One request per build at N≥3.** A board build driven with **5** sessions backed by a `wrapperapi.Client` double asserts: the batch method was called **exactly once**, the per-session method **zero** times, and the call's argument carried all 5 ids. Evidence: the asserted call records, including the argument slice.
- [ ] **A repeated session id is named once.** A build whose rows share a session id asserts the batch argument carries that id **once**, not once per row. Evidence: the asserted argument slice.
- [ ] **The badge value is unchanged.** For a session the batch answers with `last_activity = 2026-12-12T20:40:23Z` the getter returns that instant; for a session the batch answers `null`, and for a session absent from the response, the getter returns **nil** — not an error and not a zero time. Evidence: the three asserted return values.
- [ ] **A batch failure degrades, it does not break the board.** A `wrapperapi.Client` double whose batch call returns an error makes every getter in that build return **nil**, the build still completes, and the failure is logged once for the build — not once per session. Evidence: the build's returned board plus a log-line count assertion.
- [ ] **No per-session activity path survives in non-test code.** `grep -rn 'sessions/.*/activity' pkg/ --include='*.go' | grep -v '_test.go'` returns **0 lines**. Evidence: the command's stdout.
- [ ] `make test` exits 0 and its `ok`/`FAIL` summary line is quoted in the PR body. Evidence: the summary line, not "CI passed".
- [ ] `make precommit` exits 0 and its final line is quoted in the PR body.
