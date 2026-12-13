---
status: draft
spec: [046-show-through-vault-api]
created: "2026-12-12T18:00:00Z"
branch: dark-factory/show-through-vault-api
---

# Task read over the vault-api client: cache-first, page fallback

<summary>

- The board's single-task read is served from the in-memory vault-api cache first.
- A task the cache already holds is answered with no network request at all.
- A task the cache does not hold falls back to one by-name page request and still answers.
- A task that does not exist reports the board's own not-found sentinel.
- The read never opens a local vault file; it cannot reach the filesystem.
- The new read package depends on neither vault-cli's storage nor a filesystem package, and a build check proves it.
- The task detail still carries the five fields every caller reads: name, status, phase, assignee and Claude session id.
- Existing routes, status codes and response bodies are untouched.

</summary>

<objective>

Create the leaf package `pkg/vaultapiread` with a cache-first, page-fallback task read that returns the five fields every consumer reads. It is the first half of replacing the vault-cli task show operation; the goal/topic read and the factory wiring follow in later prompts.

</objective>

<context>

Read `specs/in-progress/046-show-through-vault-api.md` if it is present on your branch. Its "Settled open questions" Q1–Q3 are the rationale; the requirements below are self-contained.

Read these existing files before writing anything — do not write a signature from memory:

- `pkg/vaultapi/source.go` — the warm in-memory cache. Verified methods: `func (s *Source) Tasks(vaultName string) []Task`, `func (s *Source) Goals(vaultName string) []Goal`, `func (s *Source) Topics(vaultName string) []Topic`, `func (s *Source) Client() Client`. `NewSource` sets `completedLookback: 8 * time.Hour`; `polledOpenStatuses = []string{"todo", "next", "in_progress", "hold", "backlog"}` — that gap is why a row can be absent from the cache and need the page fallback.
- `pkg/vaultapi/client.go` — verified shapes:
  - `type Task struct { ID, Title, Path, Status, Phase, Assignee string; Vault string; ClaudeSessionID *string; ... }`
  - `type Page struct { Vault, Path, Name, Content string; Links map[string]string; Embeds map[string]string }` — `Content` is the whole file bytes, frontmatter block included.
  - `func (c *client) Page(ctx context.Context, vaultName string, pagePath string) (*Page, error)` on the `Client` interface.
  - `type NotFoundError struct{ Message string }` — a value type; classify with `stderrors.As(err, &nf)` where `nf vaultapi.NotFoundError`.
- `pkg/vaultapi/slug.go` — the `slugify` algorithm to reimplement (the package cannot import `pkg/vaultapi`; see requirement 2). Copy the algorithm verbatim, including `strings.ToLower`, the alphanumeric run rule, the collapse-to-one-hyphen rule, and `strings.TrimSuffix(..., "-")`.
- `pkg/mutations/mutations.go` — `showByName` (the exact-name match with the slug fallback and the `found=false, nil` miss contract) and the `strings.ContainsAny(id, `/\`)` folder-escape guard. This package reproduces that contract for the task read.
- `pkg/factory/ops_test.go` — the `frontmatterValue` helper shows the frontmatter shape the fixtures use: the first `---` fence, then `key: value` lines, then the closing fence. Mirror that parse, but do not import the factory test package.

Docs to follow (in-container paths):
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-package-layout-guide.md`

</context>

<requirements>

1. **Create the package `pkg/vaultapiread`** (new directory). Add the repository's standard BSD copyright header to every file.

2. **Import constraint (load-bearing — the verification fails if broken).** The package's non-test files may import only `context`, stdlib `errors` (aliased `stderrors`), and `strings`. They must NOT import:
   - `github.com/bborbe/vault-cli/...` (its `ops`/`storage` packages pull `os`),
   - `github.com/bborbe/vault-ui/pkg/vaultapi` (its `storage.go` imports `vault-cli/pkg/storage` and `slug.go` imports `os`),
   - `github.com/bborbe/vault-ui/pkg/pageerr` (imports `vault-cli/pkg/storage`),
   - `github.com/bborbe/errors` (transitively imports `os`),
   - `os`, `io/fs`, `path/filepath`.
   Use stdlib `errors` for the sentinel. Return a reader error unchanged for non-not-found failures; the factory adapter (later prompt) adds `bborbe/errors` context. `go list -deps ./pkg/vaultapiread | grep -E 'github.com/bborbe/vault-cli/pkg/storage|^os$|^io/fs$'` must return nothing (verified: `context`, `strings` and stdlib `errors` do not pull `os` or `io/fs`). Test files may import `os`/`path/filepath`; only the non-test build is checked.

3. **Shared types** in `pkg/vaultapiread/reader.go`:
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

   // Page is one by-name page read: the page identity plus its raw file bytes.
   type Page struct {
       Vault   string
       Path    string
       Name    string
       Content string
   }

   // Reader is the warm cache plus the by-name page fallback.
   type Reader interface {
       Tasks(vaultName string) []Row
       Goals(vaultName string) []Row
       Topics(vaultName string) []Row
       Page(ctx context.Context, vaultName string, pagePath string) (*Page, error)
   }
   ```
   `Goals`/`Topics` are declared now because the goal/topic read in the next prompt uses the same interface; the factory adapter implements all four.

4. **Two unexported helpers** in `pkg/vaultapiread/parse.go`:
   - `func parseFrontmatter(content string) map[string]string` — if `content` does not begin with `"---\n"`, return an empty map; otherwise take the text up to the next line that is exactly `"---"` (trim trailing spaces/CR); for each remaining line split on the first `":"`, trim spaces around key and value, and trim surrounding `"` and `'` from the value. Keep the last value for a repeated key.
   - `func slugify(title string) string` — copy the algorithm from `pkg/vaultapi/slug.go` verbatim:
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

5. **The task read** in `pkg/vaultapiread/task.go`:
   ```go
   type TaskShow struct {
       reader    Reader
       vaultName string
       tasksDir  string
   }

   func NewTaskShow(reader Reader, vaultName, tasksDir string) *TaskShow

   type TaskDetail struct {
       Name            string
       Status          string
       Phase           string
       Assignee        string
       ClaudeSessionID string
   }

   func (s *TaskShow) Execute(ctx context.Context, name string) (TaskDetail, error)
   ```
   `Execute` sequence (keep the page-call counts exact):
   a. If `name == ""` or `name` contains `/` or `\`, return `TaskDetail{}, ErrNotFound` with **no** page request. This preserves the folder-escape guard.
   b. Scan `s.reader.Tasks(s.vaultName)`; on the first row where `row.Name == name || slugify(row.Name) == name`, return
      `TaskDetail{Name: row.Name, Status: row.Status, Phase: row.Phase, Assignee: row.Assignee, ClaudeSessionID: row.ClaudeSessionID}, nil`.
      This is the cache hit: **zero** page calls.
   c. Otherwise call `s.reader.Page(ctx, s.vaultName, s.tasksDir+"/"+name+".md")`. Build the path with plain string concatenation — do not use `path/filepath`.
      - If `stderrors.Is(err, ErrNotFound)`, return `TaskDetail{}, ErrNotFound`.
      - Any other error: return `TaskDetail{}, err` unchanged.
   d. Parse `page.Content` with `parseFrontmatter`. Return `TaskDetail{Name: resultName, Status: fields["status"], Phase: fields["phase"], Assignee: fields["assignee"], ClaudeSessionID: fields["claude_session_id"]}, nil` where `resultName` is `page.Name` when non-empty, else `name`.

6. **Tests** in `pkg/vaultapiread/task_test.go` (`package vaultapiread`, plain `func Test...`, no Ginkgo). Add a `fakeReader` double that records page calls:
   ```go
   type fakeReader struct {
       tasks       []Row
       goals       []Row
       topics      []Row
       page        *Page
       pageErr     error
       pageCalls   int
       lastPath    string
   }
   func (f *fakeReader) Tasks(string) []Row { return f.tasks }
   func (f *fakeReader) Goals(string) []Row { return f.goals }
   func (f *fakeReader) Topics(string) []Row { return f.topics }
   func (f *fakeReader) Page(_ context.Context, _, p string) (*Page, error) {
       f.pageCalls++
       f.lastPath = p
       return f.page, f.pageErr
   }
   ```
   Cover:
   - **AC2:** `Tasks` returns one row with `Name: "Show Fixture Task"`, `Status: "in_progress"`, `Phase: "execution"`, `Assignee: "bborbe"`, `ClaudeSessionID: "3f2a1c4e-0000-4000-8000-00000000abcd"`; assert all five fields on the returned `TaskDetail` and assert `pageCalls == 0`.
   - **AC4(a):** a warm-source read performs **0** page calls; a row absent from the source (`tasks` empty, `page` carrying `status`/`phase`/`assignee`/`claude_session_id` frontmatter) performs exactly **1** page call and returns the page-derived detail.
   - **AC4(c):** with an empty source and a page file written to a temp dir (absent from the source) and `Page` returning `ErrNotFound`, the read returns `ErrNotFound` (`stderrors.Is(err, ErrNotFound)` true). This proves there is no disk fallback.
   - A name containing `/` or `\` returns `ErrNotFound` with 0 page calls.
   - A non-not-found `Page` error is returned unchanged (`stderrors.Is(err, ErrNotFound)` false).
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
- Go error wrapping: this package uses stdlib `errors` only (requirement 2); the repository's `github.com/bborbe/errors` convention is applied by the factory wrapper later.
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.

</constraints>

<verification>

```bash
export PATH=/usr/local/go/bin:$PATH
make precommit
go test ./pkg/vaultapiread/... -v
test -z "$(go list -deps ./pkg/vaultapiread | grep -E 'github.com/bborbe/vault-cli/pkg/storage|^os$|^io/fs$')"
```

All commands must exit 0. `make precommit` runs format, vet, the Go tests and the frontend checks; it may build the frontend on a clean checkout (`npm ci`), which is expected. The `test -z` asserts the leaf package reaches neither vault-cli's storage nor a filesystem package (the empty string passes; any matching line fails). No `git` command runs here (`hideGit: true`).

</verification>
