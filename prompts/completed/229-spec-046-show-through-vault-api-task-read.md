---
status: completed
spec: [046-show-through-vault-api]
summary: 'Verified the existing pkg/vaultapiread implementation already satisfies all requirements: AC2 five-field read, AC4 cache-hit zero-request and single by-name fallback with pageerr.ErrNotFound, no disk fallback, leaf-package imports, and all verification commands plus make precommit pass.'
execution_id: b6a4ddce-4c2a-5250-a700-34855b8a40d4-exec-229-spec-046-show-through-vault-api-task-read
dark-factory-version: dev
created: "2026-12-24T04:00:00Z"
queued: "2026-12-24T03:24:22Z"
started: "2026-12-24T03:24:25Z"
completed: "2026-12-24T03:30:43Z"
branch: dark-factory/show-through-vault-api
task: b6a4ddce-4c2a-5250-a700-34855b8a40d4
---

# Serve the single-task read from vault-api

<summary>
- The board reads a single task through vault-api instead of reading the vault file inside its own process.
- A task already held in the in-memory source cache costs no HTTP round-trip.
- A task the cache does not hold — an aborted row, or one completed before the lookback window — falls back to exactly one by-name vault-api request and still returns the row.
- A task that does not exist reports the board's own not-found sentinel, so the route layer can answer 404.
- The read returns the five fields its consumers read: name, status, phase, assignee and Claude session id.
- The legacy `todo` status is normalised to `next`, so approval promotion keeps working.
- The read lives in a leaf package that cannot reach vault-cli storage or a file.
- The HTTP routes, status codes and response shapes are unchanged.
</summary>

<objective>
Provide the shared vault-api read helpers and the single-task read in `pkg/vaultapiread`, served from the `vaultapi.Source` cache with a by-name typed-document fallback, so the board's task show route answers from vault-api and the package has no filesystem or vault-cli storage access. The result shape stays `ops.TaskDetail`, so its consumers are untouched.
</objective>

<context>
Read these before making changes.

- `pkg/vaultapiread/read.go` — package doc, `DocumentReader` interface, `mapReadError`, `stringFields`, `stringify`, `deref`.
- `pkg/vaultapiread/task.go` — `taskShow`, `NewTaskShow`, `Execute`, `normalizeStatus`.
- `pkg/vaultapiread/task_test.go` — the AC2 / AC4 tests and the `newDocReader` double.
- `pkg/vaultapiread/mocks/document_reader.go` — the counterfeiter fake `DocumentReader` with `DocumentCallCount()`.
- `pkg/vaultapi/document.go` — `DocumentKind` (`DocumentKindTask`, `DocumentKindGoal`, `DocumentKindTopic`), `EntityDocument{ID, Title string; Frontmatter map[string]any; Body string; Members []string}`, and the `DocumentReader` interface:
  ```go
  type DocumentReader interface {
      Document(ctx context.Context, vaultName string, kind DocumentKind, id string) (*EntityDocument, error)
  }
  ```
- `pkg/vaultapi/client.go` — `Client` (satisfies `DocumentReader`), `NotFoundError` (`type NotFoundError struct{ Message string }`, returned as a value and classifiable with `stderrors.As`).
- `pkg/vaultapi/source.go` — `Source.Tasks(vaultName string) []Task`, `NewSourceFromData(tasks []Task, goals []Goal, topics []Topic, vaults []string) *Source`; the cached `Task` carries `Title`, `Status`, `Phase`, `Assignee`, `ClaudeSessionID *string`, `Vault`.
- `pkg/vaultapi/slug.go` — `Slugify(title string) string`.
- `pkg/pageerr/pageerr.go` — `pageerr.ErrNotFound`, the only not-found sentinel the route layer classifies. `pageerr.Translate` only recognises vault-cli's `storage.ErrNotFound`; do NOT route a `vaultapi.NotFoundError` through it.
- vault-cli (`github.com/bborbe/vault-cli` v0.216.1, pinned in `go.mod`): `ops.ShowOperation` (`Execute(ctx context.Context, vaultPath, vaultName, taskName string) (TaskDetail, error)`) and `ops.TaskDetail` (`Name`, `Status`, `Phase`, `Assignee`, `ClaudeSessionID`, `Content`, `FilePath`, `Vault`, plus other fields).
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md` — the `bborbe/errors` wrapping and sentinel-classification idiom.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md` — external test packages and test-double conventions.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-mocking-guide.md` — counterfeiter fake conventions.

The tree may already carry this implementation: the change is recorded in `CHANGELOG.md` under the released `v0.153.0` section, and a later released refactor (`v0.162.0`) moved the read from parsing page content to vault-api's typed content endpoints. If `pkg/vaultapiread/read.go`, `task.go` and their tests already match these requirements, verify each one against the code and change only what is missing or divergent — do not rewrite working code. The spec's phrase "by-name page request" is realised by one `Document` call on the task content endpoint `GET /api/v1/tasks/{id}`.

The repo's `.dark-factory.yaml` sets `hideGit: true`, which masks `.git` in the container. Prefix Go commands with `GOFLAGS=-buildvcs=false` to avoid a VCS-stamping error.
</context>

<requirements>
1. `pkg/vaultapiread/read.go` (package `vaultapiread`) carries a package doc stating the package is a leaf: it serves the board's single-row reads from vault-api, has no filesystem access, and maps a client not-found to `pageerr.ErrNotFound`. It defines:
   ```go
   // DocumentReader is the one vault-api read this package needs: the typed
   // entity content endpoints, which carry the frontmatter map vault-api already
   // parsed and the markdown body. vaultapi.Client satisfies it.
   type DocumentReader interface {
       Document(
           ctx context.Context,
           vaultName string,
           kind vaultapi.DocumentKind,
           id string,
       ) (*vaultapi.EntityDocument, error)
   }
   ```
   plus `mapReadError(ctx context.Context, err error) error`: if `stderrors.As(err, &notFound)` for `var notFound vaultapi.NotFoundError`, return `pageerr.ErrNotFound`; otherwise return `errors.Wrap(ctx, err, "read page")`. Use `stderrors "errors"` for `As` and `github.com/bborbe/errors` for `Wrap`. Do not use `pageerr.Translate`.
2. `read.go` also defines `stringFields(frontmatter map[string]any) map[string]string` rendering every frontmatter value as a string through `stringify(value any) string` (a `string` unchanged, everything else with `%v`), and `deref(value *string) string` returning the pointed-to value or `""` for nil. A key absent from the frontmatter is absent from the returned map; callers reading `fields[key]` get `""`.
3. `pkg/vaultapiread/task.go` defines an unexported `taskShow` holding `reader DocumentReader`, `source *vaultapi.Source`, `vaultName string`, `tasksFolder string`, and:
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
4. `taskShow.Execute(ctx context.Context, vaultPath, vaultName, taskName string) (ops.TaskDetail, error)`:
   - `vaultPath` and `vaultName` are ignored; the read is keyed by the vault-api identity the constructor received.
   - Cache first: if `s.source != nil`, iterate `s.source.Tasks(s.vaultName)`; on `task.Title == taskName || vaultapi.Slugify(task.Title) == taskName` return `ops.TaskDetail{Name: task.Title, Status: normalizeStatus(task.Status), Phase: task.Phase, Assignee: task.Assignee, ClaudeSessionID: deref(task.ClaudeSessionID), Vault: task.Vault}` with nil error. This is the zero-HTTP path.
   - After a cache miss, if `s.reader == nil` return `ops.TaskDetail{}, errors.Errorf(ctx, "no vault-api page reader configured")`.
   - Fallback: exactly one `s.reader.Document(ctx, s.vaultName, vaultapi.DocumentKindTask, taskName)`. On error return `ops.TaskDetail{}, mapReadError(ctx, err)` — this maps a client not-found to `pageerr.ErrNotFound` and wraps every other error (vault-api unreachable or 429), so the route answers 404 or 500 respectively.
   - On success: `fields := stringFields(doc.Frontmatter)`; `name := doc.Title` (fall back to `taskName` when empty); return `ops.TaskDetail{Name: name, Status: normalizeStatus(fields["status"]), Phase: fields["phase"], Assignee: fields["assignee"], ClaudeSessionID: fields["claude_session_id"], Vault: s.vaultName, Content: doc.Body, FilePath: s.tasksFolder + "/" + name + ".md"}`. A frontmatter field that is absent reads empty with no error.
5. `normalizeStatus(status string) string` maps the legacy `"todo"` to `"next"` and returns every other value unchanged. This is load-bearing: approval promotion only advances a row whose read reports `next` or `backlog`.
6. `pkg/vaultapiread/task_test.go` (external package `vaultapiread_test`) uses the counterfeiter `DocumentReader` double from `pkg/vaultapiread/mocks` (a `newDocReader` helper returning declared documents and `vaultapi.NotFoundError` otherwise). Ensure these tests exist and assert:
   - **AC2 — `TestShowTaskCarriesFiveFields`**: a document with `Title: "Show Fixture Task"` and frontmatter `status: in_progress`, `phase: execution`, `assignee: bborbe`, `claude_session_id: 3f2a1c4e-0000-4000-8000-00000000abcd`; assert `Name`, `Status`, `Phase`, `Assignee`, `ClaudeSessionID` and `t.Logf` all five so the output quotes them.
   - **AC4(a) — `TestShowTaskCacheHitMakesNoPageRequest`**: a warm source built with `vaultapi.NewSourceFromData` holding the task; the warm read makes **0** document calls and returns the cached fields. A read of a row absent from the source makes exactly **1** call and returns `pageerr.ErrNotFound`. Log both counts.
   - **AC4(c) — `TestShowTaskReportsNotFoundWithoutDiskFallback`**: a row written to a temp vault on disk but absent from the source, with a reader reporting not-found; the read reports `errors.Is(err, pageerr.ErrNotFound)` (import stdlib `errors` as `stderrors`) and makes exactly one call, proving there is no disk fallback.
7. Before finishing, re-run `<verification>` and confirm it passes; walk AC2 and AC4 against the change and name the test that establishes each.
</requirements>

<constraints>
- The HTTP surface does not change: no route added, removed or re-shaped, and no status code or response body changes.
- `pkg/mutations` keeps consuming `ops.TaskDetail`; do not change its call sites in this prompt.
- The implementation lives in `pkg/vaultapiread` and imports neither `github.com/bborbe/vault-cli/pkg/storage` nor a filesystem package (`os`, `io/fs`) as a direct import.
- `pageerr.ErrNotFound` stays the only not-found sentinel the route layer classifies.
- The source cache's polling set and its 8-hour completed lookback are unchanged.
- No vault-api endpoint is added; the read uses the existing typed content endpoints. A read path with no vault-api route is a stop-and-escalate, not a record-and-continue.
- No credential is introduced and no new input surface is added; the client escapes the id per path segment.
- Follow the existing error idiom (`github.com/bborbe/errors`), never `fmt.Errorf`, never a bare `return err`. Every exported identifier needs a GoDoc comment starting with its name.
- Do NOT commit — dark-factory handles git.
- Do NOT add a `## Unreleased` CHANGELOG entry; this change is already recorded in `CHANGELOG.md` (released `v0.153.0`, with the typed-endpoint refactor in `v0.162.0`).
</constraints>

<verification>
Run `GOFLAGS=-buildvcs=false go test ./pkg/vaultapiread/... -run 'ShowTask' -v` — must exit 0 and its output must quote the five task-field values and both request counts (`cache hit page requests=0`, `cache miss page requests=1`).
Run `GOFLAGS=-buildvcs=false go test ./pkg/... -run Show -v` — must exit 0 (AC2).
Run `test -z "$(GOFLAGS=-buildvcs=false go list -f '{{range .Imports}}{{.}}{{"\n"}}{{end}}' ./pkg/vaultapiread | grep -E 'github.com/bborbe/vault-cli/pkg/storage|^os$|^io/fs$')"` — must exit 0 with no output (AC4b, direct imports only).
Run `GOFLAGS=-buildvcs=false go build ./pkg/vaultapiread/...` — must succeed.
</verification>

<!--
Open question for the reviewer: the spec text (AC3, AC4, and Settled open question 1) describes
a raw page read and local frontmatter parsing (`claude_session_started` parsed out of page
content). The tree's released `v0.162.0` refactor replaced that with vault-api's typed content
endpoints (`vaultapi.Document` / `vaultapi.EntityDocument`), where vault-api parses the
frontmatter. These prompts follow the verified current code so they are executable against the
branch; the observable behaviour the ACs assert (five fields, both session fields present, one
by-name request on a cache miss, zero on a hit) is identical. If the reviewer intends to restore
the raw-page design, the AC4 evidence commands still hold but the requirements here would need
to be rewritten against `vaultapi.Client.Page`.
-->
