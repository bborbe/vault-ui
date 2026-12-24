---
status: prompted
approved: "2026-12-12T13:30:57Z"
generating: "2026-12-13T18:42:53Z"
prompted: "2026-12-24T03:16:57Z"
branch: dark-factory/show-through-vault-api
task: b6a4ddce-4c2a-5250-a700-34855b8a40d4
---

## Summary

- The board's single-row read operations still read vault files inside the board's own process.
- This spec moves the three of them onto the vault-api client.
- It was split out of the write-path spec, which now covers writes only.
- Two findings forced the split: what a read costs, and one frontmatter field the named endpoints do not carry.
- The board's observable behaviour does not change; only where the read happens.

## Problem

`pkg/factory` builds the three single-row read operations from vault-cli's `ops.New*Operation`, which read vault files through vault-cli's storage package inside vault-ui's process. vault-api already serves the list endpoints and the page endpoint, but no reader is wired into the op set, so the board keeps a second, in-process read path to the same files. That path is the last read-side dependency on vault-cli's storage, and it is why the read surface cannot be served from the vault-api cache the board already maintains.

## Goal

The three single-row read operations are constructed from a vault-ui implementation over the vault-api client, returning exactly the shapes their existing consumers read. Every single-row read route answers from vault-api, and no non-test code constructs a vault-cli show operation.

## Non-goals

- The write path — `specs/in-progress/045-factory-op-layer-through-vault-api.md`.
- The nine daily-note operations and `Answer`.
- `pkg/vaultapi` itself — it is the client, not a thing to change here.
- Adding any vault-api endpoint. A read path with no vault-api route is a stop-and-escalate, not a record-and-continue.
- Changing any HTTP route, status code or response shape.

## Acceptance Criteria

- [ ] **AC1 — no vault-cli show constructors remain.** Evidence: stdout of `grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go'` returns **0 lines** on the PR head. Baseline at `b0fdd2e`: 3 lines — `pkg/factory/factory.go:92`, `pkg/factory/show_adapter.go:41,46`.
- [ ] **AC2 — the task read carries the five consumed fields.** Evidence: a test drives the task read with a client double returning `Name: "Show Fixture Task"`, `Status: "in_progress"`, `Phase: "execution"`, `Assignee: "bborbe"`, `ClaudeSessionID: "3f2a1c4e-0000-4000-8000-00000000abcd"`, and asserts all five on the returned detail. `go test ./pkg/... -run Show -v` exits 0 and its output quotes the five assertions.
- [ ] **AC3 — the goal and topic reads carry every consumed field.** Evidence: the same double drives both reads against a page whose frontmatter carries `claude_session_id: <uuid>` and `claude_session_started: 2026-12-12T12:00:00Z`; the test asserts `Name`, `Vault`, `Fields["claude_session_id"]`, `Fields["claude_session_started"]`, and that `Fields["status"]` and `Fields["assignee"]` match the page. An adapter that hardcodes `claude_session_started` empty fails.
- [ ] **AC4 — a cache hit costs no HTTP round-trip, and no read touches local disk.** Evidence: (a) a client double that counts page requests — a read served from a warm source performs **0** page calls, and a read of a row absent from the source performs exactly **1**; the test output quotes both counts. (b) `go list -f '{{range .Imports}}{{.}}{{"\n"}}{{end}}' ./pkg/vaultapiread | grep -E 'github.com/bborbe/vault-cli/pkg/storage|^os$|^io/fs$'` returns **0 lines** — the adapter package cannot reach a file. It asserts the **direct** imports, emitted one per line so the anchors match (a bracketed `-f '{{.Imports}}'` leaves `[os` and `fs]` unmatchable); `-deps` is transitive and always includes `os` and `io/fs` through `net/http`, so a `-deps` form can never read zero. (`pkg/factory` is deliberately excluded from this grep: it keeps its vault-cli storage imports for the write path, so a factory-wide check could not discriminate.) (c) a test constructs the read from the client double alone, with a row present on disk but absent from the source and a client that reports not-found: the read reports not-found. An adapter that falls back to the local disk returns the row and fails (b) and (c).
- [ ] **AC5 — a missing row still answers 404.** Evidence: a test asserts the returned error satisfies `errors.Is(err, pageerr.ErrNotFound)` for a client double returning a not-found value, that `clearFailure` maps it to HTTP 404, and that the goal/topic path returns `found=false, nil`.
- [ ] **AC6 — the production op set is wired to the vault-api implementation.** Evidence: the factory composition root is built with a sentinel client double; a test asserts each of the op set's three read operations returns that double's fixture value, so an operation still backed by vault-cli returns the on-disk value instead and fails. `go test ./pkg/factory -run OpSet -v` exits 0.
- [ ] **AC7 — no behaviour regressed on the existing suite.** Evidence: `make test`, `make precommit` and `make e2e` each exit 0, and all three summary lines are quoted in the PR body. `make e2e` is the repo's pre-merge gate (`docs/release-process.md`) and runs outside both `precommit` and CI.
- [ ] **Post-Deploy (Rung-2):** AC8 — the installed release serves the three routes. Evidence: on the installed build, the task resume-command route returns **200** for a task carrying a session; the topic and goal jump routes return one of `{200, 409 "no pane resolves for this session", 502 "jump server unreachable"}` for a row whose frontmatter carries `claude_session_id`, and **404** for a nonexistent name. The installed version is asserted before any probe.
  - `deploy_check:` `$(brew --prefix)/bin/vault-ui --version`
  - `deploy_target:` `$(git describe --tags --abbrev=0 origin/master)`

## Verification

### Container-executable (runs in the YOLO container at prompt time)

- `make test` — the Go suite, including the new doubles
- `make precommit` — format, vet, test, frontend checks
- `grep -rnE 'ops\.New(Show|GoalShow|TopicShow)Operation' pkg/ --include='*.go' | grep -v '_test.go'` — returns 0 lines

### Operator-executable (host, after merge)

- `make e2e` — the two browser scenarios; the repo's pre-merge gate
- `brew upgrade --cask vault-ui`, then `go version -m $(brew --prefix)/bin/vault-ui | grep 'mod github.com/bborbe/vault-ui'` and `$(brew --prefix)/bin/vault-ui --version` — the installed build is the new tag
- the three `curl` probes from AC8

## Desired Behavior

1. A task read by name returns its name, status, phase, assignee and Claude session id.
2. A goal or topic read by name returns its name, vault and frontmatter fields, including `claude_session_id` and `claude_session_started`.
3. A read of a row present in the in-memory source performs no HTTP call.
4. A read of a row absent from the source falls back to one by-name page request and still returns the row.
5. A read of a row that does not exist reports not-found in vault-ui's own sentinel, so the route layer answers 404.
6. Every single-row read route answers as it did before: same status codes, same bodies.
7. No non-test code constructs a vault-cli show operation.

## Constraints

- The HTTP surface does not change: no route added, removed or re-shaped, and no status code changes.
- `pkg/mutations` keeps consuming the same result shapes — the task detail for tasks, the entity result for goals and topics. Its call sites are not edited beyond the constructor wiring.
- `showByName`'s contract holds: exact-name match with the existing slug fallback, and `found=false, nil` on a missing row.
- `pageerr.ErrNotFound` stays the only not-found sentinel the route layer classifies.
- The implementation lives in its own leaf package `pkg/vaultapiread`, which imports neither vault-cli's storage nor a filesystem package; `pkg/factory` only wires it and keeps its storage imports for the write path.
- The source cache's polling set and its 8-hour completed lookback are unchanged.

## Failure Modes

| Trigger | Expected behavior | Recovery |
|---|---|---|
| Row absent from the source cache (aborted, or completed more than 8 h ago) | One by-name page request returns the row; the read succeeds | none — the fallback is the designed path |
| vault-api unreachable | The read returns a wrapped error; the route answers 500 with the cause | Operator confirms recovery with `curl -s -o /dev/null -w '%{http_code}' 'localhost:8000/api/tasks?vault=private-personal'` returning 200; no restart needed |
| vault-api throttles or answers 429 | The read returns the error; the route answers 500 | Retry once after the client's backoff, then confirm with the same 200 probe |
| Page present but a field's frontmatter is absent | The field reads empty; an empty session marker routes a launch down the resume branch | Operator reads the row's page (`curl -s 'localhost:8000/api/topics/<name>?vault=private-personal'`) and confirms the field is genuinely absent; if so the launch is a resume, not a new start |
| Row does not exist | `pageerr.ErrNotFound`; the route answers 404 | none — correct behaviour |
| A client not-found value reaches the route untranslated | 500 instead of 404 — the visible defect this spec exists to prevent | Map it to `pageerr.ErrNotFound` in the adapter (AC5); the AC5 test is the check |
| Two reads of one row race a cache refresh | Both return a row; one may be the pre-refresh snapshot | none — reads are idempotent and the next poll converges |

## Security / Abuse Cases

- The read path takes an entity name from a URL path segment. `showByName` already rejects an empty id and any id containing a path separator, so a name cannot escape its folder; that guard is preserved as a constraint.
- Page paths sent to vault-api are escaped per segment by the existing client, so a crafted name cannot address a different page.
- No credential is introduced: the client is the one the board already uses, and the read adds no new secret or token.
- No new input surface: the routes and their validation are unchanged.

## Suggested Decomposition

Prompts should be generated in this order — each row is one prompt.

| # | Prompt focus | Covers DBs | Covers ACs | Depends on |
|---|---|---|---|---|
| 1 | Task read over the client: cache-first, page fallback, five fields | 1, 3, 4 | AC2, AC4 | — |
| 2 | Goal/topic read over the client: entity result, frontmatter fields, not-found mapping | 2, 4, 5 | AC3, AC5 | prompt 1 (shares the page parse) |
| 3 | Factory rewiring: replace the three constructors, keep the `pageerr` boundary | 7 | AC1, AC6 | prompts 1, 2 |
| 4 | Suite green: `make test`, `make precommit`, `make e2e` | 6 | AC7 | prompt 3 |
| 5 | Release and exercise the installed build | 6 | AC8 | prompt 4 |

## Settled open questions

Decision record for the three questions this spec was split out to settle. Each is settled against the code as it stands at `b0fdd2e`.

1. **`claude_session_started` is obtainable — no new endpoint.** The page read returns the raw page file: its content field carries the file bytes verbatim, because vault-api's page index reads the file and returns it unparsed. The adapter parses the frontmatter out of that content and sets both `Fields["claude_session_started"]` and `Fields["claude_session_id"]`. The original question's premise — that the page read returns the body only — was wrong. An empty marker is a defect, not a permitted state: it routes an in-flight launch down the resume branch.
2. **Serve the task read from the in-memory source, with a by-name page fallback.** Every consumer of the 13 task-read call sites reads only name, status, phase, assignee and Claude session id — all present in the cached task — so a cache hit costs zero HTTP round-trips, no worse than today's local disk read. The cache is not complete: `aborted` is not in the polled set and completed rows older than the 8-hour lookback age out, so a miss falls back to a by-name page request. No by-name list endpoint is required.
3. **A missing row classifies as `pageerr.ErrNotFound`.** Both `clearFailure` and `showByName` classify vault-ui's own sentinel, not vault-cli's — PR #382 replaced that sentinel. The error-translation helper maps only vault-cli's sentinel and wraps every other error, so a client not-found value passed through it would reach the routes as a 500: the adapter maps it to `pageerr.ErrNotFound` itself. That mapping is part of this change.

## Do-Nothing Option

Reads keep happening in-process, the board keeps a second read path to the same files, and the parent goal's SC1 exclusion entry stays open.
