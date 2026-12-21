---
spec: ["046-show-through-vault-api"]
status: draft
created: "2026-12-21T13:00:00Z"
---

# Wire the production op set to the vault-api read implementation

<summary>
- The board's production op set builds its three single-row reads from the vault-api reader, not from vault-cli's show constructors.
- The factory keeps its vault-cli storage imports for the write path; only the read wiring changes.
- Every op-set construction site (mutation service, cleanup sweep, tests) passes an op-set reader and, where it has one, the source cache.
- No non-test code constructs a vault-cli show operation.
- A test proves the wired op set answers from a sentinel reader rather than the on-disk page.
- Existing routes, status codes and bodies are unchanged.
</summary>

<objective>
Wire `pkg/vaultapiread`'s three constructors into the production op set built by `factory.CreateOpSet`, and remove every non-test construction of a vault-cli show operation. The op-set shape (`vaultui.OpSet`) and the `ops.TaskDetail` / `ops.EntityShowResult` results its consumers read are unchanged.
</objective>

<context>
Read these before making changes.

- `pkg/factory/factory.go` — `OpSetReader` (embeds `vaultapiread.DocumentReader` and `vaultapi.PageReader`; `vaultapi.Client` satisfies it) and `CreateOpSet(vault *config.Vault, vaultAPIName string, currentDateTime libtime.CurrentDateTime, publisher ops.EscalationPublisher, sessionAdapter vaultuiops.SessionAdapter, interactionCounter ops.InteractionCounter, uuidGenerator func() string, writer vaultapi.Writer, reader OpSetReader, source *vaultapi.Source) vaultui.OpSet`. In the target state the three read fields are `vaultapiread.NewTaskShow` / `NewGoalShow` / `NewTopicShow`. If the tree still builds them with `ops.NewShowOperation` / `ops.NewGoalShowOperation` / `ops.NewTopicShowOperation`, replace those.
- `pkg/factory/mutations.go` — `mutationOpsFactory(vault vaultconfig.Vault, source *vaultapi.Source, client wrapperapi.Client)` calls `vaultOpsFactory(vault, source.Client(), source, client)`; `vaultOpsFactory(vault vaultconfig.Vault, reader OpSetReader, source *vaultapi.Source, client wrapperapi.Client)` forwards `reader` and `source` to `CreateOpSet`.
- `pkg/factory/cleanup.go` — `cleanupLister` declares `ListTasks`, `ListGoals`, `ListTopics`, `Page` and `Document` (so it satisfies `OpSetReader`); `cleanupOpsFor(vault vaultconfig.Vault, client cleanupLister, wrapper wrapperapi.Client) cleanup.VaultOps` calls `vaultOpsFactory(vault, client, nil, wrapper)`. The sweep has no source cache, so `source` is nil and the task read falls through to one document request.
- `pkg/factory/ops_test.go` — `createOpSet(vaultDir string)` and one direct `factory.CreateOpSet(...)` call; both pass `diskPageReader{vaultDir}` and `nil`. `diskPageReader` implements both `Page` and `Document`.
- `pkg/factory/opset_reads_test.go` — `sentinelReader` (implements both `Page` and `Document`) and `TestOpSetReadsUseClient`.
- `main.go` — builds `client := vaultapi.New(vaultapi.ConfigFromEnv())` and `vaultSource := vaultapi.NewSource(client, libtime.NewCurrentDateTime())`; `vaultSource` flows to the mutation service via `CreateMutationService` (whose factory reads `source.Client()` as the op-set reader) and the cleanup sweep via `CreateCleanupSweep`. `main.go` does not call `CreateOpSet` directly.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-factory-pattern.md` — the zero-logic `Create*` factory composition-root convention this rewiring follows.
- vault-cli (`github.com/bborbe/vault-cli v0.216.1`, pinned in `go.mod`): the constructors to remove are `ops.NewShowOperation` (`pkg/ops/show.go`), `ops.NewGoalShowOperation` and `ops.NewTopicShowOperation` (`pkg/ops/frontmatter_entity.go`). `config.Vault` provides `GetTasksDir()`, `GetGoalsDir()`, `GetTopicsDir()`.

The branch may already carry this change — it is recorded in `CHANGELOG.md` under the released `v0.153.0` section. If the wiring already matches, verify and do NOT rewrite working code; implement only what is missing or divergent.

The repo's `.dark-factory.yaml` sets `hideGit: true`, which masks `.git` in this container. Prefix every `go` command with `GOFLAGS=-buildvcs=false` (as the verification commands do) so VCS stamping does not fail.
</context>

<requirements>
1. In `pkg/factory/factory.go`, ensure `OpSetReader` embeds `vaultapiread.DocumentReader` and `vaultapi.PageReader`, `CreateOpSet` takes `reader OpSetReader` and `source *vaultapi.Source` as its final two parameters (after `writer vaultapi.Writer`), and the three read fields are built as:
   ```go
   Show:      vaultapiread.NewTaskShow(reader, source, vaultAPIName, vault.GetTasksDir()),
   GoalShow:  vaultapiread.NewGoalShow(reader, source, vaultAPIName, vault.GetGoalsDir()),
   TopicShow: vaultapiread.NewTopicShow(reader, source, vaultAPIName, vault.GetTopicsDir()),
   ```
   `vaultAPIName` is the vault's identity at vault-api (the parameter), not `vault.Name`. Import `github.com/bborbe/vault-ui/pkg/vaultapiread`.

2. Remove every non-test construction of a vault-cli show operation. After the change,
   `grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go'`
   must return 0 lines. Delete `pkg/factory/show_adapter.go` if it still exists — it existed only to wrap the vault-cli show constructors and is replaced by `pkg/vaultapiread`. Keep `pkg/factory`'s vault-cli `storage` import for the write path (`storage.NewTaskStorage(...)` etc. and the remaining vault-cli op constructors); only the read constructors are removed.

3. In `pkg/factory/mutations.go`, ensure `vaultOpsFactory` forwards its `reader` and `source` to `CreateOpSet`, and `mutationOpsFactory(vault, source, client)` passes `source.Client()` as the reader and `source` as the source. Do not otherwise change the mutation service's call sites.

4. In `pkg/factory/cleanup.go`, ensure `cleanupLister` declares both `Page` and `Document` so it satisfies `OpSetReader`, and `cleanupOpsFor` passes its `client` as the reader and `nil` as the source.

5. Update every `CreateOpSet` caller so it compiles with the two read parameters. Run `grep -rn "CreateOpSet(" --include='*.go' pkg/ main.go` to confirm before finishing. The call sites are:
   - `pkg/factory/mutations.go` `vaultOpsFactory` (production mutation path);
   - `pkg/factory/cleanup.go` `cleanupOpsFor` (cleanup path, nil source);
   - `pkg/factory/ops_test.go` `createOpSet` and the direct `factory.CreateOpSet` call — pass `diskPageReader{vaultDir}` and `nil`;
   - `pkg/factory/opset_reads_test.go` `TestOpSetReadsUseClient` — pass `&sentinelReader{}` and `nil`.
   `main.go` needs no change beyond the `client`/`vaultSource` it already builds; verify its wiring still compiles.

6. Ensure `pkg/factory/opset_reads_test.go`'s `TestOpSetReadsUseClient` proves AC6: with a `sentinelReader` whose `Document` returns `Title: "Sentinel " + id` (and whose `Page` returns `Name: "Sentinel " + name`) and a decoy task written to the temp vault's `Tasks/` dir, each of `set.Show`, `set.GoalShow`, `set.TopicShow` returns the sentinel name (an operation still backed by vault-cli returns the on-disk name and fails). If the test already exists, verify it.

7. Before finishing, re-run `<verification>` and confirm it passes; walk AC1 and AC6 against the change.
</requirements>

<constraints>
- The HTTP surface does not change: no route added, removed or re-shaped, and no status code changes.
- `pkg/mutations` keeps consuming the same result shapes — `ops.TaskDetail` for tasks, `ops.EntityShowResult` for goals and topics. Its call sites are not edited beyond the constructor wiring.
- `pkg/factory` only wires the new package; it keeps its vault-cli storage imports for the write path.
- `pageerr.ErrNotFound` stays the only not-found sentinel the route layer classifies.
- The source cache's polling set and its 8-hour completed lookback are unchanged.
- Follow the existing error idiom (`github.com/bborbe/errors`) and GoDoc rules (every exported identifier has a comment starting with its name).
- Do NOT commit — dark-factory handles git.
- Do NOT add a `## Unreleased` CHANGELOG entry: this change is already recorded under the released `v0.153.0` section.
</constraints>

<verification>
Run `make dist` — ensures `frontend/dist/index.html` exists (the root package embeds it; a fresh worktree carries only `.gitkeep`); must exit 0.
Run `test -z "$(grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go')"` — must exit 0 with no output (AC1: no non-test vault-cli show constructor remains).
Run `GOFLAGS=-buildvcs=false go test ./pkg/factory/... -run 'OpSet|CreateOpSet' -v` — must exit 0 and quote the sentinel names for the task, goal and topic reads (AC6).
Run `GOFLAGS=-buildvcs=false go build ./...` — must succeed.
</verification>
