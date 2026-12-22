---
spec: ["046-show-through-vault-api"]
status: draft
created: "2026-12-22T16:00:00Z"
---

# Wire the production op set to the vault-api read implementation

<summary>
- The board's production op set builds its three single-row reads from the vault-api reader, not from vault-cli's show constructors.
- The factory keeps its vault-cli storage imports for the write path; only the read wiring changes.
- Every op-set construction site (mutation service, cleanup sweep, tests) passes a reader that answers both the page and the document endpoints and, where it has one, the source cache.
- No non-test code constructs a vault-cli show operation.
- A test proves the wired op set answers from a sentinel client rather than the on-disk page.
- Existing routes, status codes and bodies are unchanged.
</summary>

<objective>
Wire `pkg/vaultapiread`'s three constructors into the production op set built by `factory.CreateOpSet`, and remove every non-test construction of a vault-cli show operation. The op-set shape (`vaultui.OpSet`) and the `ops.TaskDetail` / `ops.EntityShowResult` results its consumers read are unchanged.
</objective>

<context>
Read `docs/dod.md` — this project's configured `validationPrompt`. A worktree carries no `CLAUDE.md`; `docs/` holds the conventions.

Read before making changes:
- `pkg/factory/factory.go` — `OpSetReader` (embeds `vaultapiread.DocumentReader` and `vaultapi.PageReader`; counterfeiter directive to `pkg/factory/mocks/opset_reader.go`), and `CreateOpSet(vault *config.Vault, vaultAPIName string, currentDateTime libtime.CurrentDateTime, publisher ops.EscalationPublisher, sessionAdapter vaultuiops.SessionAdapter, interactionCounter ops.InteractionCounter, uuidGenerator func() string, writer vaultapi.Writer, reader OpSetReader, source *vaultapi.Source) vaultui.OpSet`. The three read fields must be built with:
  ```go
  Show:      vaultapiread.NewTaskShow(reader, source, vaultAPIName, vault.GetTasksDir()),
  GoalShow:  vaultapiread.NewGoalShow(reader, source, vaultAPIName, vault.GetGoalsDir()),
  TopicShow: vaultapiread.NewTopicShow(reader, source, vaultAPIName, vault.GetTopicsDir()),
  ```
  `vaultAPIName` is the vault's identity at vault-api (the parameter), not `vault.Name`. If the tree still builds any of these with `ops.NewShowOperation` / `ops.NewGoalShowOperation` / `ops.NewTopicShowOperation`, replace it.
- `pkg/factory/mutations.go` — `mutationOpsFactory(vault vaultconfig.Vault, source *vaultapi.Source, client wrapperapi.Client) vaultui.OpSet` calls `vaultOpsFactory(vault, source.Client(), source, client)`; `vaultOpsFactory(vault vaultconfig.Vault, reader OpSetReader, source *vaultapi.Source, client wrapperapi.Client) vaultui.OpSet` forwards `reader` and `source` to `CreateOpSet`. `vaultapi.Source.Client()` returns the `vaultapi.Client`, which satisfies `OpSetReader`.
- `pkg/factory/cleanup.go` — `cleanupLister` declares `ListTasks`, `ListGoals`, `ListTopics`, `Page(ctx context.Context, vaultName string, pagePath string) (*vaultapi.Page, error)` and `Document(ctx context.Context, vaultName string, kind vaultapi.DocumentKind, id string) (*vaultapi.EntityDocument, error)`, so it satisfies `OpSetReader`; `cleanupOpsFor(vault vaultconfig.Vault, client cleanupLister, wrapper wrapperapi.Client) cleanup.VaultOps` calls `vaultOpsFactory(vault, client, nil, wrapper)`. The sweep has no source cache, so `source` is nil and the task read falls through to one document request.
- `main.go` — builds `client := vaultapi.New(vaultapi.ConfigFromEnv())` and `vaultSource := vaultapi.NewSource(client, libtime.NewCurrentDateTime())`; `vaultSource` flows to the mutation service via `CreateMutationService`, whose factory reads `source.Client()` as the reader. `main.go` does not call `CreateOpSet` directly.
- `pkg/factory/ops_test.go` — `createOpSet(vaultDir string)` builds the op set with `diskPageReader{vaultDir}` and a nil source; the launcher-factory `It(...)` case calls `factory.CreateOpSet` directly and must pass the same. `diskPageReader` must implement both `Page` and `Document`.
- `pkg/factory/opset_reads_test.go` — `sentinelReader` must implement both `Page` and `Document`; `TestOpSetReadsUseClient` builds the op set with `&sentinelReader{}` and a nil source, asserting each of the three reads returns the sentinel's name.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-factory-pattern.md` — the zero-logic `Create*` factory composition-root convention this rewiring follows.
- vault-cli (`github.com/bborbe/vault-cli`, pinned in `go.mod`): the constructors to remove are `ops.NewShowOperation` (`pkg/ops/show.go`), `ops.NewGoalShowOperation` and `ops.NewTopicShowOperation` (`pkg/ops/frontmatter_entity.go`). `config.Vault` provides `GetTasksDir()`, `GetGoalsDir()`, `GetTopicsDir()`.

The tree may already carry this change — it is recorded in `CHANGELOG.md` under the released `v0.153.0` section and was later refactored to the typed document endpoint. If the wiring already matches, verify and do NOT rewrite working code.

The repo's `.dark-factory.yaml` sets `hideGit: true`, which masks `.git` in this container. Prefix every `go` command with `GOFLAGS=-buildvcs=false`.
</context>

<requirements>
1. In `pkg/factory/factory.go`, keep `CreateOpSet`'s final two parameters `reader OpSetReader` and `source *vaultapi.Source` (after `writer vaultapi.Writer`) and build the three read fields with `vaultapiread.NewTaskShow` / `NewGoalShow` / `NewTopicShow` as shown in `<context>`. Import `github.com/bborbe/vault-ui/pkg/vaultapiread`. If `OpSetReader` is missing, declare it embedding `vaultapiread.DocumentReader` and `vaultapi.PageReader` with the counterfeiter directive `//counterfeiter:generate -o ./mocks/opset_reader.go --fake-name OpSetReader . OpSetReader`, and generate `pkg/factory/mocks/opset_reader.go`.

2. Remove every non-test construction of a vault-cli show operation. After the change,
   `grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go'`
   must return 0 lines. Delete `pkg/factory/show_adapter.go` if it still exists — it existed only to wrap the vault-cli show constructors and is replaced by `pkg/vaultapiread`. Keep `pkg/factory`'s vault-cli `storage` import for the write path (`storage.NewTaskStorage(...)` etc.); only the read constructors are removed.

3. In `pkg/factory/mutations.go`, ensure `vaultOpsFactory` forwards its `reader` and `source` to `CreateOpSet`, and `mutationOpsFactory(vault, source, client)` passes `source.Client()` as the reader and `source` as the source. Do not otherwise change the mutation service's call sites.

4. In `pkg/factory/cleanup.go`, ensure `cleanupOpsFor` passes its `client` (the `cleanupLister`, which satisfies `OpSetReader`) as the reader and `nil` as the source.

5. Update every `CreateOpSet` caller so it compiles with the `OpSetReader` and `*vaultapi.Source` parameters. There are exactly these call sites — run `grep -rn "CreateOpSet(" pkg/ main.go` to confirm before finishing:
   - `pkg/factory/mutations.go` `vaultOpsFactory` (production mutation path);
   - `pkg/factory/cleanup.go` `cleanupOpsFor` (cleanup path, nil source);
   - `pkg/factory/ops_test.go` `createOpSet` and the launcher-factory `It(...)` case — pass `diskPageReader{vaultDir}` and `nil`;
   - `pkg/factory/opset_reads_test.go` — pass `&sentinelReader{}` and `nil`.
   `main.go` needs no change beyond the `client`/`vaultSource` it already builds; verify its wiring still compiles.

6. Ensure `pkg/factory/opset_reads_test.go`'s `TestOpSetReadsUseClient` proves AC6: with a `sentinelReader` that returns a `Sentinel <name>` page from `Page` and a `Sentinel <id>` document from `Document`, and a decoy task written to the temp vault's `Tasks/` dir, each of `set.Show`, `set.GoalShow`, `set.TopicShow` returns the sentinel name (an operation still backed by vault-cli returns the on-disk name and fails). `t.Logf` each returned name so the test output quotes it. If the test already exists, verify it.

7. Before finishing, re-run `<verification>` and confirm it passes; walk AC1 and AC6 against the change.
</requirements>

<constraints>
- The HTTP surface does not change: no route added, removed or re-shaped, and no status code changes.
- `pkg/mutations` keeps consuming the same result shapes — `ops.TaskDetail` for tasks, `ops.EntityShowResult` for goals and topics. Its call sites are not edited beyond the constructor wiring.
- `pkg/factory` only wires the new package; it keeps its vault-cli storage imports for the write path.
- `pageerr.ErrNotFound` stays the only not-found sentinel the route layer classifies.
- The source cache's polling set and its 8-hour completed lookback are unchanged.
- Follow the existing error idiom and GoDoc rules.
- Do NOT commit — dark-factory handles git.
- Do NOT add a `## Unreleased` CHANGELOG entry: this change is already recorded under the released `v0.153.0` section.
</constraints>

<verification>
Run `test -z "$(grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go')"` — must exit 0 with no output (AC1: no non-test vault-cli show constructor remains).
Run `GOFLAGS=-buildvcs=false go test ./pkg/factory/... -run 'OpSet' -v` — must exit 0 and quote the sentinel names for the task, goal and topic reads (AC6).
Run `GOFLAGS=-buildvcs=false go build ./...` — must succeed.
</verification>
