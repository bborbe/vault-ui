---
status: completed
spec: [042-filtered-task-fetch]
summary: Added a recording-client proof of the poll's two filtered queries, per-status/backlog/aborted and done-window board tests, a stronger partial-fetch failure test, made the e2e stub honour status and serve assignees with an aborted fixture, and recorded the baselines in docs/filtered-task-fetch.md
execution_id: vault-ui-exec-196-spec-042-evidence
dark-factory-version: v0.199.11
created: "2026-12-02T15:07:20Z"
queued: "2026-12-02T19:59:59Z"
started: "2026-12-02T20:21:10Z"
completed: "2026-12-02T20:29:17Z"
branch: dark-factory/196-spec-042-evidence
---

# Prove the filtered poll and record its baselines

<summary>
- A recording client proves the poll issues exactly two filtered task queries.
- The board's per-status row counts are pinned against the recorded baseline.
- The e2e harness honours the status filter instead of ignoring it.
- The cleanup sweep keeps its existing behaviour and tests.
- The measurement baselines are recorded durably, not only in the spec.
</summary>

<objective>
Make the filtered fetch falsifiable: prove the poll's request set with a recording client, pin the per-status row counts against the recorded baseline, and make the e2e harness exercise the filter path instead of the unfiltered one.
</objective>

<context>
Read `CLAUDE.md` (gitignored, mounted), `docs/release-process.md` (the `make e2e` gate and the "do not narrow" rule), and these coding guides:
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md` — Ginkgo v2 / Gomega.

Read `pkg/vaultapi/source.go` and `pkg/vaultapi/source_internal_test.go` — the `Source` poll and its in-package fakes. Read `pkg/board/tasks.go` — `ListTasks`, `defaultStatuses` (`todo,next,in_progress,hold,completed`), and the snapshot. Read `e2e/harness.go` — `stubHandler` ignores the request (`_ *http.Request`) and re-reads the fixture on every request, returning the full, unfiltered list. Read `e2e/no_source_test.go` and `e2e/harness_test.go` (`baseFixtureTaskCount = 6`). Read `docs/task-list-rebuild-cost.md`.

Baseline (measured 2026-12-02, live vault-api): total 56,552; `todo` 0, `next` 2268, `in_progress` 941, `hold` 173, `backlog` 397, `aborted` 7421, completed within 8 h 306. Default-status union + completed-8h = 2,427,001 B; unfiltered = 35,175,349 B.
</context>

<requirements>
1. **Recording client + URL contract.** Add an in-package test in `pkg/vaultapi` (a new `source_filter_internal_test.go`) whose fake `Client` records every `ListTaskEnvelope` query. Drive `Source.poll` once and assert: exactly two task queries; the first carries the five default statuses; the second carries `status=completed` and a parseable `updated_since`; neither is unfiltered. Also add a `client_internal_test.go` `httptest` case asserting the real client sends `r.URL.Path == "/api/v1/tasks"` and repeated `status` parameters — the fake proves the arguments, not the URL encoding. This is the AC1 proof and the request-set half of AC3; the log line is verified from the operator's log reading.

2. **Per-status counts.** Add a `pkg/board` test that seeds one task per status and drives `ListTasks` with the statuses passed explicitly — `Statuses: []string{"todo","next","in_progress","hold","backlog"}` for the default-union case and `Statuses: []string{"aborted"}` for the aborted case. Count the returned `[]api.TaskResponse` by `Status` (the response carries no counts field) and assert each equals the seeded count, including `backlog` and `aborted`. A bare `TaskQuery{}` is not usable: `defaultStatuses` excludes `backlog` and `aborted`. The `aborted` view must still return its rows after two polls: build the source with `vaultapi.NewSource(vaultapi.New(vaultapi.Config{BaseURL: srv.URL}))` against an `httptest` server serving `GET /api/v1/tasks` (and empty `/api/v1/goals` and `/api/v1/topics`, since `Refresh` polls them), call `source.Refresh(ctx)` twice (not `poll` — unexported from `pkg/board`), then read `ListTasks` with `Statuses: ["aborted"]` again. A hand-written fake `Client` is impossible outside `package vaultapi` because `ListTaskEnvelope` returns the unexported `taskList`. This is the AC4 anti-laziness proof.

3. **Done window.** Add a test asserting the completed fetch's `updated_since` equals `time.Now().Add(-8*time.Hour)` (RFC3339) within a ±1 minute tolerance, and that a completed task whose `updated_at` is older than the window is absent from `Source.Tasks(vault)` after the poll. Anchor on the `Source.completedLookback` field prompt 1 adds (8 h); do not reference `board.LookbackHours` from `pkg/vaultapi` — `pkg/board` imports `pkg/vaultapi`, so an in-package `vaultapi` test importing `pkg/board` is an import cycle. Make the recording fake filter its returned items by the query, as the real endpoint does, so "not fetched" is assertable. This is the AC5 proof.

4. **Absent-blocker case.** Add the board test prompt 1 does not cover: a task whose blocker is absent from the polled set (completed more than 8 h ago) yields an empty `Blockers` and `Blocked == false`. Assert the row's `Blockers`/`Blocked` fields (a `pkg/board` test cannot render). The backlog-blocker and in_progress-blocker cases are prompt 1's.

5. **e2e harness.** Make `e2e/harness.go`'s `stubHandler` honour `status` on `/api/v1/tasks` (an absent `status` returns the whole list, so `waitStub`'s unfiltered probe still passes) and serve `/api/v1/assignees` as `{"named": [...], "has_unassigned": bool}` built from the fixture's `assignee` frontmatter. Seed one `aborted` fixture task in `seedFixture` (`taskBody(..., "aborted", ...)`), bump `baseFixtureTaskCount` in `e2e/harness_test.go` from 6 to 7, and change `e2e/no_source_test.go`'s no-rows case from `/?vault=fixture&status=aborted` to `/?vault=fixture&status=next` — its premise is that the status filter hides every fixture task, and an aborted fixture row would otherwise fail it. Add one assertion in `e2e/board_views_test.go` that the default view renders the fixture's `in_progress` and `hold` cards and `/?status=aborted` renders the aborted card. Add the matching line to `scenarios/001-board-views-and-filters.md` (the filtered poll renders the default-status rows; the Aborted filter renders the aborted row). Do not narrow `make e2e` to the new case.

6. **Cleanup unchanged.** Assert the cleanup sweep's existing tests pass unchanged; add no cleanup code.

7. **Partial-fetch failure.** Add a `pkg/vaultapi` test where the default-status query succeeds and the completed query fails (a fake whose `ListTaskEnvelope` errors on the second call). Assert `Refresh` returns the error, `Source.Tasks(vault)` still serves the previous poll's rows for both queries, and `Unavailable()` is true — the spec's "keep the last-good cache; do not swap a half set" failure mode.

8. **Docs.** Add `docs/filtered-task-fetch.md` recording: the poll's two queries, the baselines from `<context>`, the lazy `aborted` rule, the absent-blocker rule, and the assignee endpoint. Reference it from `docs/task-list-rebuild-cost.md`.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass, except the `e2e/no_source_test.go` case and `baseFixtureTaskCount` this prompt changes.
- Do not narrow `make e2e` to the new case; the board is one page.
- No new endpoint, query parameter, CLI flag, env var, dependency, or JS library.
- The browser run belongs to the spec's operator-executable Verification (and the PR-time `make e2e` gate in `docs/release-process.md`); this prompt only compiles the tagged suite with `go vet -tags e2e ./e2e/`.
- No CHANGELOG entry: this prompt changes only tests and docs (`docs/dod.md`'s entry rule is satisfied by the prompt that ships behaviour).
- Test coverage injection goes through a constructor parameter, never a package-level `var` + `Set*` pair.
</constraints>

<verification>

```
export PATH=/usr/local/go/bin:$PATH
ROOTDIR=/workspace make precommit
go vet -tags e2e ./e2e/
go vet -tags parity_selftest_body_diverge ./pkg/handler/
test -z "$(gofmt -l e2e/)" || { gofmt -l e2e/; exit 1; }
```

All four must exit 0. `make precommit` runs the Go and frontend tests; the two tagged `go vet` lines prove the build-tagged files compile; `gofmt` is required because `go fmt ./...` skips build-tagged files. Before finishing, re-run `<verification>` and confirm it passes; walk each acceptance criterion against the change.
</verification>
