---
status: completed
spec: [043-board-push-store]
summary: Gave the e2e fixture watcher a suite-lifetime context with restart-safe cancellation, added a falsifiable plain-Go lifetime test, and anchored the outage baseline on the server's own row set for the board's query.
execution_id: vault-ui-v0129-exec-201-spec-043-closeout-harness-watcher-lifetime
dark-factory-version: v0.199.12
created: "2026-12-04T08:30:00Z"
queued: "2026-12-04T07:28:43Z"
started: "2026-12-04T07:29:30Z"
completed: "2026-12-04T07:33:19Z"
branch: dark-factory/board-push-store
---

# The e2e fixture watcher outlives its setup node, and the outage baseline stops depending on spec order

<summary>
- A task file written into the fixture vault after setup now reaches the open board: the stub's watcher and broadcaster live as long as the stub, not as long as the node that started them.
- A plain-Go regression test fails if that lifetime ever regresses, so the defect cannot return silently.
- The outage check's first-load row count no longer depends on which specs ran before it.
- Once the operator runs the browser suite, the live-update and outage specs pass with no assertion loosened.
</summary>

<objective>
Make the two live-update e2e specs (`board_views_test.go:178` and `:241`) and the outage spec's recovery assertion (`outage_test.go:73`) pass at `origin/master` without weakening any of them, by fixing the fixture watcher's context lifetime and the outage baseline's determinism.
</objective>

<context>
Read `docs/dod.md` and `docs/release-process.md` (the `make e2e` pre-merge gate and its "do not narrow" rule).

Read:
- `e2e/harness.go` — `startStub`, `listenStub`, `restartStub`, `startStubWatcher`, `runStubWatcher`, `runStubBroadcaster`, `publishStubRow`, `snapshotFixture`, `emitStubChanges`, `stopStub`, and the package vars `stubCancel`, `stubSeq`, `stubBroadcast`, `stubStreams`.
- `e2e/e2e_suite_test.go` — `BeforeSuite` (calls `startStub(ctx, vaultPath)` with the node's `SpecContext`), `AfterEach`, `AfterSuite`.
- `e2e/outage_test.go` — `rows := settledCount(page, ".task-card")` at line 28 and the recovery assertion at line 73.
- `e2e/board_views_test.go` — `settledCount` (line 267), and the two failing specs at lines 167 and 183 (assertions at 178 and 241).
- `e2e/harness_test.go` — `TestStubServesEventStream`, the existing plain-Go serialization test, including the order it uses (open the stream, then write).
- `frontend/src/App.tsx:66-83` — `buildQuery`, the exact query the board issues for the Tasks view.
- `docs/event-stream.md` — the `row_changed` frame contract.

Measured facts at `bbcc50e` (do not re-derive them; they are the premise of this prompt):

1. `startStubWatcher` does `watcherCtx, cancel := context.WithCancel(ctx)` with the context it is handed, and `BeforeSuite` hands it the node's `SpecContext`. Ginkgo creates one `SpecContext` per node and cancels it when that node finishes — `ginkgo/v2@v2.34.0/internal/suite.go:1096-1097`:
   ```go
   sc := NewSpecContext(suite)
   defer sc.cancel(fmt.Errorf("spec has finished"))
   ```
   So `runStubWatcher` and `runStubBroadcaster` both return on their first `<-ctx.Done()`, immediately after `BeforeSuite` ends.

2. Consequence, measured with a throwaway probe: after `writeFixtureTask`, `GET <stub>/api/v1/events/seq` returns `{"seq":0}` before and after the write, no frame reaches either a raw SSE client on the stub or one on the binary's `/api/events`, and `.task-card` stays at 10 for 30 s. The file itself is seen by `snapshotFixture()` (23 → 24 entries), so the scan is correct and only the loop is dead.

3. Same probe with a second `runStubWatcher`/`runStubBroadcaster` pair started on `context.WithCancel(context.Background())`: `seq 0 → 1`, and the browser's `.task-card` count grows `10 → 11` within the window. This is the whole fix.

4. `TestStubServesEventStream` passes today because it calls `startStub(context.Background(), root)` — a background context never cancels, so the plain-Go test masks the defect the browser suite hits.

5. The outage spec passes alone and fails after both `board_views` specs with `Expected <int>: 12 to equal <int>: 10` at `outage_test.go:73`: the two preceding specs write fixture tasks into the shared fixture vault, and `settledCount` settles the outage spec's baseline on a transient 10 while the server already serves 12.
</context>

<requirements>
1. **Suite-lifetime context for the stub's watcher.** In `startStubWatcher`, derive the watcher's context from `context.Background()`, not from the context passed in — keep the `context.WithCancel` and store its cancel in `stubCancel` so `stopStub` still stops it and `restartStub` starts a fresh pair. Do not thread a new parameter through `startStub`/`listenStub` for this; the lifetime is the stub's, and making it explicit at the point of creation is the point. Leave `waitStub(ctx)` and the rest of `listenStub` using the caller's context — only the two long-lived goroutines change.

2. **No goroutine leak across a restart.** `restartStub` → `listenStub` → `startStubWatcher` must cancel the previous pair before starting the new one: a `context.Background()`-derived watcher never self-cancels, so an assignment that overwrites `stubCancel` without calling the old cancel would orphan it for the rest of the suite. `stopStub` must still stop both. This guard is verified by inspection; no test is required.

3. **A plain-Go test that pins the contract.** Add `func TestStubWatcherOutlivesCallerContext(t *testing.T)` to `e2e/harness_test.go` (no build tag — it runs under `make precommit`), and `defer stopStub()` as the existing test does. Order matters and mirrors `TestStubServesEventStream`: **open** `GET /api/v1/events` under a bounded context (`context.WithTimeout(ctx, 10*time.Second)`) *before* writing the fixture task — the stub has no replay, so a frame emitted before the subscriber registers is dropped and the test would flake. Then start the stub through the same entry point the suite uses, **cancel the context you passed in**, write the fixture task, and assert a `row_changed` frame arrives with `Seq > 0` and the written title's `ID`. This is the regression guard: it fails on the current code and passes after requirement 1.
   Prove it is falsifiable: temporarily switch `startStubWatcher` back to the caller's context, confirm the new test fails, then restore the fix. Say in your final summary that you did this and what it printed.

4. **Deterministic outage baseline.** In `e2e/outage_test.go`, replace the `rows := settledCount(page, ".task-card")` baseline with a value derived from the row set the **server** serves for the board's own query, and wait until the DOM's `.task-card` count **equals** that value before capturing it, so the baseline is anchored on a positive equality rather than on two consecutive polls agreeing. Keep the recovery assertion an equality against that baseline.
   Take the query from `buildQuery` in `frontend/src/App.tsx:66-83` — it includes `phase` for the Tasks view, and a query that omits `phase` returns rows the board's query excludes, so an equality against it may never settle. Confirm the fixture carries no row the board hides client-side (the board hides a completed row that has no `completed_date`, `pkg/board/tasks.go`), or the equality can never hold.
   Do not change any assertion to `>=`, `> 0`, or a looser matcher.

5. **CHANGELOG.** Add an `## Unreleased` section at the top of `CHANGELOG.md` with one `fix:` bullet: the e2e fixture watcher is started on a suite-lifetime context, and the outage baseline is anchored on the served row set; name the origin as prompt 200's e2e stream harness, and say that the production path is unchanged.

6. **Evidence self-checks.** Before finishing, confirm (all non-git, container-runnable):
   - `grep -q 'context.WithCancel(context.Background())' e2e/harness.go` succeeds, and `context.WithCancel(ctx)` no longer appears in that file
   - `grep -q 'func TestStubWatcherOutlivesCallerContext' e2e/harness_test.go` succeeds
   - `settledCount` no longer appears in `e2e/outage_test.go`, and that file now reads the row set from `/api/tasks`
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Do not narrow `make e2e`, and do not relax any of the three assertions named in the objective. They encode the intended behaviour.
- Change no production code: `pkg/`, `frontend/src/`, `main.go` are out of scope. The defect is in `e2e/` only. If you find yourself editing a non-e2e file, stop and say so.
- `make e2e` needs Chromium and a free admin port, so it is the operator-executable verification, not this prompt's; this prompt must keep `make precommit` green and `go vet -tags e2e ./e2e/` clean.
- No new dependency.
</constraints>

<verification>

```
export PATH=/usr/local/go/bin:$PATH
make precommit
go vet -tags e2e ./e2e/
test -z "$(gofmt -l e2e/)" || { gofmt -l e2e/; exit 1; }
grep -q 'context.WithCancel(context.Background())' e2e/harness.go
! grep -q 'context.WithCancel(ctx)' e2e/harness.go
grep -q 'func TestStubWatcherOutlivesCallerContext' e2e/harness_test.go
test "$(grep -c 'settledCount' e2e/outage_test.go)" -eq 0
grep -q '/api/tasks' e2e/outage_test.go
grep -q '^## Unreleased' CHANGELOG.md
```

All commands must exit 0. `make precommit` compiles the untagged harness, runs the new plain-Go watcher-lifetime test, and runs the frontend tests; `go vet -tags e2e ./e2e/` compiles the tagged specs; `gofmt` is required because `go fmt ./...` skips build-tagged files. The `grep` pair is the before/after discriminator: `context.WithCancel(ctx)` is present today and must be gone, while the background-derived form must appear. The `settledCount` absence is paired with the `/api/tasks` presence so deleting the baseline line alone does not satisfy it. `make e2e` (Chromium + a free admin port) is the operator's gate and is run separately after this prompt lands.
</verification>
