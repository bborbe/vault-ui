---
spec: ["046-show-through-vault-api"]
status: draft
created: "2026-12-12T00:00:00Z"
---

<summary>
- The board's single-item reads are now built from the vault service client instead of in-process vault operations.
- The three old in-process show constructors are gone from production code.
- The op set is built with the shared vault service client, so every route reads through the service.
- Existing mutation and cleanup behavior is unchanged; the not-found path still answers 404.
- The factory tests now build the op set with a vault service client.
- The changelog records the change.
</summary>

<objective>
Wire the vault-api-backed `Show`, `GoalShow` and `TopicShow` implemented in the previous prompt into `CreateOpSet`, and delete the three `ops.New*ShowOperation` call sites from non-test code. The acceptance criterion is that a grep for `ops.New(Show|GoalShow|TopicShow)Operation` over non-test `pkg/` Go files returns zero lines, and that the whole suite still passes.
</objective>

<context>
Read `CLAUDE.md` for project conventions.
Read these files before changing anything:
- `pkg/vaultapi/show.go` — the three constructors added by the previous prompt: `NewShowOperation(client Client, vaultName string)`, `NewGoalShowOperation(client Client, vaultName string)`, `NewTopicShowOperation(client Client, vaultName string)`.
- `pkg/factory/factory.go` — `CreateOpSet` (the three `ops.New*ShowOperation` call sites and the `vaultAPIName` parameter).
- `pkg/factory/mutations.go` — `vaultOpsFactory` and the `defaultWriter` package-level `sync.OnceValue` pattern to mirror.
- `pkg/factory/ops_test.go` — the `createOpSet` helper and the two Show specs that read from disk today.
- `pkg/factory/cleanup_internal_test.go` — `cleanupOpsFor` calls `vaultOpsFactory`; confirm it needs no signature change.
- `main.go` — the single `vaultapi.New(vaultapi.ConfigFromEnv())` client shared with the source.
- `pkg/mutations/service_test.go` — builds op sets with the old constructors; it is a test file and is out of scope for the grep.

Reference docs (in-container paths):
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-factory-pattern.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/changelog-guide.md`
</context>

<requirements>
1. In `pkg/factory/factory.go`, add a `client vaultapi.Client` parameter to `CreateOpSet`. Place it after the existing `writer vaultapi.Writer` parameter (last). Update the doc comment to say the read operations are built over the vault-api client.

2. In `CreateOpSet`, replace the three in-process constructors:
   - `Show: ops.NewShowOperation(taskStore)` → `Show: vaultapi.NewShowOperation(client, vaultAPIName)`
   - `GoalShow: ops.NewGoalShowOperation(goalStore)` → `GoalShow: vaultapi.NewGoalShowOperation(client, vaultAPIName)`
   - `TopicShow: ops.NewTopicShowOperation(topicStore)` → `TopicShow: vaultapi.NewTopicShowOperation(client, vaultAPIName)`
   Do not change any other operation in the returned `vaultui.OpSet`.

3. In `pkg/factory/mutations.go`, add a package-level default client next to `defaultWriter`, mirroring its shape:
   ```go
   // defaultClient is the vault-api read client every op set is built with. It is
   // resolved once: the base URL comes from the environment and does not change
   // while the service runs.
   var defaultClient = sync.OnceValue(func() vaultapi.Client {
       return vaultapi.New(vaultapi.ConfigFromEnv())
   })
   ```
   Then update `vaultOpsFactory` to pass `defaultClient()` as the final argument to `CreateOpSet` (after `defaultWriter()`).

4. In `pkg/factory/ops_test.go`:
   - Add the `github.com/bborbe/vault-ui/pkg/vaultapi` import.
   - Update `createOpSet` and the second inline `CreateOpSet` call to pass a client as the final argument. Use `vaultapi.New(vaultapi.Config{BaseURL: "http://127.0.0.1:1"})`; these specs do not execute the read operations against it.
   - Delete the two disk-backed read specs — `It("shows one task's frontmatter", ...)` and `It("shows a topic", ...)` — because they asserted the old in-process read behavior. Their coverage now lives in `pkg/vaultapi/show_internal_test.go`. Keep the `It("populates every operation", ...)` spec, which still asserts `Show`, `GoalShow` and `TopicShow` are non-nil.

5. Do not change `pkg/factory/cleanup.go` or `pkg/factory/cleanup_internal_test.go` signatures: `cleanupOpsFor` calls `vaultOpsFactory`, which now supplies the client internally. Confirm the cleanup tests still pass.

6. Do not change `pkg/mutations/service_test.go`. Its use of the old vault-cli show constructors is in a `_test.go` file and is excluded from the acceptance grep.

7. Add one `refactor:` bullet to `## Unreleased` in `CHANGELOG.md`, following `changelog-guide.md`. State that the board's `Show`, `GoalShow` and `TopicShow` now read through vault-api's list and page endpoints instead of vault-cli's in-process storage, that a missing row still surfaces `storage.ErrNotFound` (the 404 path), and list the change set: `pkg/vaultapi/show.go`, `pkg/vaultapi/show_internal_test.go`, `pkg/factory/factory.go`, `pkg/factory/mutations.go`, `pkg/factory/ops_test.go`, `CHANGELOG.md`.

8. Before finishing, run the acceptance grep and confirm it prints nothing:
   `grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go'`
</requirements>

<constraints>
- Non-goal from the spec: do not add any vault-api endpoint; do not change the write path, the daily-note operations, `Answer`, or `pkg/vaultapi` itself.
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.
- The package-level `defaultClient` mirrors the existing `defaultWriter` pattern; do not thread a new client parameter through `CreateMutationService`, `CreateCleanupSweep`, `cleanupOpsFor`, or `main.go`. <!-- OPEN QUESTION (reviewer): if you prefer explicit injection from `main.go` over the package-level default, say so at audit; the minimal wiring chosen here keeps the change small and matches `defaultWriter`. -->
- No new configuration key, flag, metric or tunable threshold.
- Keep the `github.com/bborbe/vault-cli/pkg/ops` import in `pkg/factory/factory.go`; it is still used by the other constructors.
</constraints>

<verification>
Run `ROOTDIR=/workspace make precommit` — must exit 0.
Run `ROOTDIR=/workspace make test` — must exit 0.
Confirm no non-test code builds a vault-cli show operation:
`test -z "$(grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go')"`
Confirm the factory now builds the vault-api operations:
`grep -q 'vaultapi.NewShowOperation' pkg/factory/factory.go && grep -q 'vaultapi.NewGoalShowOperation' pkg/factory/factory.go && grep -q 'vaultapi.NewTopicShowOperation' pkg/factory/factory.go`
Before finishing, re-read the numbered requirements and confirm each is present in the change.
</verification>
