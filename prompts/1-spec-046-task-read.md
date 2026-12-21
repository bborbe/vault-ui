---
spec: ["046-show-through-vault-api"]
status: draft
created: "2026-12-21T13:00:00Z"
---

# Serve the single-task read from vault-api

<summary>
- The board reads a single task through vault-api instead of reading the vault file in-process.
- A task already in the in-memory source cache costs zero HTTP round-trips.
- A task the cache does not hold (aborted, or completed outside the 8-hour lookback) falls back to exactly one by-name document request.
- A task that does not exist reports vault-ui's own not-found sentinel, so the route layer can answer 404.
- The task read returns the five fields its consumers read: name, status, phase, assignee, Claude session id.
- The legacy `todo` status is normalized to `next` so the approval promotion keeps working.
- The read lives in a new leaf package that cannot reach a file or vault-cli storage.
- Existing routes and response shapes are unchanged.
</summary>

<objective>
Create (or verify) the leaf package `pkg/vaultapiread` with the shared vault-api read helpers and the single-task read, served from the `vaultapi.Source` cache with a by-name typed document request (`vaultapi.DocumentReader.Document`) fallback. The read returns `ops.TaskDetail` exactly as vault-cli's show operation did, so `pkg/mutations` and the route layer consume it unchanged.
</objective>

<context>
Read these before writing anything.

- `pkg/vaultapiread/read.go`, `pkg/vaultapiread/task.go`, `pkg/vaultapiread/task_test.go`, `pkg/vaultapiread/mocks/document_reader.go` — the implementation may already exist (see the note below).
- `pkg/vaultapi/document.go` — `DocumentKind` (`DocumentKindTask`, `DocumentKindGoal`, `DocumentKindTopic`), `EntityDocument` (`ID`, `Title`, `Frontmatter map[string]any`, `Body string`, `Members []string`), the `DocumentReader` interface (`Document(ctx context.Context, vaultName string, kind DocumentKind, id string) (*EntityDocument, error)`), and `client.Document` (a 404 becomes `NotFoundError`). The typed endpoint returns the frontmatter map vault-api already parsed plus the markdown body; this package parses no YAML itself.
- `pkg/vaultapi/client.go` — the `Client` interface (includes `Document` and `Page`), `Page`, `NotFoundError` (`type NotFoundError struct{ Message string }`, returned as a value, classifiable with `stderrors.As`), and the `Task` struct (`Title`, `Status`, `Phase`, `Assignee`, `ClaudeSessionID *string`, `Vault`, `Path`, plus other fields).
- `pkg/vaultapi/source.go` — `Source.Tasks(vaultName string) []Task` and `NewSourceFromData(tasks []Task, goals []Goal, topics []Topic, vaults []string) *Source` (the warm-test seam).
- `pkg/vaultapi/slug.go` — `Slugify(title string) string`.
- `pkg/pageerr/pageerr.go` — `pageerr.ErrNotFound`, the only not-found sentinel the route layer classifies. Its `Translate` helper only recognises vault-cli's `storage.ErrNotFound`, so it must NOT be used on a `vaultapi.NotFoundError`.
- vault-cli (`github.com/bborbe/vault-cli v0.216.1`, pinned in `go.mod`): `pkg/ops/show.go` declares `ShowOperation` (`Execute(ctx, vaultPath, vaultName, taskName string) (TaskDetail, error)`) and `TaskDetail` (`Name`, `Status`, `Phase`, `Assignee`, `ClaudeSessionID`, `Content`, `FilePath`, `Vault`, plus other fields).
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md` — the `bborbe/errors` wrapping idiom and sentinel-classification style.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md` — external test packages and counterfeiter test-double conventions.

The branch may already carry this change — it is recorded in `CHANGELOG.md` under the released `v0.153.0` section. If `pkg/vaultapiread/read.go` and `pkg/vaultapiread/task.go` already exist and match these requirements, verify each one against the code and do NOT rewrite working code; implement only what is missing or divergent.

The repo's `.dark-factory.yaml` sets `hideGit: true`, which masks `.git` in this container. Prefix every `go` command with `GOFLAGS=-buildvcs=false` (as the verification commands do) so VCS stamping does not fail.
</context>

<requirements>
1. Create `pkg/vaultapiread/read.go` (package `vaultapiread`) with a package doc stating the package is a leaf: it serves single-row reads from vault-api, has no filesystem access, and maps a client not-found to `pageerr.ErrNotFound`. Define the reader interface with a counterfeiter directive:
   ```go
   // DocumentReader is the one vault-api read this package needs: the typed
   // entity content endpoints, which carry the frontmatter map vault-api already
   // parsed and the markdown body. vaultapi.Client satisfies it.
   //
   //counterfeiter:generate -o ./mocks/document_reader.go --fake-name DocumentReader . DocumentReader
   type DocumentReader interface {
       Document(
           ctx context.Context,
           vaultName string,
           kind vaultapi.DocumentKind,
           id string,
       ) (*vaultapi.EntityDocument, error)
   }
   ```
   Regenerate `pkg/vaultapiread/mocks/document_reader.go` with `GOFLAGS=-buildvcs=false go generate ./pkg/vaultapiread/...` if the mock is absent or stale.

2. In the same file implement `mapReadError(ctx context.Context, err error) error`: classify `vaultapi.NotFoundError` with `stderrors.As` (import `stderrors "errors"`) and return `pageerr.ErrNotFound`; wrap every other error with `github.com/bborbe/errors`: `errors.Wrap(ctx, err, "read page")`. Do not route the client error through `pageerr.Translate`.

3. In the same file implement the frontmatter/value helpers:
   - `stringFields(frontmatter map[string]any) map[string]string` rendering every value through `stringify`.
   - `stringify(value any) string` returning a string unchanged and every other value through `fmt.Sprintf("%v", value)`.
   - `deref(value *string) string` returning the pointed-to value or `""` for nil.
   No YAML parsing belongs in this package: vault-api's typed document endpoint returns the frontmatter already parsed as `map[string]any`.

4. Create `pkg/vaultapiread/task.go` with:
   ```go
   // NewTaskShow returns the single-task read served from the source cache with a
   // by-name document fallback. vaultName is the vault's identity at vault-api
   // (not the board's config key); tasksFolder is the vault's tasks directory
   // (e.g. "Tasks").
   func NewTaskShow(
       reader DocumentReader,
       source *vaultapi.Source,
       vaultName, tasksFolder string,
   ) ops.ShowOperation
   ```
   with an unexported `taskShow` struct holding `reader DocumentReader`, `source *vaultapi.Source`, `vaultName string`, `tasksFolder string`.

5. Implement `taskShow.Execute(ctx context.Context, vaultPath, vaultName, taskName string) (ops.TaskDetail, error)`:
   - `vaultPath` and `vaultName` parameters are ignored; the read is keyed by the vault-api identity the constructor received.
   - Cache first: if `s.source != nil`, iterate `s.source.Tasks(s.vaultName)`; on `task.Title == taskName || vaultapi.Slugify(task.Title) == taskName` return `ops.TaskDetail{Name: task.Title, Status: normalizeStatus(task.Status), Phase: task.Phase, Assignee: task.Assignee, ClaudeSessionID: deref(task.ClaudeSessionID), Vault: task.Vault}` with a nil error. A cache hit performs **0** `Document` calls.
   - If `s.reader == nil` (reachable only after a cache miss) return `ops.TaskDetail{}, errors.Errorf(ctx, "no vault-api page reader configured")`.
   - Fallback: exactly one `s.reader.Document(ctx, s.vaultName, vaultapi.DocumentKindTask, taskName)`. On error return `ops.TaskDetail{}, mapReadError(ctx, err)` (covers vault-api unreachable and 429: the wrapped error propagates and the route answers 500).
   - On success: `fields := stringFields(doc.Frontmatter)`; `name := doc.Title`, falling back to `taskName` when `doc.Title` is empty; return `ops.TaskDetail{Name: name, Status: normalizeStatus(fields["status"]), Phase: fields["phase"], Assignee: fields["assignee"], ClaudeSessionID: fields["claude_session_id"], Vault: s.vaultName, Content: doc.Body, FilePath: s.tasksFolder + "/" + name + ".md"}`.
   - A frontmatter field absent from the document returns the empty string for that field with no error.

6. Implement `normalizeStatus(status string) string` mapping the legacy `"todo"` to `"next"` and returning every other value unchanged. This is load-bearing: the approval promotion only advances a row whose read reports `next` or `backlog`, so returning the raw `todo` would silently stop an approved inbox row from leaving the todo bucket. Add a table test covering `"todo"` → `"next"` and at least one passthrough value (e.g. `"in_progress"`).

7. Add `pkg/vaultapiread/task_test.go` (external package `vaultapiread_test`) with a helper `newDocReader(docs map[string]*vaultapi.EntityDocument) *mocks.DocumentReader` wrapping the counterfeiter `mocks.DocumentReader` (stubbing `DocumentStub` to return the declared document or `vaultapi.NotFoundError{Message: "not found"}`), so the counterfeiter's `DocumentCallCount()` proves request counts. Cover:
   - AC2 (`TestShowTaskCarriesFiveFields`): a reader returning a document with `Title: "Show Fixture Task"` and frontmatter `status: in_progress`, `phase: execution`, `assignee: bborbe`, `claude_session_id: 3f2a1c4e-0000-4000-8000-00000000abcd`; assert all five `TaskDetail` fields and `t.Logf` them so the output quotes the assertions.
   - AC4(a) (`TestShowTaskCacheHitMakesNoPageRequest`): a warm `vaultapi.Source` built with `vaultapi.NewSourceFromData` holding the task — the read makes **0** `Document` calls; a read of a row absent from the source makes exactly **1** and returns an error satisfying `errors.Is(err, pageerr.ErrNotFound)`. Log both call counts.
   - AC4(c) (`TestShowTaskReportsNotFoundWithoutDiskFallback`): a row that exists on disk (write a temp vault file under `t.TempDir()`) but is absent from the source, with a reader that reports not-found — the read reports `errors.Is(err, pageerr.ErrNotFound)` and makes exactly one `Document` call (no disk fallback).

8. Before finishing, re-run `<verification>` and confirm it passes; walk AC2 and AC4 against the change and name the test that establishes each.
</requirements>

<constraints>
- The HTTP surface does not change: no route added, removed or re-shaped, and no status code changes.
- `pkg/mutations` keeps consuming `ops.TaskDetail`; do not change its call sites in this prompt.
- The implementation lives in `pkg/vaultapiread` and imports neither vault-cli's storage package nor a filesystem package (`os`, `io/fs`). Its DIRECT imports must not include `github.com/bborbe/vault-cli/pkg/storage`, `os`, or `io/fs`.
- `pageerr.ErrNotFound` stays the only not-found sentinel the route layer classifies.
- The source cache's polling set and its 8-hour completed lookback are unchanged.
- The vault-api client escapes the entity id per segment (`url.PathEscape` in `documentPath`) and this read adds no new input surface or credential; do not add input parsing beyond the existing by-name lookup.
- Follow the existing error idiom (`github.com/bborbe/errors`), never `fmt.Errorf`, never a bare `return err`.
- Every exported identifier needs a GoDoc comment starting with its name.
- Do NOT commit — dark-factory handles git.
- Do NOT add a `## Unreleased` CHANGELOG entry for this change: it is already recorded under the released `v0.153.0` section.
</constraints>

<verification>
Run `make dist` — ensures `frontend/dist/index.html` exists (the root package embeds it; a fresh worktree carries only `.gitkeep`); must exit 0.
Run `GOFLAGS=-buildvcs=false go test ./pkg/vaultapiread/... -run 'ShowTask|NormalizeStatus' -v` — must exit 0 and its output must quote the five task-field assertions and both call counts.
Run `GOFLAGS=-buildvcs=false go test ./pkg/... -run Show -v` — must exit 0 and its output must quote the five task-field assertions (AC2).
Run `imports=$(GOFLAGS=-buildvcs=false go list -f '{{range .Imports}}{{.}}{{"\n"}}{{end}}' ./pkg/vaultapiread) && test -z "$(printf '%s\n' "$imports" | grep -E 'github.com/bborbe/vault-cli/pkg/storage|^os$|^io/fs$')"` — must exit 0 with no output (AC4b; the direct-import list must not contain vault-cli storage, `os` or `io/fs`).
Run `GOFLAGS=-buildvcs=false go build ./pkg/vaultapiread/...` — must succeed.
</verification>
