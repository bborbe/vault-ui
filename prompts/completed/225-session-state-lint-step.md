---
status: completed
summary: Added the session-state grep guard (tree-walking, git-free, with planted-violation specs) and wired lint-session-state into make precommit.
execution_id: vault-ui-remove-session-decisions-exec-225-session-state-lint-step
dark-factory-version: v0.201.6
created: "2026-12-22T14:25:00Z"
queued: "2026-12-22T14:56:21Z"
started: "2026-12-22T15:50:46Z"
completed: "2026-12-22T15:56:38Z"
pr-url: https://github.com/bborbe/vault-ui/pull/450
branch: feat/remove-session-decisions
task: a02406c2-8aec-4569-9c19-59ba2f4aa997
---

# Guard the removed session-state surfaces in precommit

<summary>
- A new guard fails `make precommit` when any removed session-state logic returns
- It checks the exact patterns and removed file paths the removal task pinned
- Each pattern alternative and removed path has its own planted-violation test proving the guard fires
- The guard walks the tree itself, so it works even when version-control metadata is hidden in the container
- The clean tree passes the guard
</summary>

<objective>
Add a precommit guard that fails the build, naming the offending path and line,
when any of the removed session-state surfaces reappears in vault-ui's sources,
and prove it with a planted violation per removed surface.
</objective>

<context>
Read `ownership_grep_guard_test.go` at the repo root and the `test-ownership-guard` target in `Makefile` — the existing grep-guard shape (a `*_test.go` Ginkgo suite at the repo root wired into `precommit`, keeping the pattern literals inside the guard file so its own hits are excluded).
Read `Makefile` `precommit` target (`precommit: format vet test test-frontend`) and the `dist` target comment (every Go target that compiles the module depends on `dist`).
Read `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`, `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md` and `docs/dod.md` (project Definition of Done — the validationPrompt).
This prompt assumes the previous removal prompt has landed: the removed files/packages are already gone. Prompt 2's constraints name `pkg/factory/wrapper_stub_test.go` and say to drop its `Sessions`/`Liveness`/`Terminate`/`StartSession` methods; verify that landed and delete any `StartSession`, `Liveness` or `Terminate` stubs still present — the guard scans `*_test.go` and will fail on `StartSession(`.
</context>

<requirements>
1. Add `session_state_grep_guard_test.go` at the repo root (`package main_test`, Ginkgo/Gomega — it shares the package with `ownership_grep_guard_test.go` and `main_test.go`: prefix its helpers e.g. `ssg` and do not redeclare `TestSuite`) that scans the working tree's `*.go`, `*.ts` and `*.tsx` files (skip `vendor/`, `node_modules/`, `frontend/dist/`, and the guard file itself) for the pinned pattern set, and fails with the offending `path:line` on any match:
   `ClassifySessionState|ClassifyParams|session-heartbeat|/api/1\.0/stop|StartSession\(|/take-over|takeOverSession|stopSession|runSession|cleanup\.NewSweep|sessionsnapshot\.NewSnapshot|NewWrapperLiveIDs|sessionstate\.NewState`
   It must also fail when any removed path or package exists: the files `pkg/session/classify.go`, `pkg/session/evidence.go`, `pkg/session/live.go`, the directories `pkg/sessionsnapshot`, `pkg/cleanup`, `pkg/heartbeat`, `pkg/sessionstate`, `pkg/stop`, `pkg/terminate`, plus the file `pkg/handler/api_stop.go`. Implement the path check as a plain existence check (`os.Stat`), not `IsDir`, so the file entry fires too.
   It must work without `.git`: walk the tree with `filepath.WalkDir` and a `regexp`, and never shell out to `git` at all (not `git grep`, not `git rev-parse`). Split the scan into a helper taking a root directory (e.g. `ssgScan(root string)`); the Ginkgo spec resolves the clean-tree root with `os.Getwd()` (the root package runs with cwd at the repo root, and `.dark-factory.yaml` sets `hideGit: true`), and the `DescribeTable` entries pass `t.TempDir()` as root.
   Name the Ginkgo `Describe` exactly `session-state grep guard` so the Make target's `-ginkgo.focus` matches it. Keep the pattern literals only in this guard file so it does not match itself (unlike the ownership guard, this guard scans `*_test.go` files too and excludes only itself).
2. Add a Make target `lint-session-state: dist` that runs the guard with `go test -count=1 -run TestSuite . -args -ginkgo.focus "session-state grep guard" -ginkgo.fail-on-empty` (follow the `test-ownership-guard` shape, including its `: dist` prerequisite) and add it to the `precommit` target so `make precommit` runs it. Add the target to `.PHONY`.
3. Planted-violation proof: add a Ginkgo `DescribeTable` in the guard file itself (do not use a sibling `*_test.go` — the guard scans every `*.go`/`*.ts`/`*.tsx` file except the guard file, so a sibling holding the literals would fail the clean-tree check) with one `Entry` per pattern alternative in the requirement-1 regex — all thirteen: `ClassifySessionState`, `ClassifyParams`, `session-heartbeat`, `/api/1.0/stop`, `StartSession(`, `/take-over`, `takeOverSession`, `stopSession`, `runSession`, `cleanup.NewSweep`, `sessionsnapshot.NewSnapshot`, `NewWrapperLiveIDs`, `sessionstate.NewState` — each creating a temp dir with a source file containing the literal, running the guard's scanning function against it, and asserting it reports the offending path and line. Add one `Entry` per removed path asserting the guard fails when that path exists, one `Entry` per scanned extension (`.go`, `.ts`, `.tsx`) proving the walk finds matches in each, one `Entry` per excluded prefix (`vendor/`, `node_modules/`, `frontend/dist/`) proving it does not trip the guard, and one case asserting the clean tree passes.
4. Add a `## Unreleased` CHANGELOG bullet (e.g. `chore:`) for the new precommit guard. The previous prompt's bullet covers the removal, not the guard — add a separate entry.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git
- Existing tests must still pass
- The guard must not fail on the clean tree (run it and confirm)
- No new Python scripts; Go only
- Use `github.com/bborbe/errors` in production code; no `fmt.Errorf` there. This is a `_test.go` guard and may use `fmt.Errorf` exactly as `ownership_grep_guard_test.go` does (`go-error-wrapping-guide.md` exempts `*_test.go`; `docs/dod.md` is the validation prompt)
</constraints>

<verification>
Run `ROOTDIR=/workspace make precommit` — must pass.
Note: `.dark-factory.yaml` sets `hideGit: true`. If `make precommit` fails with a VCS-stamping error (`error obtaining VCS status`), re-run it as `GOFLAGS=-buildvcs=false ROOTDIR=/workspace make precommit`. If it fails inside the existing `test-ownership-guard` with `not a git repository`, that guard is pre-existing and shells out to `git grep`/`git rev-parse` (it also makes `go test ./...` fail, since the root package holds it); report it and instead run `GOFLAGS=-buildvcs=false ROOTDIR=/workspace make lint-session-state`, `GOFLAGS=-buildvcs=false go test ./pkg/...` and `cd frontend && npm ci && npm test` and confirm all pass. (The root-package guard itself is covered by `make lint-session-state` via `-ginkgo.focus`.)
Self-check: `GOFLAGS=-buildvcs=false ROOTDIR=/workspace make lint-session-state` exits 0 on the clean tree; temporarily creating `pkg/session/classify.go` with `ClassifySessionState` makes the guard fail naming that path (remove it afterwards).
</verification>
