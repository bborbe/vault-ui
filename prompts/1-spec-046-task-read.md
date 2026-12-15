---
spec: ["046-show-through-vault-api"]
status: draft
created: "2026-12-15T20:00:00Z"
---

# Serve the single-task read from vault-api

<summary>
- The board reads a single task through vault-api instead of reading the vault file in-process.
- A task already in the in-memory source cache costs zero HTTP round-trips.
- A task the cache does not hold (aborted, or completed outside the 8-hour lookback) falls back to exactly one by-name page request.
- A task that does not exist reports vault-ui's own not-found sentinel, so the route layer can answer 404.
- The task read returns the five fields its consumers read: name, status, phase, assignee, Claude session id.
- The legacy `todo` status is normalized to `next` so the approval promotion keeps working.
- The read lives in a new leaf package that cannot reach a file or vault-cli storage.
- Existing routes and response shapes are unchanged.
</summary>

<objective>
Create the leaf package `pkg/vaultapiread` with the shared vault-api read helpers and the single-task read, served from the `vaultapi.Source` cache with a by-name `vaultapi.Client.Page` fallback. The read returns `ops.TaskDetail` exactly as vault-cli's show operation did, so `pkg/mutations` and the route layer consume it unchanged.
</objective>

<context>
Read these before writing anything.

- `pkg/vaultapi/client.go` — the `Client` interface (`Page(ctx context.Context, vaultName string, pagePath string) (*Page, error)`), the `Page` struct (`Vault`, `Path`, `Name`, `Content` string fields, plus `Links`/`Embeds`), the cached `Task` struct (`Title`, `Status`, `Phase`, `Assignee`, `ClaudeSessionID *string`, `Vault`), and `NotFoundError` (`type NotFoundError struct{ Message string }`, returned as a value, classifiable with `stderrors.As`).
- `pkg/vaultapi/source.go` — `Source.Tasks(vaultName string) []Task` and `NewSourceFromData(tasks []Task, goals []Goal, topics []Topic, vaults []string) *Source` (the warm-test seam).
- `pkg/vaultapi/slug.go` — `Slugify(title string) string`.
- `pkg/pageerr/pageerr.go` — `pageerr.ErrNotFound`, the only not-found sentinel the route layer classifies. Its `Translate` helper only recognises vault-cli's `storage.ErrNotFound`, so it must NOT be used on a `vaultapi.NotFoundError`.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md` — the `bborbe/errors` wrapping idiom and sentinel-classification style.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md` — external test packages and test-double conventions.
- vault-cli (`github.com/bborbe/vault-cli`, pinned in `go.mod`): `pkg/ops/show.go` declares `ShowOperation` (`Execute(ctx, vaultPath, vaultName, taskName string) (TaskDetail, error)`) and `TaskDetail` (`Name`, `Status`, `Phase`, `Assignee`, `ClaudeSessionID`, `Content`, `FilePath`, `Vault`, plus other fields). The tree's `pkg/vaultapiread/task.go` and `pkg/factory/factory.go` show the exact fields in use.

The branch may already carry this change — it is recorded in `CHANGELOG.md` under the released `v0.153.0` section. If `pkg/vaultapiread/read.go` and `pkg/vaultapiread/task.go` already exist and match these requirements, verify each one against the code and do NOT rewrite working code; implement only what is missing or divergent.

The repo's `.dark-factory.yaml` sets `hideGit: true`, which masks `.git` in this container. If a `go` command fails with a VCS-stamping error, prefix it with `GOFLAGS=-buildvcs=false`.
</context>

<requirements>
1. Create `pkg/vaultapiread/read.go` (package `vaultapiread`) with a package doc stating the package is a leaf: it serves single-row reads from vault-api, has no filesystem access, and maps a client not-found to `pageerr.ErrNotFound`. Define:
   ```go
   // PageReader is the one vault-api read this package needs. vaultapi.Client satisfies it.
   type PageReader interface {
       Page(ctx context.Context, vaultName string, pagePath string) (*vaultapi.Page, error)
   }

   // mapReadError turns vault-api's not-found into vault-ui's sentinel and wraps every other error.
   func mapReadError(ctx context.Context, err error) error {
       var notFound vaultapi.NotFoundError
       if stderrors.As(err, &notFound) {
           return pageerr.ErrNotFound
       }
       return errors.Wrap(ctx, err, "read page")
   }
   ```
   `mapReadError` uses `stderrors "errors"` for `As` and `github.com/bborbe/errors` for `Wrap`. Do not route the client error through `pageerr.Translate`.

2. In the same file implement `parseFrontmatter(content string) map[string]string` parsing the leading `---\n`-delimited block:
   - no leading `---\n` → empty map (not an error);
   - no closing `\n---\n` → empty map (unterminated block);
   - YAML unmarshal failure → empty map.
   Use `yamlv3 "go.yaml.in/yaml/v3"` (`yamlv3.Unmarshal` into `map[string]any`) and render each value through `stringify`:
   ```go
   func stringify(value any) string {
       if text, ok := value.(string); ok {
           return text
       }
       return fmt.Sprintf("%v", value)
   }
   ```
   The `%v` path is load-bearing: an unquoted YAML datetime (e.g. `claude_session_started: 2026-12-12T12:00:00Z`) parses to `time.Time`, and `%v` yields a non-empty string for the callers. A field absent from the frontmatter reads as the empty string — the callers only read fields that are present, and an absent field is not an error.

3. In the same file implement `deref(value *string) string` returning the pointed-to value or `""` for nil.

4. Create `pkg/vaultapiread/task.go` (package `vaultapiread`) with:
   ```go
   // NewTaskShow returns the single-task read served from the source cache with a
   // by-name page fallback. vaultName is the vault's identity at vault-api (not the
   // board's config key); tasksFolder is the vault's tasks directory (e.g. "Tasks").
   func NewTaskShow(
       reader PageReader,
       source *vaultapi.Source,
       vaultName, tasksFolder string,
   ) ops.ShowOperation
   ```
   with an unexported `taskShow` struct holding `reader PageReader`, `source *vaultapi.Source`, `vaultName string`, `tasksFolder string`.

5. Implement `taskShow.Execute(ctx context.Context, vaultPath, vaultName, taskName string) (ops.TaskDetail, error)`:
   - `vaultPath` and `vaultName` parameters are ignored; the read is keyed by the vault-api identity the constructor received.
   - Cache first: if `s.source != nil`, iterate `s.source.Tasks(s.vaultName)`; on `task.Title == taskName || vaultapi.Slugify(task.Title) == taskName` return
     `ops.TaskDetail{Name: task.Title, Status: normalizeStatus(task.Status), Phase: task.Phase, Assignee: task.Assignee, ClaudeSessionID: deref(task.ClaudeSessionID), Vault: task.Vault}` with a nil error.
   - If `s.reader == nil` (only reachable after a cache miss) return `ops.TaskDetail{}, errors.Errorf(ctx, "no vault-api page reader configured")`.
   - Page fallback: exactly one `s.reader.Page(ctx, s.vaultName, s.tasksFolder+"/"+taskName+".md")`. On error return `ops.TaskDetail{}, mapReadError(ctx, err)` (this covers the vault-api-unreachable and 429 failure modes: the wrapped error propagates and the route answers 500).
   - On success parse `parseFrontmatter(page.Content)` and return
     `ops.TaskDetail{Name: page.Name, Status: normalizeStatus(fields["status"]), Phase: fields["phase"], Assignee: fields["assignee"], ClaudeSessionID: fields["claude_session_id"], Vault: page.Vault, Content: page.Content, FilePath: page.Path}`.
   - A page whose frontmatter omits one of these fields returns the empty string for that field with no error.

6. Implement `normalizeStatus(status string) string` mapping the legacy `"todo"` to `"next"` and returning every other value unchanged. This is load-bearing: the approval promotion only advances a row whose read reports `next` or `backlog`, so returning the raw `todo` would silently stop an approved inbox row from leaving the todo bucket.

7. Add `pkg/vaultapiread/task_test.go` (external package `vaultapiread_test`) with a `fakeReader` double implementing `PageReader` that counts its `Page` calls and returns a declared page or `vaultapi.NotFoundError` for an undeclared path. Cover:
   - AC2 (`TestShowTaskCarriesFiveFields`): a reader returning a page whose content carries `status: in_progress`, `phase: execution`, `assignee: bborbe`, `claude_session_id: 3f2a1c4e-0000-4000-8000-00000000abcd`; assert all five `TaskDetail` fields and `t.Logf` them so the output quotes the assertions.
   - AC4(a) (`TestShowTaskCacheHitMakesNoPageRequest`): a warm `vaultapi.Source` built with `vaultapi.NewSourceFromData` holding the task — the read makes **0** page calls; a read of a row absent from the source makes exactly **1** and returns `pageerr.ErrNotFound`. Log both call counts.
   - AC4(c) (`TestShowTaskReportsNotFoundWithoutDiskFallback`): a row that exists on disk (write a temp vault file) but is absent from the source, with a reader that reports not-found — the read reports `errors.Is(err, pageerr.ErrNotFound)` and makes exactly one page call (no disk fallback).
   - Add an internal `pkg/vaultapiread/frontmatter_test.go` (`package vaultapiread`) covering `parseFrontmatter` (`TestParseFrontmatter`): normal block, an unquoted datetime yielding a non-empty value, no block, and an unterminated block.

8. Before finishing, re-run `<verification>` and confirm it passes; walk AC2 and AC4 against the change and name the test that establishes each.
</requirements>

<constraints>
- The HTTP surface does not change: no route added, removed or re-shaped, and no status code changes.
- `pkg/mutations` keeps consuming `ops.TaskDetail`; do not change its call sites in this prompt.
- The implementation lives in `pkg/vaultapiread` and imports neither vault-cli's storage package nor a filesystem package (`os`, `io/fs`). Its DIRECT imports must not include `github.com/bborbe/vault-cli/pkg/storage`, `os`, or `io/fs`.
- `pageerr.ErrNotFound` stays the only not-found sentinel the route layer classifies.
- The source cache's polling set and its 8-hour completed lookback are unchanged.
- The vault-api client escapes page paths per segment and this read adds no new input surface or credential; do not add input parsing beyond the existing by-name lookup.
- Follow the existing error idiom (`github.com/bborbe/errors`), never `fmt.Errorf`, never a bare `return err`.
- Every exported identifier needs a GoDoc comment starting with its name.
- Do NOT commit — dark-factory handles git.
- Do NOT add a `## Unreleased` CHANGELOG entry for this change: it is already recorded under the released `v0.153.0` section.
</constraints>

<verification>
Run `GOFLAGS=-buildvcs=false go test ./pkg/vaultapiread/... -run 'ShowTask|ParseFrontmatter' -v` — must exit 0 and its output must quote the five task-field assertions and both page-call counts.
Run `GOFLAGS=-buildvcs=false go test ./pkg/... -run Show -v` — must exit 0 and its output must quote the five task-field assertions (AC2).
Run `imports=$(GOFLAGS=-buildvcs=false go list -f '{{range .Imports}}{{.}}{{"\n"}}{{end}}' ./pkg/vaultapiread) && test -z "$(printf '%s\n' "$imports" | grep -E 'github.com/bborbe/vault-cli/pkg/storage|^os$|^io/fs$')"` — must exit 0 with no output (AC4b; the direct-import list must not contain vault-cli storage, `os` or `io/fs`).
Run `GOFLAGS=-buildvcs=false go build ./pkg/vaultapiread/...` — must succeed.
</verification>
