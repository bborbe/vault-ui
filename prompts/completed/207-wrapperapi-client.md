---
status: completed
summary: Added pkg/wrapperapi, an HTTP client for claude-wrapper's session, activity, pane, jump and liveness endpoints with a typed no-pane 404 reason, plus Ginkgo tests; make precommit passed.
execution_id: vault-ui-wrapper-session-state-exec-207-wrapperapi-client
dark-factory-version: v0.201.3
created: "2026-12-10T00:30:00Z"
queued: "2026-12-09T23:29:05Z"
started: "2026-12-09T23:30:15Z"
completed: "2026-12-09T23:34:29Z"
branch: dark-factory/207-wrapperapi-client
---

# Add a claude-wrapper session client package

<summary>
- vault-ui gains one small HTTP client package for claude-wrapper's session endpoints
- It can read the session list, one session, a session's activity, and its pane
- It can ask the wrapper to jump to a session's pane
- It can read the wrapper's liveness set
- A session that has no pane is reported as a typed "no pane" answer, not a generic error
- Every other failure is a normal error the caller can log and fall back from
- Nothing in the existing code changes yet — this package is added and tested only
</summary>

<objective>
Add `pkg/wrapperapi`, the single place vault-ui will talk to claude-wrapper for session state, so the board can stop reading `~/.claude` and running `ps` and `wezterm` itself. This prompt adds the client and its tests only; no existing package is rewired yet.
</objective>

<context>
Read `docs/dod.md` for the Definition of Done this repo applies to every change.

Read these three existing client packages first — they are the pattern to follow, and they already talk to this same service:
- `pkg/openable/openable.go` — the closest exemplar: `DefaultBaseURL = "http://localhost:18090"`, `NewClient(baseURL string, client *http.Client)`, one request built inline, `errors.Wrap`/`errors.Errorf` from `github.com/bborbe/errors`, `io.ReadAll` then `json.Unmarshal`.
- `pkg/stop/stop.go` — same shape, and it shows the `UnavailableError` idiom for a caller that must distinguish "wrapper down" from "wrapper said no".
- `pkg/flaggedstate/flaggedstate.go` — same base URL; its callers in `pkg/factory/api.go` pass `os.Getenv("CLAUDE_WRAPPER_URL")` into it.

Read `docs/pane-resolution.md` and `docs/liveness-classification.md` for what the pane and liveness answers mean; this package must expose them faithfully, not reinterpret them.

Read `pkg/activity/activity_test.go` and `pkg/pane/resolver_test.go` for the test style (Ginkgo/Gomega suites are already set up per package; follow the sibling `*_suite_test.go` bootstrap).

The endpoints and their exact JSON were verified against the running daemon on 2026-12-09:

- `GET /api/1.0/sessions` → JSON array of session objects.
- `GET /api/1.0/sessions/{id}` → one session object.
- `GET /api/1.0/sessions/{id}/activity` → `{"session_id":"…","transcript_mtime":"<RFC3339|null>","registry_location":"<string>","last_activity":"<RFC3339|null>"}`; unknown id → `404` `{"error":{"code":"Not Found","message":"session \"…\" not found"}}`.
- `GET /api/1.0/sessions/{id}/pane` → `{"session_id":"…","pane_id":"…","window_id":<int|null>,"tab_name":"<string>"}`; no pane → `404` `{"error":{"code":"Not Found","message":"no-pane: session \"…\" has no pane"}}`.
- `POST /api/1.0/sessions/{id}/jump` → `{"session_id":"…","pane_id":"…","activated":true}`; no pane → `404` with a `no-pane:` message; activation failure → `502` with a `jump-failed:` message.
- `GET /api/1.0/liveness` → JSON array of `{"session_id":"…","liveness":"live|not-live","source":"…","pid":<int>,"heartbeat_live":<bool>,"name":"…"}`, with `pid`, `heartbeat_live` and `name` omitted when absent.

⚠️ The wrapper's error `code` field is **always** `http.StatusText(status)` — `"Not Found"`, `"Bad Gateway"`, never a symbolic code. The symbolic reasons (`no-pane`, `jump-failed`) appear only as a **prefix on `message`**. Classify on the message prefix, not on `code`.

A live session object carries at least: `id`, `state` (`starting|generating|idle|exited`), `model`, `permission_mode`, `cwd`, `mode`, `role`, `started_at`, `exit_code`, `last_event_age_seconds`, `pending_turns`, `assistant_turns`.
</context>

<requirements>
1. Create `pkg/wrapperapi/client.go` with the package doc comment explaining that this is the client for claude-wrapper's session endpoints and that it replaces vault-ui's own `~/.claude` reads and its `ps`/`wezterm` subprocesses.

2. Declare the constants: `DefaultBaseURL = "http://localhost:18090"` and `DefaultTimeout = 5 * time.Second`. Add `ConfigFromEnv() string` returning `CLAUDE_WRAPPER_URL` when set, else `DefaultBaseURL`. For the env-read shape follow `pkg/vaultapi/client.go`'s `ConfigFromEnv` (which reads `VAULT_API_URL` the same way); the existing `CLAUDE_WRAPPER_URL` readers in `pkg/factory/api.go` are inline `os.Getenv` calls, not a helper.

3. Declare value types with JSON tags for exactly the fields listed in `<context>`: `Session`, `Activity`, `Pane`, `Jump`, `Liveness`.
   - On `Session`, `ExitCode` and `LastEventAgeSeconds` are `*int` (the wrapper sends both as nullable) so "absent" stays distinguishable from `0`; `PendingTurns` and `AssistantTurns` are plain `int`.
   - On `Activity`, `TranscriptMtime` and `LastActivity` are `*string` (they can be null); `RegistryLocation` is a plain `string`.
   - On `Pane`, `WindowID` is `*int` — the wrapper sends an integer — and `TabName` is a plain `string`.
   - On `Liveness`, `Heartbeat` is `*bool` (`heartbeat_live`, omitted when the store has no row) so "absent" stays distinguishable from `false`; `PID` is an `int` and `Name` a `string`, both omitted when zero/empty.
   - Add `const LivenessLive = "live"`.

4. Declare `NotFoundError` with a `Code string` field and an `Error() string` method, plus `IsNotFound(err error) (string, bool)` that uses `errors.As` to unwrap and return a symbolic reason. The wrapper reports the reason in the message prefix, so classify there: a 404 whose message begins with `no-pane:` yields `("no-pane", true)`; any other 404 yields `("not_found", true)`. This is what lets a caller tell "this session has no pane" apart from "this session is unknown".

5. Declare the `Client` interface: `BaseURL() string`, `Sessions(ctx) ([]Session, error)`, `Session(ctx, sessionID string) (Session, error)`, `Activity(ctx, sessionID string) (Activity, error)`, `Pane(ctx, sessionID string) (Pane, error)`, `Jump(ctx, sessionID string) (Jump, error)`, `Liveness(ctx) ([]Liveness, error)`.

6. Implement it with `NewClient(baseURL string, client *http.Client) Client`: blank base URL falls back to `DefaultBaseURL`, nil client falls back to `&http.Client{Timeout: DefaultTimeout}`, base URL trimmed of a trailing slash.

7. Use one unexported `do(ctx, method, path string, out any) error` helper for all six calls. It must:
   - build the request with `http.NewRequestWithContext`;
   - read the body with `io.ReadAll` and `defer` the close;
   - on `404`, parse `{"error":{"message":…}}` and return `&NotFoundError{Code: "no-pane"}` when the message begins with `no-pane:`, otherwise `&NotFoundError{Code: "not_found"}`; default to `not_found` when the body does not parse;
   - on any other non-2xx, return an error that names the path, the status code and the wrapper's code when present;
   - otherwise `json.Unmarshal` into `out`.

8. Escape the session id in the path with `url.PathEscape` before concatenation.

9. Write `pkg/wrapperapi/client_test.go` in the package's existing Ginkgo/Gomega style (add `client_suite_test.go` if the package has none yet). Use `httptest.NewServer` — never a real socket. Cover, at minimum:
   - each of the six calls decodes the fields it promises (assert field values, not just "no error");
   - `Activity` with all three timestamps null decodes to nil pointers;
   - `Pane` and `Jump` against a `404` whose body is `{"error":{"code":"Not Found","message":"no-pane: session \"x\" has no pane"}}` return an error for which `IsNotFound` reports `("no-pane", true)`;
   - `Session` against a `404` whose body is `{"error":{"code":"Not Found","message":"session \"x\" not found"}}` reports `("not_found", true)`;
   - a `500` returns an error and a non-nil `*NotFoundError` is NOT reported by `IsNotFound`;
   - `NewClient("", nil)` uses `DefaultBaseURL`;
   - `ConfigFromEnv` returns `DefaultBaseURL` when `CLAUDE_WRAPPER_URL` is unset and that value when it is set (use `t.Setenv` or `os.Setenv` with a deferred restore);
   - a session id containing a character that must be escaped (for example `a/b`) is sent as a single escaped path segment — assert the path the test server actually received.

10. Do not touch any other package. `pkg/wrapperapi` must compile and its tests pass on their own.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Do NOT modify any file outside `pkg/wrapperapi/`, except the single `## Unreleased` entry in `CHANGELOG.md` that `docs/dod.md` requires.
- Do NOT add a dependency; `net/http`, `encoding/json` and `github.com/bborbe/errors` are already available.
- Follow the existing error idiom: `errors.Wrap`, `errors.Wrapf`, `errors.Errorf` from `github.com/bborbe/errors`. Never `fmt.Errorf`, never a bare `return err`.
- Every exported identifier needs a GoDoc comment starting with its name.
- Tests must not reach the network or the filesystem: `httptest` only.
</constraints>

<verification>
Run `ROOTDIR=/workspace go test ./pkg/wrapperapi` — must pass.
Run `ROOTDIR=/workspace make precommit` — must pass.

Before you finish: re-run both commands and confirm they pass, then walk each numbered requirement above against the code you wrote and confirm it is satisfied.
</verification>
