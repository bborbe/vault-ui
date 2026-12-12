---
spec: ["046-show-through-vault-api"]
status: draft
created: "2026-12-12T00:00:00Z"
---

<summary>
- The board's three single-item read operations now read their data from the vault service instead of reading vault files inside the board process.
- Showing one task returns the fields the session routes already use: name, status, phase, assignee and current session id.
- Showing one goal or topic returns its name, vault and the frontmatter fields the mutation and cleanup code reads, including the launch-in-progress marker.
- A missing item is reported as the same not-found condition the existing 404 path recognizes, so callers keep behaving as they do today.
- The new reads are pinned by unit tests driven by a fake vault service, so the behavior is verified without a live service.
- The three old in-process show constructors are left in place in this step; the next step swaps them out.
</summary>

<objective>
Implement the three single-item read operations (`Show`, `GoalShow`, `TopicShow`) over `vaultapi.Client` inside package `vaultapi`, returning the exact vault-cli result shapes `pkg/mutations` and `pkg/factory/cleanup.go` consume. This is the read half of moving the board's remaining vault-cli operations onto vault-api; it must not add a vault-api endpoint and must not change the write path.
</objective>

<context>
Read `CLAUDE.md` for project conventions.
Read these files before changing anything:
- `pkg/vaultapi/client.go` — the `Client` interface, `Task`, `Goal`, `Topic`, `Page`, `OpenQuestion`, `NotFoundError`, `StatusError`. Do NOT change this file; the existing `Page` method already returns what is needed.
- `pkg/vaultapi/source.go` — `matchesVault` (case-insensitive vault comparison), the `Source` and its `fakeClient` test double pattern.
- `pkg/vaultapi/listop.go` — the `deref` helper and the pattern of mapping a `vaultapi` row onto a vault-cli type.
- `pkg/vaultapi/storage.go` — the existing wrapper idiom (writes through the client, reads on disk); this prompt is the read counterpart and must not alter writes.
- `pkg/ops.go` — the `OpSet` fields `Show ops.ShowOperation`, `GoalShow ops.EntityShowOperation`, `TopicShow ops.EntityShowOperation`.
- `pkg/mutations/tasks.go` — every `set.Show.Execute` consumer (`.Phase`, `.Status`, `.Assignee`, `.ClaudeSessionID`, `.Name`).
- `pkg/mutations/topics.go` — `set.TopicShow.Execute` at `TakeOverTopic`, which reads `Fields["claude_session_started"]`.
- `pkg/mutations/mutations.go` — `showByName`, which reads `Name`, `Vault` and `Fields["claude_session_id"]` and classifies `storage.ErrNotFound`.
- `pkg/mutations/phases.go` — `entityPhaseReader`, which reads `Fields["phase"]` and `Fields["status"]`.
- `pkg/factory/cleanup.go` — `ShowTask` reads `Name/Status/Assignee/ClaudeSessionID`; `ShowTopic` reads `Fields["status"]`, `["assignee"]`, `["claude_session_id"]`, `["claude_session_started"]`.

The vault-cli interfaces these implementations must satisfy (read them with `go doc github.com/bborbe/vault-cli/pkg/ops.ShowOperation` / `EntityShowOperation`):

```go
// ops.ShowOperation
Execute(ctx context.Context, vaultPath string, vaultName string, taskName string) (ops.TaskDetail, error)

// ops.EntityShowOperation
Execute(ctx context.Context, vaultPath, vaultName, entityName string) (ops.EntityShowResult, error)
```

The exact result shapes (verified from vault-cli v0.211.0):

```go
type ops.TaskDetail struct {
    Name            string
    Status          string
    Phase           string
    Assignee        string
    Priority        int
    Category        string
    Recurring       string
    DeferDate       string
    PlannedDate     string
    DueDate         string
    ClaudeSessionID string
    Goals           []string
    Description     string
    Content         string
    ModifiedDate    string
    CompletedDate   string
    FilePath        string
    Vault           string
    Flag            bool
    FlagSetBy       string
    FlagSetAt       string
    OpenQuestions   []domain.OpenQuestion // Index int, Text string; always non-nil
}

type ops.EntityShowResult struct {
    Name       string
    FilePath   string
    Vault      string
    Fields     map[string]string
    FieldOrder []string
    Content    string
}
```

The domain constructors used by the overlay (verified from vault-cli v0.211.0):

```go
func domain.NewGoal(data map[string]any, meta domain.FileMetadata, content domain.Content) *domain.Goal
func domain.NewTopic(data map[string]any, meta domain.FileMetadata, content domain.Content) *domain.Topic
// domain.FileMetadata{Name string, FilePath string, ModifiedDate *time.Time}
// (*domain.Goal).Keys() []string
// (*domain.Goal).GetField(key string) string
```

Reference docs (in-container paths):
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-package-layout-guide.md`
</context>

<requirements>
1. Create `pkg/vaultapi/show.go` (package `vaultapi`). It implements `ops.ShowOperation` and `ops.EntityShowOperation` over the existing `Client` interface. Do not add a method or field to `Client`, and do not add an endpoint.

2. Add exactly these constructors. `vaultName` is the vault's vault-api identity (the value `CreateOpSet` already receives as `vaultAPIName`); when it is empty the `Execute` argument is used instead, mirroring `listOperation`:
   ```go
   func NewShowOperation(client Client, vaultName string) ops.ShowOperation
   func NewGoalShowOperation(client Client, vaultName string) ops.EntityShowOperation
   func NewTopicShowOperation(client Client, vaultName string) ops.EntityShowOperation
   ```

3. `showOperation.Execute(ctx, vaultPath, vaultName, taskName)` ignores `vaultPath` (there is no disk read). It:
   - resolves the vault name as described above;
   - calls `client.ListTasks(ctx, url.Values{"vault": {name}})` (omit the `vault` key when `name == ""`);
   - scans the returned rows for the first row whose `Title == taskName` and, when `name != ""`, whose `Vault` matches `matchesVault(row.Vault, name)`;
   - maps that `Task` onto `ops.TaskDetail` with these fields: `Name: t.Title`, `Status: t.Status`, `Phase: t.Phase`, `Assignee: t.Assignee`, `Priority: t.Priority`, `Category: t.TaskType`, `DeferDate: deref(t.DeferDate)`, `PlannedDate: deref(t.PlannedDate)`, `DueDate: deref(t.DueDate)`, `ClaudeSessionID: deref(t.ClaudeSessionID)`, `Goals: t.Goals`, `ModifiedDate: t.UpdatedAt`, `CompletedDate: deref(t.CompletedDate)`, `FilePath: t.Path`, `Vault: t.Vault`, `Flag: t.Flag`, `FlagSetBy: t.FlagSetBy`, `FlagSetAt: deref(t.FlagSetAt)`, and `OpenQuestions` converted from `[]vaultapi.OpenQuestion` to `[]domain.OpenQuestion` (`{Index: q.Index, Text: q.Text}`), always non-nil. Leave `Content`, `Description` and `Recurring` empty; no consumer reads them.
   - If no row matches, return `errors.Wrapf(ctx, storage.ErrNotFound, "task %q", taskName)`.

4. `entityShowOperation` (goal and topic) implements `ops.EntityShowOperation`. `Execute(ctx, vaultPath, vaultName, entityName)` ignores `vaultPath`. It:
   - resolves the vault name the same way;
   - for a goal calls `client.ListGoals(ctx)`, for a topic `client.ListTopics(ctx)`;
   - scans for the first row whose `Title == entityName` and (when `name != ""`) whose `Vault` matches `matchesVault(row.Vault, name)`;
   - if none matches, return `errors.Wrapf(ctx, storage.ErrNotFound, "<goal|topic> %q", entityName)`.
   - Seeds the `Fields` map from the typed row so the result is useful even when the page read below yields no frontmatter: `status`, `phase`, `assignee`, `claude_session_id` (deref), plus `priority` (formatted with `strconv.Itoa`) for both kinds.
   - Reads the page with `client.Page(ctx, name, row.Path)` and overlays its frontmatter onto `Fields`:
     - If `Page` returns a `vaultapi.NotFoundError` (classify with `stderrors.As`), return `errors.Wrapf(ctx, storage.ErrNotFound, "<goal|topic> %q", entityName)`.
     - Any other `Page` error is wrapped and returned (`errors.Wrapf(ctx, err, "read <goal|topic> page %q", row.Path)`).
     - On success: if `page.Content` does not start with `"---\n"`, skip the overlay. Otherwise call `storage.ParseFrontmatterMap(ctx, []byte(page.Content))`; on a parse error log it with `glog.Warningf` and skip the overlay (do not fail the read).
     - On a parsed frontmatter map, construct the typed entity so the overlay goes through vault-cli's own normalization exactly as the old in-process show did: `domain.NewGoal(fm, domain.FileMetadata{Name: row.Title, FilePath: row.Path}, domain.Content(page.Content))` for a goal, `domain.NewTopic(...)` for a topic. Iterate `entity.Keys()` and set `Fields[key] = entity.GetField(key)`. Do NOT read raw values with `FrontmatterMap.GetString` directly — `GetField` normalizes `status`/`phase`/`priority` and is what the current consumers were written against. This overlay is what carries `claude_session_started` (and any other frontmatter key the typed row omits).
   - Returns `ops.EntityShowResult{Name: row.Title, FilePath: row.Path, Vault: row.Vault, Fields: fields, Content: page.Content when read else "", FieldOrder: sorted keys of Fields}`.
   - <!-- OPEN QUESTION (reviewer): the design relies on `Page.Content` carrying the full page (frontmatter block + body), which the e2e stub and the markdown renderer both assume. If the real vault-api returns the body only, the overlay is skipped and `claude_session_started` is unavailable — the exact gap the spec's Open question 1 names. The typed-row seed keeps status/assignee/phase/claude_session_id working, but the topic take-over and cleanup marker path would regress. Confirm the contract against a live vault-api before merge. -->

5. Match on exact title only. <!-- OPEN QUESTION (reviewer): the old goal storage retried a slug when the exact name missed (`goalStorage.FindGoalByName`). The board sends the item title (the list item's `Name` is `Title`), so exact-title matching is sufficient for the mutation routes; note this behavior difference if any route ever sends a slug. -->

6. Create `pkg/vaultapi/show_internal_test.go` (`package vaultapi`, Ginkgo; the suite already exists as `TestVaultAPI` in `source_internal_test.go`). Define a `showClient` test double implementing `Client` (you may embed the existing `fakeClient` and override `Page`, or write a fresh struct — it is in-package so it can name the unexported `taskList` return type). Give it `tasks`, `goals`, `topics` slices and a `pages map[string]*Page`. Add specs that assert:
   - `Show.Execute` for a task returns `TaskDetail` with `Name`, `Status`, `Phase`, `Assignee`, `ClaudeSessionID` set from the row.
   - `GoalShow.Execute` returns `EntityShowResult` with `Name`, `Vault`, and `Fields["status"]`, `Fields["phase"]`, `Fields["assignee"]`, `Fields["claude_session_id"]`.
   - `TopicShow.Execute` returns `EntityShowResult` with `Name`, `Vault`, `Fields["claude_session_id"]` and `Fields["claude_session_started"]` taken from a page whose `Content` is `"---\nstatus: in_progress\nassignee: alice\nclaude_session_id: sid\nclaude_session_started: \"2026-12-12T00:00:00Z\"\n---\n# Topic A\n"` (quote the marker so YAML keeps it a string; yaml.v3 resolves an unquoted timestamp to `time.Time`).
   - A missing task, goal and topic each return an error for which `github.com/bborbe/errors.Is(err, storage.ErrNotFound)` is true.
   - A topic whose page `Content` has no frontmatter block still returns the typed seed fields (`status`, `assignee`, `claude_session_id`) with `claude_session_started` empty and no error.
   These specs are the acceptance evidence for "a Client double drives Show/GoalShow/TopicShow" and "a missing row is not-found".

7. Do not touch `pkg/factory/` in this prompt. The old `ops.NewShowOperation`/`NewGoalShowOperation`/`NewTopicShowOperation` call sites stay for now; the next prompt removes them.
</requirements>

<constraints>
- Non-goal from the spec: do not add any vault-api endpoint. The existing `Client.Page` and the three list methods are the only reads.
- Non-goal from the spec: do not change the write path, the nine daily-note operations, `Answer`, or `pkg/vaultapi` itself.
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.
- Use `github.com/bborbe/errors` for wrapping (`errors.Wrapf`, `errors.Is`); use `stderrors "errors"` only for `stderrors.As` on `NotFoundError`.
- No new configuration key, flag, metric or tunable threshold.
- Read cost is accepted, not optimized: each Show is one full-list HTTP round trip (plus one page read for goals/topics). Do not add a by-name endpoint or cache to work around it.
</constraints>

<verification>
Run `ROOTDIR=/workspace make precommit` — must exit 0.
Run `go test ./pkg/vaultapi/...` — must exit 0.
Confirm the new file exists and the constructors are present:
`grep -q 'func NewShowOperation' pkg/vaultapi/show.go && grep -q 'func NewGoalShowOperation' pkg/vaultapi/show.go && grep -q 'func NewTopicShowOperation' pkg/vaultapi/show.go`
Before finishing, re-read the numbered requirements and confirm each spec above is present in `show_internal_test.go`.
</verification>
