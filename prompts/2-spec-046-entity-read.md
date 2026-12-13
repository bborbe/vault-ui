---
status: draft
spec: [046-show-through-vault-api]
created: "2026-12-12T18:05:00Z"
branch: dark-factory/show-through-vault-api
---

# Goal and topic read over the vault-api client: entity result, frontmatter fields

<summary>

- A goal or topic read by name is served by one by-name vault-api page request.
- The read returns the row's name, its vault and every frontmatter field the page carries.
- Both the session id and the session-started marker are parsed out of the page bytes; the marker is never hardcoded empty.
- A slug addresses the same row the title does, resolved from the in-memory cache without touching disk.
- A missing row reports the board's own not-found sentinel.
- The read package still has no filesystem or vault-cli-storage dependency.
- Existing goal and topic routes answer exactly as before.

</summary>

<objective>

Add the goal/topic entity read to `pkg/vaultapiread` (created by the previous prompt), returning name, vault and the parsed frontmatter fields the consumers read, with tests proving the five consumed fields (including `claude_session_started`) and the not-found path. This is the second half of replacing the vault-cli show operations; the factory wiring follows.

</objective>

<context>

Read `specs/in-progress/046-show-through-vault-api.md` if present. Its Settled open question Q1 is the rationale: the page read returns the raw file bytes, so the adapter parses the frontmatter out of that content and sets both `claude_session_id` and `claude_session_started`.

Read the package created by the previous prompt before writing anything:
- `pkg/vaultapiread/reader.go` — `ErrNotFound`, `Row`, `Page`, `Reader` (`Tasks`/`Goals`/`Topics`/`Page`).
- `pkg/vaultapiread/task.go` — `TaskShow`, the cache-first/page-fallback shape to mirror.
- `pkg/vaultapiread/parse.go` — `parseFrontmatter`, `slugify`.

Read these consumers to see exactly which fields the result must carry — do not guess:
- `pkg/factory/cleanup.go` — `ShowTopic` reads `detail.Fields["status"]`, `detail.Fields["assignee"]`, `detail.Fields["claude_session_id"]`, `detail.Fields["claude_session_started"]`; `ShowTask` reads the `ops.TaskDetail` fields (a later prompt).
- `pkg/mutations/topics.go` — `TakeOverTopic` reads `show.Fields["claude_session_started"]` from `set.TopicShow.Execute`.
- `pkg/mutations/mutations.go` — `showByName` uses `detail.Name` (with the `vaultapi.Slugify(detail.Name) == id` fallback), `detail.Vault`, and `detail.Fields["claude_session_id"]`.
- vault-cli `ops.EntityShowResult` (module `github.com/bborbe/vault-cli@v0.211.0/pkg/ops/frontmatter_entity.go`): `type EntityShowResult struct { Name, FilePath, Vault string; Fields map[string]string; FieldOrder []string; Content string }` and `type EntityShowOperation interface { Execute(ctx, vaultPath, vaultName, entityName string) (EntityShowResult, error) }`. This package returns its own `EntityResult`; the factory adapter (later prompt) maps it onto this shape.

Docs to follow (in-container paths):
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-package-layout-guide.md`

</context>

<requirements>

1. **Add `pkg/vaultapiread/entity.go`** to the existing package. Keep the import constraint from the previous prompt: non-test files import only `context`, stdlib `errors` (aliased `stderrors`) and `strings`.

2. **The entity read.** Define:
   ```go
   type EntityShow struct {
       reader    Reader
       vaultName string
       dir       string
       rows      func(vaultName string) []Row
   }

   func NewGoalShow(reader Reader, vaultName, goalsDir string) *EntityShow {
       return &EntityShow{reader: reader, vaultName: vaultName, dir: goalsDir,
           rows: func(v string) []Row { return reader.Goals(v) }}
   }

   func NewTopicShow(reader Reader, vaultName, topicsDir string) *EntityShow {
       return &EntityShow{reader: reader, vaultName: vaultName, dir: topicsDir,
           rows: func(v string) []Row { return reader.Topics(v) }}
   }

   type EntityResult struct {
       Name   string
       Vault  string
       Fields map[string]string
   }

   func (s *EntityShow) Execute(ctx context.Context, name string) (EntityResult, error)
   ```
   `Execute` sequence:
   a. If `name == ""` or `name` contains `/` or `\`, return `EntityResult{}, ErrNotFound` with **no** page request (the folder-escape guard).
   b. Resolve the page path and the display title from the cache: scan `s.rows(s.vaultName)` for the first row where `row.Name == name || slugify(row.Name) == name`. If found, set `resolvedName = row.Name` and, when `row.Path != ""`, set `pagePath = row.Path`. Start with `resolvedName = name` and `pagePath = s.dir + "/" + name + ".md"` so an absent row still resolves by exact name.
   c. Call `s.reader.Page(ctx, s.vaultName, pagePath)`. If `stderrors.Is(err, ErrNotFound)`, return `EntityResult{}, ErrNotFound`. Any other error: return `EntityResult{}, err` unchanged.
   d. `fields := parseFrontmatter(page.Content)`. Return
      `EntityResult{Name: resultName, Vault: resultVault, Fields: fields}, nil`
      where `resultName` is `page.Name` when non-empty, else `resolvedName`, and `resultVault` is `page.Vault` when non-empty, else `s.vaultName`.
   The page is always read: the cache is used only to turn a slug into the page path and the title. `claude_session_started` lives only in the page bytes, so a cache-only result would drop it.

3. **Tests** in `pkg/vaultapiread/entity_test.go` (`package vaultapiread`, plain `func Test...`, reusing the `fakeReader` from the task test or a local copy). Cover:
   - **AC3 — the five consumed fields, both reads.** A `fakeReader` whose `goals` and `topics` each carry one row (`Name: "Some Goal"` / `"Some Topic"`, `Vault: "private-personal"`, `Path: "Goals/Some Goal.md"` / `"23 Topics/Some Topic.md"`) and whose `page.Content` frontmatter carries `status: in_progress`, `assignee: bborbe`, `claude_session_id: 3f2a1c4e-0000-4000-8000-00000000abcd`, `claude_session_started: 2026-12-12T12:00:00Z`. Drive `NewGoalShow(...).Execute` and `NewTopicShow(...).Execute` against that same double and assert, for both: `Name`, `Vault`, `Fields["claude_session_id"]`, `Fields["claude_session_started"]` (non-empty — an adapter that hardcodes it empty fails here), `Fields["status"] == "in_progress"`, `Fields["assignee"] == "bborbe"`.
   - **Slug fallback:** a row titled `"Some Goal"` with `Path: "Goals/Some Goal.md"`, read by `name = "some-goal"`, pages `Goals/Some Goal.md` and returns `Name == "Some Goal"`.
   - **Not-found (AC5, leaf level):** `Page` returns `ErrNotFound`; assert `stderrors.Is(err, ErrNotFound)` and that `pageCalls == 1`.
   - **Guard:** a name containing `/` or `\` returns `ErrNotFound` with 0 page calls.
   - **Non-not-found error unchanged:** `Page` returns a plain error; assert it is returned unchanged (`stderrors.Is(err, ErrNotFound)` false).

4. **Self-check before finishing.** Re-run the verification below and confirm it passes; walk each numbered requirement against the change.

</requirements>

<constraints>

- The HTTP surface does not change: no route added, removed or re-shaped, and no status code changes.
- No vault-api endpoint is added.
- `pkg/mutations` call sites are not edited in this prompt.
- `showByName`'s contract holds: exact-name match with the existing slug fallback, and `found=false, nil` on a missing row. This read preserves it by resolving the slug through the cache before the page request.
- `pageerr.ErrNotFound` stays the only not-found sentinel the route layer classifies; this package returns its own `ErrNotFound`, and the wiring prompt maps it.
- The source cache's polling set and its 8-hour completed lookback are unchanged.
- The implementation stays in the leaf package `pkg/vaultapiread`, which imports neither vault-cli's storage nor a filesystem package.
- Go error wrapping: this package uses stdlib `errors` only; the repository's `github.com/bborbe/errors` convention is applied by the factory wrapper later.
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

All commands must exit 0. `make precommit` runs format, vet, the Go tests and the frontend checks; a frontend build on a clean checkout (`npm ci`) is expected. The `test -z` asserts the leaf package still reaches neither vault-cli's storage nor a filesystem package. No `git` command runs here (`hideGit: true`).

</verification>
