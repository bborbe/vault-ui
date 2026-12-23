---
spec: ["046-show-through-vault-api"]
status: draft
created: "2026-12-24T00:00:00Z"
---

# Serve the single-goal and single-topic reads from vault-api

<summary>
- A goal or topic is read through vault-api instead of from the vault file in the board's process.
- The read returns the entity result shape its consumers already use: name, vault, frontmatter fields and content.
- The frontmatter fields include the Claude session id and the Claude session start marker.
- A slug the route sends is resolved to the page title against the in-memory cache before the document is requested.
- A missing page reports vault-ui's own not-found sentinel; the route layer answers 404 and the goal/topic lookup reports the row absent with no error.
- The not-found mapping is proved for both the goal path and the topic path.
- Existing routes, status codes and response shapes are unchanged.
</summary>

<objective>
The single-goal and single-topic reads are served from `pkg/vaultapiread` over the vault-api client, returning `ops.EntityShowResult` exactly as vault-cli's goal/topic show operations did so `pkg/mutations`'s `showByName` consumes them unchanged. A client not-found is mapped to `pageerr.ErrNotFound` by the adapter itself, for both goal and topic.
</objective>

<context>
Read these before changing anything.

- `pkg/vaultapiread/read.go` — the shared helpers from the task-read prompt: `DocumentReader` (`Document(ctx, vaultName string, kind vaultapi.DocumentKind, id string) (*vaultapi.EntityDocument, error)`), `mapReadError` (maps `vaultapi.NotFoundError` to `pageerr.ErrNotFound`, wraps every other error), `stringFields`, `stringify`, `deref`. Reuse them; do not duplicate.
- `pkg/vaultapiread/entity.go` — `entityShow`, `NewGoalShow`, `NewTopicShow`, `Execute`, `sortedKeys`.
- `pkg/vaultapiread/entity_test.go` — `TestShowEntityCarriesFrontmatterFields` and `entityFrontmatter`/`assertEntityFields`, using the `newDocReader` double from `task_test.go`.
- `pkg/vaultapi/document.go` — `DocumentKindGoal`, `DocumentKindTopic`, `EntityDocument` (`Title`, `Frontmatter map[string]any`, `Body`), `DocumentReader`.
- `pkg/vaultapi/source.go` — `Source.Goals(vaultName string) []Goal`, `Source.Topics(vaultName string) []Topic`, and the `Goal`/`Topic` `Title` fields.
- `pkg/vaultapi/slug.go` — `Slugify(title string) string`.
- `pkg/mutations/mutations.go` — `showByName(ctx context.Context, show ops.EntityShowOperation, vault vaultconfig.Vault, id string) (ops.TaskListItem, bool, error)`: rejects an empty id and any id containing `/` or `\`; returns `found=false, nil` on `pageerr.ErrNotFound`; compares `detail.Name` and `vaultapi.Slugify(detail.Name)` to the id; reads `detail.Fields["claude_session_id"]`.
- `pkg/mutations/tasks.go` — `clearFailure(err error, taskID string) error` maps `pageerr.ErrNotFound` to HTTP 404 (`newHTTPError(404, ...)`) and every other error to 500.
- `pkg/mutations/read_not_found_internal_test.go` — the existing `notFoundReader` double (implements both `Page` and `Document`, returning `vaultapi.NotFoundError`) and `TestShowEntityMapsClientNotFound`, which today drives only the goal path.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md` — the `bborbe/errors` wrapping idiom and sentinel-classification style.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md` — external test packages and internal-package tests for unexported helpers.
- vault-cli (`github.com/bborbe/vault-cli`, pinned in `go.mod`): `pkg/ops/frontmatter_entity.go` declares `EntityShowOperation` (`Execute(ctx context.Context, vaultPath, vaultName, entityName string) (EntityShowResult, error)`) and `EntityShowResult` (`Name`, `FilePath`, `Vault` string; `Fields map[string]string`; `FieldOrder []string`; `Content string`).

**The tree already carries this change.** It was released in `v0.153.0` and later refactored to read vault-api's typed content endpoints (`Document`) instead of parsing frontmatter out of a raw page. Treat every requirement below as a contract to verify against the existing code: where the code already matches, verify and do NOT rewrite it; implement only what is missing or divergent. The one known gap is the topic leg of the not-found test (requirement 6).

**Reviewer note (open question):** the spec's "Settled open questions" and AC3 wording describe parsing `claude_session_started` out of a raw `Client.Page` `Content` field. The v0.160.x refactor moved that parse into vault-api: the typed document endpoint returns `Frontmatter` already parsed, and the adapter renders it with `stringFields`. AC3's observable assertion is unchanged — `Fields["claude_session_started"]` is non-empty — and the unquoted-YAML-datetime rendering concern is gone because vault-api parses the frontmatter.

The repo's `.dark-factory.yaml` sets `hideGit: true`, which masks `.git` in this container. Prefix `go` commands with `GOFLAGS=-buildvcs=false` (the commands below already do).
</context>

<requirements>
1. Verify `pkg/vaultapiread/entity.go` (package `vaultapiread`) defines an unexported `entityShow` struct holding `reader DocumentReader`, `vaultName string`, `folder string`, `kind vaultapi.DocumentKind`, and `lookup func(id string) (title string, ok bool)`. Implement anything missing.

2. Verify the constructors (implement anything missing):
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
   `NewGoalShow` sets `kind: vaultapi.DocumentKindGoal` and `folder: goalsFolder`; `NewTopicShow` sets `kind: vaultapi.DocumentKindTopic` and `folder: topicsFolder`. When `source != nil`, set `lookup` to resolve an id against the cache: for goals iterate `source.Goals(vaultName)` and for topics iterate `source.Topics(vaultName)`, matching `item.Title == id || vaultapi.Slugify(item.Title) == id` and returning `(item.Title, true)`; otherwise `("", false)`. When `source == nil` leave `lookup` nil (the caller addresses by title).

3. Verify `entityShow.Execute(ctx context.Context, vaultPath, vaultName, entityName string) (ops.EntityShowResult, error)` behaves exactly as follows (implement any divergence):
   - `vaultPath` and `vaultName` are ignored; the read is keyed by the constructor's vault-api identity.
   - If `s.reader == nil` return `ops.EntityShowResult{}, errors.Errorf(ctx, "no vault-api page reader configured")`.
   - Resolve the title: start with `title := entityName`; when `s.lookup != nil` and it resolves, use the resolved title.
   - Exactly one `s.reader.Document(ctx, s.vaultName, s.kind, title)`. On error return `ops.EntityShowResult{}, mapReadError(ctx, err)` — a client not-found becomes `pageerr.ErrNotFound` (AC5) and a vault-api-unreachable or 429 failure is wrapped so the route answers 500 (spec Failure Modes).
   - On success take `fields := stringFields(doc.Frontmatter)`, `name := doc.Title` falling back to `title` when empty, and return
     `ops.EntityShowResult{Name: name, FilePath: s.folder + "/" + name + ".md", Vault: s.vaultName, Fields: fields, FieldOrder: sortedKeys(fields), Content: doc.Body}`.
   - `Fields` is built from the document's frontmatter map, so `claude_session_id` and `claude_session_started` are both present. An adapter that hardcodes `claude_session_started` empty fails AC3.

4. Verify `sortedKeys(fields map[string]string) []string` returns the keys in ascending order (`sort.Strings`).

5. Verify `pkg/vaultapiread/entity_test.go` (external package `vaultapiread_test`) proves AC3 (`TestShowEntityCarriesFrontmatterFields`): drive both `NewGoalShow` and `NewTopicShow` against a document whose frontmatter carries `status: in_progress`, `phase: execution`, `assignee: bborbe`, `claude_session_id: 3f2a1c4e-0000-4000-8000-00000000abcd` and `claude_session_started: 2026-12-12T12:00:00Z`, and assert for each:
   - `Name` and `Vault` match the document;
   - `Fields["status"]` and `Fields["assignee"]` match the document;
   - `Fields["claude_session_id"]` matches the document;
   - `Fields["claude_session_started"]` is non-empty (and carries `2026-12-12`; do not assert a brittle rendering layout).
   Log each field map with `t.Logf` so the output quotes it. An adapter that hardcodes `claude_session_started` empty must fail this test.

6. Extend `pkg/mutations/read_not_found_internal_test.go` (`package mutations`, `TestShowEntityMapsClientNotFound`) to prove AC5 for BOTH the goal path and the topic path. The `notFoundReader` double returns `vaultapi.NotFoundError` from `Document` (and from `Page`, which the `OpSetReader` interface still needs). Construct both `show := vaultapiread.NewGoalShow(notFoundReader{}, nil, "vault", "Goals")` and `topicShow := vaultapiread.NewTopicShow(notFoundReader{}, nil, "vault", "Topics")`; for each, assert:
   - `errors.Is(err, pageerr.ErrNotFound)` on the `Execute` error;
   - `clearFailure(err, "Missing")` is an `*HTTPError` with `Status == 404`;
   - `showByName(ctx, show, vaultconfig.Vault{Name: "vault"}, "Missing")` returns `found=false, nil`.
   The goal leg already exists — verify it and add the missing topic leg rather than duplicating.

7. Before finishing, re-run `<verification>` and confirm every command passes; walk AC3 and AC5 against the change and name the test that establishes each.
</requirements>

<constraints>
- The HTTP surface does not change: no route added, removed or re-shaped, and no status code changes.
- `pkg/mutations` keeps consuming `ops.EntityShowResult`; do not change its call sites in this prompt.
- The implementation lives in `pkg/vaultapiread` and imports neither vault-cli's storage package nor a filesystem package. Its DIRECT imports must not include `github.com/bborbe/vault-cli/pkg/storage`, `os`, or `io/fs`.
- Do NOT add local frontmatter parsing or a YAML import to non-test code (the PF ownership guard rejects it).
- `showByName`'s contract holds: exact-name match with the existing slug fallback, and `found=false, nil` on a missing row; it continues to reject an empty id and any id containing a path separator.
- `pageerr.ErrNotFound` stays the only not-found sentinel the route layer classifies.
- Document paths sent to vault-api are escaped by the existing client, so a crafted name cannot address a different page.
- The source cache's polling set and its 8-hour completed lookback are unchanged.
- Follow the existing error idiom (`github.com/bborbe/errors`), never `fmt.Errorf`, never a bare `return err`.
- Every exported identifier needs a GoDoc comment starting with its name.
- Do NOT commit — dark-factory handles git.
- Do NOT add a `## Unreleased` CHANGELOG entry: this change is already recorded under the released `v0.153.0` section.
</constraints>

<verification>
Run `GOFLAGS=-buildvcs=false go test ./pkg/vaultapiread/... -run 'ShowEntity' -v` — must exit 0 and its output must quote the goal and topic field maps including a non-empty `claude_session_started`.
Run `GOFLAGS=-buildvcs=false go test ./pkg/mutations/... -run 'ShowEntityMapsClientNotFound' -v` — must exit 0 (AC5, goal and topic legs).
Run `imports=$(GOFLAGS=-buildvcs=false go list -f '{{range .Imports}}{{.}}{{"\n"}}{{end}}' ./pkg/vaultapiread) && test -z "$(printf '%s\n' "$imports" | grep -E 'github.com/bborbe/vault-cli/pkg/storage|^os$|^io/fs$')"` — must exit 0 with no output.
Run `GOFLAGS=-buildvcs=false go build ./pkg/vaultapiread/... ./pkg/mutations/...` — must succeed.
</verification>
