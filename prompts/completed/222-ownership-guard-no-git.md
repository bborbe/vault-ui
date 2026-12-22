---
status: completed
summary: Made the ownership guard's clean-tree specs skip with an explicit message when git metadata is masked, and added a CHANGELOG entry
execution_id: vault-ui-remove-session-decisions-exec-222-ownership-guard-no-git
dark-factory-version: v0.201.6
created: "2026-12-22T16:05:00Z"
queued: "2026-12-22T15:11:15Z"
started: "2026-12-22T15:14:27Z"
completed: "2026-12-22T15:18:51Z"
branch: feat/remove-session-decisions
---

# Skip the ownership guard's clean-tree specs when git metadata is masked

<summary>
- The ownership guard no longer fails the build when the workspace has no git metadata
- The two clean-tree specs skip with a clear message when git cannot resolve the repo root
- The planted-match specs still run against temporary git fixtures and still pass
- Host and CI keep the full ownership guard; only the git-masked dark-factory container skips the clean-tree specs
- The skip names why it happened, so a masked-git run is not mistaken for a silent pass
</summary>

<objective>
Make `ownership_grep_guard_test.go` pass inside the dark-factory container, where
`hideGit=true` masks `.git`, so `make precommit` is a usable baseline and
validation command again, without changing the guard's enforcement on the host
or in CI.
</objective>

<context>
Read `ownership_grep_guard_test.go` at the repo root — the CI ownership guard.
`.dark-factory.yaml` sets `hideGit: true`, so inside the dark-factory container
`.git` is masked and `git rev-parse --show-toplevel` fails with
`fatal: not a git repository`. The two specs that call `ogRepoRoot()`
("passes on the clean tree" and "sees the canonical zeros, so the clean pass is
not vacuous") therefore fail, which makes `make precommit` fail in the container
even though it passes on the host. The planted-match specs use
`ogNewGitFixture()` (a `git init` in a temp dir) and work in the container.
Read `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`
and `docs/dod.md` (the validationPrompt).
</context>

<requirements>
1. Change `ogRepoRoot()` in `ownership_grep_guard_test.go` to return `(string, error)` instead of failing the spec on a non-zero `git rev-parse` (keep the `exec.Command("git", "rev-parse", "--show-toplevel")` call and trim the output on success).
2. Add a helper (e.g. `ogRepoRootOrSkip() string`) that calls `ogRepoRoot()` and, on error, calls `ginkgo.Skip("git metadata unavailable (hideGit masks .git in the dark-factory container); the ownership guard's clean-tree specs run on host and CI")`; return the root on success.
3. Use `ogRepoRootOrSkip()` in the two specs that call `ogRepoRoot()` ("passes on the clean tree" and "sees the canonical zeros, so the clean pass is not vacuous"). Leave every other spec, pattern, pathspec and exemption unchanged — the planted-match, read-only and excluded-path specs keep using `ogNewGitFixture()` and must still run and pass.
4. Add a bullet under the existing `## Unreleased` heading in `CHANGELOG.md` (e.g. `test:`) noting the clean-tree ownership-guard specs skip when git metadata is masked.
5. Before finishing, re-run `<verification>` and confirm it passes.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git
- Existing tests must still pass
- Do not weaken the guard's patterns, pathspecs, exemptions or baseline
- Do not shell out to git in a new way; keep the single `git rev-parse` call
- Use `github.com/bborbe/errors` in production code; this is a `_test.go` file and may use `fmt.Errorf` as it already does
</constraints>

<verification>
Run `ROOTDIR=/workspace make precommit` — must pass. Note: `.dark-factory.yaml` sets `hideGit: true`, so inside the container `.git` is masked; after this change the clean-tree specs skip and the rest of the suite passes.
Self-check: `grep -n 'ogRepoRootOrSkip' ownership_grep_guard_test.go` shows the helper and both call sites; `ROOTDIR=/workspace make test-ownership-guard` exits 0 in the container (the target runs `dist` first and carries `-count=1`).
</verification>
