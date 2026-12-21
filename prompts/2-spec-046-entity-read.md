---
spec: ["046-show-through-vault-api"]
status: draft
created: "2026-12-21T13:00:00Z"
---

# Serve the single-goal and single-topic reads from vault-api

<summary>
- A goal or topic is read through vault-api instead of the vault file.
- The read returns the entity result shape its consumers already use: name, vault, frontmatter fields, content.
- The frontmatter fields include `claude_session_id` and `claude_session_started`, returned by vault-api's typed document endpoint.
- A slug the route sends is resolved to the page title against the in-memory cache before the document is requested.
- A missing page reports vault-ui's own not-found sentinel; `clearFailure` maps it to 404 and the goal/topic lookup reports the row absent with no error.
- Existing routes and response shapes are unchanged.
</summary>

<objective>
Add (or verify) the single-goal and single-topic reads in `pkg/vaultapiread`, over the shared `DocumentReader` / `mapReadError` / `stringFields` helpers from the task-read prompt. The reads return `ops.EntityShowResult` exactly as vault-cli's goal/topic show operations did, so `pkg/mutations`'s `showByName` consumes them unchanged.
</objective>

<context>
Read these before writing anything.

- `pkg/vaultapiread/read.go` — must already exist (created by the task-read prompt). It defines `DocumentReader`, `mapReadError`, `stringFields`, `stringify`, `deref`. Reuse them; do not duplicate.
- `pkg/vaultapiread/entity.go`, `pkg/vaultapiread/entity_test.go`, `pkg/vaultapiread/mocks/document_reader.go` — the implementation may already exist (see the note below).
- `pkg/vaultapi/document.go` — `DocumentKind` (`DocumentKindGoal`, `DocumentKindTopic`), `EntityDocument` (`Title`, `Frontmatter map[string]any`, `Body`), and `DocumentReader.Document`.
- `pkg/vaultapi/client.go` — `NotFoundError` and the `Goal` / `Topic` row types (`Title`, `Vault`).
- `pkg/vaultapi/source.go` — `Source.Goals(vaultName string) []Goal`, `Source.Topics(vaultName string) []Topic`, `NewSourceFromData(tasks, goals, topics, vaults)`.
- `pkg/vaultapi/slug.go` — `Slugify(title string) string`.
- `pkg/mutations/mutations.go` — `showByName(ctx context.Context, show ops.EntityShowOperation, vault vaultconfig.Vault, id string) (ops.TaskListItem, bool, error)`: rejects an empty id and any id containing `/` or `\`; returns `found=false, nil` on `pageerr.ErrNotFound`; compares `detail.Name` and `vaultapi.Slugify(detail.Name)` to the id; reads `detail.Fields["claude_session_id"]`.
- `pkg/mutations/tasks.go` — `clearFailure(err error, taskID string) error` maps `pageerr.ErrNotFound` to HTTP 404 (`newHTTPError(404, ...)`) and every other error to 500.
- `pkg/mutations/read_not_found_internal_test.go` — the existing `notFoundReader` double and `TestShowEntityMapsClientNotFound`.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md` — the `bborbe/errors` wrapping idiom and sentinel-classification style.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md` — external test packages and internal-package tests for unexported helpers.
- vault-cli (`github.com/bborbe/vault-cli v0.216.1`, pinned in `go.mod`): `pkg/ops/frontmatter_entity.go` declares `EntityShowOperation` (`Execute(ctx, vaultPath, vaultName, entityName string) (EntityShowResult, error)`) and `EntityShowResult` (`Name`, `FilePath`, `Vault` string; `Fields map[string]string`; `FieldOrder []string`; `Content string`).

The branch may already carry this change — it is recorded in `CHANGELOG.md` under the released `v0.153.0` section. If `pkg/vaultapiread/entity.go` and its tests already exist and match these requirements, verify each one against the code and do NOT rewrite working code; implement only what is missing or divergent.

The repo's `.dark-factory.yaml` sets `hideGit: true`, which masks `.git` in this container. Prefix every `go` command with `GOFLAGS=-buildvcs=false` (as the verification commands do) so VCS stamping does not fail.
</context>

<requirements>
1. Create `pkg/vaultapiread/entity.go` (package `vaultapiread`) with an unexported `entityShow` struct holding `reader DocumentReader`, `vaultName string`, `folder string`, `kind vaultapi.DocumentKind`, and `lookup func(id string) (title string, ok bool)`.

2. Implement the two constructors:
   ```go
   // NewGoalShow returns the single-goal read, served from the vault-api goal
   // document endpoint.
   func NewGoalShow(
       reader DocumentReader,
       source *vaultapi.Source,
       vaultName, goalsFolder string,
   ) ops.EntityShowOperation

   // NewTopicShow returns the single-topic read on the same terms as NewGoalShow.
   func NewTopicShow(
       reader DocumentReader,
       source *vaultapi.Source,
       vaultName, topicsFolder string,
   ) ops.EntityShowOperation
   ```
   Set `folder` to the goals/topics folder and `kind` to `vaultapi.DocumentKindGoal` / `vaultapi.DocumentKindTopic`. When `source != nil`, set `lookup` to resolve an id against the cache: for goals iterate `source.Goals(vaultName)` and for topics iterate `source.Topics(vaultName)`, matching `item.Title == id || vaultapi.Slugify(item.Title) == id` and returning `(item.Title, true)`; otherwise `("", false)`. When `source == nil` leave `lookup` nil (the caller addresses by title).

3. Implement `entityShow.Execute(ctx context.Context, vaultPath, vaultName, entityName string) (ops.EntityShowResult, error)`:
   - `vaultPath`/`vaultName` are ignored; the read is keyed by the constructor's vault-api identity.
   - If `s.reader == nil` return `ops.EntityShowResult{}, errors.Errorf(ctx, "no vault-api page reader configured")`.
   - Resolve the title: start with `title := entityName`; if `s.lookup != nil` and it resolves, use the resolved title.
   - Exactly one `s.reader.Document(ctx, s.vaultName, s.kind, title)`. On error return `ops.EntityShowResult{}, mapReadError(ctx, err)` (this maps a client not-found to `pageerr.ErrNotFound` and wraps every other error, covering the vault-api-unreachable and 429 failure modes).
   - Parse `fields := stringFields(doc.Frontmatter)`; `name := doc.Title`, falling back to `title` when `doc.Title` is empty; return `ops.EntityShowResult{Name: name, FilePath: s.folder + "/" + name + ".md", Vault: s.vaultName, Fields: fields, FieldOrder: sortedKeys(fields), Content: doc.Body}`.
   The typed document endpoint carries `claude_session_id` and `claude_session_started` in its frontmatter map, so both are present here. An adapter that hardcodes `claude_session_started` empty fails AC3.

4. Implement `sortedKeys(fields map[string]string) []string` returning the keys in ascending order (use `sort.Strings`).

5. Add `pkg/vaultapiread/entity_test.go` (external package `vaultapiread_test`) reusing the `newDocReader` helper from the task-read test. Drive both `NewGoalShow` and `NewTopicShow` against a document whose frontmatter carries `claude_session_id: 3f2a1c4e-0000-4000-8000-00000000abcd` and `claude_session_started: 2026-12-12T12:00:00Z`, plus `status`, `phase`, `assignee`. Assert (AC3, `TestShowEntityCarriesFrontmatterFields`):
   - `Name` and `Vault` match the document;
   - `Fields["claude_session_id"]` and `Fields["claude_session_started"]` are non-empty and correct (`claude_session_started` MUST be present — an adapter that hardcodes it empty fails);
   - `Fields["status"]` and `Fields["assignee"]` match the document.
   Log the field map with `t.Logf` so the output quotes it.
   Add two further cases:
   - **Slug lookup**: a `vaultapi.Source` primed with a goal `Title: "A Flag Starts the Work It Names"`, `Vault: "private-personal"` (e.g. `vaultapi.NewSourceFromData(nil, []vaultapi.Goal{...}, nil, []string{"private-personal"})`); reading id `"a-flag-starts-the-work-it-names"` requests `Document` for the title and returns `Name == "A Flag Starts the Work It Names"`. Mirror with a topic.
   - **Nil source**: with `source == nil`, the id is passed straight to `Document` (address by title).

6. Extend `pkg/mutations/read_not_found_internal_test.go` (`package mutations`, `TestShowEntityMapsClientNotFound`) to prove AC5 for BOTH goal and topic. `notFoundReader` returns `vaultapi.NotFoundError` from both `Page` and `Document`. For each of `show := vaultapiread.NewGoalShow(notFoundReader{}, nil, "vault", "Goals")` and `topicShow := vaultapiread.NewTopicShow(notFoundReader{}, nil, "vault", "Topics")`, assert:
   - `errors.Is(err, pageerr.ErrNotFound)` on the `Execute` error;
   - `clearFailure(err, "Missing")` is an `*HTTPError` with `Status == 404`;
   - `showByName(ctx, show, vaultconfig.Vault{Name: "vault"}, "Missing")` returns `found=false, nil` (and the same for `topicShow`).
   If the file currently covers only the goal leg, verify it and add the missing topic leg rather than duplicating.

7. Before finishing, re-run `<verification>` and confirm it passes; walk AC3 and AC5 against the change and name the test that establishes each.
</requirements>

<constraints>
- The HTTP surface does not change: no route added, removed or re-shaped, and no status code changes.
- `pkg/mutations` keeps consuming `ops.EntityShowResult`; do not change its call sites in this prompt.
- The implementation lives in `pkg/vaultapiread` and imports neither vault-cli's storage package nor a filesystem package (`os`, `io/fs`). Its DIRECT imports must not include `github.com/bborbe/vault-cli/pkg/storage`, `os`, or `io/fs`.
- `showByName`'s contract holds: exact-name match with the existing slug fallback, and `found=false, nil` on a missing row; it continues to reject an empty id and any id containing a path separator.
- `pageerr.ErrNotFound` stays the only not-found sentinel the route layer classifies.
- The vault-api client escapes the entity id per segment (`url.PathEscape` in `documentPath`), so a crafted name cannot address a different page.
- The source cache's polling set and its 8-hour completed lookback are unchanged.
- Follow the existing error idiom (`github.com/bborbe/errors`), never `fmt.Errorf`, never a bare `return err`.
- Every exported identifier needs a GoDoc comment starting with its name.
- Do NOT commit — dark-factory handles git.
- Do NOT add a `## Unreleased` CHANGELOG entry for this change: it is already recorded under the released `v0.153.0` section.
</constraints>

<verification>
Run `make dist` — ensures `frontend/dist/index.html` exists (the root package embeds it; a fresh worktree carries only `.gitkeep`); must exit 0.
Run `GOFLAGS=-buildvcs=false go test ./pkg/vaultapiread/... -run 'ShowEntity' -v` — must exit 0 and its output must quote the goal and topic field maps including a non-empty `claude_session_started`.
Run `GOFLAGS=-buildvcs=false go test ./pkg/mutations/... -run 'ShowEntityMapsClientNotFound' -v` — must exit 0.
Run `imports=$(GOFLAGS=-buildvcs=false go list -f '{{range .Imports}}{{.}}{{"\n"}}{{end}}' ./pkg/vaultapiread) && test -z "$(printf '%s\n' "$imports" | grep -E 'github.com/bborbe/vault-cli/pkg/storage|^os$|^io/fs$')"` — must exit 0 with no output.
Run `GOFLAGS=-buildvcs=false go build ./pkg/vaultapiread/...` — must succeed.
</verification>
