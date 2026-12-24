---
status: verifying
verifying: "2026-12-24T03:30:43Z"
---

## Summary

- `pkg/sessionsnapshot` answers `TranscriptMtime` **lazily**, probing `GET /api/1.0/sessions/{id}/activity` once per session per refresh window.
- The board reaches that probe through the snapshot (`pkg/board/board.go:250` returns `b.sessions.TranscriptMtime`); it never holds `NewWrapperProbe` itself.
- claude-wrapper `v0.465.0` serves `GET /api/1.0/activity?session=…&session=…`, answering the whole set in one request.
- This spec adds a one-shot prefetch so a board build costs **one** activity request instead of one per session.

## Problem

`pkg/activity.NewWrapperProbe` returns a `TranscriptMtimeGetter` that calls `client.Activity(ctx, sessionID)` — one `GET /api/1.0/sessions/{id}/activity` per session. It is constructed once, inside `CreateSessionSnapshot` (`pkg/factory/api.go:329-344`), and reaches the board only as the snapshot's `TranscriptMtime` method (`pkg/board/board.go:244-251`).

`snapshot.TranscriptMtime` (`pkg/sessionsnapshot/snapshot.go:237-262`) is **lazy**: on the first lookup for a session in a window it calls the probe, caches the result — including a nil — and serves later lookups from that cache until `refreshedAt` advances. So a window in which the board renders N sessions costs N activity requests, issued on the request path, spread across whichever sessions are asked about.

claude-wrapper serves the collection sibling: `GET /api/1.0/activity` with repeated `?session=`, one row per requested id, same definition of activity (the later of the transcript mtime and the registry file's mtime). It is deliberately a filtered read rather than a field on `/api/1.0/liveness`, because that response is unbounded over the daemon's lifetime (1 542 rows measured) and computing activity per row would cost ~47× the work needed.

## Goal

A board build issues **exactly one** `GET /api/1.0/activity` request for every session it renders, and no non-test code calls the per-session activity endpoint. The snapshot's window, its cache, its nil semantics and its liveness classification are unchanged.

## Desired Behavior

1. **The board declares its session set before rendering.** It collects the deduplicated session ids of the rows it is about to render and hands them to the snapshot in one call.
2. **The snapshot answers that set in one request.** Ids not already cached in the current window are fetched in a single batched call; ids already cached in the window are not re-fetched.
3. **Lookups after the prefetch are cache hits.** `TranscriptMtime` keeps its current signature and its lazy path, which now serves as the fallback for an id the prefetch did not cover.
4. **Every absence stays nil, never an error.** A `null` `last_activity`, an id absent from the response, an unparseable timestamp and an empty id all yield nil — as today.
5. **An outage degrades once.** A failed batch logs one warning for the build and leaves the ids it covered uncached-and-nil for that window; the board still renders and the snapshot still publishes.
6. **A 404-shaped answer is not an outage.** A row missing from a successful response is silent; a transport/5xx failure warns once.

## Non-goals

- **How transcripts are read.** `pkg/transcript*` and the wrapper's own mtime computation are untouched.
- **The liveness classification.** `docs/liveness-classification.md`'s four outcomes, signal order and 5-minute window are unchanged; activity remains signal #4 and never creates a verdict. The doc's description of **where the value comes from** is updated (AC #8).
- **The snapshot's refresh contract.** Its timer, atomic publish, `refreshedAt` advance, cache-keying and staleness rule are unchanged.
- **Changing `TranscriptMtime`'s signature.** It stays lazy and nil-returning; the prefetch is additive.
- **Any other claude-wrapper endpoint.** `Sessions`, `Session`, `Pane`, `Jump`, `Terminate`, `Liveness` keep their shape.
- **The wrapper side.** The route is released in `v0.465.0`; no change to `bborbe/claude-supervisor`.
- **A production request-count metric.** The evidence is a counting double in a test.

## Constraints

- **Nil is the only absence.** The getter's signature carries no error; a wrapper outage must never break the board.
- **One warning per failed build**, not one per session.
- **One probe instance** stays constructed in `pkg/factory/api.go`, consumed only by the snapshot.
- **No behaviour change in the badge.** For any session the old path answered with an instant, the new path answers with the same instant.
- **No new production metric, no new config key, no new vault-ui endpoint.**

## Failure Modes

| Trigger | Expected | Recovery |
|---|---|---|
| Batch call returns a transport/5xx error | one warning; the covered ids read nil for that window; board renders, snapshot publishes | the next window's build retries |
| Response omits a requested id | that id reads nil, silently | none |
| `last_activity` is `null` | nil, silently | none |
| `last_activity` is not RFC3339 | nil, logged at V(4) once for that value | none |
| A build asks about an id it did not prefetch | the existing lazy path probes it individually | prefetch set completeness is asserted by AC #5 |
| Duplicate ids in the request | sent once | dedupe before the call |

## Do-Nothing Option

Doing nothing keeps one activity request per rendered session per window, on the request path. The board's activity traffic was already cut ≈28× (≈52 → ≈1.9 req/s) by the snapshot's per-window cache, so the residue is ~33 requests per 60 s window — small in absolute terms. This is an architecture fix, not a traffic fix: the N+1 grows linearly with the fleet and sits on the board's refresh path. Deferring it costs only that growth.

## Acceptance Criteria

- [ ] **No per-session activity call remains in non-test code.** `grep -rn 'client\.Activity(' pkg/ --include='*.go' | grep -v '_test.go'` returns **0 lines**, and `grep -n 'Activity(ctx context.Context, sessionID string)' pkg/wrapperapi/client.go` returns **0 lines**. Evidence: both commands' stdout in the PR body.
- [ ] **The batched request is well-formed.** A `wrapperapi` test drives the batch method with ids `[a, b]` against an `httptest` server and asserts the received URL carries `session=a` and `session=b` and that the parsed answer maps both ids. Evidence: the server's recorded `r.URL.Query()["session"]` and the returned map. *(A request-shape test, not a grep: `url.Values` and a literal string are equally acceptable implementations.)*
- [ ] **One request per build at N≥3.** A board build rendering **5** sessions, over a `wrapperapi.Client` double, asserts the batch method was called **exactly once** and the per-session method **zero** times. Evidence: the asserted call records and the argument slice.
- [ ] **The prefetch covers every id the build asks about.** The same build asserts that every `TranscriptMtime` lookup it performs hits the cache — no lazy probe fires — by asserting the double's per-session call count is **0** while 5 distinct sessions are rendered. Evidence: the per-session call count and the rendered row count.
- [ ] **A repeated session id is named once.** A build whose rows share a session id asserts the batch argument carries that id **once**. Evidence: the asserted argument slice.
- [ ] **The badge value is unchanged.** For a session the batch answers `last_activity = 2026-12-12T20:40:23Z` the lookup returns that instant; for `null`, and for an id absent from the response, it returns **nil** — not an error and not a zero time. Evidence: the three asserted return values.
- [ ] **A batch failure degrades once.** A double whose batch call errors makes every covered lookup read nil, the board still builds, and exactly **one** warning line is logged for the build. Evidence: the returned board and a log-line count assertion.
- [ ] **The classification doc matches the code.** `grep -n 'sessions/{id}/activity' docs/liveness-classification.md` returns **0 lines**, and the doc names `GET /api/1.0/activity` as the source. Evidence: both commands' stdout.
- [ ] **No per-session activity path survives in non-test code.** `grep -rn 'sessions/[^ ]*/activity' pkg/ --include='*.go' | grep -v '_test.go'` returns **0 lines**. Evidence: the command's stdout.
- [ ] `make test` exits 0 and its `ok`/`FAIL` summary line is quoted in the PR body. Evidence: the summary line, not "CI passed".
- [ ] `make precommit` exits 0 and its final line is quoted in the PR body.

## Verification

```
make test        # exits 0, summary line quoted
make precommit   # exits 0, final line quoted
```

## Suggested Decomposition

| # | Prompt focus | Covers DBs | Covers ACs | Depends on |
|---|---|---|---|---|
| 1 | `pkg/wrapperapi`: add `ActivityBatch(ctx, ids []string)`, delete `Activity`; request-shape and error tests | DB1, DB5, DB6 | AC1, AC2 | — |
| 2 | `pkg/activity`: map-backed getter over a prefetched answer, nil-on-absence preserved | DB3, DB4 | AC6 | 1 |
| 3 | `pkg/sessionsnapshot`: additive `Prefetch(ctx, ids)`, cache-aware, one call per build; window and cache unchanged | DB2, DB3, DB5 | AC3, AC4, AC7 | 1, 2 |
| 4 | `pkg/board` + `pkg/factory`: collect the build's deduped ids, call the prefetch once, keep the single probe wiring | DB1, DB2 | AC3, AC4, AC5 | 3 |
| 5 | `docs/liveness-classification.md`: name the batched route as the activity source | — | AC8 | 3 |
