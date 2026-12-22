---
spec: ["046-show-through-vault-api"]
status: draft
created: "2026-12-22T16:00:00Z"
---

# Serve the single-goal and single-topic reads from vault-api

<summary>
- Goal and topic single-row reads come from vault-api instead of a local file read.
- A read returns the row's name, vault and full frontmatter map, including `claude_session_id` and `claude_session_started`.
- A route that addresses a goal or topic by slug resolves the slug against the in-memory vault-api source before the read.
- A missing row reports the board's own not-found sentinel, so the route layer answers 404.
- A goal or topic lookup for a missing row reports "not found" with no error.
- Existing routes, status codes and response bodies are unchanged.
</summary>

<objective>
Add the single-goal and single-topic reads to `pkg/vaultapiread` over the shared `DocumentReader` / `mapReadError` / `stringFields` helpers from the task-read prompt, returning `ops.EntityShowResult` with the full frontmatter map, and prove a client not-found maps to `pageerr.ErrNotFound` so the route layer answers 404.
</objective>

<context>
Read `docs/dod.md` — this project's configured `validationPrompt`. A worktree carries no `CLAUDE.md`; `docs/` holds the conventions.

Read before writing:
- `pkg/vaultapiread/read.go` and `pkg/vaultapiread/task.go` — the package's `DocumentReader` interface, `mapReadError`, `stringFields`, `stringify`, `deref` and the task read. Prompt 1 establishes them; reuse them, do not duplicate.
- `pkg/vaultapi/document.go` — `DocumentKind` (`DocumentKindGoal`, `DocumentKindTopic`), `EntityDocument` (`Title`, `Frontmatter map[string]any`, `Body`), `DocumentReader.Document(ctx, vaultName, kind, id)`. vault-api parses the page's frontmatter and returns it in `Frontmatter`; this read parses nothing itself.
- `pkg/vaultapi/source.go` — `Source.Goals(vaultName string) []Goal`, `Source.Topics(vaultName string) []Topic`; `Goal` and `Topic` carry `Title` and `Vault`.
- `pkg/vaultapi/slug.go` — `Slugify(title string) string`.
- `pkg/pageerr/pageerr.go` — `pageerr.ErrNotFound`; `Translate` only recognises vault-cli's sentinel and must not be used here.
- `pkg/mutations/mutations.go` — `showByName(ctx, show ops.EntityShowOperation, vault vaultconfig.Vault, id string) (ops.TaskListItem, bool, error)`: rejects an empty id and any id containing `/` or `\`; returns `found=false, nil` on `pageerr.ErrNotFound`; compares `detail.Name` and `vaultapi.Slugify(detail.Name)` to the id; reads `detail.Fields["claude_session_id"]`.
- `pkg/mutations/tasks.go` — `clearFailure(err error, taskID string) error` maps `errors.Is(err, pageerr.ErrNotFound)` to `newHTTPError(404, taskNotFound(taskID))` and every other error to `newHTTPErrorFrom(err)`.
- `pkg/mutations/read_not_found_internal_test.go` — `TestShowEntityMapsClientNotFound` (the AC5 test).
- `pkg/vaultapiread/entity_test.go` — the AC3 test.
- vault-cli (`github.com/bborbe/vault-cli`, pinned in `go.mod`): `pkg/ops/frontmatter_entity.go` declares `EntityShowOperation` (`Execute(ctx context.Context, vaultPath, vaultName, entityName string) (EntityShowResult, error)`) and `EntityShowResult` (`Name`, `FilePath`, `Vault`, `Fields map[string]string`, `FieldOrder []string`, `Content`).
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md` and `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`.

The tree may already carry this change — it is recorded in `CHANGELOG.md` under the released `v0.153.0` section and was later refactored to the typed document endpoint. If `pkg/vaultapiread/entity.go` and the two tests already exist and match these requirements, verify each one and do NOT rewrite working code; implement only what is missing or divergent.

The repo's `.dark-factory.yaml` sets `hideGit: true`, which masks `.git` in this container. Prefix every `go` command with `GOFLAGS=-buildvcs=false`.
</context>

<requirements>
1. `pkg/vaultapiread/entity.go`: implement one shared `entityShow` type serving both goals and topics. Fields: `reader DocumentReader`, `vaultName string`, `folder string`, `kind vaultapi.DocumentKind`, and `lookup func(id string) (title string, ok bool)`.

2. Constructors:
   ```go
   func NewGoalShow(
       reader DocumentReader,
       source *vaultapi.Source,
       vaultName, goalsFolder string,
   ) ops.EntityShowOperation

   func NewTopicShow(
       reader DocumentReader,
       source *vaultapi.Source,
       vaultName, topicsFolder string,
   ) ops.EntityShowOperation
   ```
   - `NewGoalShow` sets `kind: vaultapi.DocumentKindGoal`, `folder: goalsFolder`; `NewTopicShow` sets `kind: vaultapi.DocumentKindTopic`, `folder: topicsFolder`.
   - When `source != nil`, set `lookup` to resolve the route's id against `source.Goals(vaultName)` (goal) / `source.Topics(vaultName)` (topic): return the row's `Title` when `row.Title == id || vaultapi.Slugify(row.Title) == id`, else `("", false)`. When `source == nil` (the cleanup sweep), leave `lookup` nil and treat the id as the page title.

3. `Execute(ctx context.Context, vaultPath, vaultName, entityName string) (ops.EntityShowResult, error)`:
   - Ignore the caller's `vaultPath` and `vaultName`; key the client by the constructor's `vaultName`.
   - If `reader == nil`, return `ops.EntityShowResult{}, errors.Errorf(ctx, "no vault-api page reader configured")`.
   - `title := entityName`; if `lookup != nil` and it resolves, `title = resolved`.
   - Call `doc, err := s.reader.Document(ctx, s.vaultName, s.kind, title)` exactly once. On error return `ops.EntityShowResult{}, mapReadError(ctx, err)` — a `vaultapi.NotFoundError` becomes `pageerr.ErrNotFound`; every other error is wrapped and reaches the route as 500 (covering the vault-api-unreachable and 429 failure modes).
   - `fields := stringFields(doc.Frontmatter)`; `name := doc.Title` (fall back to `title` when empty).
   - Return `ops.EntityShowResult{Name: name, FilePath: s.folder + "/" + name + ".md", Vault: s.vaultName, Fields: fields, FieldOrder: sortedKeys(fields), Content: doc.Body}`.
   - A document whose frontmatter omits a field returns the empty string for that key with no error.

4. Implement `sortedKeys(fields map[string]string) []string` returning the map's keys in ascending order (`sort.Strings`). `FieldOrder` is informational; consumers read the map.

5. `pkg/vaultapiread/entity_test.go` (external package `vaultapiread_test`) — the AC3 test `TestShowEntityCarriesFrontmatterFields`. Drive both `NewGoalShow` and `NewTopicShow` with a `DocumentReader` double returning a document whose frontmatter carries `status: in_progress`, `phase: execution`, `assignee: bborbe`, `claude_session_id: 3f2a1c4e-0000-4000-8000-00000000abcd`, `claude_session_started: 2026-12-12T12:00:00Z`, and assert for each read: `Name`, `Vault`, `Fields["claude_session_id"]`, `Fields["claude_session_started"]`, `Fields["status"]`, `Fields["assignee"]`. Log the fields with `t.Logf` so the output quotes them. A read that hardcodes `claude_session_started` empty must fail this test.

6. Add slug-lookup tests in `pkg/vaultapiread/entity_test.go`:
   - `TestGoalShowResolvesSlugViaSource` — a `*vaultapi.Source` primed with `vaultapi.NewSourceFromData(nil, []vaultapi.Goal{{Title: "Show Fixture Goal", Vault: "v"}}, nil, []string{"v"})`; reading by slug `"show-fixture-goal"` resolves to the title and issues the `Document` request with the title as its id (assert via the double's recorded id argument, e.g. `DocumentArgsForCall(0)`). With `source` nil, the id is passed through unchanged.
   - `TestTopicShowResolvesSlugViaSource` — the same with `vaultapi.NewSourceFromData(nil, nil, []vaultapi.Topic{{Title: "Show Fixture Topic", Vault: "v"}}, []string{"v"})` and slug `"show-fixture-topic"`.

7. `pkg/mutations/read_not_found_internal_test.go` — keep or add `TestShowEntityMapsClientNotFound` (AC5): a reader double returning `vaultapi.NotFoundError{Message: "not found"}` from `Document`; assert (a) `errors.Is(err, pageerr.ErrNotFound)` on the goal read's error, (b) `clearFailure(err, "Missing")` returns an `*HTTPError` with `Status == 404`, and (c) `showByName(ctx, show, vaultconfig.Vault{Name: "vault"}, "Missing")` returns `found == false` and `showErr == nil`. Do not edit production code in `pkg/mutations`.

8. Before finishing, re-run `<verification>` and confirm it passes; walk AC3 and AC5 against the change and name the test that establishes each.
</requirements>

<constraints>
- The HTTP surface does not change: no route added, removed or re-shaped, and no status code changes.
- `pkg/mutations` keeps consuming `ops.EntityShowResult`; do not change its call sites in this prompt.
- `showByName`'s contract holds: exact-name match with the existing slug fallback, and `found=false, nil` on a missing row; its guard rejecting an empty id and any id containing a path separator is preserved.
- `pageerr.ErrNotFound` stays the only not-found sentinel the route layer classifies; map the client's `vaultapi.NotFoundError` to it in the adapter, never through `pageerr.Translate`.
- The implementation lives in `pkg/vaultapiread` and imports neither vault-cli's storage package nor a filesystem package (`os`, `io/fs`). Its DIRECT imports must not include `github.com/bborbe/vault-cli/pkg/storage`, `os`, or `io/fs`.
- The source cache's polling set and its 8-hour completed lookback are unchanged.
- Page paths sent to vault-api are escaped per segment by the existing client, so a crafted name cannot address a different page. No credential is introduced.
- Follow the existing error idiom (`github.com/bborbe/errors`), never `fmt.Errorf`, never a bare `return err`.
- Every exported identifier needs a GoDoc comment starting with its name.
- Do NOT commit — dark-factory handles git.
- Do NOT add a `## Unreleased` CHANGELOG entry: this change is already recorded under the released `v0.153.0` section.
</constraints>

<verification>
Run `GOFLAGS=-buildvcs=false go test ./pkg/vaultapiread/... -run 'ShowEntity|ResolvesSlug' -v` — must exit 0 and its output must quote the goal and topic field maps including `claude_session_started` (AC3).
Run `GOFLAGS=-buildvcs=false go test ./pkg/mutations/... -run 'ShowEntityMapsClientNotFound' -v` — must exit 0 (AC5).
Run `test -z "$(GOFLAGS=-buildvcs=false go list -f '{{range .Imports}}{{.}}{{"\n"}}{{end}}' ./pkg/vaultapiread | grep -E 'github.com/bborbe/vault-cli/pkg/storage|^os$|^io/fs$')"` — must exit 0 with no output.
Run `GOFLAGS=-buildvcs=false go build ./pkg/vaultapiread/...` — must succeed.
</verification>
