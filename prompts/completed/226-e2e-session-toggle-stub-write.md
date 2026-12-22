---
status: completed
summary: The session-toggle e2e stub now rewrites the fixture page's running frontmatter atomically and restores it via DeferCleanup, so the click's read-back completes and the reconcile nudge fires.
execution_id: vault-ui-remove-session-decisions-exec-226-e2e-session-toggle-stub-write
dark-factory-version: v0.201.6
created: "2026-12-22T17:15:00Z"
queued: "2026-12-22T16:19:23Z"
started: "2026-12-22T16:19:39Z"
completed: "2026-12-22T16:25:06Z"
pr-url: https://github.com/bborbe/vault-ui/pull/450
branch: feat/remove-session-decisions
task: a02406c2-8aec-4569-9c19-59ba2f4aa997
---

# Make the session-toggle e2e stub land the running write it answers

<summary>
- The two failing session-toggle e2e specs pass again after the click's page-write wait
- The stubbed running PATCH now also updates the fixture page on disk so the board's read-back sees the write land
- The fixture page is restored after each spec so other specs see the original page
- Production code is unchanged; only the e2e stub and its cleanup change
- The other session-toggle specs keep their assertions and request recording
</summary>

<objective>
Fix the e2e session-toggle stub so the stubbed running PATCH also lands the
`running` value on the fixture page, letting the click's page-write read-back
complete and the reconcile nudge fire, and make `make e2e` exit 0.
</objective>

<context>
Read `e2e/task_mutations_test.go` — `stubSessionRoutes` stubs the browser's
running PATCH with a fixed 202 body and never writes the fixture page.
Read `frontend/src/App.tsx` `toggleSession` and `frontend/src/pageWriteWait.ts`
— a Start/Stop click now writes the page, waits for the board's list read
(`api.fetchRunning`, GET `/api/tasks?...`) to show `running: true` (or false),
bounded to 60 s, and only then sends the reconcile nudge.
Read `e2e/harness.go` `stubList` / `stubFrontmatter` — the fixture vault-api
stub reads the fixture pages from disk on every request, so editing the fixture
page file is what makes the read-back show the write.
Read `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`
and `docs/dod.md` (the validationPrompt). `make e2e` is host-side (Chromium +
Playwright) — do not run it in the container; verify only with the compile and
precommit commands below.
</context>

<requirements>
1. In `e2e/task_mutations_test.go`'s `stubSessionRoutes`, make the stubbed running PATCH handler also update the fixture page on disk before fulfilling:
   - extract the task id from the request URL (`/api/tasks/<id>/running?...`, URL-unescape it) and read the `running` boolean from the request body JSON (`{"running":true|false}`);
   - locate the fixture page under `vaultPath` in `25 Tasks` (the stub route matches only `/api/tasks/<id>/running`, and the id is the page title, so the file is `25 Tasks/<id>.md`);
   - rewrite the page's frontmatter to set `running: true` or `running: false` (replace an existing `running:` line, or insert it before the closing `---` of the frontmatter when absent);
   - write the page atomically (temp file in the same folder, then `os.Rename`) so the stub watcher and the board's concurrent reads never see a truncated frontmatter; save the original file bytes the first time a page is modified and restore every modified page with `DeferCleanup` registered inside `stubSessionRoutes` so a failed assertion still restores the fixture.
2. Keep the existing 202 response body and the request recorder assertions unchanged; do not change production code, the board, or the other stubs (reconcile, jump).
3. Verify the suite compiles in the container with `GOFLAGS=-buildvcs=false go test -tags e2e -count=1 -run '^$' ./e2e/` (compiles the e2e package without running specs) and `ROOTDIR=/workspace make precommit` passes.
4. Add a `## Unreleased` bullet in `CHANGELOG.md` (e.g. `test: ... e2e stub ...`) noting the session-toggle e2e stub lands the running write so the click's read-back completes.
5. Before finishing, re-run `<verification>` and confirm it passes.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git
- Existing tests must still pass
- Touch only `e2e/task_mutations_test.go` (and `CHANGELOG.md`); no production source change
- Use `github.com/bborbe/errors` in production code; this is a `_test.go` file and may use `fmt.Errorf`
</constraints>

<verification>
Run `ROOTDIR=/workspace make precommit` — must pass (the e2e package is build-tagged and not run there).
Self-check: `GOFLAGS=-buildvcs=false go test -tags e2e -count=1 -run '^$' ./e2e/` compiles cleanly; `grep -n 'vaultPath' e2e/task_mutations_test.go` shows the fixture page write (zero matches in that file today, so a hit proves it was added); `awk '/^## Unreleased/{f=1;next} /^## /{f=0} f' CHANGELOG.md | grep -n 'e2e'` confirms the new Unreleased bullet.
</verification>
