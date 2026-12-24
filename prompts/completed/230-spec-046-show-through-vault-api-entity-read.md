---
status: completed
spec: [046-show-through-vault-api]
summary: Verified the vault-api single-goal/topic reads and tightened AC3's claude_session_started assertion plus added the missing AC5 topic leg.
execution_id: b6a4ddce-4c2a-5250-a700-34855b8a40d4-exec-230-spec-046-show-through-vault-api-entity-read
dark-factory-version: dev
created: "2026-12-24T04:00:00Z"
queued: "2026-12-24T03:32:28Z"
started: "2026-12-24T03:32:32Z"
completed: "2026-12-24T03:38:33Z"
branch: dark-factory/show-through-vault-api
task: b6a4ddce-4c2a-5250-a700-34855b8a40d4
---

# Serve the single-goal and single-topic reads from vault-api

<summary>
- A goal or topic is read through vault-api instead of the vault file inside the board's process.
- The read returns the same entity result its consumers already use: name, vault, frontmatter fields and content.
- The frontmatter fields include the Claude session id and the session start time, both supplied by vault-api's parsed frontmatter.
- A slug the route sends is resolved to the page title against the in-memory cache before the read.
- A missing row reports the board's own not-found sentinel; the clear path maps it to 404 and the goal/topic lookup reports the row absent with no error.
- The path-separator guard on the incoming name is preserved.
- The HTTP routes, status codes and response bodies are unchanged.
</summary>

<objective>
Provide the single-goal and single-topic reads in `pkg/vaultapiread` over the shared `DocumentReader` / `mapReadError` / `stringFields` helpers, returning `ops.EntityShowResult` exactly as vault-cli's goal/topic show operations did, so `pkg/mutations`'s `showByName` and `clearFailure` classify a missing row as 404 unchanged.
</objective>

<context>
Read these before making changes.

- `pkg/vaultapiread/read.go` — the shared helpers: `DocumentReader`, `mapReadError`, `stringFields`, `stringify`, `deref` (from the task-read prompt). Reuse them; do not duplicate.
- `pkg/vaultapiread/entity.go` — `entityShow`, `NewGoalShow`, `NewTopicShow`, `Execute`, `sortedKeys`.
- `pkg/vaultapiread/entity_test.go` — the AC3 test and `assertEntityFields`.
- `pkg/vaultapiread/mocks/document_reader.go` — the counterfeiter `DocumentReader` fake.
- `pkg/vaultapi/document.go` — `DocumentKindGoal`, `DocumentKindTopic`, `EntityDocument`, `DocumentReader`.
- `pkg/vaultapi/source.go` — `Source.Goals(vaultName string) []Goal`, `Source.Topics(vaultName string) []Topic`; both row types carry `Title`, `Vault`, `Path`.
- `pkg/vaultapi/slug.go` — `Slugify(title string) string`.
- `pkg/vaultapi/client.go` — `NotFoundError`.
- `pkg/mutations/mutations.go` — `showByName(ctx context.Context, show ops.EntityShowOperation, vault vaultconfig.Vault, id string) (ops.TaskListItem, bool, error)`: rejects an empty id and any id containing `/` or `\`; returns `found=false, nil` on `pageerr.ErrNotFound`; compares `detail.Name` and `vaultapi.Slugify(detail.Name)` to the id; reads `detail.Fields["claude_session_id"]`.
- `pkg/mutations/tasks.go` — `clearFailure(err error, taskID string) error` maps `pageerr.ErrNotFound` to an `*HTTPError` with `Status == 404` and every other error to 500.
- `pkg/mutations/read_not_found_internal_test.go` — the existing AC5 test (`TestShowEntityMapsClientNotFound`) and its `notFoundReader`.
- vault-cli (`github.com/bborbe/vault-cli` v0.216.1): `ops.EntityShowOperation` (`Execute(ctx context.Context, vaultPath, vaultName, entityName string) (EntityShowResult, error)`) and `ops.EntityShowResult` (`Name`, `FilePath`, `Vault string`; `Fields map[string]string`; `FieldOrder []string`; `Content string`).
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md` and `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`.

The tree may already carry this implementation (released `v0.153.0`; refactored to the typed content endpoints in `v0.162.0`). Verify each requirement against the code and change only what is missing or divergent. The spec's "page read" is realised by the typed content endpoints `GET /api/v1/goals/{id}/content` and `GET /api/v1/topics/{id}/content`.
</context>

<requirements>
1. `pkg/vaultapiread/entity.go` defines an unexported `entityShow` holding `reader DocumentReader`, `vaultName string`, `folder string`, `kind vaultapi.DocumentKind`, and `lookup func(id string) (title string, ok bool)`.
2. Constructors:
   ```go
   // NewGoalShow returns the single-goal read, served from the vault-api goal
   // document endpoint. vaultName is the vault's identity at vault-api; goalsFolder
   // is the vault's goals directory (e.g. "Goals"). source may be nil, in which
   // case an id is taken to be the page title.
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
   When `source != nil`, set `lookup` to resolve an id against the cache: for goals iterate `source.Goals(vaultName)` and for topics `source.Topics(vaultName)`, matching `item.Title == id || vaultapi.Slugify(item.Title) == id` and returning `(item.Title, true)`; otherwise `("", false)`. When `source == nil`, leave `lookup` nil.
3. `entityShow.Execute(ctx context.Context, vaultPath, vaultName, entityName string) (ops.EntityShowResult, error)`:
   - `vaultPath` and `vaultName` are ignored; the read is keyed by the constructor's vault-api identity.
   - If `s.reader == nil` return `ops.EntityShowResult{}, errors.Errorf(ctx, "no vault-api page reader configured")`.
   - Resolve the title: `title := entityName`; if `s.lookup != nil` and it resolves, use the resolved title.
   - Exactly one `s.reader.Document(ctx, s.vaultName, s.kind, title)`. On error return `ops.EntityShowResult{}, mapReadError(ctx, err)` — this maps a client not-found to `pageerr.ErrNotFound` and wraps every other error (vault-api unreachable or 429 → route 500).
   - On success: `fields := stringFields(doc.Frontmatter)`; `name := doc.Title` (fall back to `title` when empty); return `ops.EntityShowResult{Name: name, FilePath: s.folder + "/" + name + ".md", Vault: s.vaultName, Fields: fields, FieldOrder: sortedKeys(fields), Content: doc.Body}`. The fields come from vault-api's parsed frontmatter, so `claude_session_id` and `claude_session_started` are present when the page carries them; an adapter that hardcodes `claude_session_started` empty fails AC3.
4. `sortedKeys(fields map[string]string) []string` returns the keys in ascending order (`sort.Strings`).
5. `pkg/vaultapiread/entity_test.go` (external package `vaultapiread_test`) uses the shared `newDocReader` double to drive both `NewGoalShow` and `NewTopicShow` against documents whose frontmatter carries `claude_session_id: 3f2a1c4e-0000-4000-8000-00000000abcd`, `claude_session_started: 2026-12-12T12:00:00Z`, `status: in_progress`, `phase: execution`, `assignee: bborbe`. Assert and log (AC3, `TestShowEntityCarriesFrontmatterFields`):
   - `Name` and `Vault` match the document;
   - `Fields["claude_session_id"]` equals the fixture uuid;
   - `Fields["claude_session_started"]` equals `2026-12-12T12:00:00Z` (not merely non-empty — an adapter that hardcodes it empty must fail);
   - `Fields["status"]` and `Fields["assignee"]` match the document.
6. `pkg/mutations/read_not_found_internal_test.go` (internal package `mutations`, `TestShowEntityMapsClientNotFound`) proves AC5 for **both** goal and topic. The existing `notFoundReader` implements `DocumentReader` returning `vaultapi.NotFoundError` and `Page` returning the same. For `vaultapiread.NewGoalShow(notFoundReader{}, nil, "vault", "Goals")` **and** `vaultapiread.NewTopicShow(notFoundReader{}, nil, "vault", "Topics")`, assert:
   - `errors.Is(err, pageerr.ErrNotFound)` on the `Execute` error;
   - `clearFailure(err, "Missing")` is an `*HTTPError` with `Status == 404`;
   - `showByName(ctx, show, vaultconfig.Vault{Name: "vault"}, "Missing")` returns `found=false, nil`.
   If the file already covers only the goal leg, add the missing topic leg without weakening the existing assertions.
7. Before finishing, re-run `<verification>` and confirm it passes; walk AC3 and AC5 against the change and name the test that establishes each.
</requirements>

<constraints>
- The HTTP surface does not change: no route added, removed or re-shaped, and no status code or response body changes.
- `pkg/mutations` keeps consuming `ops.EntityShowResult`; do not change its call sites in this prompt.
- The implementation lives in `pkg/vaultapiread` and imports neither `github.com/bborbe/vault-cli/pkg/storage` nor a filesystem package (`os`, `io/fs`) as a direct import.
- `showByName`'s contract holds: exact-name match with the existing slug fallback, `found=false, nil` on a missing row, and rejection of an empty id or any id containing a path separator.
- `pageerr.ErrNotFound` stays the only not-found sentinel the route layer classifies.
- The source cache's polling set and its 8-hour completed lookback are unchanged.
- No vault-api endpoint is added. A read path with no vault-api route is a stop-and-escalate, not a record-and-continue.
- Follow the existing error idiom (`github.com/bborbe/errors`), never `fmt.Errorf`, never a bare `return err`. Every exported identifier needs a GoDoc comment starting with its name.
- Do NOT commit — dark-factory handles git.
- Do NOT add a `## Unreleased` CHANGELOG entry; this change is already recorded in `CHANGELOG.md` (released `v0.153.0`, with the typed-endpoint refactor in `v0.162.0`).
</constraints>

<verification>
Run `GOFLAGS=-buildvcs=false go test ./pkg/vaultapiread/... -run 'ShowEntity' -v` — must exit 0 and its output must quote the goal and topic field maps including `claude_session_started:2026-12-12T12:00:00Z`.
Run `GOFLAGS=-buildvcs=false go test ./pkg/mutations/... -run 'ShowEntityMapsClientNotFound' -v` — must exit 0 (AC5, both goal and topic legs).
Run `test -z "$(GOFLAGS=-buildvcs=false go list -f '{{range .Imports}}{{.}}{{"\n"}}{{end}}' ./pkg/vaultapiread | grep -E 'github.com/bborbe/vault-cli/pkg/storage|^os$|^io/fs$')"` — must exit 0 with no output.
Run `GOFLAGS=-buildvcs=false go build ./pkg/vaultapiread/...` — must succeed.
</verification>

<!--
Open question for the reviewer: as in the task-read prompt, the spec's AC3/AC5 wording speaks of
a raw page read, while the verified tree reads vault-api's typed content endpoints
(`vaultapi.Document` / `vaultapi.EntityDocument`) where vault-api parses the frontmatter. The
observable assertions AC3 names are met identically. Also note the existing AC5 test covered only
the goal leg; requirement 6 adds the topic leg the spec's "goal/topic path" wording implies.
-->
