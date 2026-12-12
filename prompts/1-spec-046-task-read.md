---
spec: ["046-show-through-vault-api"]
status: draft
created: "2026-12-12T14:50:00Z"
---

# Task read over the vault-api client: cache-first, page fallback

<summary>

- The board's single-task read is served from the in-memory vault-api cache first.
- A task present in the cache is returned with zero HTTP requests.
- A task absent from the cache falls back to one by-name page request.
- A task that does not exist reports not-found in the board's own sentinel.
- The read never reads the local filesystem.
- The read package has no dependency on vault-cli's storage package or a filesystem package.
- The task detail carries the five fields every caller reads: name, status, phase, assignee and Claude session id.
- Existing read routes keep the same status codes and response bodies.

</summary>

<objective>

Create the leaf read package `pkg/vaultapiread` with a cache-first, page-fallback task read that returns the five fields every consumer reads. It is the first half of replacing the vault-cli task show operation; the goal/topic read and the factory wiring follow in later prompts.

</objective>

<context>

Read these before writing anything. If `specs/in-progress/046-show-through-vault-api.md` exists on your branch, read it too — the requirements below are self-contained, and the spec's "Settled open questions" (Q1–Q3) are the rationale.

- `pkg/vaultapi/source.go` — `Source` is the warm in-memory cache. Verified methods: `Tasks(vaultName string) []Task`, `Goals(vaultName string) []Goal`, `Topics(vaultName string) []Topic`, `Client() Client`. The cache is filled by the EventStream and a resync; `polledOpenStatuses = []string{"todo", "next", "in_progress", "hold", "backlog"}` plus a completed-status 8-hour lookback (`completedLookback`), which is why a row can be absent from the cache.
- `pkg/vaultapi/client.go` — verified shapes:
  - `type Task struct { ID, Title, Path, Status, Phase, Assignee string; Vault string; ClaudeSessionID *string; ... }`
  - `type Page struct { Vault, Path, Name, Content string; ... }` — `Content` is the whole file bytes, frontmatter block included.
  - `Page(ctx context.Context, vaultName string, pagePath string) (*Page, error)`
  - `type NotFoundError struct{ Message string }` — a value type; classify with `stderrors.As(err, &nf)`.
- `pkg/factory/show_adapter.go` — today's `notFoundShow` wrapper around `ops.NewGoalShowOperation` / `ops.NewTopicShowOperation`, and `pageerr.Translate`. This prompt does not touch it; it shows the error-boundary style the later wiring keeps.
- `pkg/factory/ops_test.go` — the `frontmatterValue` helper is the frontmatter-parse shape to copy (leading `---` block, split each line on the first `:`, trim spaces and surrounding quotes).
- `pkg/factory/adapter_internal_test.go` — plain `func Test...` style in `package factory` (not Ginkgo). Mirror it for this package's tests.
- `pkg/mutations/tasks.go` — the ~10 `Show.Execute` call sites read only `Name`, `Status`, `Phase`, `Assignee`, `ClaudeSessionID`.
- `pkg/factory/cleanup.go` — `ShowTask` reads only `Name`, `Status`, `Assignee`, `ClaudeSessionID`.
- `pkg/ops.go` — `OpSet.Show` is `ops.ShowOperation`.
- The vault-cli target interface, verified from `vault-cli@v0.211.0` (`pkg/ops/show.go`):
  ```go
  type ShowOperation interface {
      Execute(ctx context.Context, vaultPath string, vaultName string, taskName string) (TaskDetail, error)
  }
  type TaskDetail struct {
      Name, Status, Phase, Assignee, ClaudeSessionID string
      // ... more fields; only these five are read by the consumers above
  }
  ```
- Coding plugin guides (in-container paths):
  - `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`

</context>

<requirements>

1. **Create package `pkg/vaultapiread`** (new directory). Add the repository's standard copyright header.

2. **Import constraint (load-bearing — the verification fails if broken).** The package's non-test files may import only `context`, `errors` (stdlib, aliased `stderrors`), and `strings`. It must NOT import:
   - `github.com/bborbe/vault-cli/...` (its `ops`/`storage` packages pull `os`),
   - `github.com/bborbe/vault-ui/pkg/vaultapi` (it transitively imports `vault-cli/pkg/ops` and `vault-cli/pkg/storage`),
   - `github.com/bborbe/vault-ui/pkg/pageerr` (it imports `vault-cli/pkg/storage`),
   - `github.com/bborbe/errors` (verified: it transitively imports `os` and `io/fs`),
   - `os`, `io/fs`, `path/filepath`.
   The verification's `go list -deps ./pkg/vaultapiread | grep -E 'github.com/bborbe/vault-cli/pkg/storage|^os$|^io/fs$'` must return nothing. Use stdlib `errors` for sentinels, and return the reader's error unchanged for non-not-found failures (the factory wrapper adds `bborbe/errors` context in the wiring prompt).

3. **Define the shared types** (prompt 2 adds to this package; keep these names):
   ```go
   // ErrNotFound reports that the named row does not exist.
   var ErrNotFound = stderrors.New("not found")

   // Row is one cached row, projected to the fields a single-row read needs.
   type Row struct {
       Name            string // the page title, e.g. "Do the thing"
       Vault           string // the vault-api vault name
       Path            string // vault-relative page path, e.g. "25 Tasks/Do the thing.md"
       Status          string
       Phase           string
       Assignee        string
       ClaudeSessionID string
   }

   // Reader is the warm cache plus the by-name page fallback.
   type Reader interface {
       Tasks(vaultName string) []Row
       Goals(vaultName string) []Row
       Topics(vaultName string) []Row
       Page(ctx context.Context, vaultName string, pagePath string) (string, error)
   }

   // TaskDetail is one task's detail: the five fields every caller reads.
   type TaskDetail struct {
       Name            string
       Status          string
       Phase           string
       Assignee        string
       ClaudeSessionID string
   }
   ```

4. **Add two unexported helpers** in the same package:
   - `parseFrontmatter(content string) map[string]string` — if `content` does not start with `"---\n"`, return an empty map; otherwise take the text up to the next `"\n---"`; for each line split on the first `":"`, trim spaces, and trim surrounding `"` and `'` from the value. Keep the last value for a repeated key.
   - `slugify(title string) string` — copy this algorithm verbatim (it is `vaultapi.Slugify`, reimplemented because importing `pkg/vaultapi` would pull the filesystem):
     ```go
     func slugify(title string) string {
         var builder strings.Builder
         previousHyphen := true
         for _, r := range strings.ToLower(title) {
             switch {
             case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
                 builder.WriteRune(r)
                 previousHyphen = false
             case !previousHyphen:
                 builder.WriteRune('-')
                 previousHyphen = true
             }
         }
         return strings.TrimSuffix(builder.String(), "-")
     }
     ```

5. **Add the task read** in `pkg/vaultapiread/task.go`:
   ```go
   type TaskShow struct {
       reader    Reader
       vaultName string
       tasksDir  string
   }

   func NewTaskShow(reader Reader, vaultName, tasksDir string) *TaskShow {
       return &TaskShow{reader: reader, vaultName: vaultName, tasksDir: tasksDir}
   }

   func (s *TaskShow) Execute(ctx context.Context, name string) (TaskDetail, error)
   ```
   `Execute` sequence (the contract; keep the page-call counts exact):
   a. If `name == ""` or `name` contains `/` or `\`, return `TaskDetail{}, ErrNotFound` with **no** page request. This preserves the folder-escape guard the route layer relies on.
   b. Scan `s.reader.Tasks(s.vaultName)`; on the first row where `row.Name == name || slugify(row.Name) == name`, return
      `TaskDetail{Name: row.Name, Status: row.Status, Phase: row.Phase, Assignee: row.Assignee, ClaudeSessionID: row.ClaudeSessionID}, nil`.
      This is the cache hit: **zero** page calls.
   c. Otherwise call `s.reader.Page(ctx, s.vaultName, s.tasksDir+"/"+name+".md")`. Build the path with plain string concatenation — do not use `path/filepath`.
      - If `stderrors.Is(err, ErrNotFound)`, return `TaskDetail{}, ErrNotFound`.
      - Any other error: return `TaskDetail{}, err` unchanged.
   d. Parse the returned content with `parseFrontmatter`; return
      `TaskDetail{Name: name, Status: fields["status"], Phase: fields["phase"], Assignee: fields["assignee"], ClaudeSessionID: fields["claude_session_id"]}, nil`.

6. **Tests** in `pkg/vaultapiread/task_test.go` (`package vaultapiread`, plain `func Test...`). Add a `fakeReader` double that records page calls:
   ```go
   type fakeReader struct {
       tasks       []Row
       goals       []Row
       topics      []Row
       pageContent string
       pageErr     error
       pageCalls   int
       lastPath    string
   }
   func (f *fakeReader) Tasks(string) []Row                  { return f.tasks }
   func (f *fakeReader) Goals(string) []Row                  { return f.goals }
   func (f *fakeReader) Topics(string) []Row                 { return f.topics }
   func (f *fakeReader) Page(_ context.Context, _, p string) (string, error) {
       f.pageCalls++
       f.lastPath = p
       return f.pageContent, f.pageErr
   }
   ```
   Cover:
   - **AC2:** `Tasks` returns one row with `Name: "Show Fixture Task"`, `Status: "in_progress"`, `Phase: "execution"`, `Assignee: "bborbe"`, `ClaudeSessionID: "3f2a1c4e-0000-4000-8000-00000000abcd"`; assert all five fields on the returned `TaskDetail`.
   - **AC4(a):** a warm-source read performs **0** page calls; a row absent from the source (`tasks` empty, `pageContent` carrying `status`/`phase`/`assignee`/`claude_session_id`) performs exactly **1** page call and returns the page-derived detail.
   - **AC4(c):** with an empty source, a page file written to a temp dir but absent from the source, and a `Page` double returning `ErrNotFound`, the read returns `ErrNotFound`. (The test file may import `os`/`path/filepath`; only the non-test package is dependency-checked.) This proves there is no disk fallback.
   - A name containing `/` or `\` returns `ErrNotFound` with 0 page calls.
   - A non-not-found `Page` error is returned unchanged (`errors.Is(err, ErrNotFound)` is false).
   - `slugify("A Flag Starts the Work It Names") == "a-flag-starts-the-work-it-names"`.

7. **Self-check before finishing.** Re-run the verification below and confirm it passes; walk each numbered requirement against the change.

</requirements>

<constraints>

- The HTTP surface does not change: no route added, removed or re-shaped, and no status code changes.
- No vault-api endpoint is added.
- `pkg/mutations` call sites are not edited in this prompt.
- `showByName`'s contract holds: exact-name match with the existing slug fallback, and `found=false, nil` on a missing row.
- `pageerr.ErrNotFound` stays the only not-found sentinel the route layer classifies; this package returns its own `ErrNotFound`, and the wiring prompt maps it.
- The source cache's polling set and its 8-hour completed lookback are unchanged.
- The implementation lives in its own leaf package `pkg/vaultapiread`, which imports neither vault-cli's storage nor a filesystem package.
- Go error wrapping: this one package uses stdlib `errors` only (see requirement 2); the repository's `github.com/bborbe/errors` convention is applied by the factory wrapper later.
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.

</constraints>

<verification>

```bash
make precommit
go test ./pkg/vaultapiread/... -v
test -z "$(go list -deps ./pkg/vaultapiread | grep -E 'github.com/bborbe/vault-cli/pkg/storage|^os$|^io/fs$')"
```

`make precommit` — format, vet and `go test -race ./...` must pass. The `go test` runs the new specs. The `test -z` asserts the leaf package reaches neither vault-cli's storage nor a filesystem package (the empty string passes; any matching line fails). No `git` command runs in the container (`hideGit: true`).

</verification>
