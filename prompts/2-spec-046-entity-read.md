---
spec: ["046-show-through-vault-api"]
status: draft
created: "2026-12-12T14:51:00Z"
---

# Goal and topic read over the vault-api page, with the session-started marker

<summary>

- The board's single-goal read is served from the vault-api page.
- The board's single-topic read is served from the same page read.
- Both return the name, vault and every frontmatter field the routes read.
- The session-started marker is carried, so an in-flight launch is not mistaken for a resume.
- A slug-addressed id is resolved to the page through the in-memory cache.
- A missing goal or topic reports the board's own not-found sentinel.
- The read still never reads the local filesystem.

</summary>

<objective>

Add `EntityShow` to `pkg/vaultapiread` for goals and topics over the same `Reader` introduced in prompt 1, returning name, vault, frontmatter fields (including `claude_session_started`) and the raw content, and mapping a missing page to the package's `ErrNotFound`.

</objective>

<context>

Read these before writing anything. If `specs/in-progress/046-show-through-vault-api.md` exists on your branch, read it too — the requirements below are self-contained.

- `pkg/vaultapiread/task.go` (created by prompt 1) — reuse its `Row`, `Reader`, `ErrNotFound`, `parseFrontmatter` and `slugify`; do not duplicate them.
- `pkg/vaultapi/client.go` — verified:
  - `type Page struct { Vault, Path, Name, Content string; ... }` — `Content` is the whole file bytes, frontmatter block included (this is settled open question Q1).
  - `type Goal struct { Title, Path, Status, Phase, Assignee, Vault string; ClaudeSessionID *string; ... }`
  - `type Topic struct { Title, Path, Status, Phase, Assignee, Vault string; ClaudeSessionID *string; ... }`
  - `Page(ctx context.Context, vaultName string, pagePath string) (*Page, error)`; a 404 is a `vaultapi.NotFoundError` value.
- `pkg/mutations/mutations.go` — `showByName` reads `detail.Name`, `detail.Vault` and `detail.Fields["claude_session_id"]`, and compares `detail.Name` (or its slug) to the id. The adapter must preserve that contract.
- `pkg/mutations/topics.go` (the `TakeOverTopic` path) and `pkg/factory/cleanup.go` (`ShowTopic`) — the two named consumers of `Fields["claude_session_started"]`.
- `pkg/factory/show_adapter.go` — the target interface, `ops.EntityShowOperation` and `ops.EntityShowResult`, verified from `vault-cli@v0.211.0` (`pkg/ops/frontmatter_entity.go`):
  ```go
  type EntityShowOperation interface {
      Execute(ctx context.Context, vaultPath, vaultName, entityName string) (EntityShowResult, error)
  }
  type EntityShowResult struct {
      Name       string
      FilePath   string
      Vault      string
      Fields     map[string]string
      FieldOrder []string
      Content    string
  }
  ```
- Coding plugin guides (in-container paths):
  - `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`

</context>

<requirements>

1. **Add `pkg/vaultapiread/entity.go`** in the existing package. Keep the same import constraint as prompt 1: non-test files may import only `context`, `errors` (stdlib, aliased `stderrors`) and `strings`. Do not import `pkg/vaultapi`, `pkg/pageerr`, `github.com/bborbe/errors`, `os`, `io/fs` or `path/filepath`.

2. **Add the result type and the read**:
   ```go
   // EntityResult is one goal or topic's detail.
   type EntityResult struct {
       Name    string
       Vault   string
       Path    string
       Fields  map[string]string
       Content string
   }

   type EntityShow struct {
       reader    Reader
       vaultName string
       dir       string
       rows      func(Reader, string) []Row
   }

   func NewGoalShow(reader Reader, vaultName, goalsDir string) *EntityShow {
       return &EntityShow{
           reader: reader, vaultName: vaultName, dir: goalsDir,
           rows: func(r Reader, v string) []Row { return r.Goals(v) },
       }
   }

   func NewTopicShow(reader Reader, vaultName, topicsDir string) *EntityShow {
       return &EntityShow{
           reader: reader, vaultName: vaultName, dir: topicsDir,
           rows: func(r Reader, v string) []Row { return r.Topics(v) },
       }
   }

   func (s *EntityShow) Execute(ctx context.Context, name string) (EntityResult, error)
   ```

3. **`Execute` sequence** (the contract):
   a. If `name == ""` or `name` contains `/` or `\`, return `EntityResult{}, ErrNotFound` with no page request.
   b. Resolve the page path: scan `s.rows(s.reader, s.vaultName)`. On the first row where `row.Name == name || slugify(row.Name) == name`, use `pagePath = row.Path`, `resolvedName = row.Name`, `resolvedVault = row.Vault`. Otherwise use `pagePath = s.dir+"/"+name+".md"`, `resolvedName = name`, `resolvedVault = s.vaultName`. (The source lookup is what resolves a slug id — the board addresses a goal by its slug while the file is named by its title.)
   c. `content, err := s.reader.Page(ctx, s.vaultName, pagePath)`. If `stderrors.Is(err, ErrNotFound)`, return `EntityResult{}, ErrNotFound`; any other error is returned unchanged.
   d. `fields := parseFrontmatter(content)`. Return `EntityResult{Name: resolvedName, Vault: resolvedVault, Path: pagePath, Fields: fields, Content: content}, nil`. The parser fills `status`, `assignee`, `claude_session_id` and `claude_session_started` exactly when the page carries them — do not hardcode or drop `claude_session_started`.

4. **Tests** in `pkg/vaultapiread/entity_test.go` (`package vaultapiread`, plain `func Test...`). Reuse the `fakeReader` pattern from prompt 1 (add `goals`/`topics` fields and the page-call counter if not already present). Cover:
   - **AC3:** a `Reader` double whose page content carries
     `claude_session_id: 3f2a1c4e-0000-4000-8000-00000000abcd`,
     `claude_session_started: 2026-12-12T12:00:00Z`,
     `status: in_progress`, and `assignee: bborbe`. Drive both `NewGoalShow` and `NewTopicShow`; assert on the returned `EntityResult`: `Name`, `Vault`, `Fields["claude_session_id"]`, `Fields["claude_session_started"]`, `Fields["status"]`, `Fields["assignee"]`. Assert the exact `claude_session_started` value from the page — an adapter that hardcodes it empty fails this assertion.
   - **Slug resolution:** the source (`Goals`) returns one row `Name: "Some Goal"`, `Path: "24 Goals/Some Goal.md"`; call `Execute(ctx, "some-goal")`; assert the page double was called with `"24 Goals/Some Goal.md"` and the result's `Name` is `"Some Goal"`.
   - **Fallback path:** an empty source uses `dir + "/" + name + ".md"` as the page path.
   - **AC5 (leaf):** a page double returning `ErrNotFound` yields `errors.Is(err, ErrNotFound)`; a name containing `/` or `\` returns `ErrNotFound` with 0 page calls.

5. **Self-check before finishing.** Re-run the verification below and confirm it passes; walk each numbered requirement against the change.

</requirements>

<constraints>

- The HTTP surface does not change: no route added, removed or re-shaped, and no status code changes.
- No vault-api endpoint is added.
- `pkg/mutations` and `pkg/factory` call sites are not edited in this prompt; the wiring prompt connects the read.
- `claude_session_started` is load-bearing: an empty marker routes an in-flight launch down the resume branch and leaves the marker on disk. The read must carry the page's value, never a hardcoded empty string.
- `showByName`'s contract holds: exact-name match with the existing slug fallback, and `found=false, nil` on a missing row.
- `pageerr.ErrNotFound` stays the only not-found sentinel the route layer classifies; this package returns its own `ErrNotFound`, and the wiring prompt maps it.
- The source cache's polling set and its 8-hour completed lookback are unchanged.
- The implementation lives in the leaf package `pkg/vaultapiread`, which imports neither vault-cli's storage nor a filesystem package.
- This one package uses stdlib `errors` only; the repository's `github.com/bborbe/errors` convention is applied by the factory wrapper later.
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.

</constraints>

<verification>

```bash
make precommit
go test ./pkg/vaultapiread/... -v
test -z "$(go list -deps ./pkg/vaultapiread | grep -E 'github.com/bborbe/vault-cli/pkg/storage|^os$|^io/fs$')"
```

`make precommit` — format, vet and `go test -race ./...` must pass. The `go test` runs the new specs. The `test -z` asserts the leaf package still reaches neither vault-cli's storage nor a filesystem package. No `git` command runs in the container (`hideGit: true`).

</verification>
