---
spec: ["046-show-through-vault-api"]
status: draft
created: "2026-12-22T16:00:00Z"
---

# Serve the single-task read from vault-api

<summary>
- The board reads a single task through vault-api instead of reading the vault file in its own process.
- A task already held in the board's in-memory vault-api source costs zero HTTP requests.
- A task the source does not hold (aborted, or completed outside the 8-hour lookback) falls back to exactly one by-name vault-api document request.
- A task that does not exist reports the board's own not-found sentinel, so the route layer can answer 404.
- The task read returns the five fields its consumers read: name, status, phase, assignee and Claude session id.
- The legacy `todo` status is normalized to `next` so the approval promotion keeps working.
- The read lives in a new leaf package that imports neither vault-cli's storage package nor a filesystem package.
- Existing routes, status codes and response bodies are unchanged.
</summary>

<objective>
Create the leaf package `pkg/vaultapiread` with the shared vault-api read helpers and the single-task read, served from the `vaultapi.Source` cache with a by-name vault-api document fallback. The read returns `ops.TaskDetail` exactly as vault-cli's show operation did, so `pkg/mutations` and the route layer consume it unchanged.
</objective>

<context>
Read `docs/dod.md` — this project's configured `validationPrompt`. A worktree carries no `CLAUDE.md`; `docs/` holds the conventions.

Read before writing:
- `pkg/vaultapi/document.go` — `DocumentKind` (`DocumentKindTask`, `DocumentKindGoal`, `DocumentKindTopic`), `EntityDocument` (`ID`, `Title`, `Frontmatter map[string]any`, `Body`, `Members`), the `DocumentReader` interface and `Document(ctx context.Context, vaultName string, kind DocumentKind, id string) (*EntityDocument, error)`. `vaultapi.Client` includes `Document`. vault-api parses the page's frontmatter and returns it in `Frontmatter`; a vault-api 404 comes back as `vaultapi.NotFoundError`.
- `pkg/vaultapi/client.go` — `NotFoundError` (`type NotFoundError struct{ Message string }`, returned as a value, classifiable with `stderrors.As`), `Task` (carries `Title`, `Status`, `Phase`, `Assignee`, `Vault`, `Path`, `ClaudeSessionID *string`), `New(cfg Config) Client`.
- `pkg/vaultapi/source.go` — `Source.Tasks(vaultName string) []Task`, `NewSourceFromData(tasks []Task, goals []Goal, topics []Topic, vaults []string) *Source` (the warm-test seam).
- `pkg/vaultapi/slug.go` — `Slugify(title string) string`.
- `pkg/pageerr/pageerr.go` — `pageerr.ErrNotFound`, the only not-found sentinel the route layer classifies. Its `Translate` helper only recognises vault-cli's `storage.ErrNotFound`, so it must NOT be used on a `vaultapi.NotFoundError`.
- vault-cli (`github.com/bborbe/vault-cli`, pinned in `go.mod`): `pkg/ops/show.go` declares `ShowOperation` (`Execute(ctx context.Context, vaultPath, vaultName, taskName string) (TaskDetail, error)`) and `TaskDetail` (`Name`, `Status`, `Phase`, `Assignee`, `ClaudeSessionID`, `Content`, `FilePath`, `Vault`, plus other fields).
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md` — the `bborbe/errors` wrapping idiom and sentinel classification.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md` — external test packages and test-double conventions.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-mocking-guide.md` — the counterfeiter mock convention this repo uses (`//counterfeiter:generate` directives; see `pkg/vaultapi/document.go` and `pkg/factory/factory.go`).

The tree may already carry this change — it is recorded in `CHANGELOG.md` under the released `v0.153.0` section and was later refactored to the typed document endpoint (also in `CHANGELOG.md`). If `pkg/vaultapiread/read.go` and `pkg/vaultapiread/task.go` already exist and match these requirements, verify each one against the code and do NOT rewrite working code; implement only what is missing or divergent.

The repo's `.dark-factory.yaml` sets `hideGit: true`, which masks `.git` in this container. Prefix every `go` command with `GOFLAGS=-buildvcs=false` to avoid a VCS-stamping error.
</context>

<requirements>
1. `pkg/vaultapiread/read.go` (package `vaultapiread`): package doc stating the package is a leaf — it serves the board's single-row reads from vault-api, has no filesystem access, and maps a client not-found to `pageerr.ErrNotFound`. Declare the reader interface with its counterfeiter directive:
   ```go
   // DocumentReader is the one vault-api read this package needs. vaultapi.Client satisfies it.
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
   Generate `pkg/vaultapiread/mocks/document_reader.go` from this interface; the mock exposes `DocumentStub` and `DocumentCallCount()`.

2. In the same file implement the error translation:
   ```go
   // mapReadError turns vault-api's not-found into vault-ui's sentinel and wraps every other error.
   func mapReadError(ctx context.Context, err error) error {
       var notFound vaultapi.NotFoundError
       if stderrors.As(err, &notFound) {
           return pageerr.ErrNotFound
       }
       return errors.Wrap(ctx, err, "read page")
   }
   ```
   using `stderrors "errors"` for `As` and `github.com/bborbe/errors` for `Wrap`. Do not route the client error through `pageerr.Translate`.

3. In the same file implement the helpers the reads share:
   - `stringFields(frontmatter map[string]any) map[string]string` — renders every entry through `stringify`, always returning a non-nil map.
   - `stringify(value any) string` — a `string` unchanged; every other value via `fmt.Sprintf("%v", value)`.
   - `deref(value *string) string` — the pointed-to value, or `""` for nil.

4. `pkg/vaultapiread/task.go`: implement the single-task read.
   - Constructor:
     ```go
     func NewTaskShow(
         reader DocumentReader,
         source *vaultapi.Source,
         vaultName, tasksFolder string,
     ) ops.ShowOperation
     ```
     `vaultName` is the vault's identity at vault-api (not the board's config key); `tasksFolder` is the vault's tasks directory (e.g. `"Tasks"`). The unexported struct holds `reader DocumentReader`, `source *vaultapi.Source`, `vaultName string`, `tasksFolder string`.
   - `Execute(ctx context.Context, vaultPath, vaultName, taskName string) (ops.TaskDetail, error)` ignores the caller's `vaultPath` and `vaultName`; the source and the client are keyed by the constructor's `vaultName`.
   - Cache-first: when `source != nil`, scan `source.Tasks(s.vaultName)`; on `task.Title == taskName || vaultapi.Slugify(task.Title) == taskName` return `ops.TaskDetail{Name: task.Title, Status: normalizeStatus(task.Status), Phase: task.Phase, Assignee: task.Assignee, ClaudeSessionID: deref(task.ClaudeSessionID), Vault: task.Vault}` with a nil error and make no client call.
   - On a cache miss, if `reader == nil` return `ops.TaskDetail{}, errors.Errorf(ctx, "no vault-api page reader configured")`.
   - Fallback: exactly one `s.reader.Document(ctx, s.vaultName, vaultapi.DocumentKindTask, taskName)`. On error return `ops.TaskDetail{}, mapReadError(ctx, err)` — this covers the vault-api-unreachable and 429 failure modes: the wrapped error propagates and the route answers 500. On success:
     - `fields := stringFields(doc.Frontmatter)`
     - `name := doc.Title`; when empty fall back to `taskName`
     - return `ops.TaskDetail{Name: name, Status: normalizeStatus(fields["status"]), Phase: fields["phase"], Assignee: fields["assignee"], ClaudeSessionID: fields["claude_session_id"], Vault: s.vaultName, Content: doc.Body, FilePath: s.tasksFolder + "/" + name + ".md"}`.
   - A document whose frontmatter omits one of these fields returns the empty string for that field with no error.

5. Implement `normalizeStatus(status string) string` mapping the legacy `"todo"` to `"next"` and returning every other value unchanged. This is load-bearing: the approval promotion only advances a row whose read reports `next` or `backlog`, so returning the raw `todo` would silently stop an approved inbox row from leaving the todo bucket.

6. Tests — `pkg/vaultapiread/task_test.go` (external package `vaultapiread_test`), using a `DocumentReader` double that counts its `Document` calls and serves declared documents (the counterfeiter mock's `DocumentStub` + `DocumentCallCount()`, or a hand-written double). Cover:
   - AC2: `TestShowTaskCarriesFiveFields` — a reader returning a document with `Title: "Show Fixture Task"` and frontmatter `status: in_progress`, `phase: execution`, `assignee: bborbe`, `claude_session_id: 3f2a1c4e-0000-4000-8000-00000000abcd`; assert all five `TaskDetail` fields and `t.Logf` them so the output quotes the assertions.
   - AC4(a): `TestShowTaskCacheHitMakesNoPageRequest` — a warm `vaultapi.Source` built with `vaultapi.NewSourceFromData` holding the task; the read makes **0** `Document` calls; a read of a row absent from the source makes exactly **1** and returns `errors.Is(err, pageerr.ErrNotFound)`. `t.Logf` both call counts.
   - AC4(c): `TestShowTaskReportsNotFoundWithoutDiskFallback` — a row written to a temp vault directory on disk but absent from the source, with a reader that reports `vaultapi.NotFoundError`: the read reports `errors.Is(err, pageerr.ErrNotFound)` and makes exactly one `Document` call (no disk fallback).
   - Add `TestNormalizeStatus` (internal package `vaultapiread` in `pkg/vaultapiread/task_internal_test.go` or an assertion through `Execute` in `task_test.go`): `"todo"` maps to `"next"`, and `"next"` / `"in_progress"` are returned unchanged.

7. Before finishing, re-run `<verification>` and confirm it passes; walk AC2 and AC4 against the change and name the test that establishes each.
</requirements>

<constraints>
- The HTTP surface does not change: no route added, removed or re-shaped, and no status code changes.
- `pkg/mutations` keeps consuming `ops.TaskDetail`; do not change its call sites in this prompt.
- The implementation lives in `pkg/vaultapiread` and imports neither vault-cli's storage package nor a filesystem package (`os`, `io/fs`). Its DIRECT imports must not include `github.com/bborbe/vault-cli/pkg/storage`, `os`, or `io/fs`.
- `pageerr.ErrNotFound` stays the only not-found sentinel the route layer classifies.
- The source cache's polling set and its 8-hour completed lookback are unchanged.
- Page paths sent to vault-api are escaped per segment by the existing client; this read adds no new input surface or credential and no input parsing beyond the existing by-name lookup.
- Follow the existing error idiom (`github.com/bborbe/errors`), never `fmt.Errorf`, never a bare `return err`.
- Every exported identifier needs a GoDoc comment starting with its name.
- Do NOT commit — dark-factory handles git.
- Do NOT add a `## Unreleased` CHANGELOG entry: this change is already recorded under the released `v0.153.0` section.
</constraints>

<verification>
Run `GOFLAGS=-buildvcs=false go test ./pkg/vaultapiread/... -run 'ShowTask|NormalizeStatus' -v` — must exit 0 and its output must quote the five task-field assertions and both `Document` call counts.
Run `GOFLAGS=-buildvcs=false go test ./pkg/... -run Show -v` — must exit 0 and its output must quote the five task-field assertions (AC2).
Run `test -z "$(GOFLAGS=-buildvcs=false go list -f '{{range .Imports}}{{.}}{{"\n"}}{{end}}' ./pkg/vaultapiread | grep -E 'github.com/bborbe/vault-cli/pkg/storage|^os$|^io/fs$')"` — must exit 0 with no output (AC4b: the direct-import list must not contain vault-cli storage, `os` or `io/fs`).
Run `GOFLAGS=-buildvcs=false go build ./pkg/vaultapiread/...` — must succeed.
</verification>
