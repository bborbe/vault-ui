---
spec: ["046-show-through-vault-api"]
status: draft
created: "2026-12-13T18:12:09Z"
---

<summary>
- The board's production op set builds its three single-row reads from the vault-api reader, not from vault-cli's show constructors.
- The factory keeps its vault-cli storage imports for the write path; only the read wiring changes.
- Every op-set construction site (mutation service, cleanup sweep, tests) passes a page reader and, where it has one, the source cache.
- No non-test code constructs a vault-cli show operation.
- A test proves the wired op set answers from a sentinel client rather than the on-disk page.
- Existing routes, status codes and bodies are unchanged.
</summary>

<objective>
Wire `pkg/vaultapiread`'s three constructors into the production op set built by `factory.CreateOpSet`, and remove every non-test construction of a vault-cli show operation. The op-set shape (`vaultui.OpSet`) and the `ops.TaskDetail` / `ops.EntityShowResult` results its consumers read are unchanged.
</objective>

<context>
Read these before making changes.

- `pkg/factory/factory.go` — `CreateOpSet` builds `vaultui.OpSet`. In the target state its parameters end with `writer vaultapi.Writer, reader vaultapiread.PageReader, source *vaultapi.Source`, and the three read fields are `vaultapiread.NewTaskShow` / `NewGoalShow` / `NewTopicShow`. If the tree still builds them with `ops.NewShowOperation` / `ops.NewGoalShowOperation` / `ops.NewTopicShowOperation`, replace those. The change is recorded in `CHANGELOG.md` under the released `v0.153.0` section, so if the wiring already matches, verify and do NOT rewrite working code.
- `pkg/factory/mutations.go` — `mutationOpsFactory(vault, source)` calls `vaultOpsFactory(vault, source.Client(), source)`; `vaultOpsFactory(vault vaultconfig.Vault, reader vaultapiread.PageReader, source *vaultapi.Source)` forwards `reader` and `source` to `CreateOpSet`.
- `pkg/factory/cleanup.go` — `cleanupOpsFor(vault vaultconfig.Vault, client cleanupLister)` calls `vaultOpsFactory(vault, client, nil)`. The `cleanupLister` interface declares `Page(ctx, vaultName, pagePath string) (*vaultapi.Page, error)`, so it satisfies `vaultapiread.PageReader`; the sweep has no source cache, so `source` is nil and the task read falls through to one page request.
- `main.go` — builds `client := vaultapi.New(vaultapi.ConfigFromEnv())` and `vaultSource := vaultapi.NewSource(client, libtime.NewCurrentDateTime())`; `vaultSource` flows to the API handler and the mutation service, whose factory reads `source.Client()` as the page reader.
- `pkg/factory/opset_reads_test.go` — `TestOpSetReadsUseClient` builds the op set with a `sentinelReader` and a decoy task on disk, asserting each of the three reads returns the sentinel's name.
- `pkg/factory/ops_test.go` — `createOpSet(vaultDir string)` builds the op set with `diskPageReader{vaultDir}` and a nil source.
- vault-cli (`github.com/bborbe/vault-cli@v0.211.0`): the constructors to remove are `ops.NewShowOperation`, `ops.NewGoalShowOperation`, `ops.NewTopicShowOperation`. `config.Vault` provides `GetTasksDir()`, `GetGoalsDir()`, `GetTopicsDir()`.
</context>

<requirements>
1. In `pkg/factory/factory.go`, make `CreateOpSet` take `reader vaultapiread.PageReader` and `source *vaultapi.Source` as its final two parameters (after `writer vaultapi.Writer`), and build the three read fields:
   ```go
   Show:      vaultapiread.NewTaskShow(reader, source, vaultAPIName, vault.GetTasksDir()),
   GoalShow:  vaultapiread.NewGoalShow(reader, source, vaultAPIName, vault.GetGoalsDir()),
   TopicShow: vaultapiread.NewTopicShow(reader, source, vaultAPIName, vault.GetTopicsDir()),
   ```
   `vaultAPIName` is the vault's identity at vault-api (the parameter), not `vault.Name`. Import `github.com/bborbe/vault-ui/pkg/vaultapiread`.

2. Remove every non-test construction of a vault-cli show operation. After the change,
   `grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go'`
   must return 0 lines. Delete `pkg/factory/show_adapter.go` if it still exists — it existed only to wrap the vault-cli show constructors and is replaced by `pkg/vaultapiread`. Keep `pkg/factory`'s vault-cli `storage` import for the write path (`vaultapi.NewTaskStorage(storage.NewTaskStorage(...))` etc.); only the read constructors are removed.

3. In `pkg/factory/mutations.go`, ensure `vaultOpsFactory` forwards its `reader` and `source` to `CreateOpSet`, and `mutationOpsFactory(vault, source)` passes `source.Client()` as the reader and `source` as the source. Do not otherwise change the mutation service's call sites.

4. In `pkg/factory/cleanup.go`, ensure `cleanupOpsFor` passes its `client` (the `cleanupLister`, which satisfies `PageReader`) as the reader and `nil` as the source.

5. Update every `CreateOpSet` caller so it compiles with the new two parameters:
   - `pkg/factory/mutations.go` `vaultOpsFactory` (production mutation path);
   - `pkg/factory/cleanup.go` `cleanupOpsFor` (cleanup path, nil source);
   - `pkg/factory/ops_test.go` `createOpSet` (and any other `CreateOpSet` call in that file, e.g. the launcher-factory case) — pass `diskPageReader{vaultDir}` and `nil`;
   - `pkg/factory/opset_reads_test.go` — pass `&sentinelReader{}` and `nil`.
   `main.go` needs no change beyond the `client`/`vaultSource` it already builds; verify its wiring still compiles.

6. Ensure `pkg/factory/opset_reads_test.go`'s `TestOpSetReadsUseClient` proves AC6: with a `sentinelReader` that returns a `Sentinel <name>` page and a decoy task written to the temp vault's `Tasks/` dir, each of `set.Show`, `set.GoalShow`, `set.TopicShow` returns the sentinel name (an operation still backed by vault-cli returns the on-disk name and fails). If the test already exists, verify it.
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
Run `grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go'` — must print 0 lines (AC1).
Run `go test ./pkg/factory/... -run 'OpSet|CreateOpSet' -v` — must exit 0 and quote the sentinel names for the task, goal and topic reads (AC6).
Run `go build ./...` — must succeed.
</verification>
