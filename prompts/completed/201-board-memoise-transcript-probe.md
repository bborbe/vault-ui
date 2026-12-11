---
status: completed
summary: Memoised the transcript probe across the refresh path and the goal/topic builders, skipping it entirely for finished and unbound rows
execution_id: vault-ui-exec-201-board-memoise-transcript-probe
dark-factory-version: v0.201.3
created: "2026-12-11T19:32:09Z"
queued: "2026-12-11T19:32:09Z"
started: "2026-12-11T19:34:13Z"
completed: "2026-12-11T19:39:30Z"
branch: dark-factory/201-board-memoise-transcript-probe
---

# Memoise the transcript probe on the refresh path and the goal and topic builders

<summary>
- A board refresh stops asking the wrapper the same question twice per row.
- Each build asks about a session once, no matter how many rows share it.
- Finished and unbound rows are skipped, matching what the full build already does.
- The goal and topic views get the same treatment, so no view keeps the extra load.
- Open rows render exactly as they do today; finished rows now render as the full build renders them instead of diverging on refresh.
- On the live board, a rebuild now asks the wrapper once per session instead of twice per row, and not at all about finished sessions, so a rebuild issues far fewer wrapper activity requests.
</summary>

<objective>
Make the board's refresh path and its goal and topic builders probe the transcript at most once per distinct session per build and never for a finished or unbound row, so a rebuild stops repeating the same probe twice per row and the refresh path stops probing the finished rows the full build already skips — while open rows render exactly as today and finished rows render as the full build renders them.
</objective>

<context>
Read `CLAUDE.md` (gitignored, mounted). Read these coding guides:
- the coding plugin's efficient-service guide (§ Design: Do Less Work, § Idle Cost) — if `go-efficient-service-guide.md` is absent from the mounted plugin clone, read `go-service-implementation-patterns.md` instead
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/changelog-guide.md`

Read the code this change extends — the memo and the skip already exist, and this prompt applies them to the three builders that do not use them:

- `pkg/board/tasks.go` — `deriveTaskRow` is the exemplar: it selects one `probe` per row by choosing between `noTranscriptProbe` (when `finishedStatuses[item.Status]` or `item.ClaudeSessionID == ""`) and `sig.transcripts.TranscriptMtime`, then passes that single `probe` to **both** `session.ClassifyParams.TranscriptMtime` and `activity.ComputeActivityDateWith`. Its `transcripts` field comes from `taskRowSignals`, which constructs the per-build `transcriptMemo`.
- `pkg/board/tasks.go` — `transcriptMemo` (the `TranscriptMtime` method, the `values` map, the nil-memoised comment), `finishedStatuses` (`completed`, `aborted`; `hold` is deliberately not finished) and `noTranscriptProbe`.
- `pkg/board/tasks.go` — `refreshTaskRows` is the defect: it calls `b.transcriptProbe()` twice per row — once as `ClassifyParams.TranscriptMtime` and once as the probe passed to `activity.ComputeActivityDateWith` — with no memo and no finished-row guard.
- `pkg/board/goals.go` — `goalsForVault` lists the items and calls `b.goalResponse(...)` once per row; `goalResponse` builds one `session.ClassifyParams` per row with `TranscriptMtime: b.transcriptProbe()`, calls `classifySessionID`, then passes a second `b.transcriptProbe()` to `activity.ComputeActivityDateWith`. There is no per-vault scope inside `goalResponse` today, so a per-vault memo has to be constructed in `goalsForVault` and passed in.
- `pkg/board/topics.go` — the topic builder differs from the goal builder: it builds one `session.ClassifyParams` per vault, outside the item loop, with `TranscriptMtime: b.transcriptProbe()`, then calls `classifySessionID` and `activity.ComputeActivityDateWith` (each with a probe) per row.
- `pkg/activity/activity.go` — `NewWrapperProbe` and `ComputeActivityDateWith`: one invocation of the raw getter is one claude-wrapper `Activity` HTTP call. In production the board's getter is `sessionsnapshot.Snapshot.TranscriptMtime`, which caches per session for the 60 s refresh window (`SessionRefreshInterval`), so the board-level win is one lookup per distinct session per build plus no probe at all for finished rows. A live three-window pprof reading of the daemon (~52 activity req/s over 33 sessions, ~1.6 req/s per session) shows that cache does not collapse the board's calls in practice, so the memo is a real wrapper-call saving too: it removes the second probe per open row. Both effects count — the memo collapses two probes per open row to one per distinct session per build, and the finished-row skip removes the finished rows' probes entirely.
- `pkg/board/refresh_internal_test.go` — the existing seam for `refreshTaskRows`; extend it rather than adding a new harness.
- `pkg/board/board_test.go` — `fakeProbe` and `seamCounter` already count `TranscriptMtime` calls; reuse them instead of writing a new counter.
- `docs/liveness-classification.md` — the classification contract. Finished rows will now skip the probe on every path, so reconcile any "stale transcript → quiet" wording that this makes inaccurate for finished rows.
- `docs/task-list-rebuild-cost.md` — the rebuild-cost decision record this change acts on. Its claim that the generation advances only once per ≥60 s refresh is contradicted by the live wrapper-request measurement (and by `SyncRegistry` advancing `Generation` every 15 s); do not repeat it as fact.
</context>

<requirements>
1. **Memoise inside `refreshTaskRows`.** In `refreshTaskRows` (`pkg/board/tasks.go`), construct one `transcriptMemo` per call, wrapping `b.transcriptProbe()` and an empty `values` map — the same construction `taskRowSignals` performs. Then, per row, select the probe exactly as `deriveTaskRow` does: `noTranscriptProbe` when `finishedStatuses[item.Status]` or `item.ClaudeSessionID == ""`, otherwise the memo's `TranscriptMtime` method value. Bind that one selection to a local `probe` and pass it to **both** `session.ClassifyParams.TranscriptMtime` and `activity.ComputeActivityDateWith`. Do not call `b.transcriptProbe()` anywhere inside the row loop after this change.

2. **Skip the probe for finished rows in the refresh path.** Requirement 1 already routes a finished or unbound row to `noTranscriptProbe`. Keep the `finishedStatuses` guard identical to `deriveTaskRow`'s — do not add `hold` to it, and do not invent a second status set. This intentionally makes the refresh path agree with the full build: today the refresh path probes finished rows and the full build does not, so a finished row can classify differently depending on which build produced it. After this change both paths agree.

3. **Thread a per-vault memo into the goal builder.** In `pkg/board/goals.go`, `goalResponse` builds its `session.ClassifyParams` per row, so construct the `transcriptMemo` in `goalsForVault` — once per vault, beside the existing per-vault setup — and pass it into `goalResponse` as a new parameter. Inside `goalResponse`, select the probe per row by the same `finishedStatuses`/empty-id rule as requirement 1, and pass that one probe to both `params.TranscriptMtime` and `activity.ComputeActivityDateWith`. A goal whose session is absent or finished must not cost a wrapper call.

4. **Apply the same shape to the topic builder.** In `pkg/board/topics.go`, the `params` struct is already hoisted per vault, so construct the `transcriptMemo` at that same scope. Keep the per-vault `params` for its invariant fields (clock, live window, the id sets), and inside the item loop set `params.TranscriptMtime` to that row's selected probe — the same `finishedStatuses`/empty-id rule as requirement 1 — before each `classifySessionID` call, then pass the same selected probe to `activity.ComputeActivityDateWith`. A topic whose session is absent or finished must not cost a wrapper call.

5. **Leave the full build alone.** `deriveTaskRow` and `taskRowSignals` are already correct — do not restructure them, do not move `transcriptMemo`, and do not change `finishedStatuses`. This prompt changes the three callers that bypass the memo.

6. **Tests.** Assert on call counts, not elapsed time. These counters measure the board's probe seam; in production that seam is the session snapshot's cached `TranscriptMtime`, whose per-session cache does not collapse the board's calls in practice, so both the once-per-session assertion and the finished-row zero-call assertion prove a wrapper-call saving: the memo removes the second probe per open row, and the skip removes the probes for finished rows. `refreshTaskRows` is unexported, so its tests belong in `pkg/board/refresh_internal_test.go`, which is `package board` — the `fakeProbe`/`seamCounter` in `board_test.go` are declared in the external `board_test` package and are **not visible** there. For the refresh tests, add a counting probe implementing `SessionProbe` — both `TranscriptMtime` and `Generation()` — plus a configurable `SessionSignals` stub, to `refresh_internal_test.go` (its existing `stubProbe`/`stubSignals` answer nil for every read and report the live set known). For the `ListGoals`/`ListTopics` tests, which run through the exported board in `board_test.go`, reuse the existing `fakeProbe`/`seamCounter`.
   - Extend `pkg/board/refresh_internal_test.go`: a refresh over several rows that share one session id calls the probe **once**, not once per row and not twice per row.
   - A refresh over a row whose status is `completed` and a row with an empty `ClaudeSessionID` calls the probe **zero** times. Assert the finished row's activity date equals its `ModifiedDate` and its session state equals what the full build produces for that row: `live` when the id is in the registry, `quiet` when it is store-seen local, `indeterminate` when the store has not seen it. This proves the in-memory live sets still win without a probe.
   - A refresh whose probe returns a nil `*libtime.DateTime` asks once and memoises the nil — a second row sharing that session does not re-ask.
   - In `pkg/board/board_test.go`, a `ListGoals` over two goals sharing one session id, and a `ListTopics` over two topics sharing one session id, each call the probe **once** for that session; a completed goal and a completed topic each call it **zero** times. Give each completed item a `CompletedDate` inside the Done window, or it is filtered out before the builder runs and never exercises the zero-probe path.
   Keep every existing test in the package passing.

7. **Reconcile the classification doc.** `docs/liveness-classification.md` documents that a stale transcript classifies a session as `quiet`. Finished rows now skip the probe entirely, so state in that doc, under `## The four outcomes` as a short paragraph after the table, that a `completed`/`aborted` row classifies from the in-memory live sets alone and never consults the transcript. Edit only the sentences this change makes inaccurate; do not restructure the doc.

8. **CHANGELOG.** Append one `perf:` bullet to `## Unreleased` — create `## Unreleased` above the highest `## vX.Y.Z` heading if it is absent: the board's refresh path and its goal and topic builders now share one memoised transcript probe per build instead of one wrapper activity call per row per field, so a rebuild costs one call per distinct session rather than two per row.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Existing `make precommit` tests must still pass.
- Open rows render exactly as before. Finished rows now classify without the transcript probe, matching the full build instead of diverging on refresh: a finished row's session state and activity date are what `deriveTaskRow` already produces, and the in-memory live sets still win with no probe spent. This is a call-count change for open rows and a consistency fix for finished rows.
- No new dependency, endpoint, query parameter, CLI flag, env var, metric or config field.
- Do not change `activity.ComputeActivityDateWith`, `NewWrapperProbe`, `session.ClassifySessionState`, `transcriptMemo`, `noTranscriptProbe` or `finishedStatuses`.
- Do not add a cache with a TTL. The memo lives for one build and is discarded with it — a cross-build cache is out of scope for this change.
- Production code: every external call takes a `context.Context`; wrap errors with `errors.Wrap`/`errors.Wrapf(ctx, ...)`; never `fmt.Errorf` or `context.Background()` in non-test `pkg/` code.
</constraints>

<verification>

```
export PATH=/usr/local/go/bin:$PATH
ROOTDIR=/workspace make precommit
```

Must exit 0. Before finishing, re-run the block and confirm it passes, then walk each numbered requirement against the change.
</verification>
