---
status: completed
summary: Goal and topic slug resolution now reads titles from vault-api's cached Source.Goals/Source.Topics lists instead of listing the vault directory, with ResolveSluggedFilename taking a title slice and nil-source tests added.
execution_id: vault-ui-slug-vault-api-list-exec-220-resolve-slug-via-vault-api-list
dark-factory-version: v0.201.3
created: "2026-12-15T16:45:00Z"
queued: "2026-12-15T16:31:23Z"
started: "2026-12-15T16:32:31Z"
completed: "2026-12-15T16:37:09Z"
branch: dark-factory/220-resolve-slug-via-vault-api-list
---

# Resolve a goal or topic slug from vault-api's list instead of reading the vault directory

<summary>
- Slug resolution for goal and topic writes no longer lists a vault directory on the board's filesystem.
- The candidate page titles come from vault-api's goal and topic lists, the same rows the board already reads.
- A slug-addressed goal or topic write still resolves to the page named by its title; an unknown slug still fails with the original lookup error and issues no second page request.
- The slug helper keeps one implementation, now over a supplied list of titles rather than a directory path.
- The board's server-side code that talks to vault-api makes no filesystem read or write.
</summary>

<objective>
Goal and topic slug lookups resolve against vault-api's goal/topic list instead of listing the vault directory, so the board process no longer reads the vault filesystem to resolve a slug.
</objective>

<context>
Read `docs/dod.md` — it is this project's configured `validationPrompt`. (A worktree carries no `CLAUDE.md`; it is git-ignored, so this file and `docs/` are the conventions.)

`pkg/vaultapi/slug.go`'s `ResolveSluggedFilename(vaultPath, dir, id)` currently lists `filepath.Join(vaultPath, dir)` with `os.ReadDir` to find the page whose title slugs to `id`. It is called from `goalStorage.FindGoalByName` (`pkg/vaultapi/storage.go`) and `topicStorage.FindTopicByName` when the direct page lookup by name misses. That directory listing is a direct filesystem read under a vault directory from the board process; the goal is that vault reads go through vault-api.

`pkg/vaultapi/storage.go` already has the vault-api-list pattern for tasks: `taskStorage.FindTaskByName` checks `s.source.Tasks(s.vault)` (rows fetched from vault-api's `GET /api/v1/tasks` list) before falling back to a direct page read. `Source.Goals(vaultName)` and `Source.Topics(vaultName)` serve the same cached rows from `GET /api/v1/goals` / `GET /api/v1/topics` (`pkg/vaultapi/client.go` `ListGoals`/`ListTopics`); each `Goal`/`Topic` carries `Title` and `ID`. `pkg/vaultapiread/entity.go` already resolves slugs over `source.Goals` / `source.Topics` in its `lookup` closures — mirror that title lookup.

Read before writing:
- `pkg/vaultapi/slug.go` — `Slugify`, `ResolveSluggedFilename`.
- `pkg/vaultapi/storage.go` — `taskStorage.FindTaskByName` (the source-first pattern), `goalStorage` / `FindGoalByName`, `topicStorage` / `FindTopicByName`, `NewGoalStorage`, `NewTopicStorage`.
- `pkg/vaultapi/source.go` — `Source.Goals`, `Source.Topics`, `NewSourceFromData`.
- `pkg/factory/factory.go` — `CreateOpSet` constructs `goalStore` and `topicStore`; `source` is already in scope there.
- `pkg/vaultapi/slug_internal_test.go`, `pkg/vaultapi/storage_slug_internal_test.go`, `pkg/vaultapi/storage_topic_slug_internal_test.go` — the three tests that build a temp vault directory today.
- `pkg/factory/adapter_internal_test.go`, `pkg/mutations/service_test.go` — other `NewGoalStorage` / `NewTopicStorage` call sites.
- `pkg/vaultapiread/entity.go` — the existing slug-over-source lookup shape.
</context>

<requirements>
1. `pkg/vaultapi/slug.go`: make `ResolveSluggedFilename` resolve over a supplied list of page titles, not a directory. Change its signature to `ResolveSluggedFilename(titles []string, id string) (string, bool)`, returning the first title whose `Slugify(title) == id`. Update its GoDoc comment to describe the title-list behaviour (the current comment says it returns false when the directory cannot be read). It must make no filesystem call; drop the `os` and `path/filepath` imports from the file. Keep `Slugify` unchanged.

2. Give `goalStorage` a `*Source`, mirroring `NewTopicStorage`: `NewGoalStorage` gains a `source *Source` parameter (place it as `NewTopicStorage(reader, source, writer, vaultPath, topicsDir, vault)` does) and stores it on the struct. Update every call site: `pkg/factory/factory.go` (pass the `source` in scope), `pkg/factory/adapter_internal_test.go` and `pkg/mutations/service_test.go` (pass `nil`, matching the existing `NewTopicStorage(reader, nil, ...)` calls), and the slug tests in `pkg/vaultapi` (pass a primed `*Source`, per requirement 5).

3. `goalStorage.FindGoalByName`: on a direct page-lookup miss, when `s.source != nil`, collect the titles from `s.source.Goals(s.vault)` and call `ResolveSluggedFilename`; on a match retry the page read with the resolved title, and if that retry also fails return the original lookup error. When `s.source == nil` or no title slugs to the id, return the original lookup error and issue no second page request. Keep the existing direct-lookup-first behaviour.

4. `topicStorage.FindTopicByName`: same change using `s.source.Topics(s.vault)` and the resolved title. Same no-fallback-on-unknown behaviour.

5. Tests — rewrite the three directory-based tests to use the vault-api list:
   - `pkg/vaultapi/slug_internal_test.go`: `TestResolveSluggedFilenameFindsTheTitleNamedFile` asserts the resolver returns `"A Flag Starts the Work It Names"` for the slug `"a-flag-starts-the-work-it-names"` from a supplied title list, and returns false for an unknown slug. No temp directory, no `os.MkdirAll` / `os.WriteFile`.
   - `pkg/vaultapi/storage_slug_internal_test.go`: keep `TestGoalStorageFindGoalByNameFallsBackToTheSlug` and `TestGoalStorageFindGoalByNameDoesNotFallBackForAnUnknownSlug` — build the storage with a `*Source` primed with a goal whose `Title` is `"A Flag Starts the Work It Names"` (e.g. `NewSourceFromData(nil, []Goal{{Title: "A Flag Starts the Work It Names", Vault: "private-personal"}}, nil, nil)`) instead of a temp directory, and keep the same call-sequence assertions.
   - `pkg/vaultapi/storage_topic_slug_internal_test.go`: mirror both goal tests using `NewSourceFromData` topics (`[]Topic{{Title: "A Flag Starts the Work It Names", Vault: "private-personal"}}`).
   - Add a nil-source case to each storage test file: with `source` nil, `FindGoalByName` / `FindTopicByName` returns the original lookup error and issues exactly one page request (covers the new `s.source == nil` branch).
   - `go test -v ./pkg/vaultapi/... -run Slug` must print `--- PASS:` lines for these tests.

6. Add a `## Unreleased` entry to `CHANGELOG.md` describing the change, as `docs/dod.md` requires.

7. Before finishing, re-run `<verification>` and confirm it passes; walk each numbered requirement above against the change.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Keep `ResolveSluggedFilename` the single slug-to-title implementation; do not add a second resolver.
- Do not change the write queue, the SSE frames, the optimistic-write path, or any mutation route behaviour.
- Do not change `Slugify`'s output.
- Do not add a new HTTP request per lookup: read the cached list via `Source.Goals` / `Source.Topics`.
- Existing tests must still pass.
- Go conventions: `github.com/bborbe/errors` wrapping with `ctx`, no `fmt.Errorf`, no bare `return err`.
</constraints>

<verification>
Run `make precommit` — must pass.

Before you finish: re-run it and confirm it passes, then walk each numbered requirement above against the code you wrote and confirm it is satisfied.
</verification>
