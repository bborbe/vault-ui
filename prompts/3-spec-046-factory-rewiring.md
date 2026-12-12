---
spec: ["046-show-through-vault-api"]
status: draft
created: "2026-12-12T14:52:00Z"
---

# Wire the vault-api read into the op set and delete the vault-cli show constructors

<summary>

- The board's task, goal and topic reads are built from the new vault-api read instead of vault-cli.
- No production code constructs a vault-cli show operation.
- The factory passes each read its vault-api name and page folder.
- The read's not-found becomes the board's own not-found sentinel, so routes still answer 404.
- The cleanup sweep's task and topic reads are rewired too.
- The mutation service and cleanup sweep receive the vault-api source.
- A composition-root test proves each read returns the vault-api double's value.
- Behaviour and status codes are unchanged.

</summary>

<objective>

Replace the three vault-cli show constructors in the factory op set with adapters over `pkg/vaultapiread`, map the read's `ErrNotFound` to `pageerr.ErrNotFound`, thread the vault-api source into the mutation service and cleanup sweep, and update every call site and test.

</objective>

<context>

Read these before writing anything. If `specs/in-progress/046-show-through-vault-api.md` exists on your branch, read it too — the requirements below are self-contained.

- `pkg/vaultapiread/task.go` and `pkg/vaultapiread/entity.go` (created by prompts 1–2) — `Reader`, `Row`, `ErrNotFound`, `TaskShow`/`NewTaskShow(reader, vaultName, tasksDir)`, `EntityShow`/`NewGoalShow`/`NewTopicShow(reader, vaultName, dir)`, and `TaskDetail`/`EntityResult`.
- `pkg/factory/factory.go` — `CreateOpSet`, verified signature:
  ```go
  func CreateOpSet(
      vault *config.Vault,
      vaultAPIName string,
      currentDateTime libtime.CurrentDateTime,
      publisher ops.EscalationPublisher,
      starter ops.ClaudeSessionStarter,
      resumer ops.ClaudeResumer,
      interactionCounter ops.InteractionCounter,
      uuidGenerator func() string,
      launcherFactory ops.LauncherFactory,
      writer vaultapi.Writer,
  ) vaultui.OpSet
  ```
  Today it sets `Show: ops.NewShowOperation(taskStore)`, `GoalShow: NewGoalShow(goalStore)`, `TopicShow: NewTopicShow(topicStore)`.
- `pkg/factory/show_adapter.go` — the current `notFoundShow`, `NewGoalShow(store storage.GoalStorage)`, `NewTopicShow(store storage.TopicStorage)` and the `ops.NewGoalShowOperation`/`ops.NewTopicShowOperation` calls. This file is rewritten.
- `pkg/factory/mutations.go` — `vaultOpsFactory(vault vaultconfig.Vault) vaultui.OpSet`, `mutationOpsFactory(vault vaultconfig.Vault) vaultui.OpSet`, `CreateMutationService(loader, configPath, launches, locks, client wrapperapi.Client, publisher mutations.EventPublisher, writeQueue mutations.WriteQueue, refresher mutations.Refresher, pending mutations.PendingRecorder) mutations.Service`. Its `Ops` closure calls `mutationOpsFactory(vault)`.
- `pkg/factory/cleanup.go` — `CreateCleanupSweep(loader, configPath, launches, locks, homeDir, client cleanupLister, wrapper wrapperapi.Client) run.Func`; `createCleanupSweepParams(..., client cleanupLister, wrapper wrapperapi.Client, opsFor func(vault vaultconfig.Vault, client cleanupLister) cleanup.VaultOps)`; `cleanupPassConfig(cfg *vaultconfig.Config, client cleanupLister, opsFor func(...)) cleanup.PassConfig`; `cleanupOpsFor(vault vaultconfig.Vault, client cleanupLister) cleanup.VaultOps`; `newCleanupVaultOps(vault *config.Vault, set vaultui.OpSet, client cleanupLister, apiName string) cleanup.VaultOps`. `cleanupOpsFor` calls `vaultOpsFactory(vault)`. It already has `derefString(*string) string`.
- `pkg/factory/api.go` — `CreateAPIHandler(...)` already receives `vaultSource *vaultapi.Source` and calls `CreateMutationService(..., vaultSource, vaultSource)` for `refresher` and `pending`.
- `main.go` — builds `client := vaultapi.New(vaultapi.ConfigFromEnv())` and `vaultSource := vaultapi.NewSource(client, ...)`; calls `factory.CreateCleanupSweep(loader, configPath, launches, locks, homeDir, client, wrapperClient)`.
- `pkg/vaultapi/source.go` — `Tasks(vaultName string) []Task`, `Goals(vaultName string) []Goal`, `Topics(vaultName string) []Topic`, `Client() Client`, `NewSourceFromData(tasks []Task, goals []Goal, topics []Topic, vaults []string) *Source`.
- `pkg/vaultapi/client.go` — `Task`/`Goal`/`Topic` carry `Title`, `Path`, `Status`, `Phase`, `Assignee`, `Vault`, `ClaudeSessionID *string`; `Page` returns `*Page` with `Content string`; `NotFoundError` is a value type.
- `pkg/pageerr/pageerr.go` — `var ErrNotFound = stderrors.New("not found")` and `Translate(ctx, err)` (which maps only `vault-cli/pkg/storage`'s sentinel).
- The target interfaces, verified from `vault-cli@v0.211.0`:
  ```go
  // pkg/ops/show.go
  type ShowOperation interface {
      Execute(ctx context.Context, vaultPath, vaultName, taskName string) (TaskDetail, error)
  }
  // pkg/ops/frontmatter_entity.go
  type EntityShowOperation interface {
      Execute(ctx context.Context, vaultPath, vaultName, entityName string) (EntityShowResult, error)
  }
  type EntityShowResult struct {
      Name, FilePath, Vault string
      Fields map[string]string
      FieldOrder []string
      Content string
  }
  ```
- `pkg/factory/ops_test.go` — `createOpSet(vaultDir)` (line ~105) and an inline `CreateOpSet` (line ~362); `frontmatterValue`; the Show/TopicShow tests assert `detail.Name`, `detail.Status`, `result.Name`.
- `pkg/factory/cleanup_internal_test.go` — three `cleanupOpsFor(vault, client)` calls; `listClient` implements `cleanupLister`.
- `pkg/factory/adapter_internal_test.go` — plain `func Test...` style.
- Coding plugin guides (in-container paths):
  - `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md`
  - `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`

</context>

<requirements>

1. **Rewrite `pkg/factory/show_adapter.go`.** Remove `notFoundShow`, the old `NewGoalShow(store storage.GoalStorage)` / `NewTopicShow(store storage.TopicStorage)`, and both `ops.NewGoalShowOperation` / `ops.NewTopicShowOperation` calls. Add:
   - A `vaultReader` implementing `vaultapiread.Reader` over the source:
     ```go
     type vaultReader struct{ source *vaultapi.Source }

     func (r vaultReader) Tasks(vaultName string) []vaultapiread.Row {
         return taskRows(r.source.Tasks(vaultName))
     }
     func (r vaultReader) Goals(vaultName string) []vaultapiread.Row {
         return goalRows(r.source.Goals(vaultName))
     }
     func (r vaultReader) Topics(vaultName string) []vaultapiread.Row {
         return topicRows(r.source.Topics(vaultName))
     }
     func (r vaultReader) Page(ctx context.Context, vaultName, pagePath string) (string, error) {
         page, err := r.source.Client().Page(ctx, vaultName, pagePath)
         if err != nil {
             var nf vaultapi.NotFoundError
             if stderrors.As(err, &nf) {
                 return "", vaultapiread.ErrNotFound
             }
             return "", err
         }
         return page.Content, nil
     }
     ```
     Map each row: `Name: item.Title`, `Vault`, `Path`, `Status`, `Phase`, `Assignee`, `ClaudeSessionID: derefString(item.ClaudeSessionID)`.
   - The ops adapters and constructors:
     ```go
     type taskShowOp struct{ read *vaultapiread.TaskShow }

     func (o taskShowOp) Execute(
         ctx context.Context, _, vaultName, taskName string,
     ) (ops.TaskDetail, error) {
         d, err := o.read.Execute(ctx, taskName)
         if err != nil {
             return ops.TaskDetail{}, readErr(ctx, err)
         }
         return ops.TaskDetail{
             Name: d.Name, Status: d.Status, Phase: d.Phase,
             Assignee: d.Assignee, ClaudeSessionID: d.ClaudeSessionID, Vault: vaultName,
         }, nil
     }

     type entityShowOp struct{ read *vaultapiread.EntityShow }

     func (o entityShowOp) Execute(
         ctx context.Context, _, vaultName, entityName string,
     ) (ops.EntityShowResult, error) {
         d, err := o.read.Execute(ctx, entityName)
         if err != nil {
             return ops.EntityShowResult{}, readErr(ctx, err)
         }
         return ops.EntityShowResult{
             Name: d.Name, Vault: d.Vault, FilePath: d.Path,
             Fields: d.Fields, Content: d.Content,
         }, nil
     }

     func readErr(ctx context.Context, err error) error {
         if stderrors.Is(err, vaultapiread.ErrNotFound) {
             return pageerr.ErrNotFound
         }
         return errors.Wrap(ctx, err, "read page")
     }

     func NewShow(reader vaultapiread.Reader, vaultName, tasksDir string) ops.ShowOperation {
         return taskShowOp{read: vaultapiread.NewTaskShow(reader, vaultName, tasksDir)}
     }
     func NewGoalShow(reader vaultapiread.Reader, vaultName, goalsDir string) ops.EntityShowOperation {
         return entityShowOp{read: vaultapiread.NewGoalShow(reader, vaultName, goalsDir)}
     }
     func NewTopicShow(reader vaultapiread.Reader, vaultName, topicsDir string) ops.EntityShowOperation {
         return entityShowOp{read: vaultapiread.NewTopicShow(reader, vaultName, topicsDir)}
     }
     ```
     `pageerr.ErrNotFound` stays the only sentinel the route layer classifies. The adapter ignores the `vaultName` argument `Execute` receives and uses the vault-api name the constructor was built with.

2. **`pkg/factory/factory.go`.** Add `reader vaultapiread.Reader` after `writer vaultapi.Writer`. Replace the three constructions with:
   ```go
   Show:      NewShow(reader, vaultAPIName, vault.GetTasksDir()),
   // ...
   GoalShow:  NewGoalShow(reader, vaultAPIName, vault.GetGoalsDir()),
   // ...
   TopicShow: NewTopicShow(reader, vaultAPIName, vault.GetTopicsDir()),
   ```
   Leave every other construction (write ops, daily-note ops, `Answer`, storages) unchanged.

3. **`pkg/factory/mutations.go`.** Change `vaultOpsFactory` to take `source *vaultapi.Source`, build `vaultReader{source: source}`, and pass it to `CreateOpSet`. Change `mutationOpsFactory` to take and forward the source. Add a `source *vaultapi.Source` parameter to `CreateMutationService` (place it after `client`) and use it in the `Ops` closure: `return mutationOpsFactory(vault, source)`.

4. **`pkg/factory/api.go`.** Pass the existing `vaultSource` to `CreateMutationService` (the new parameter). `CreateAPIHandler`'s signature does not change.

5. **`pkg/factory/cleanup.go` and `main.go`.** Thread the source through the sweep:
   - `CreateCleanupSweep(..., client cleanupLister, source *vaultapi.Source, wrapper wrapperapi.Client)`.
   - `createCleanupSweepParams(..., client cleanupLister, source *vaultapi.Source, wrapper wrapperapi.Client, opsFor func(vault vaultconfig.Vault, client cleanupLister, source *vaultapi.Source) cleanup.VaultOps)`.
   - `cleanupPassConfig(cfg *vaultconfig.Config, client cleanupLister, source *vaultapi.Source, opsFor func(...)) cleanup.PassConfig`.
   - `cleanupOpsFor(vault vaultconfig.Vault, client cleanupLister, source *vaultapi.Source) cleanup.VaultOps`, passing `vaultReader{source: source}` to `vaultOpsFactory`.
   - `main.go`: pass `vaultSource` to `CreateCleanupSweep` (before `wrapperClient`).

6. **Update every call site.**
   - `pkg/factory/ops_test.go`: add a `diskReader` implementing `vaultapiread.Reader` (`Tasks`/`Goals`/`Topics` return nil to force the page fallback; `Page` reads `filepath.Join(vaultDir, pagePath)` and returns `vaultapiread.ErrNotFound` when `stderrors.Is(err, fs.ErrNotExist)`, else the file content or the raw error). Pass it to both `CreateOpSet` calls (the `createOpSet` helper and the inline one). The existing `set.Show` / `set.TopicShow` assertions must still pass (`detail.Name == "Task A"`, `detail.Status == "next"`, `result.Name == "Topic A"`).
   - `pkg/factory/cleanup_internal_test.go`: add a `*vaultapi.Source` argument to the three `cleanupOpsFor` calls (e.g. `vaultapi.NewSourceFromData(nil, nil, nil, nil)`).
   - Update any other `CreateOpSet` / `vaultOpsFactory` / `mutationOpsFactory` / `CreateMutationService` / `CreateCleanupSweep` caller. Do NOT edit `pkg/mutations/service_test.go` or `pkg/handler/queued_writes_test.go` — they build `ops.NewShowOperation` directly in test files and are excluded from the AC1 grep.

7. **Add the composition-root test** `pkg/factory/opset_read_test.go` (`package factory_test`) with `func TestOpSetReadsFromVaultAPI(t *testing.T)`:
   - Mirror `createOpSet`'s dependency doubles, but pass a sentinel `vaultapiread.Reader` double instead of `diskReader`.
   - The double returns fixture rows and page content: a task row `{Name: "Show Fixture Task", Status: "in_progress", Phase: "execution", Assignee: "bborbe", ClaudeSessionID: "3f2a1c4e-0000-4000-8000-00000000abcd"}` and a goal/topic page carrying `status`, `assignee`, `claude_session_id`, `claude_session_started`.
   - Assert `set.Show.Execute(...)` returns the five fixture values; assert `set.GoalShow.Execute(...)` and `set.TopicShow.Execute(...)` return the fixture `Name`, `Vault` and `Fields` (including `claude_session_started`). An operation still backed by vault-cli would read the on-disk value and fail.
   - Assert a double whose `Page` returns `vaultapiread.ErrNotFound` makes `set.Show.Execute` return an error satisfying `stderrors.Is(err, pageerr.ErrNotFound)`.
   - This test runs with `go test ./pkg/factory -run TestOpSetReadsFromVaultAPI -v`.

8. **Add the not-found boundary tests** in `pkg/mutations` (`package mutations`, an internal test file):
   - A fake `ops.EntityShowOperation` returning `pageerr.ErrNotFound` makes `showByName(ctx, fake, vault, id)` return `found=false, nil`.
   - `clearFailure(pageerr.ErrNotFound, id)` returns an `*HTTPError` with code 404 (extend the existing clear-failure test if one exists; do not duplicate it).

9. **Self-check before finishing.** Re-run the verification below and confirm it passes; walk each numbered requirement against the change.

</requirements>

<constraints>

- The HTTP surface does not change: no route added, removed or re-shaped, and no status code changes.
- `pkg/mutations` call sites are not edited beyond the constructor wiring.
- `showByName`'s contract holds: exact-name match with the existing slug fallback, and `found=false, nil` on a missing row.
- `pageerr.ErrNotFound` stays the only not-found sentinel the route layer classifies.
- The source cache's polling set and its 8-hour completed lookback are unchanged.
- No vault-api endpoint is added. No new dependency and no new package outside `pkg/factory` and `pkg/vaultapiread`.
- `vaultui.OpSet`'s field types do not change — `pkg/mutations` and `pkg/factory/cleanup.go` consume them. Implement the existing `ops.ShowOperation` / `ops.EntityShowOperation` interfaces; do not edit `pkg/ops.go`.
- Go error wrapping follows the repository's `github.com/bborbe/errors` convention in `pkg/factory` (the leaf package is the one exception).
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.

</constraints>

<verification>

```bash
make test
make precommit
go test ./pkg/factory/... ./pkg/mutations/... -v
go test ./pkg/factory -run TestOpSetReadsFromVaultAPI -v
test -z "$(grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go')"
```

`make test` (AC7) and `make precommit` — format, vet and `go test -race ./...` — must each exit 0. The two `go test` commands run the composition-root and not-found tests. The final `test -z` is AC1: it passes only when no non-test file constructs a vault-cli show operation (the empty string passes; any matching line fails). No `git` command runs in the container (`hideGit: true`), and `make e2e` / the release probe are operator-rung, not container verification.

</verification>
