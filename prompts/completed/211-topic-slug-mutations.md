---
status: completed
summary: Goal and topic mutations addressed by slug now resolve to the page title in the storage wrapper and answer 404 when unresolved, with tests and changelog.
execution_id: vault-ui-topic-slug-exec-211-topic-slug-mutations
dark-factory-version: v0.201.3
created: "2026-12-12T10:52:19Z"
queued: "2026-12-12T10:52:19Z"
started: "2026-12-12T11:01:39Z"
completed: "2026-12-12T11:08:59Z"
---

# Resolve a topic slug to its title before any goal or topic write

<summary>
- A board mutation addressed by a page slug now reaches the page it names instead of failing silently.
- The topic path gains the same slug fallback the goal path already has, in the one place that owns it.
- A mutation whose target cannot be resolved answers a client error instead of claiming success.
- Goals and topics keep sharing a single slug-to-title resolver, so the two cannot drift apart again.
- Task mutations are untouched: a task's route id is already the identifier vault-cli accepts.
</summary>

<objective>
Make every goal and topic mutation that the board addresses by slug resolve to the page's title before vault-cli sees it, and answer a non-2xx when no page matches — so a mutation either lands or reports failure, never the silent 202 that hides a dropped write.
</objective>

<context>
Read `docs/dod.md` — it is this project's configured `validationPrompt`. (A worktree carries no `CLAUDE.md`; it is git-ignored, so this file and `docs/` are the conventions.)

The board addresses a goal or topic by its slug (`a-flag-starts-the-work-it-names`) while the file is named by its title (`A Flag Starts the Work It Names.md`). vault-cli resolves by filename, so a slug lookup misses and the write is dropped with a `write_failed` frame while the route has already answered 202.

The goal half was fixed by giving `goalStorage.FindGoalByName` a slug fallback. The topic half was not: `topicStorage.FindTopicByName` delegates straight to disk. Resolution belongs in the storage wrapper, not at the call sites — the vault-cli set operations call `FindGoalByName` / `FindTopicByName` and keep passing the route id.

Read before writing:
- `pkg/vaultapi/slug.go` — `slugify` and `resolveSluggedFilename`, the single slug-to-title resolver.
- `pkg/vaultapi/storage.go` — `goalStorage.FindGoalByName`, the fallback to mirror, and `topicStorage`, which lacks it.
- `pkg/vaultapi/storage_slug_internal_test.go` — the test shape for the fallback (recording double, call-sequence assertion).
- `pkg/mutations/mutations.go` — `findGoal`, `findTopic`, `showByName`, `enqueueWrite`, `recordPending`.
- `pkg/mutations/goals.go` / `pkg/mutations/topics.go` — `RunGoal` / `RunTopic` resolve the row first and answer 404 when it is absent; every other mutation enqueues without a lookup.
- `pkg/factory/factory.go` — `NewGoalStorage` receives `vault.GetGoalsDir()`; `NewTopicStorage` receives no directory today.
</context>

<requirements>
1. Export the resolver. Rename `resolveSluggedFilename` to `ResolveSluggedFilename` in `pkg/vaultapi/slug.go`, keeping its signature and behaviour identical. Update its existing call site in `goalStorage.FindGoalByName` and every reference in `pkg/vaultapi/slug_internal_test.go`.

2. Export `slugify` as `Slugify` in the same file, for requirement 5's caller in another package. Update its two references in `pkg/vaultapi/slug_internal_test.go`.

3. Give `topicStorage` the topics folder. `NewTopicStorage` gains a `topicsDir` parameter, mirroring `NewGoalStorage(disk, w, vaultPath, goalsDir, vault)`; store it on the struct. Update all three call sites: `pkg/factory/factory.go` (pass `vault.GetTopicsDir()`) and the two in `pkg/mutations/service_test.go`.

4. `topicStorage.FindTopicByName` mirrors `goalStorage.FindGoalByName`: on a lookup miss, call `ResolveSluggedFilename(vaultPath, s.topicsDir, name)` and retry the disk lookup with the resolved title. When nothing slugs to the id, return the original error and issue no second lookup.

5. `showByName` in `pkg/mutations/mutations.go` accepts a row whose title slugs to the id. Today it rejects when `detail.Name != id`; accept when `detail.Name == id` or `vaultapi.Slugify(detail.Name) == id`, keeping the existing path-separator guard and the exact-match rule for everything else.

6. Resolve the target before enqueueing the write. Add a `findGoal` / `findTopic` pre-check that returns `newHTTPError(404, goalNotFound(id))` / `newHTTPError(404, topicNotFound(id))` when the row is absent — exactly as `RunGoal` / `RunTopic` do — to the goal and topic paths of: `UpdateFlag` (before it calls `flagTarget`; that helper takes no context and cannot answer), `UpdatePhase` (before it calls `phaseTargetFor`, for the same reason), `UpdateGoalStatus`, `UpdateTopicStatus`, `ExecuteGoalCommand`, `ExecuteTopicCommand`, `AssignGoalToMe`, `AssignTopicToMe`, `ClearGoalSession`, `ClearTopicSession`. Task mutations and the task branch of `flagTarget` / `phaseTargetFor` are out of scope; leave them unchanged.

7. Tests:
   - `pkg/vaultapi/storage_topic_slug_internal_test.go`: mirror `storage_slug_internal_test.go` — the slug resolves through the fallback and the disk sees the title on the second call; an unknown slug issues exactly one call and returns the original error.
   - `pkg/mutations`: one test per family (flag, phase, status, command) asserting that a slug-addressed request answers success and the resulting write lands on the page whose title that slug denotes. The set operation still receives the route id — resolution happens in the storage wrapper — so assert on the written page, not on the op's argument.
   - `pkg/mutations`: a table test over every gated entry point (`UpdateFlag`, `UpdatePhase`, `UpdateGoalStatus`, `UpdateTopicStatus`, `ExecuteGoalCommand`, `ExecuteTopicCommand`, `AssignGoalToMe`, `AssignTopicToMe`, `ClearGoalSession`, `ClearTopicSession`) pinning that an unresolvable goal or topic id returns a 404 `HTTPError` and enqueues nothing — one row per function, so a site missing the gate fails.

8. Add a `## Unreleased` entry to `CHANGELOG.md` describing the change, as `docs/dod.md` requires.

9. Before finishing, re-run `<verification>` and confirm it passes; walk each numbered requirement above against the change.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Do not add a second slug-to-title implementation: `ResolveSluggedFilename` stays the only one, called from both the goal and the topic storage.
- `ShowTopic` is a page reader, not a resolver — do not route mutations through it.
- Do not change the identity used by `recordPending`, `goalWritten` or `topicWritten`: they key on the route id the client sent, and a resolved title there would leave the optimistic overlay uncleared.
- Do not change the write queue, the SSE frames, or the optimistic-write path.
- Existing tests must still pass.
- Task mutations, task flag toggles and task phase moves must behave exactly as today.
</constraints>

<verification>
Run `make precommit` — must pass.

Before you finish: re-run it and confirm it passes, then walk each numbered requirement above against the code you wrote and confirm it is satisfied.
</verification>
