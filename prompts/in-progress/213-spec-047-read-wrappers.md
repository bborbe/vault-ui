---
status: failed
spec: [047-vault-ui-reads-through-vault-api]
created: "2026-12-13T18:32:27Z"
queued: "2026-12-13T22:17:12Z"
completed: "2026-12-13T22:17:15Z"
branch: dark-factory/vault-ui-reads-through-vault-api
task: 640f0c4c-45bb-4801-8fd0-0f3114a63798
lastFailReason: |-
    setup workflow: sync with remote: restore spec bookkeeping after merge: restore stashed bookkeeping: error: Your local changes to the following files would be overwritten by merge:
    	specs/in-progress/045-factory-op-layer-through-vault-api.md
    Please commit your changes or stash them before you merge.
    Aborting (conflict resolution failed: ): stash pop failed with no unmerged paths to resolve
---

# Read wrappers onto the vault-api page endpoint

<summary>
- The board's storage wrappers for tasks, goals, topics and daily notes stop reading vault files from disk inside the board process.
- Their reads now go through vault-api's page endpoint as live requests, so vault-api is the only reader of a vault file.
- A write's diff read — the read each write does to see the page it is about to change — also goes through vault-api.
- A daily note that does not exist yet reads as empty previous content, so the first write of a day still works.
- The factory no longer builds a disk storage config or any disk-backed storage wrapper.
- The board's behaviour, routes and response bodies are unchanged; only where the read happens changes.
- A new unit test proves the production daily-note wrapper reads through a page reader alone and maps a 404 to empty.
- Every test edit is mechanical (constructor and fake swaps) and weakens no assertion.
</summary>

<objective>
Move the four read families (task, goal, topic, daily note) in `pkg/vaultapi`'s storage wrappers off the disk-backed `storage.*` store and onto the vault-api page endpoint, so no non-test code reads a vault page from disk. The wrappers keep their write methods and their `storage.*Storage` interfaces unchanged, so the vault-cli operations that consume them are untouched in this prompt.
</objective>

<context>
Read these before making changes.

- `pkg/vaultapi/storage.go` — `NewTaskStorage`/`NewGoalStorage`/`NewTopicStorage`, the `taskStorage`/`goalStorage`/`topicStorage` structs, their `disk storage.*` fields, `WriteTask`/`WriteGoal`/`WriteTopic` (each does a diff read via `s.disk.Find*ByName`), `Find*ByName`, `ListTasks*`/`ListTopics`, and the `previousMap`/`changedFields`/`changedBody`/`rowID`/`identifierOf` helpers.
- `pkg/vaultapi/dailynote.go` — `NewDailyNoteStorage`, the `dailyNoteStorage` struct with its `disk storage.DailyNoteStorage` field, `ReadDailyNote` (delegates to `s.disk.ReadDailyNote`), and `WriteDailyNote` (diffs `s.disk.ReadDailyNote` against the new content).
- `pkg/vaultapi/client.go` — the `Client` interface and its `Page(ctx, vaultName, pagePath string) (*Page, error)`; the `Page` struct (`Vault`, `Path`, `Name`, `Content` string fields); and `NotFoundError` (returned as a value, classifiable with `stderrors.As`). `Client` is what the factory passes as the reader.
- `pkg/vaultapi/source.go` — `Source.Tasks(vaultName string) []Task`, `Source.Goals(vaultName) []Goal`, `Source.Topics(vaultName) []Topic`; the row types carry `ID`, `Title`, `Path`. Used to resolve a board id to the page path before a page read.
- `pkg/vaultapi/slug.go` — `Slugify(title string) string` and `ResolveSluggedFilename(vaultPath, dir, id string) (string, bool)`. `ResolveSluggedFilename` lists a directory with `os.ReadDir`; it is allowed to stay (it reads a directory listing, not a page, and the AC1 probe forbids only `os.ReadFile`/`os.Open`).
- `pkg/vaultapiread/task.go` — `NewTaskShow(reader PageReader, source *vaultapi.Source, vaultName, tasksFolder string)` and its `taskShow.Execute`, which shows the reader+source resolution pattern this prompt mirrors for the storage wrappers.
- vault-cli (`github.com/bborbe/vault-cli@v0.211.0`): `pkg/storage/storage.go` declares the `TaskStorage`/`GoalStorage`/`TopicStorage`/`DailyNoteStorage` interfaces the wrappers implement. `pkg/storage/base.go` exports `ParseFrontmatterMap(ctx context.Context, content []byte) (map[string]any, error)`. `pkg/domain/task.go`/`goal.go`/`topic.go` declare `NewTask(data map[string]any, meta FileMetadata, content Content) *Task` (and Goal/Topic equivalents); `pkg/domain/file_metadata.go` declares `FileMetadata{Name, FilePath string; ModifiedDate *time.Time}`.
- `pkg/factory/factory.go` — `CreateOpSet(vault *config.Vault, vaultAPIName string, ..., writer vaultapi.Writer, reader vaultapiread.PageReader, source *vaultapi.Source) vaultui.OpSet` builds the wrappers from `storage.NewConfigFromVault(vault)` and `storage.New*Storage(...)`; `pkg/dailynote/ops.go` builds the daily-note wrapper from `storage.NewDailyNoteStorage(deps.StorageConfig)`.
</context>

<requirements>
1. In `pkg/vaultapi`, define a local `PageReader` interface (place it in `storage.go` near the wrappers) so `pkg/vaultapi` does not import `pkg/vaultapiread` (that would create a `vaultapi → vaultapiread → vaultapi` cycle):
   ```go
   // PageReader is the one vault-api read the storage wrappers need. Client satisfies it.
   type PageReader interface {
       Page(ctx context.Context, vaultName string, pagePath string) (*Page, error)
   }
   ```
   `vaultapi.Client` and `vaultapiread.PageReader` both satisfy it structurally.

2. Rewrite the three page-storage wrappers in `pkg/vaultapi/storage.go` to read through `PageReader` instead of `disk storage.*Storage`. New constructor signatures (each still returns the vault-cli storage interface):
   ```go
   func NewTaskStorage(
       reader PageReader, source *Source, w Writer,
       vaultPath, tasksDir, vault string,
   ) storage.TaskStorage

   func NewGoalStorage(
       reader PageReader, w Writer, vaultPath, goalsDir, vault string,
   ) storage.GoalStorage

   func NewTopicStorage(
       reader PageReader, source *Source, w Writer, vaultPath, topicsDir, vault string,
   ) storage.TopicStorage
   ```
   Struct fields become `reader PageReader`, `source *Source` (task and topic; goal needs none — `GoalStorage` has no list method), `writer Writer`, `vaultPath`, the folder, `vault`. Remove every `disk storage.*` field — the AC1 probe `grep -nE '^[[:space:]]+disk[[:space:]]+storage\.' pkg/vaultapi/*.go` must print 0 lines.

3. Implement `FindTaskByName`, `FindGoalByName`, `FindTopicByName` as a live page request that builds the vault-cli domain object from the page content. Add one shared helper per type, e.g.:
   ```go
   func taskFromPage(ctx context.Context, vaultPath string, page *Page) (*domain.Task, error) {
       data, err := storage.ParseFrontmatterMap(ctx, []byte(page.Content))
       if err != nil {
           return nil, errors.Wrap(ctx, err, "parse task frontmatter")
       }
       return domain.NewTask(data, domain.FileMetadata{Name: page.Name, FilePath: filepath.Join(vaultPath, page.Path)}, domain.Content(page.Content)), nil
   }
   ```
   Call it as `taskFromPage(ctx, s.vaultPath, page)` (and the Goal/Topic equivalents): `FilePath` must stay the **absolute** path the WorkOn launch prompt embeds (`vault-cli pkg/ops/workon.go:289,574`), so join `vaultPath` with the vault-relative `page.Path` — do not pass `page.Path` alone.
   and the `domain.NewGoal`/`domain.NewTopic` equivalents. `storage.ParseFrontmatterMap` returns an error when the page has no frontmatter — this matches the old disk read (`readEntityComponentsFromPath` → `parseToFrontmatterMap` errored the same way), so keep that error path.
   - Task lookup: when `source != nil`, scan `source.Tasks(s.vault)` for the row whose `Title == name` or `Slugify(Title) == name` or `ID == name`, and read `Page(s.vault, row.Path)`; when no row matches or `source == nil`, read `Page(s.vault, s.tasksDir+"/"+name+".md")` (the old exact-file case). A `NotFoundError` from `Page` must be mapped to vault-cli's `storage.ErrNotFound` before returning (`return nil, errors.Wrapf(ctx, storage.ErrNotFound, "%s", name)`); every other error is returned wrapped. Do NOT return `vaultapi.NotFoundError` as-is: `pkg/fieldwrite`'s clear path passes the finder error through `pageerr.Translate`, which classifies only `storage.ErrNotFound`, so the session-clear route would flip its 404 to a 500. Apply the same mapping in `FindGoalByName`/`FindTopicByName`.
   - Goal lookup: read `Page(s.vault, s.goalsDir+"/"+name+".md")`; on error, if `ResolveSluggedFilename(s.vaultPath, s.goalsDir, name)` resolves a filename, retry `Page(s.vault, s.goalsDir+"/"+resolved+".md")`; return the original error if the retry misses. This preserves the slug fallback the old `FindGoalByName` did.
   - Topic lookup: identical to goal, with `s.topicsDir`.

4. Change each write method's diff read to call the wrapper's own finder instead of the disk store: `prev, _ := s.FindTaskByName(ctx, s.vaultPath, task.Name)` (and the Goal/Topic equivalents). This is the "read each write does to diff the page it is about to change" — it must go through vault-api now. Leave the rest of `WriteTask`/`WriteGoal`/`WriteTopic` (the `changedFields`/`changedBody`/`cleared`/`Approve*`/`Patch*`/`Delete*` logic) byte-for-byte unchanged.

5. Implement `ListTasks`, `ListTasksStrict`, `ListTasksTolerant` and `ListTopics` as **live reads, not error stubs**. `vault-cli@v0.211.0/pkg/ops/goal_complete.go` calls `taskStorage.ListTasks` (`linkedTaskMembers`, line 269) and `topicStorage.ListTopics` (`cascadeTopics`, line 159) through the interfaces, and `pkg/factory/factory.go:91` wires `GoalComplete` with these stores — a stub makes `complete-goal` return 500 and fails `pkg/mutations/service_test.go:958`. Build each task by reading `Page(s.vault, row.Path)` for every `source.Tasks(s.vault)` row (and each topic from `source.Topics(s.vault)`) so the full frontmatter, including `goal_close_exempt`, reaches the closure gate. When `source == nil`, return an empty list (never panic). `ListTasksStrict` returns the first read error; `ListTasksTolerant`/`ListTasks` skip a failed row and return its name in the warnings slice. Add a `PageReader`+`Source` fake test asserting `ListTasks` returns parsed `*domain.Task` rows (including a `goal_close_exempt: true` row) and `ListTasksTolerant` returns the skipped name.

6. Rewrite the daily-note wrapper in `pkg/vaultapi/dailynote.go`. New constructor:
   ```go
   func NewDailyNoteStorage(
       reader PageReader, w Writer, vaultPath, dailyDir, vault string,
   ) storage.DailyNoteStorage
   ```
   - `ReadDailyNote(ctx, vaultPath, date)` issues `s.reader.Page(ctx, s.vault, s.dailyDir+"/"+date+".md")`. On a `vaultapi.NotFoundError` return `"", nil` (a daily note that does not exist yet reads as empty previous content). On any other error return it wrapped. On success return `page.Content`.
   - `WriteDailyNote` diffs `s.ReadDailyNote(ctx, vaultPath, date)` against the content the op built (replacing the old `s.disk.ReadDailyNote`), then sends the derived `{section, entry, remove}` writes through `s.writer.WriteDailyNote` exactly as today. Leave `dailyNoteChanges`, `commonPrefix`, `commonSuffix`, `headingAbove`, `firstEntryLine` unchanged.

7. Rewire `pkg/factory/factory.go` and `pkg/dailynote/ops.go`:
   - Delete `storageConfig := storage.NewConfigFromVault(vault)` and every `storage.NewTaskStorage`/`NewGoalStorage`/`NewTopicStorage`/`NewDailyNoteStorage` call in `pkg/factory`. The AC1 probe `grep -rnE 'storage\.New[A-Za-z]*Storage\(' -- '*.go' ':!*_test.go' ':!e2e/*'` must print 0 lines, and the AC2 probe `grep -rnE 'NewConfigFromVault\(' -- '*.go' ':!*_test.go' ':!e2e/*'` must print 0 lines.
   - Build the wrappers with the reader/source already passed to `CreateOpSet`:
     ```go
     taskStore := vaultapi.NewTaskStorage(reader, source, writer, vault.Path, vault.GetTasksDir(), vaultAPIName)
     goalStore := vaultapi.NewGoalStorage(reader, writer, vault.Path, vault.GetGoalsDir(), vaultAPIName)
     topicStore := vaultapi.NewTopicStorage(reader, source, writer, vault.Path, vault.GetTopicsDir(), vaultAPIName)
     ```
     `reader` is the `vaultapiread.PageReader` parameter; it satisfies `vaultapi.PageReader` structurally. Keep the 10 vault-cli op constructors (`ops.NewWorkOnOperation(...)` etc.) exactly as they are in this prompt — removing them is the next prompt's job.
   - In `pkg/dailynote/ops.go`, change `Deps`: drop `StorageConfig *storage.Config`; add `Reader vaultapi.PageReader` and `DailyDir string`. Build the store with `vaultapi.NewDailyNoteStorage(deps.Reader, deps.Writer, deps.VaultPath, deps.DailyDir, deps.VaultName)`. In `pkg/factory/factory.go` set `Reader: reader, DailyDir: vault.GetDailyDir()` in the `dailynote.Deps{...}` literal.

8. Update every caller of the changed constructors so the tree compiles, keeping assertions intact:
   - `pkg/vaultapi/storage_internal_test.go` and `pkg/vaultapi/dailynote_internal_test.go`: replace the `stubTaskDisk{...}`/disk-store fakes with a `PageReader` fake that returns the same page content the stub disk returned; pass the new constructor arguments. Keep every existing assertion.
   - `pkg/vaultapi/storage_slug_internal_test.go` and `pkg/vaultapi/storage_topic_slug_internal_test.go`: replace the `recordingGoalStorage`/`recordingTopicStorage` disk fake passed as the first constructor argument with a `PageReader` fake that serves the temp-dir page (`os.ReadFile(filepath.Join(root, pagePath))`, returning `vaultapi.NotFoundError` on a miss), and pass the new constructor arguments. Keep the slug-fallback assertion (first lookup by slug fails, second by resolved title succeeds).
   - `pkg/mutations/service_test.go`: replace `vaultapi.NewTaskStorage(storage.NewTaskStorage(storageConfig), writer, ...)` (and the Goal/Topic equivalents) with the reader-based constructors, passing the file's existing `diskPageReader{root: vault.Path}` as the reader and the folder names as `tasksDir`/`goalsDir`/`topicsDir`. Replace `storage.NewDailyNoteStorage(storageConfig)` with `vaultapi.NewDailyNoteStorage(diskPageReader{root: vault.Path}, writer, vault.Path, vault.DailyFolder, vault.VaultName)` (add `DailyFolder` to the test `vaultconfig.Vault` literal if absent). Keep every assertion; the vault-cli op constructors in these tests are untouched in this prompt.
   - `pkg/factory/adapter_internal_test.go`: pass a `diskPageReader{vault.Path}` (or equivalent) as the reader to `NewGoalStorage`/`NewTopicStorage`. Keep every assertion.
   - `pkg/factory/ops_test.go` `createOpSet`: pass `diskPageReader{vaultDir}` and a nil source to `CreateOpSet` is already the case for the reader/source params; verify the wrappers inside `CreateOpSet` now build from it (no change needed at the call site beyond what step 7 does).

9. Add `pkg/vaultapi/dailynote_internal_test.go` coverage for AC3 (keep it in the internal test package): construct the **production** `NewDailyNoteStorage` with only a fake `PageReader` and a fake `Writer` (no disk dependency). Assert (a) `ReadDailyNote` returns the page's content when the reader returns a page; (b) `ReadDailyNote` returns `"", nil` when the reader returns `vaultapi.NotFoundError`. This proves the first write of a day does not break.
</requirements>

<constraints>
- The HTTP surface does not change: no route added, removed or re-shaped, and no status code or response body changes.
- The wrappers keep implementing `storage.TaskStorage` / `GoalStorage` / `TopicStorage` / `DailyNoteStorage` unchanged, so `fieldwrite`, `entitywrite`, `approve_adapter`, `pkg/mutations` and the vault-cli op constructors that consume them compile and behave as before.
- `Find*ByName` must be a live page request, never a `Source` row for the page content (a `Source` row carries no `Content`/`RawMap`). The `Source` is used only to resolve a board id to a `Path`.
- The daily-note read's 404 maps to empty previous content.
- `pkg/vaultapi` must not import `pkg/vaultapiread`; the `PageReader` interface is defined locally in `pkg/vaultapi`.
- Do not change the 10 vault-cli operation constructors in this prompt — they are replaced in the next prompt.
- Follow the existing error idiom (`github.com/bborbe/errors`), never `fmt.Errorf`, never a bare `return err`. Every exported identifier needs a GoDoc comment starting with its name.
- Every test edit is mechanical (constructor/fake swap); do not remove or weaken any existing assertion.
- Do NOT commit — dark-factory handles git. Do NOT add a `## Unreleased` CHANGELOG entry; the parity prompt owns the changelog.
</constraints>

<verification>
Run `grep -nE '^[[:space:]]+disk[[:space:]]+storage\.' pkg/vaultapi/*.go | grep -v '_test.go'` — must print 0 lines.
Run `grep -nE 'os\.(ReadFile|Open)\(' pkg/vaultapi/*.go | grep -v '_test.go'` — must print 0 lines.
Run `grep -rnE 'storage\.New[A-Za-z]*Storage\(' --include='*.go' . | grep -v '_test.go' | grep -v e2e/` — must print 0 lines.
Run `grep -rnE 'NewConfigFromVault\(' --include='*.go' . | grep -v '_test.go' | grep -v e2e/` — must print 0 lines.
Run `go test ./pkg/vaultapi/... -run 'DailyNote' -v` — must exit 0 and quote the two daily-note-read assertions (page content; 404 → empty).
Run `make test` — must exit 0.
Run `make precommit` — must exit 0.
</verification>
