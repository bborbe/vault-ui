---
status: draft
spec: [046-show-through-vault-api]
created: "2026-12-12T18:10:00Z"
branch: dark-factory/show-through-vault-api
---

# Wire the three single-row reads to the vault-api implementation

<summary>

- The three single-row read operations now read through vault-api, not vault-cli's disk storage.
- The task read is cache-first with a page fallback; the goal and topic reads page by name.
- A missing row maps to the board's own not-found sentinel, so the routes still answer 404.
- The vault-api-backed reader is threaded through the mutation service and the cleanup sweep, including startup.
- No non-test code constructs a vault-cli show operation anymore.
- The factory's existing disk-fixture tests keep passing through a fixture reader.
- A new factory test proves all three read operations answer from a client double, not disk.

</summary>

<objective>

Add the factory adapters and rewire `CreateOpSet` and every production call site so the op set's three show operations read through `pkg/vaultapiread` over the vault-api source; delete the vault-cli show constructors; and add the tests that prove the client-backed reads and the not-found mapping.

</objective>

<context>

Read `specs/in-progress/046-show-through-vault-api.md` if present (AC1, AC5, AC6 and the Failure Modes table are the contract).

Read the package the previous two prompts built:
- `pkg/vaultapiread/reader.go` — `ErrNotFound`, `Row`, `Page`, `Reader`.
- `pkg/vaultapiread/task.go` — `TaskShow`, `NewTaskShow(reader, vaultName, tasksDir)`, `TaskDetail`.
- `pkg/vaultapiread/entity.go` — `EntityShow`, `NewGoalShow`/`NewTopicShow(reader, vaultName, dir)`, `EntityResult`.

Read these production files before changing them — do not write a signature from memory:
- `pkg/factory/factory.go` — `CreateOpSet(...)` and the three lines `Show: ops.NewShowOperation(taskStore)`, `GoalShow: ops.NewGoalShowOperation(goalStore)`, `TopicShow: ops.NewTopicShowOperation(topicStore)`. `vault.GetTasksDir()`, `vault.GetGoalsDir()`, `vault.GetTopicsDir()` exist on `config.Vault`.
- `pkg/factory/show_adapter.go` — `notFoundShow`, `NewGoalShow`, `NewTopicShow` (these call `ops.NewGoalShowOperation` / `ops.NewTopicShowOperation`; the file is deleted by this prompt).
- `pkg/factory/mutations.go` — `vaultOpsFactory(vault)`, `mutationOpsFactory(vault)`, `CreateMutationService(...)` and its `Ops` closure.
- `pkg/factory/cleanup.go` — `CreateCleanupSweep(...)`, `createCleanupSweepParams(...)`, `cleanupPassConfig(...)`, `cleanupOpsFor(vault, client)` (calls `vaultOpsFactory(vault)`), and `derefString(*string) string` (reuse it).
- `pkg/factory/api.go` — `CreateAPIHandler(...)` already receives `vaultSource *vaultapi.Source` and calls `CreateMutationService(loader, configPath, launches, locks, client, CreateMutationPublisher(manager, hub), writeQueue, vaultSource, vaultSource)`.
- `main.go` — `vaultSource := vaultapi.NewSource(client, libtime.NewCurrentDateTime())`; `CreateAPIHandler(...)`; `CreateCleanupSweep(loader, configPath, launches, locks, homeDir, client, wrapperClient)`.
- `pkg/vaultapi/client.go` — `Page`, `Task`/`Goal`/`Topic` (`Title`, `Vault`, `Path`, `Status`, `Phase`, `Assignee`, `ClaudeSessionID *string`), and `type NotFoundError struct{ Message string }` (value type; `stderrors.As(err, &nf)`).
- `pkg/vaultapi/source.go` — `Source.Tasks/Goals/Topics(vaultName string)` and `Source.Client() Client`.
- `pkg/ops.go` — `OpSet.Show ops.ShowOperation`, `OpSet.GoalShow ops.EntityShowOperation`, `OpSet.TopicShow ops.EntityShowOperation`.
- `pkg/pageerr/pageerr.go` — `ErrNotFound` (the sentinel the route layer classifies).
- vault-cli types (`github.com/bborbe/vault-cli@v0.211.0/pkg/ops`): `TaskDetail{Name, Status, Phase, Assignee, ClaudeSessionID, ...}` and `EntityShowResult{Name, FilePath, Vault, Fields map[string]string, ...}`; interfaces `ShowOperation.Execute(ctx, vaultPath, vaultName, taskName) (TaskDetail, error)` and `EntityShowOperation.Execute(ctx, vaultPath, vaultName, entityName) (EntityShowResult, error)`.
- Tests to update: `pkg/factory/ops_test.go` (`createOpSet`, the two show specs, the inline `factory.CreateOpSet` in the launcher spec), `pkg/factory/cleanup_internal_test.go` (three `cleanupOpsFor` calls), `pkg/mutations/clear_failure_internal_test.go` (already covers `clearFailure(pageerr.ErrNotFound) == 404` — reference it, do not duplicate).

Docs to follow (in-container paths):
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-factory-pattern.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`

</context>

<requirements>

1. **New file `pkg/factory/vaultapiread.go`** (`package factory`) holding the adapters. Imports: `context`, `stderrors "errors"`, `github.com/bborbe/errors`, `github.com/bborbe/vault-cli/pkg/ops`, `github.com/bborbe/vault-ui/pkg/pageerr`, `github.com/bborbe/vault-ui/pkg/vaultapi`, `github.com/bborbe/vault-ui/pkg/vaultapiread`.

   a. `sourceReader` implements `vaultapiread.Reader` over `*vaultapi.Source`:
   ```go
   type sourceReader struct{ source *vaultapi.Source }

   func newSourceReader(source *vaultapi.Source) vaultapiread.Reader { return sourceReader{source: source} }

   func (r sourceReader) Tasks(vaultName string) []vaultapiread.Row
   func (r sourceReader) Goals(vaultName string) []vaultapiread.Row
   func (r sourceReader) Topics(vaultName string) []vaultapiread.Row
   func (r sourceReader) Page(ctx context.Context, vaultName, pagePath string) (*vaultapiread.Page, error)
   ```
   Project each `vaultapi.Task` to `vaultapiread.Row{Name: t.Title, Vault: t.Vault, Path: t.Path, Status: t.Status, Phase: t.Phase, Assignee: t.Assignee, ClaudeSessionID: derefString(t.ClaudeSessionID)}`; Goals and Topics the same with their own `Title/Vault/Path/Status/Phase/Assignee/ClaudeSessionID`.
   `Page` calls `r.source.Client().Page(ctx, vaultName, pagePath)`. Classify the not-found value with `var nf vaultapi.NotFoundError; if stderrors.As(err, &nf) { return nil, vaultapiread.ErrNotFound }`; any other error returns unchanged; on success return `&vaultapiread.Page{Vault: p.Vault, Path: p.Path, Name: p.Name, Content: p.Content}`.

   b. `taskShowAdapter` implements `ops.ShowOperation`:
   ```go
   type taskShowAdapter struct{ inner *vaultapiread.TaskShow }

   func (a taskShowAdapter) Execute(ctx context.Context, vaultPath, vaultName, taskName string) (ops.TaskDetail, error) {
       detail, err := a.inner.Execute(ctx, taskName)
       if err != nil {
           if stderrors.Is(err, vaultapiread.ErrNotFound) {
               return ops.TaskDetail{}, pageerr.ErrNotFound
           }
           return ops.TaskDetail{}, errors.Wrapf(ctx, err, "show task %s", taskName)
       }
       return ops.TaskDetail{
           Name: detail.Name, Status: detail.Status, Phase: detail.Phase,
           Assignee: detail.Assignee, ClaudeSessionID: detail.ClaudeSessionID,
           Vault: vaultName,
       }, nil
   }
   ```

   c. `entityShowAdapter` implements `ops.EntityShowOperation`:
   ```go
   type entityShowAdapter struct{ inner *vaultapiread.EntityShow }

   func (a entityShowAdapter) Execute(ctx context.Context, vaultPath, vaultName, entityName string) (ops.EntityShowResult, error) {
       result, err := a.inner.Execute(ctx, entityName)
       if err != nil {
           if stderrors.Is(err, vaultapiread.ErrNotFound) {
               return ops.EntityShowResult{}, pageerr.ErrNotFound
           }
           return ops.EntityShowResult{}, errors.Wrapf(ctx, err, "show %s", entityName)
       }
       return ops.EntityShowResult{Name: result.Name, Vault: result.Vault, Fields: result.Fields}, nil
   }
   ```
   The `pageerr.ErrNotFound` mapping is the whole point of AC5: `showByName` and `clearFailure` classify that sentinel, so a raw `vaultapiread.ErrNotFound` reaching them would answer 500 instead of 404.

2. **`pkg/factory/factory.go`** — `CreateOpSet` gains a final parameter `reader vaultapiread.Reader`. Replace the three show lines:
   ```go
   Show:      taskShowAdapter{inner: vaultapiread.NewTaskShow(reader, vaultAPIName, vault.GetTasksDir())},
   GoalShow:  entityShowAdapter{inner: vaultapiread.NewGoalShow(reader, vaultAPIName, vault.GetGoalsDir())},
   TopicShow: entityShowAdapter{inner: vaultapiread.NewTopicShow(reader, vaultAPIName, vault.GetTopicsDir())},
   ```
   Leave every other field unchanged (`taskStore`/`goalStore`/`topicStore` are still used by the write ops).

3. **Delete `pkg/factory/show_adapter.go`.** Its `NewGoalShow`/`NewTopicShow` are the only non-test callers of `ops.NewGoalShowOperation` / `ops.NewTopicShowOperation`. After deleting it, `grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go'` must be empty.

4. **Thread the reader through production wiring.** Use one `vaultapiread.Reader`, built once from the source with `newSourceReader`.
   - `pkg/factory/mutations.go`:
     - `vaultOpsFactory(vault vaultconfig.Vault)` → `vaultOpsFactory(vault vaultconfig.Vault, reader vaultapiread.Reader)`; pass `reader` as the new `CreateOpSet` argument.
     - `mutationOpsFactory(vault vaultconfig.Vault)` → `mutationOpsFactory(vault vaultconfig.Vault, reader vaultapiread.Reader)`; pass to `vaultOpsFactory`.
     - `CreateMutationService(...)` gains a `reader vaultapiread.Reader` parameter; the `Ops` closure calls `mutationOpsFactory(vault, reader)`.
   - `pkg/factory/api.go`: in `CreateAPIHandler`, build `reader := newSourceReader(vaultSource)` and pass it into `CreateMutationService(...)` as the new argument.
   - `pkg/factory/cleanup.go`:
     - `CreateCleanupSweep(...)` gains a `source *vaultapi.Source` parameter; build `reader := newSourceReader(source)` and pass it into `createCleanupSweepParams`.
     - `createCleanupSweepParams(...)` gains a `reader vaultapiread.Reader` parameter; replace its `cleanupOpsFor` argument with a closure `func(vault vaultconfig.Vault, client cleanupLister) cleanup.VaultOps { return cleanupOpsFor(vault, client, reader) }` (both the seed call and the `VaultsFor` call use it).
     - `cleanupOpsFor(vault vaultconfig.Vault, client cleanupLister)` → `cleanupOpsFor(vault vaultconfig.Vault, client cleanupLister, reader vaultapiread.Reader)`; pass `reader` to `vaultOpsFactory`.
   - `main.go`: add `vaultSource` to the `CreateCleanupSweep(...)` call (the `vaultSource` variable already exists) in the position matching the new parameter. `CreateAPIHandler` already receives `vaultSource`, so no call change there.

5. **Update the existing factory tests** (do not weaken them):
   - `pkg/factory/ops_test.go` (`package factory_test`):
     - Add a `fixtureReader` implementing `vaultapiread.Reader` over the on-disk fixture: `Tasks`/`Goals`/`Topics` reuse the `readTasks`/`readGoals`/`readTopics` helpers in `fixture_source_test.go` and map them to `vaultapiread.Row`; `Page` reads `filepath.Join(vaultDir, pagePath)` with `os.ReadFile` and returns `&vaultapiread.Page{Name: strings.TrimSuffix(filepath.Base(pagePath), ".md"), Vault: vaultName, Content: string(bytes)}`, or a not-found error when the file is absent.
     - Change `createOpSet(vaultDir)` to build a `fixtureReader` and pass it to `factory.CreateOpSet`. Update the inline `factory.CreateOpSet(...)` in the launcher spec the same way.
     - The two show specs keep passing: `set.Show.Execute(..., "Task A")` is a cache hit from `fixtureReader.Tasks`; `set.TopicShow.Execute(..., "Topic A")` pages through `fixtureReader.Page`.
   - `pkg/factory/cleanup_internal_test.go` (`package factory`): add a `stubReader` implementing `vaultapiread.Reader` (empty slices, `nil` page) and pass it to the three `cleanupOpsFor(vault, client, stubReader{})` calls. These specs exercise only the list/filter path; they never call a show op.

6. **AC6 — the composition root reads from a client double.** Add a plain Go test (not Ginkgo) named so `go test ./pkg/factory -run OpSet -v` runs it, e.g. `func TestOpSetReadsThroughVaultAPIClient(t *testing.T)` in `pkg/factory` (external `factory_test`). Build a `vaultapiread.Reader` double carrying distinct fixture values (e.g. task `Name: "Client Task"`, goal `Name: "Client Goal"`, topic `Name: "Client Topic"`, and a `Page` returning a frontmatter body), build the op set with `factory.CreateOpSet(vault, ..., reader)` against an empty temp vault, and assert `set.Show.Execute`, `set.GoalShow.Execute`, `set.TopicShow.Execute` each return the double's fixture value. An operation still backed by vault-cli would read the empty temp vault and fail. Reuse the same fakes/writer the `createOpSet` helper uses.

7. **AC5 — the not-found mapping.** Add:
   - A factory test (plain `func Test...`) with a `vaultapiread.Reader` whose `Page` returns `vaultapiread.ErrNotFound`; assert `set.GoalShow.Execute(...)` returns an error satisfying `stderrors.Is(err, pageerr.ErrNotFound)`. (The task adapter maps the same way; one kind is enough here.)
   - A `pkg/mutations` test in `package mutations` (e.g. `show_by_name_internal_test.go`) with a fake `ops.EntityShowOperation` whose `Execute` returns `pageerr.ErrNotFound`; assert `showByName(ctx, fake, vault, "Some Goal")` returns `found == false`, `err == nil`, and an empty `ops.TaskListItem`. Do not duplicate the existing `clear_failure_internal_test.go` coverage of `clearFailure` → 404.

8. **Self-check before finishing.** Re-run the verification below and confirm it passes; walk each acceptance criterion this prompt covers (AC1, AC5, AC6) against the change.

</requirements>

<constraints>

- The HTTP surface does not change: no route added, removed or re-shaped, and no status code changes.
- No vault-api endpoint is added. A read path with no vault-api route is a stop-and-escalate, not a record-and-continue.
- `pkg/mutations` call sites are not edited beyond the constructor wiring and the AC5 test; the result shapes it consumes are unchanged.
- `showByName`'s contract holds: exact-name match with the existing slug fallback, and `found=false, nil` on a missing row.
- `pageerr.ErrNotFound` stays the only not-found sentinel the route layer classifies; the adapters map `vaultapiread.ErrNotFound` onto it.
- `pkg/factory` keeps its vault-cli storage imports for the write path; only the three show constructors are removed.
- The source cache's polling set and its 8-hour completed lookback are unchanged.
- Do NOT change the write path (`specs/in-progress/045-*.md`), the nine daily-note operations, `Answer`, or `pkg/vaultapi` itself.
- Go error wrapping: the adapters use `github.com/bborbe/errors`; the leaf package keeps stdlib `errors`.
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass, except the call-site updates named above.

</constraints>

<verification>

```bash
export PATH=/usr/local/go/bin:$PATH
make precommit
go test ./pkg/factory -run OpSet -v
go test ./pkg/mutations/ -count=1
test -z "$(grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go')"
```

All commands must exit 0. `make precommit` runs format, vet, the Go tests and the frontend checks; a frontend build on a clean checkout (`npm ci`) is expected. `go test ./pkg/factory -run OpSet -v` runs the AC6 test. The final `test -z` is AC1: the empty string passes, any surviving non-test `ops.New(Show|GoalShow|TopicShow)Operation` line fails. No `git` command runs here (`hideGit: true`). `make e2e` is the operator's pre-merge gate and is deliberately not run in the container.

</verification>
