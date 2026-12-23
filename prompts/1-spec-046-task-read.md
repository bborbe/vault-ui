---
spec: ["046-show-through-vault-api"]
status: draft
created: "2026-12-24T00:00:00Z"
---

# Serve the single-task read from vault-api

<summary>
- The board reads a single task through vault-api instead of reading the vault file in its own process.
- A task already held in the in-memory source cache costs zero HTTP round-trips.
- A task the cache does not hold (aborted, or completed outside the 8-hour lookback) falls back to exactly one by-name vault-api request and still returns the row.
- A task that does not exist reports vault-ui's own not-found sentinel, so the route layer can answer 404.
- The task read returns the five fields its consumers read: name, status, phase, assignee and Claude session id.
- The legacy `todo` status is reported as `next`, so the approval promotion keeps working.
- The read lives in a leaf package that can reach no file and no vault-cli storage.
- Existing routes, status codes and response shapes are unchanged.
</summary>

<objective>
The single-task read is served from the leaf package `pkg/vaultapiread` over the vault-api client: a row present in the in-memory source cache costs no HTTP call, a cache miss costs exactly one typed document request, and a row vault-api reports missing comes back as `pageerr.ErrNotFound` so the route layer answers 404. The read returns `ops.TaskDetail` exactly as vault-cli's show operation did, so `pkg/mutations` and the route layer consume it unchanged.
</objective>

<context>
Read these before changing anything.

- `pkg/vaultapiread/read.go` — the shared leaf-package helpers: `DocumentReader` (the typed entity content read), `mapReadError`, `stringFields`, `stringify`, `deref`. `vaultapi.Client` satisfies `DocumentReader`.
- `pkg/vaultapiread/task.go` — `taskShow`, `NewTaskShow`, `Execute`, `normalizeStatus`.
- `pkg/vaultapiread/task_test.go` — the existing task-read tests and the `newDocReader` double built on the counterfeiter mock `pkg/vaultapiread/mocks.DocumentReader` (`DocumentCallCount()`, `DocumentStub`).
- `pkg/vaultapi/document.go` — `DocumentKind` (`DocumentKindTask`, `DocumentKindGoal`, `DocumentKindTopic`), `EntityDocument` (`ID`, `Title`, `Frontmatter map[string]any`, `Body`, `Members`), and `DocumentReader.Document(ctx context.Context, vaultName string, kind DocumentKind, id string) (*EntityDocument, error)`.
- `pkg/vaultapi/client.go` — `NotFoundError` (`type NotFoundError struct{ Message string }`, returned as a value, classifiable with `stderrors.As`).
- `pkg/vaultapi/source.go` — `Source.Tasks(vaultName string) []Task`, `NewSourceFromData(tasks []Task, goals []Goal, topics []Topic, vaults []string) *Source` (the warm-test seam). The cached `Task` carries `Title`, `Status`, `Phase`, `Assignee`, `ClaudeSessionID *string`, `Vault`.
- `pkg/vaultapi/slug.go` — `Slugify(title string) string`.
- `pkg/pageerr/pageerr.go` — `pageerr.ErrNotFound`, the only not-found sentinel the route layer classifies. Its `Translate` helper only recognises vault-cli's `storage.ErrNotFound`, so it must NOT be used on a `vaultapi.NotFoundError`.
- `ownership_grep_guard_test.go` — the PF guard pattern (`[Ff]rontmatter[A-Z][A-Za-z]*|SplitFrontmatter|ParseFrontmatter|readFrontmatter|yaml\.Unmarshal|yaml\.NewDecoder|yaml\.safe_load`) fails `make test` / `make precommit` on any non-test match. Do NOT add local frontmatter parsing: vault-api is the only frontmatter parser.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md` — the `bborbe/errors` wrapping idiom and sentinel-classification style.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md` — external test packages and test-double conventions.
- vault-cli (`github.com/bborbe/vault-cli`, pinned in `go.mod`): `pkg/ops/show.go` declares `ShowOperation` (`Execute(ctx context.Context, vaultPath, vaultName, taskName string) (TaskDetail, error)`) and `TaskDetail` (`Name`, `Status`, `Phase`, `Assignee`, `ClaudeSessionID`, `Content`, `FilePath`, `Vault`, plus other fields).

**The tree already carries this change.** It was released in `v0.153.0` and later refactored to read vault-api's typed content endpoints (`Document`) instead of parsing frontmatter out of a raw page. Treat every requirement below as a contract to verify against the existing code: where the code already matches, verify and do NOT rewrite it; implement only what is missing or divergent.

**Reviewer note (open question):** the spec's "Settled open questions" and AC4 wording still describe the older design — reading `Client.Page` and parsing `parseFrontmatter` out of its raw `Content` — which was deliberately removed in the v0.160.x refactor so vault-api is the only frontmatter parser. This prompt follows the tree's current design (the typed `Document` endpoint). The observable behaviour and all six ACs are unchanged: one by-name request on a cache miss, zero on a hit, `pageerr.ErrNotFound` on a missing row, and all five task fields carried.

The repo's `.dark-factory.yaml` sets `hideGit: true`, which masks `.git` in this container. Prefix `go` commands with `GOFLAGS=-buildvcs=false` (the commands below already do).
</context>

<requirements>
1. Verify `pkg/vaultapiread/read.go` (package `vaultapiread`) holds the leaf contract; implement anything missing:
   - a package doc stating the package serves single-row reads from vault-api, has no filesystem access, and maps a client not-found to `pageerr.ErrNotFound`;
   - the `DocumentReader` interface, exactly:
     ```go
     type DocumentReader interface {
         Document(ctx context.Context, vaultName string, kind vaultapi.DocumentKind, id string) (*vaultapi.EntityDocument, error)
     }
     ```
     with the counterfeiter directive `//counterfeiter:generate -o ./mocks/document_reader.go --fake-name DocumentReader . DocumentReader`;
   - `mapReadError(ctx context.Context, err error) error`: classify a `vaultapi.NotFoundError` value with `stderrors.As(err, &notFound)` and return `pageerr.ErrNotFound`; wrap every other error with `github.com/bborbe/errors`'s `errors.Wrap(ctx, err, "read page")`. Never route the client error through `pageerr.Translate`;
   - `stringFields(frontmatter map[string]any) map[string]string` rendering every value through `stringify(value any) string` (a `string` unchanged, every other value via `fmt.Sprintf("%v", value)`);
   - `deref(value *string) string` returning the pointed-to value or `""` for nil.
   Do NOT add local frontmatter parsing or a YAML import: the PF guard rejects it and the typed endpoint already returns the parsed frontmatter map.

2. Verify `pkg/vaultapiread/task.go` defines an unexported `taskShow` struct (`reader DocumentReader`, `source *vaultapi.Source`, `vaultName string`, `tasksFolder string`) and the constructor:
   ```go
   // NewTaskShow returns the single-task read served from the source cache with a
   // by-name document fallback. vaultName is the vault's identity at vault-api (not the
   // board's config key); tasksFolder is the vault's tasks directory (e.g. "Tasks").
   func NewTaskShow(
       reader DocumentReader,
       source *vaultapi.Source,
       vaultName, tasksFolder string,
   ) ops.ShowOperation
   ```
   returning an `ops.ShowOperation` from `github.com/bborbe/vault-cli/pkg/ops`.

3. Verify `taskShow.Execute(ctx context.Context, vaultPath, vaultName, taskName string) (ops.TaskDetail, error)` behaves exactly as follows (implement any divergence):
   - `vaultPath` and `vaultName` parameters are ignored; the read is keyed by the vault-api identity the constructor received.
   - Cache first: when `s.source != nil`, iterate `s.source.Tasks(s.vaultName)`; on `task.Title == taskName || vaultapi.Slugify(task.Title) == taskName` return
     `ops.TaskDetail{Name: task.Title, Status: normalizeStatus(task.Status), Phase: task.Phase, Assignee: task.Assignee, ClaudeSessionID: deref(task.ClaudeSessionID), Vault: task.Vault}` with a nil error. A cache hit makes **0** reader calls.
   - If `s.reader == nil` (reachable only after a cache miss) return `ops.TaskDetail{}, errors.Errorf(ctx, "no vault-api page reader configured")`.
   - Fallback: exactly one `s.reader.Document(ctx, s.vaultName, vaultapi.DocumentKindTask, taskName)`. On error return `ops.TaskDetail{}, mapReadError(ctx, err)` — this maps a client not-found to `pageerr.ErrNotFound` (AC5) and wraps a vault-api-unreachable or 429 failure so the route answers 500 (spec Failure Modes).
   - On success take `fields := stringFields(doc.Frontmatter)`, `name := doc.Title` falling back to `taskName` when empty, and return
     `ops.TaskDetail{Name: name, Status: normalizeStatus(fields["status"]), Phase: fields["phase"], Assignee: fields["assignee"], ClaudeSessionID: fields["claude_session_id"], Vault: s.vaultName, Content: doc.Body, FilePath: s.tasksFolder + "/" + name + ".md"}`.
   - A document whose frontmatter omits one of these fields returns the empty string for that field with no error (spec Failure Modes: an absent field reads empty).

4. Verify `normalizeStatus(status string) string` maps the legacy `"todo"` to `"next"` and returns every other value unchanged. This is load-bearing: the approval promotion only advances a row whose read reports `next` or `backlog`, so returning the raw `todo` would silently stop an approved inbox row from leaving the todo bucket.

5. Verify `pkg/vaultapiread/task_test.go` (external package `vaultapiread_test`) proves the three acceptance criteria. Use the committed counterfeiter mock `pkg/vaultapiread/mocks.DocumentReader` (regenerate it only if the interface changed; do not hand-write a second double):
   - AC2 (`TestShowTaskCarriesFiveFields`): a double returning a document with `Title: "Show Fixture Task"` and frontmatter `status: in_progress`, `phase: execution`, `assignee: bborbe`, `claude_session_id: 3f2a1c4e-0000-4000-8000-00000000abcd`; assert all five `TaskDetail` fields and `t.Logf` them so the test output quotes the five assertions.
   - AC4(a) (`TestShowTaskCacheHitMakesNoPageRequest`): a warm `vaultapi.Source` built with `vaultapi.NewSourceFromData` holding one task — the read makes **0** `Document` calls; a read of a row absent from the source makes exactly **1** call and reports `errors.Is(err, pageerr.ErrNotFound)`. Log both counts.
   - AC4(c) (`TestShowTaskReportsNotFoundWithoutDiskFallback`): write a temp vault file for the row (so the row exists on disk) while it is absent from the source and the double reports `vaultapi.NotFoundError`; assert the read reports `errors.Is(err, pageerr.ErrNotFound)` and makes exactly one `Document` call — an adapter that fell back to local disk would return the row and fail.
   Add a test for `normalizeStatus` (internal package `vaultapiread`) covering `"todo"` → `"next"` and a pass-through value, if one is not already present.

6. Before finishing, re-run `<verification>` and confirm every command passes; walk AC2 and AC4 against the change and name the test that establishes each.
</requirements>

<constraints>
- The HTTP surface does not change: no route added, removed or re-shaped, and no status code changes.
- `pkg/mutations` keeps consuming `ops.TaskDetail`; do not change its call sites in this prompt.
- The implementation lives in `pkg/vaultapiread` and imports neither vault-cli's storage package nor a filesystem package. Its DIRECT imports must not include `github.com/bborbe/vault-cli/pkg/storage`, `os`, or `io/fs`.
- Do NOT add local frontmatter parsing or a YAML import to non-test code (the PF ownership guard rejects it).
- `pageerr.ErrNotFound` stays the only not-found sentinel the route layer classifies.
- The source cache's polling set and its 8-hour completed lookback are unchanged.
- Page/document paths sent to vault-api are escaped by the existing client, and this read adds no new input surface or credential; do not add input parsing beyond the existing by-name lookup.
- Follow the existing error idiom (`github.com/bborbe/errors`), never `fmt.Errorf`, never a bare `return err`.
- Every exported identifier needs a GoDoc comment starting with its name.
- Do NOT commit — dark-factory handles git.
- Do NOT add a `## Unreleased` CHANGELOG entry: this change is already recorded under the released `v0.153.0` section.
</constraints>

<verification>
Run `GOFLAGS=-buildvcs=false go test ./pkg/vaultapiread/... -run 'ShowTask|NormalizeStatus' -v` — must exit 0 and its output must quote the five task-field assertions and both call counts (`cache hit ... 0`, `cache miss ... 1`).
Run `GOFLAGS=-buildvcs=false go test ./pkg/... -run Show -v` — must exit 0 and its output must quote the five task-field assertions (AC2).
Run `imports=$(GOFLAGS=-buildvcs=false go list -f '{{range .Imports}}{{.}}{{"\n"}}{{end}}' ./pkg/vaultapiread) && test -z "$(printf '%s\n' "$imports" | grep -E 'github.com/bborbe/vault-cli/pkg/storage|^os$|^io/fs$')"` — must exit 0 with no output (AC4b: the direct-import list must not contain vault-cli storage, `os` or `io/fs`).
Run `GOFLAGS=-buildvcs=false go build ./pkg/vaultapiread/...` — must succeed.
</verification>
