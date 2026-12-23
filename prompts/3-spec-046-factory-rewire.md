---
spec: ["046-show-through-vault-api"]
status: draft
created: "2026-12-24T00:00:00Z"
---

# Wire the production op set to the vault-api read implementation

<summary>
- The board's production op set builds its three single-row reads from the vault-api reader, not from vault-cli's show constructors.
- No non-test code constructs a vault-cli show operation.
- Every op-set construction site passes the vault-api reader and, where it has one, the source cache.
- The factory keeps whatever vault-cli storage imports its write path still needs; only the read wiring changes.
- A test proves the wired op set answers from a sentinel client rather than the on-disk page.
- Existing routes, status codes and bodies are unchanged.
</summary>

<objective>
Wire `pkg/vaultapiread`'s three constructors into the production op set built by `factory.CreateOpSet`, and remove every non-test construction of a vault-cli show operation. The op-set shape (`vaultui.OpSet`) and the `ops.TaskDetail` / `ops.EntityShowResult` results its consumers read are unchanged.
</objective>

<context>
Read these before making changes.

- `pkg/factory/factory.go` — `OpSetReader` (embeds `vaultapiread.DocumentReader` and `vaultapi.PageReader`; `vaultapi.Client` satisfies it) and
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
  Its three read fields are built as:
  ```go
  Show:      vaultapiread.NewTaskShow(reader, source, vaultAPIName, vault.GetTasksDir()),
  GoalShow:  vaultapiread.NewGoalShow(reader, source, vaultAPIName, vault.GetGoalsDir()),
  TopicShow: vaultapiread.NewTopicShow(reader, source, vaultAPIName, vault.GetTopicsDir()),
  ```
  `vaultAPIName` is the vault's identity at vault-api (the parameter), not `vault.Name`.
- `pkg/factory/mutations.go` — `mutationOpsFactory(vault vaultconfig.Vault, source *vaultapi.Source) vaultui.OpSet` calls `vaultOpsFactory(vault, source.Client(), source)`; `vaultOpsFactory(vault vaultconfig.Vault, reader OpSetReader, source *vaultapi.Source) vaultui.OpSet` forwards `reader` and `source` to `CreateOpSet`; `apiVaultName(vault vaultconfig.Vault) string` resolves the vault-api identity.
- `pkg/factory/ops_test.go` — `createOpSet(vaultDir string) vaultui.OpSet` calls `factory.CreateOpSet` with `diskPageReader{vaultDir}` (implements both `Page` and `Document` over the temp vault files) and a nil source.
- `pkg/factory/opset_reads_test.go` — `sentinelReader` (implements both `Page` and `Document`) and `TestOpSetReadsUseClient`, which writes a decoy task to disk and asserts each of the three reads returns the sentinel's name.
- `pkg/factory/approve_adapter.go` — the vault-cli `storage` import the write path keeps (`pkg/factory` non-test code still imports `github.com/bborbe/vault-cli/pkg/storage` here); do not remove it.
- `pkg/mutations/service_test.go` — builds op sets directly with `vaultapiread.NewTaskShow` / `NewTopicShow` / `NewGoalShow` (test code).
- `main.go` — builds `client := vaultapi.New(vaultapi.ConfigFromEnv())` and `vaultSource := vaultapi.NewSource(client, libtime.NewCurrentDateTime())`; `vaultSource` flows to the mutation service via `CreateMutationService`. `main.go` does not call `CreateOpSet` directly.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-factory-pattern.md` — the zero-logic `Create*` factory composition-root convention this wiring follows.
- vault-cli (`github.com/bborbe/vault-cli`, pinned in `go.mod`): the constructors to keep removed are `ops.NewShowOperation` (`pkg/ops/show.go`), `ops.NewGoalShowOperation` and `ops.NewTopicShowOperation` (`pkg/ops/frontmatter_entity.go`). `config.Vault` provides `GetTasksDir()`, `GetGoalsDir()`, `GetTopicsDir()`.

**The tree already carries this change.** It was released in `v0.153.0` and later refactored to read vault-api's typed content endpoints (`Document`), which is why `CreateOpSet` takes `OpSetReader` (both `Page` and `Document`) rather than only a document reader. Treat every requirement below as a contract to verify against the existing code: where the code already matches, verify and do NOT rewrite it; implement only what is missing or divergent.

**Reviewer note (open question):** the spec's Suggested Decomposition mentions a cleanup sweep (`pkg/factory/cleanup.go` in the earlier generation attempt). That file no longer exists in the tree; no production call site other than `pkg/factory/mutations.go` calls `CreateOpSet`. Run `grep -rn 'CreateOpSet(' pkg/ main.go` before finishing and update every call site that exists — do not recreate a cleanup file.

The repo's `.dark-factory.yaml` sets `hideGit: true`, which masks `.git` in this container. Prefix `go` commands with `GOFLAGS=-buildvcs=false` (the commands below already do).
</context>

<requirements>
1. Verify `pkg/factory/factory.go` defines `OpSetReader` (embedding `vaultapiread.DocumentReader` and `vaultapi.PageReader`, with the counterfeiter directive `//counterfeiter:generate -o ./mocks/opset_reader.go --fake-name OpSetReader . OpSetReader`) and `CreateOpSet` with the signature in `<context>`, building the three read fields from `vaultapiread.NewTaskShow`, `vaultapiread.NewGoalShow` and `vaultapiread.NewTopicShow` with `vaultAPIName` and `vault.GetTasksDir()` / `vault.GetGoalsDir()` / `vault.GetTopicsDir()`. Implement anything missing or divergent.

2. Verify no non-test construction of a vault-cli show operation remains. After the change,
   `grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go'`
   must return 0 lines (AC1). `pkg/factory/show_adapter.go` must not exist — it existed only to wrap the vault-cli show constructors and was deleted. Keep `pkg/factory/approve_adapter.go`'s vault-cli `storage` import (write path); only the read constructors are removed.

3. Verify `pkg/factory/mutations.go`: `vaultOpsFactory` forwards its `reader` and `source` to `CreateOpSet`, and `mutationOpsFactory(vault, source)` passes `source.Client()` as the reader and `source` as the source. Do not otherwise change the mutation service's call sites.

4. Verify every `CreateOpSet` caller compiles with the current nine-parameter signature. Run `grep -rn 'CreateOpSet(' pkg/ main.go` and confirm each call site:
   - `pkg/factory/mutations.go` `vaultOpsFactory` (production mutation path);
   - `pkg/factory/ops_test.go` `createOpSet` — passes `diskPageReader{vaultDir}` and `nil`;
   - `pkg/factory/opset_reads_test.go` — passes `&sentinelReader{}` and `nil`;
   - any other call site the grep reports. `main.go` calls `CreateMutationService` only; verify its wiring still compiles.

5. Verify `pkg/factory/opset_reads_test.go`'s `TestOpSetReadsUseClient` proves AC6: a `sentinelReader` returning a `Sentinel <name>` document for every id, with a decoy task written to the temp vault's `Tasks/` dir, must make each of `set.Show`, `set.GoalShow` and `set.TopicShow` return the sentinel name (an operation still backed by vault-cli returns the on-disk name and fails). The sentinel reader must implement both `Page` and `Document` so it satisfies `OpSetReader`. If the test already exists, verify it.

6. Before finishing, re-run `<verification>` and confirm every command passes; walk AC1 and AC6 against the change and name the test that establishes each.
</requirements>

<constraints>
- The HTTP surface does not change: no route added, removed or re-shaped, and no status code changes.
- `pkg/mutations` keeps consuming the same result shapes — `ops.TaskDetail` for tasks, `ops.EntityShowResult` for goals and topics. Its call sites are not edited beyond the constructor wiring.
- `pkg/factory` only wires the new package; it keeps whatever vault-cli storage imports its write path still needs.
- `pageerr.ErrNotFound` stays the only not-found sentinel the route layer classifies.
- The source cache's polling set and its 8-hour completed lookback are unchanged.
- Follow the existing error idiom (`github.com/bborbe/errors`) and GoDoc rules.
- Do NOT commit — dark-factory handles git.
- Do NOT add a `## Unreleased` CHANGELOG entry: this change is already recorded under the released `v0.153.0` section.
</constraints>

<verification>
Run `test -z "$(grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go')"` — must exit 0 with no output (AC1: no non-test vault-cli show constructor remains).
Run `GOFLAGS=-buildvcs=false go test ./pkg/factory/... -run 'OpSet|CreateOpSet' -v` — must exit 0 and quote the sentinel names for the task, goal and topic reads (AC6).
Run `GOFLAGS=-buildvcs=false go build ./...` — must succeed.
</verification>
