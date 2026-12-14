---
status: completed
spec: [047-vault-ui-reads-through-vault-api]
summary: Ported the ten vault-cli operations and the Open Questions parser into pkg/vaultuiops, rewired factory/dailynote/mutation tests to the new constructors, and validated with make precommit exit 0.
execution_id: vault-ui-exec-214-spec-047-reimplement-ops
dark-factory-version: v0.201.3
created: "2026-12-13T18:32:27Z"
queued: "2026-12-13T22:53:32Z"
started: "2026-12-13T22:53:38Z"
completed: "2026-12-13T23:04:23Z"
branch: dark-factory/vault-ui-reads-through-vault-api
task: 640f0c4c-45bb-4801-8fd0-0f3114a63798
---

# Reimplement the ten operations in vault-ui and re-home the Open Questions parse

<summary>
- The board no longer constructs any of its ten write/operation objects from vault-cli's operation constructors.
- The ten operations live in a new vault-ui package and keep their exact behaviour, byte-for-byte.
- They keep reading through the vault-api-backed storage wrappers built in the previous prompt, so every read still goes through vault-api.
- The task-answer operation's Open Questions parser moves into vault-ui instead of vault-cli's storage package.
- The factory and the daily-note builder construct the ten operations from the new package.
- No non-test code calls a vault-cli `New*Operation` constructor.
- Existing operations' tests continue to pass against the reimplemented objects.
- The board's routes, status codes and bodies are unchanged.

NOTE FOR HUMAN REVIEWER (open question): this prompt ports roughly 2,900 lines of operation logic from vault-cli into vault-ui. The port is mechanical (copy, change the package clause, qualify vault-cli `ops` types, rename the constructor), but it is large. If the reviewer prefers, this port can be split by operation family (entity ops vs task/daily-note ops) as separate prompts — the spec's Suggested Decomposition lists it as one prompt, so it is written as one here. The behaviour-preservation risk is the reason every step below insists on a verbatim copy and on the existing op tests staying green.
</summary>

<objective>
Create `pkg/vaultuiops`, a vault-ui package that reimplements the ten vault-cli operations (`WorkOn`, `Defer`, `Complete`, `GoalWorkOn`, `GoalDefer`, `GoalComplete`, `TopicWorkOn`, `TopicDefer`, `TopicComplete`, `TaskAnswer`) by porting their implementation verbatim from `github.com/bborbe/vault-cli@v0.211.0/pkg/ops`, so no non-test code calls a vault-cli operation constructor. The ported operations consume the vault-api-backed storage wrappers from the previous prompt unchanged, and the task-answer operation parses Open Questions locally instead of via `storage`.
</objective>

<context>
Read these before making changes.

- `github.com/bborbe/vault-cli@v0.211.0/pkg/ops/` — the source to port. The ten files are `workon.go`, `defer.go`, `complete.go`, `goal_workon.go`, `goal_defer.go`, `goal_complete.go`, `topic_workon.go`, `topic_defer.go`, `topic_complete.go`, `task_answer.go`, plus the shared `defer_date_parser.go`. Read each fully. The module source is at `$(go env GOMODCACHE)/github.com/bborbe/vault-cli@v0.211.0/pkg/ops/`; run `go mod download github.com/bborbe/vault-cli` first if the directory is absent.
- `github.com/bborbe/vault-cli@v0.211.0/pkg/storage/base.go` — the Open Questions parser to re-home: `type OpenQuestionItem struct` (fields `Index int`, `Question string`, `Answer string`, `Marker string`, `Line int`), `const AnswerDelimiter = " → **"`, `func FormatOpenQuestionItem(item OpenQuestionItem, answer string, ending string) string`, `func splitAnswer(text string) (string, string)`, `func ParseOpenQuestions(ctx context.Context, content string) ([]OpenQuestionItem, error)`, and its helpers `openQuestionsSectionBounds(lines []string) (int, int)` and `openQuestionItem(line string) (string, string, bool)`.
- `pkg/vaultapi/storage.go` and `pkg/vaultapi/dailynote.go` (from the previous prompt) — the vault-api-backed wrappers still implement `storage.TaskStorage` / `GoalStorage` / `TopicStorage` / `DailyNoteStorage`, so the ported operations take those same interfaces unchanged.
- `pkg/ops.go` — `vaultui.OpSet` holds `ops.WorkOnOperation`, `ops.DeferOperation`, `ops.CompleteOperation`, `ops.GoalWorkOnOperation`, `ops.GoalDeferOperation`, `ops.GoalCompleteOperation`, `ops.TopicWorkOnOperation`, `ops.TopicDeferOperation`, `ops.TopicCompleteOperation`, `ops.TaskAnswerOperation`. These vault-cli interfaces are imported as **types only** and stay the return types of the new constructors.
- `pkg/dailynote/ops.go` — builds `WorkOn`, `Defer`, `Complete` via `ops.NewWorkOnOperation`/`NewDeferOperation`/`NewCompleteOperation`.
- `pkg/factory/factory.go` — `CreateOpSet` builds the remaining seven via `ops.New*Operation` and assembles `vaultui.OpSet`.
- `pkg/mutations/service_test.go` — builds an op set for mutation tests via `ops.New*Operation`; update it to the new constructors so the tests exercise the ported operations.
- vault-cli `pkg/ops` types that stay in vault-cli and must be qualified with `ops.` in the ported code: `MutationResult`, `ClaudeSessionStarter`, `ClaudeResumer`, `LauncherFactory`, `InteractionCounter`, and the ten operation interfaces (`WorkOnOperation`, `DeferOperation`, `CompleteOperation`, `TaskAnswerOperation`, `GoalWorkOnOperation`, `GoalDeferOperation`, `GoalCompleteOperation`, `TopicWorkOnOperation`, `TopicDeferOperation`, `TopicCompleteOperation`). The `attention.StoredAnswerReader`, `config.Vault`, `domain.*` and `libtime` imports stay as they are.
</context>

<requirements>
1. Create package `pkg/vaultuiops` (directory `pkg/vaultuiops/`). For each of the ten operations and the shared defer-date parser, copy the vault-cli source file into `pkg/vaultuiops/<name>.go` and make these edits, keeping every function body, comment and error message byte-for-byte:
   - Change the `package ops` clause to `package vaultuiops`.
   - Delete the `//counterfeiter:generate ...` directive line (the mocks are vault-cli's).
   - Rename the exported constructor as follows, and have it return the vault-cli `ops.*Operation` interface (not a local interface):
     | vault-cli source | new vault-ui constructor | returns |
     |---|---|---|
     | `NewWorkOnOperation` (workon.go) | `NewTaskWorkOn` | `ops.WorkOnOperation` |
     | `NewDeferOperation` (defer.go) | `NewTaskDefer` | `ops.DeferOperation` |
     | `NewCompleteOperation` (complete.go) | `NewTaskComplete` | `ops.CompleteOperation` |
     | `NewTaskAnswerOperation` (task_answer.go) | `NewTaskAnswer` | `ops.TaskAnswerOperation` |
     | `NewGoalWorkOnOperation` (goal_workon.go) | `NewGoalWorkOn` | `ops.GoalWorkOnOperation` |
     | `NewGoalDeferOperation` (goal_defer.go) | `NewGoalDefer` | `ops.GoalDeferOperation` |
     | `NewGoalCompleteOperation` (goal_complete.go) | `NewGoalComplete` | `ops.GoalCompleteOperation` |
     | `NewTopicWorkOnOperation` (topic_workon.go) | `NewTopicWorkOn` | `ops.TopicWorkOnOperation` |
     | `NewTopicDeferOperation` (topic_defer.go) | `NewTopicDefer` | `ops.TopicDeferOperation` |
     | `NewTopicCompleteOperation` (topic_complete.go) | `NewTopicComplete` | `ops.TopicCompleteOperation` |
     None of these new names may contain the substring `Operation(` after `New` — the AC1 probe `New(WorkOn|Defer|Complete|TopicComplete|GoalComplete|TaskAnswer|GoalWorkOn|GoalDefer|TopicWorkOn|TopicDefer)Operation\(` must not match them.
   - Qualify every reference to a symbol that stays in vault-cli's `ops` package with `ops.` (the list in `<context>`). Run `go build ./pkg/vaultuiops/...` and qualify each symbol the compiler reports undefined until it builds. Keep the `storage.TaskStorage` / `GoalStorage` / `TopicStorage` / `DailyNoteStorage` field and parameter types unchanged (type-only imports are allowed).
   - Copy `defer_date_parser.go` to `pkg/vaultuiops/defer_date_parser.go` with the same package/qualification edits; it carries `parseDeferDate`, `isDeferDateInPast`, `nextWeekday` used by the defer operations.

2. Re-home the Open Questions parser. Create `pkg/vaultuiops/openquestions.go` (package `vaultuiops`) by copying from `storage/base.go` the symbols `OpenQuestionItem`, `AnswerDelimiter`, `FormatOpenQuestionItem`, `splitAnswer`, `ParseOpenQuestions`, `openQuestionsSectionBounds`, `openQuestionItem`, renaming the exported ones to unexported (`openQuestionItem` the type, `answerDelimiter`, `formatOpenQuestionItem`, `parseOpenQuestions`, `splitAnswer` stays). Keep the behaviour identical. Update `pkg/vaultuiops/task_answer.go` to call `parseOpenQuestions`, `openQuestionItem`, `answerDelimiter`, `formatOpenQuestionItem` instead of `storage.ParseOpenQuestions` / `storage.OpenQuestionItem` / `storage.AnswerDelimiter` / `storage.FormatOpenQuestionItem`. After this, `pkg/vaultuiops` must not call any `storage.ParseOpenQuestions`/`FormatOpenQuestionItem`.

3. Rewire the constructors:
   - `pkg/dailynote/ops.go`: replace `ops.NewWorkOnOperation(...)` → `vaultuiops.NewTaskWorkOn(...)`, `ops.NewDeferOperation(...)` → `vaultuiops.NewTaskDefer(...)`, `ops.NewCompleteOperation(...)` → `vaultuiops.NewTaskComplete(...)`. Import `github.com/bborbe/vault-ui/pkg/vaultuiops`. Keep the argument lists identical (the storage wrappers still satisfy the `storage.*Storage` parameters).
   - `pkg/factory/factory.go`: replace the seven `ops.New*Operation` constructions with the matching `vaultuiops.New*` constructors (GoalComplete, TopicComplete, TaskAnswer, GoalWorkOn, GoalDefer, TopicWorkOn, TopicDefer). Keep the same arguments and the same `vaultui.OpSet` fields. Keep the `ops` import for the parameter types (`ops.EscalationPublisher`, `ops.ClaudeSessionStarter`, `ops.ClaudeResumer`, `ops.InteractionCounter`, `ops.LauncherFactory`).
   - `pkg/mutations/service_test.go`: replace every `ops.New*Operation` for these ten with the matching `vaultuiops.New*`, so the mutation tests exercise the ported operations. Keep every assertion.

4. Confirm the vault-cli operation constructors are gone from non-test code. After the change,
   `grep -rnE 'New(WorkOn|Defer|Complete|TopicComplete|GoalComplete|TaskAnswer|GoalWorkOn|GoalDefer|TopicWorkOn|TopicDefer)Operation\(' --include='*.go' . | grep -v '_test.go' | grep -v e2e/`
   must print 0 lines. The vault-cli `ops` package is still imported in `pkg/factory`, `pkg/dailynote` and `pkg/vaultuiops` for its types — that is allowed.

5. Prove the ported operations behave identically. Point the existing operation tests at the new constructors: for any vault-cli `ops` package test you can reuse, add a vault-ui test that drives the ported constructor through the same case and asserts the same result. At minimum add, in `pkg/vaultuiops/`, a table test for the two defer operations (`NewTaskDefer`, `NewGoalDefer`) that asserts: a past date is refused with the same message; a valid date calls `Find*ByName` then `Write*` and returns `MutationResult{Success: true, Message: <YYYY-MM-DD>}`. Drive them with a counterfeiter/stub `storage.TaskStorage`/`GoalStorage` (the vault-cli mocks in `github.com/bborbe/vault-cli/mocks` or a local stub). This is the boundary test for the port: it must traverse the real `Execute` → storage call path.
</requirements>

<constraints>
- Behaviour is frozen: the ported operations must produce the same `MutationResult`, the same error messages and the same storage calls as the vault-cli originals. Do not "improve" any logic; copy it verbatim and change only the package clause, constructor name, `ops.` qualification, and the Open Questions re-home.
- The ported operations keep using `storage.TaskStorage` / `GoalStorage` / `TopicStorage` / `DailyNoteStorage` as **types** (type-only imports are allowed per the spec). They must not call `storage.New*Storage` or any `storage` reader/parser function.
- `vaultui.OpSet` is unchanged: the new constructors return the same vault-cli `ops.*Operation` interfaces, so `pkg/mutations`, `pkg/handler` and the route layer compile and behave unchanged.
- Do not change the HTTP surface, routes, status codes or response bodies.
- Follow the existing error idiom; every exported identifier needs a GoDoc comment starting with its name.
- Do NOT commit — dark-factory handles git. Do NOT add a `## Unreleased` CHANGELOG entry; the parity prompt owns the changelog.
</constraints>

<verification>
Run `go build ./pkg/vaultuiops/...` — must succeed.
Run `grep -rnE 'New(WorkOn|Defer|Complete|TopicComplete|GoalComplete|TaskAnswer|GoalWorkOn|GoalDefer|TopicWorkOn|TopicDefer)Operation\(' --include='*.go' . | grep -v '_test.go' | grep -v e2e/` — must print 0 lines (AC1, the constructor probe).
Run `go test ./pkg/vaultuiops/... -run Defer -v` — must exit 0 and quote the past-date refusal and the success result.
Run `make test` — must exit 0 (the existing operation tests in `pkg/mutations` and `pkg/dailynote` must stay green against the ported objects).
Run `make precommit` — must exit 0.
</verification>
