---
status: completed
spec: [046-show-through-vault-api]
summary: Verified the production op set is already wired to pkg/vaultapiread with no remaining vault-cli show constructors; all verification checks and make precommit pass.
execution_id: b6a4ddce-4c2a-5250-a700-34855b8a40d4-exec-231-spec-046-show-through-vault-api-factory-rewire
dark-factory-version: dev
created: "2026-12-24T04:00:00Z"
queued: "2026-12-24T03:43:58Z"
started: "2026-12-24T03:44:02Z"
completed: "2026-12-24T03:45:51Z"
branch: dark-factory/show-through-vault-api
task: b6a4ddce-4c2a-5250-a700-34855b8a40d4
---

# Wire the production op set to the vault-api read implementation

<summary>
- The board's production op set builds its three single-row reads from the vault-api reader, not from vault-cli's show constructors.
- The factory keeps its vault-cli storage imports for the write path; only the read wiring changes.
- Every op-set construction site passes a reader implementing the typed document read and the page read; the mutation path also passes the source cache.
- No non-test code constructs a vault-cli show operation.
- A test proves the wired op set answers from a sentinel client rather than the on-disk page.
- Existing routes, status codes and response bodies are unchanged.
</summary>

<objective>
Wire `pkg/vaultapiread`'s three constructors into the production op set built by `factory.CreateOpSet` and remove every non-test construction of a vault-cli show operation, so no single-row read route reads a vault file in the board's process. The op-set shape (`vaultui.OpSet`) and the `ops.TaskDetail` / `ops.EntityShowResult` results its consumers read are unchanged.
</objective>

<context>
Read these before making changes.

- `pkg/factory/factory.go` — `OpSetReader` (embeds `vaultapiread.DocumentReader` and `vaultapi.PageReader`; `vaultapi.Client` satisfies it), and `CreateOpSet`:
  ```go
  func CreateOpSet(
      vault *config.Vault,
      vaultAPIName string,
      currentDateTime libtime.CurrentDateTime,
      publisher ops.EscalationPublisher,
      interactionCounter ops.InteractionCounter,
      uuidGenerator func() string,
      writer vaultapi.Writer,
      reader OpSetReader,
      source *vaultapi.Source,
  ) vaultui.OpSet
  ```
  Its read fields are `Show: vaultapiread.NewTaskShow(reader, source, vaultAPIName, vault.GetTasksDir())`, `GoalShow: vaultapiread.NewGoalShow(reader, source, vaultAPIName, vault.GetGoalsDir())`, `TopicShow: vaultapiread.NewTopicShow(reader, source, vaultAPIName, vault.GetTopicsDir())`.
- `pkg/factory/mutations.go` — `mutationOpsFactory(vault vaultconfig.Vault, source *vaultapi.Source) vaultui.OpSet` calls `vaultOpsFactory(vault, source.Client(), source)`; `vaultOpsFactory(vault vaultconfig.Vault, reader OpSetReader, source *vaultapi.Source) vaultui.OpSet` forwards `reader` and `source` to `CreateOpSet`.
- `pkg/factory/ops_test.go` — `createOpSet(vaultDir string)` calls `factory.CreateOpSet(..., diskPageReader{vaultDir}, nil)`; `diskPageReader` implements both `Page` and `Document`.
- `pkg/factory/opset_reads_test.go` — `TestOpSetReadsUseClient` builds the op set with `&sentinelReader{}` and `nil`, against a decoy task written on disk, asserting each of `set.Show`, `set.GoalShow`, `set.TopicShow` returns the sentinel name.
- `pkg/factory/mocks/opset_reader.go` — the counterfeiter fake for `OpSetReader` (has `Document*` and `Page*` methods).
- `main.go` — builds `client := vaultapi.New(vaultapi.ConfigFromEnv())` and `vaultSource := vaultapi.NewSource(client, libtime.NewCurrentDateTime())`; `vaultSource` flows to `CreateMutationService`, whose factory reads `source.Client()` as the reader. `main.go` does not call `CreateOpSet` directly.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-factory-pattern.md` — the zero-logic `Create*` composition-root convention.
- vault-cli (`github.com/bborbe/vault-cli` v0.216.1): the constructors that must not remain in non-test code are `ops.NewShowOperation`, `ops.NewGoalShowOperation`, `ops.NewTopicShowOperation`; `config.Vault` provides `GetTasksDir()`, `GetGoalsDir()`, `GetTopicsDir()`.

The tree may already carry this wiring (released `v0.153.0`). Verify each requirement against the code and change only what is missing or divergent.
</context>

<requirements>
1. In `pkg/factory/factory.go`, `OpSetReader` embeds `vaultapiread.DocumentReader` and `vaultapi.PageReader`, and `CreateOpSet` takes `reader OpSetReader` and `source *vaultapi.Source` as its final two parameters (after `writer vaultapi.Writer`). The three read fields are built with `vaultapiread.NewTaskShow`, `vaultapiread.NewGoalShow` and `vaultapiread.NewTopicShow`, passing `vaultAPIName` (the vault's identity at vault-api, not `vault.Name`) and `vault.GetTasksDir()` / `vault.GetGoalsDir()` / `vault.GetTopicsDir()`. Keep the `pkg/factory` vault-cli `storage` imports for the write path; only the read constructors change.
2. No non-test code constructs a vault-cli show operation. After the change,
   `grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go'`
   returns 0 lines. Delete `pkg/factory/show_adapter.go` if it exists — it existed only to wrap the vault-cli show constructors.
3. `pkg/factory/mutations.go`: `mutationOpsFactory(vault, source)` passes `source.Client()` as the reader and `source` as the source; `vaultOpsFactory` forwards both to `CreateOpSet`. Do not otherwise edit the mutation service's call sites.
4. Update every `CreateOpSet` caller so the tree compiles. Confirm with `grep -rn "CreateOpSet(" pkg/ main.go --include='*.go'`; the production caller is `pkg/factory/mutations.go` `vaultOpsFactory`, and the test callers are `pkg/factory/ops_test.go` `createOpSet` and `pkg/factory/opset_reads_test.go` `TestOpSetReadsUseClient`. Each passes a reader that satisfies `OpSetReader` (`Document` and `Page`) and, where it has one, the source cache (`nil` in the tests; the mutation path passes the live source). `main.go` needs no change beyond the `client` / `vaultSource` it already builds; verify it still compiles.
5. `pkg/factory/opset_reads_test.go` `TestOpSetReadsUseClient` proves AC6: a `sentinelReader` returns `EntityDocument{Title: "Sentinel " + id, ...}` for the document read and `Page` with a sentinel name for the page read; a decoy task is written under the temp vault's `Tasks/` directory; each of `set.Show`, `set.GoalShow` and `set.TopicShow` returns the sentinel name, so an operation still backed by vault-cli would return the on-disk name and fail. Log the returned names. If the test already exists, verify it and add any missing leg.
6. Before finishing, re-run `<verification>` and confirm it passes; walk AC1 and AC6 against the change and name the test that establishes each.
</requirements>

<constraints>
- The HTTP surface does not change: no route added, removed or re-shaped, and no status code or response body changes.
- `pkg/mutations` keeps consuming the same result shapes — `ops.TaskDetail` for tasks, `ops.EntityShowResult` for goals and topics. Its call sites are not edited beyond the constructor wiring.
- `pkg/factory` only wires `pkg/vaultapiread`; it keeps its vault-cli storage imports for the write path.
- `pkg/vaultapiread` imports neither vault-cli's storage package nor a filesystem package.
- `pageerr.ErrNotFound` stays the only not-found sentinel the route layer classifies.
- The source cache's polling set and its 8-hour completed lookback are unchanged.
- No vault-api endpoint is added.
- Follow the existing error idiom and GoDoc rules.
- Do NOT commit — dark-factory handles git.
- Do NOT add a `## Unreleased` CHANGELOG entry; this change is already recorded in `CHANGELOG.md` (released `v0.153.0`, typed-endpoint refactor in `v0.162.0`).
</constraints>

<verification>
Run `test -z "$(grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go')"` — must exit 0 with no output (AC1).
Run `GOFLAGS=-buildvcs=false go test ./pkg/factory -run 'OpSet' -v` — must exit 0 and quote the sentinel names for the task, goal and topic reads (AC6).
Run `GOFLAGS=-buildvcs=false go build ./pkg/...` — must succeed.
Run `test -z "$(GOFLAGS=-buildvcs=false go list -f '{{range .Imports}}{{.}}{{"\n"}}{{end}}' ./pkg/vaultapiread | grep -E 'github.com/bborbe/vault-cli/pkg/storage|^os$|^io/fs$')"` — must exit 0 with no output.
</verification>
