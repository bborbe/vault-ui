---
status: completed
summary: Cleanup sweep now reloads the vault config at the start of every pass, rebuilding the vault set and ops from the same config, keeping the last good config on reload failure, and logging the derived project dir each pass.
execution_id: vault-ui-config-reload-exec-203-cleanup-sweep-config-reload
dark-factory-version: v0.201.1
created: "2026-12-07T13:29:58Z"
queued: "2026-12-07T13:29:58Z"
started: "2026-12-07T13:30:45Z"
completed: "2026-12-07T13:35:32Z"
---

# Reload the vault config on every cleanup pass

<summary>
- The cleanup sweep picks up a `session_project_dir` edit on its next pass, with no vault-ui restart
- A config reload that fails keeps the previous vault set, logs a warning, and clears nothing it would not have cleared under that set
- The board and the sweep now agree on the vault config: both read it per use
- Every pass logs the project dir it derives for each vault, so a pass's config is observable from the log
- A startup load failure stays fatal, exactly as today
- The sweep's durable contract document says so
</summary>

<objective>
Make the five-minute cleanup sweep reload the vault config at the start of every pass, so a config edit reaches the sweep as fast as it reaches the board. Today the sweep loads the config once at startup and acts on that snapshot for the process lifetime; measured 2026-12-07, a corrected `session_project_dir` sat on disk for 3m46s while the running sweep cleared a live goal's `claude_session_id` from the stale copy — which turns the card's ▶ Resume into ▶ Start and loses the manager binding.
</objective>

<context>
Read `README.md` and the `docs/` pages listed below for project conventions — this worktree has no `CLAUDE.md` (it is gitignored and untracked, so it is absent from the container).

Read before changing anything:
- `pkg/cleanup/cleanup.go` — `SweepParams`, `sweep.Run`, `sweep.RunLoop`, `sweep.runVault`, `clearItemSession`
- `pkg/cleanup/derive.go` — `DeriveClaudeProjectDir` (the value the new log line prints)
- `pkg/factory/cleanup.go` — `CreateCleanupSweep`, `cleanupSweepParams`, `cleanupOpsFor`
- `pkg/factory/api.go` — `vaultProvider.Vaults`: the board's per-request load, and the pattern to mirror ("It never caches")
- `pkg/vaultconfig/vaultconfig.go` — `Load(ctx, loader, configPath)` reads vault-ui's `config.yaml` on every call and reaches vault-cli's vault list through `loader.GetAllVaults`; the pinned `vault-cli@v0.206.0` loader reads its file on every call too, so a rewrite of EITHER file is picked up by the next `Load`. Note `session_project_dir` is a vault-cli key (`config.Vault.SessionProjectDir`), NOT a vault-ui `config.yaml` key (`rawConfig` has none; `BuildVaultConfig` copies it from the vault-cli entry).
- `pkg/cleanup/cleanup_test.go` — `newFixture`, `newVault`, `writeTranscript`, `runSweep`, `noLiveNames`
- `pkg/factory/cleanup_internal_test.go` — the in-package factory test style and `writeVaultFile`
- `pkg/vaultconfig/vaultconfig_test.go` — `fakeLoader`, the `config.Loader` fake to copy
- `docs/cleanup-retention-invariant.md` — the sweep's durable contract
</context>

<requirements>
1. In `pkg/cleanup/cleanup.go`, add a per-pass resolver to `SweepParams`:

   ```go
   // PassConfig is one pass's resolved vault set together with the ops factory
   // built from that same config.
   type PassConfig struct {
       Vaults []Vault
       OpsFor VaultOpsFactory
   }
   ```

   ```go
   // VaultsFor resolves the vault set and ops factory for one pass. RunLoop reuses
   // one SweepParams for the process lifetime, so a frozen Vaults/OpsFor pair would
   // keep a config edit out of the sweep until a restart. Nil keeps the static pair
   // and exists only for the existing tests in this package; production always sets it.
   VaultsFor func(ctx context.Context) (PassConfig, error)
   ```

   Keep `Vaults` and `OpsFor` as the startup seed and the last-good fallback — the package's own tests build `SweepParams` without `VaultsFor` and must stay green.

2. In `sweep.Run`, resolve the pass config BEFORE the live-name scan and the vault loop:
   - `VaultsFor == nil` → use the static pair `PassConfig{Vaults: s.params.Vaults, OpsFor: s.params.OpsFor}`.
   - resolver error → `glog.Warningf("[Cleanup] vault config reload failed, keeping previous config: %v", err)` and reuse the last good `PassConfig`. The static pair is always seeded (the startup load is fatal and `vaultconfig.Load` errors when no vault survives the merge), so no empty-set branch is needed.
   - resolver success → store it as the last good pair and use it for this pass.
   Keep the last good pair on the `sweep` struct next to `lastFilesRead`, seeded from the static pair on first use. Iterate `passCfg.Vaults`.

   **`runVault` must receive the pass's ops, or the reload is inert.** Change its signature to `runVault(ctx context.Context, vault Vault, ops VaultOps, liveNames map[string]string) int`, call it as `s.runVault(ctx, vault, passCfg.OpsFor(vault), liveNames)`, and delete the `ops := s.params.OpsFor(vault)` line inside it (`pkg/cleanup/cleanup.go:207`).

3. In `sweep.runVault`, immediately after `projectDir := DeriveClaudeProjectDir(...)`, log the derived dir once per vault per pass:

   ```go
   glog.Infof("[Cleanup] vault %s project dir %s", vault.Name, projectDir)
   ```

   Keep that wording exactly — the post-deploy live check greps it.

4. In `pkg/factory/cleanup.go`, make ONE mapping path serve both startup and every pass, with an injectable ops builder so the reload can be tested without a real vault.

   Replace `cleanupSweepParams` with:

   ```go
   func cleanupPassConfig(
       cfg *vaultconfig.Config,
       pageIndex index.PageIndex,
       opsFor func(vault vaultconfig.Vault, pageIndex storage.PageStorage) cleanup.VaultOps,
   ) cleanup.PassConfig
   ```

   It builds the `[]cleanup.Vault` AND the `OpsFor` closure from the SAME `cfg`, and delegates each vault's ops to `opsFor`. Today `cleanupSweepParams` builds `byName` and `vaults` from the startup config; a per-pass reload must rebuild both, or the ops keep reading the startup paths while the sweep's vault list moves. Production passes `cleanupOpsFor`; the test passes a recording fake.

   Then add:

   ```go
   func createCleanupSweepParams(
       loader config.Loader,
       configPath string,
       launches launchregistry.Registry,
       locks sessionlock.Registry,
       homeDir string,
       pageIndex index.PageIndex,
       filesRead func() int64,
       opsFor func(vault vaultconfig.Vault, pageIndex storage.PageStorage) cleanup.VaultOps,
   ) (cleanup.SweepParams, error)
   ```

   It loads the config once, wrapping a failure with `errors.Wrap(ctx, err, "load vault config for cleanup sweep")` (the message `CreateCleanupSweep` uses today), seeds `Vaults`/`OpsFor` from `cleanupPassConfig(cfg, …)`, and sets

   ```go
   VaultsFor: func(ctx context.Context) (cleanup.PassConfig, error) {
       cfg, err := vaultconfig.Load(ctx, loader, configPath)
       if err != nil {
           return cleanup.PassConfig{}, err
       }
       return cleanupPassConfig(cfg, …), nil
   },
   ```

   `CreateCleanupSweep` calls `createCleanupSweepParams(loader, configPath, launches, locks, homeDir, pageIndex, filesRead, cleanupOpsFor)`, returns its error, and runs `cleanup.NewSweep(params).RunLoop(ctx)`. A bad config at startup stays fatal: the sweep never starts. Delete `cleanupSweepParams` — `createCleanupSweepParams` plus `cleanupPassConfig` replace it, and leaving it behind leaves dead code. `createCleanupSweepParams` keeps the rest of the deleted body: the `session.NewPSScanner`/`session.NewProcessTable` pair with `LiveNames` and `ProcessScanner`, `Now`, every `Default*` duration, `HomeDir`, `CurrentUser`, `LaunchRegistry`, `SessionLock` and `FilesRead`. Dropping `LiveNames` in particular silently changes the re-bind pass.

5. Tests in `pkg/factory/cleanup_internal_test.go` (in-package `factory`):
   a. **Reload picks up a change across two real passes.** `session_project_dir` is a vault-cli key, so drive it through a mutable `config.Loader` fake (copy `pkg/vaultconfig/vaultconfig_test.go`'s `fakeLoader` shape) whose single vault starts with `SessionProjectDir: <dirA>`. The fake vault's `Path` must be a real temp dir containing its `TasksDir` folder, or `vaultconfig.Load` drops the vault and errors. Pass a temp vault-ui `config.yaml` as `configPath`, a temp home dir, and an `opsFor` that returns a `cleanup.VaultOps` fake that records calls and never applies writes (its `ListTasks` returns the same item with `claude_session_id` intact on every pass — this is what makes the second pass discriminate). Seed the launch registry (`Begin(vaultName, <task>, "task")`, then `Finish(vaultName, <task>)`) — without a record `shouldClearUUID` retains the item as non-local. Give the task a valid UUID `claude_session_id` and place its transcript under `DeriveClaudeProjectDir(home, vaultPath, <dirB>)` only. Run `cleanup.NewSweep(params).Run` once → the fake ops saw `ClearTaskField(<task>, "claude_session_id")` (the stale loader looked under A and found no transcript). Set the fake loader's vault `SessionProjectDir` to `<dirB>` and Run again → no further clear; the card is retained. Assert on the recorded ops calls, never on a struct field.
   b. **The retention decision must turn on the transcript path alone.** The task clear path never evicts the launch record — only `reclearResurrectedTopicMarkers` calls `Evict`/`EvictIfFinished`, and only for `Kind == "topic"` — so the record seeded before pass 1 is still there for pass 2. Say in a comment that this is why the second pass discriminates.
   c. **A failed reload keeps the old config.** After a successful first pass under `<dirA>`, make the loader return an error; Run again → the fake ops records a `ListTasks` call for the vault and a second `ClearTaskField(<task>, "claude_session_id")` (`cleared == 1`), proving the last-good `<dirA>` config was reused. An implementation that drops the vault set or aborts the pass records no `ListTasks` and clears 0. If the package has no log-capture helper, say in a comment that the `vault config reload failed, keeping previous config` warning is unasserted.
   d. **A startup failure is fatal.** Call `createCleanupSweepParams` with a loader returning an error → expect an error and no sweep returned. No pass runs.

6. Update `docs/cleanup-retention-invariant.md`: the sweep reloads the vault config at the start of every pass, keeps the last good config when a reload fails, and logs `[Cleanup] vault <name> project dir <dir>` each pass. Do not add a Frozen values row — no new value is introduced.

7. Add a `## Unreleased` section at the top of `CHANGELOG.md` with one `- fix:` bullet: the cleanup sweep now reloads the vault config on every pass, so a `session_project_dir` edit takes effect on the next pass instead of at the next restart — the stale copy cleared a live goal's `claude_session_id` 3m46s after the config had been corrected.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Do NOT run `go mod vendor`. No dependency change is expected.
- bborbe conventions: wrap with `github.com/bborbe/errors`, never silently ignore an error return, keep business logic out of `Create*` factories.
- Do NOT change `DefaultCleanupInterval`, the marker TTL, the orphan grace, the retention invariant, or the board's `vaultProvider`.
- Existing tests must still pass — the sweep's own tests build `SweepParams` without `VaultsFor`, so the nil path has to stay green.
- The new log line's wording is fixed: `[Cleanup] vault %s project dir %s`.
</constraints>

<verification>
Run `make precommit` from the repo root — must pass. It runs `go fmt`, `go vet`, `go test -race ./...` and the frontend checks (`npm ci` in `frontend/`), so the npm step needs registry access. There is no npm-free full gate: `make vet`/`make test` depend on `dist`, which builds the frontend because `frontend/dist/index.html` is absent, and `assets.go` embeds `frontend/dist`, so the root package does not compile without it. If npm is unreachable, run `go vet ./pkg/...` and `go test -race ./pkg/...` and report that `make precommit` (and the root package) could not be exercised.

Then `go test ./pkg/factory/... ./pkg/cleanup/... -count=1` — must pass.

(`ROOTDIR=/workspace` is not read by this repo's Makefile — it appears only in prompt files — so do not prefix these commands with it.)
</verification>
