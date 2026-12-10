---
status: completed
summary: Added a claude-wrapper-backed session.LiveIDs source with httptest coverage and a CHANGELOG entry.
execution_id: vault-ui-wrapper-session-state-exec-210-session-wrapper-liveness
dark-factory-version: v0.201.3
created: "2026-12-10T01:05:00Z"
queued: "2026-12-10T08:23:31Z"
started: "2026-12-10T08:24:24Z"
completed: "2026-12-10T08:28:36Z"
branch: dark-factory/210-session-wrapper-liveness
---

# Read the live session set from claude-wrapper

<summary>
- vault-ui can ask claude-wrapper which sessions are live instead of scanning `ps`
- The answer carries the ids the board needs to decide whether a session is running
- The `ps` parse stays on the read path until the wiring prompt replaces it
- A wrapper that cannot be reached reports "cannot tell", never "nothing is live"
- The board's classifier keeps its existing three-signal behaviour
- The old scanner stays in place in this prompt; it is removed once its last caller moves
</summary>

<objective>
Add a claude-wrapper-backed live-session source so the board stops running `ps` to decide whether a session is live. This prompt adds the source and its tests; it rewires nothing.
</objective>

<context>
Read `docs/dod.md` and `docs/liveness-classification.md`.

Read `pkg/session/classify.go` — `ClassifySessionState` checks three signals in a fixed order: `RegistrySessionIDs` (the attention store, authoritative), transcript recency through the `TranscriptMtime` probe, then `ResumeSessionIDs` — today a `ps` cross-check for a live `--resume` / `--session-id` process. `LiveIDsUnknown` is the "cannot tell" flag that must never be read as "nothing is live".

Read `pkg/session/process.go` — `ProcessScanner`, `NewPSScanner(args...)` (the `exec.CommandContext(ctx, "ps", …)` call) and `ParseLiveSessionIDs`.

Read `pkg/wrapperapi/client.go` — `Liveness(ctx)` returns every entry the wrapper knows, each with `SessionID`, `Liveness`, `Source`, `PID`, `Heartbeat` and `Name`; `const LivenessLive = "live"` is the value that means running. The endpoint returns the whole known set (over a thousand ids on this machine, ~40 live), so a caller filters rather than paging.

**The launch-flag distinction is lost, and that is accepted.** The wrapper reports that a session is live, not whether it was started with `--resume` or `--session-id`. `ResumeSessionIDs` therefore becomes the wrapper's live set, and the classifier's third signal means "the wrapper says this id is running" — which is what the `ps` cross-check was approximating. State this in the code comment so the next reader does not think a distinction was dropped by accident.
</context>

<requirements>
1. In `pkg/session/live.go`, add a `LiveIDs` interface with one method:
   ```go
   LiveSessionIDs(ctx context.Context) (ids []string, known bool)
   ```
   `known` is false when the wrapper could not be reached or answered non-2xx. Never return a nil slice; an unknown source returns an empty, non-nil slice with `known == false`. A caller must NOT map `known` onto `ClassifyParams.LiveIDsUnknown` — that flag belongs to the attention-store read and gates the store-authority branch in `ClassifySessionState`; on `known == false` the caller keeps the previous live ids, as `sessionsnapshot.RefreshOnce` already does when its scanner errors.

2. Add `NewWrapperLiveIDs(client wrapperapi.Client) LiveIDs`. It calls `client.Liveness(ctx)`, keeps only entries whose `Liveness` equals `wrapperapi.LivenessLive`, and returns their `SessionID`s. On error it logs at `glog.V(4)` and returns `(empty, false)`.

3. Add a doc comment on `LiveIDs` explaining that this replaces `NewPSScanner` as the board's live-session source, and that the wrapper does not distinguish a resumed process from a launched one, so this set is what the `ps` cross-check used to approximate.

4. Do NOT delete or change `ProcessScanner`, `NewPSScanner`, `ParseLiveSessionIDs`, `ParseLiveSessionNames`, `ParseLiveProcesses`, `ParseLaunchProcesses`, `ParseLaunchNames`, `ProcessTable` or `NewProcessTable` in this prompt. They still have callers; removing them is a later prompt.

5. Add tests in `pkg/session/live_test.go` in the existing Ginkgo/Gomega suite, using `httptest.NewServer`. Cover:
   - a `/liveness` body with three entries (`live`, `not-live`, `live`) yields exactly the two live ids and `known == true`;
   - an entry with `liveness: "live"` but no `pid` and no `heartbeat_live` is still included — the verdict is `liveness`, not the side fields;
   - a `500` yields an empty non-nil slice and `known == false`;
   - a transport failure (a server closed before the call) yields an empty non-nil slice and `known == false`;
   - an empty array yields an empty non-nil slice and `known == true` — an empty live set is a real answer, not an outage.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Do NOT modify any file outside `pkg/session/`, except the single `## Unreleased` entry in `CHANGELOG.md` that `docs/dod.md` requires.
- Import `github.com/bborbe/vault-ui/pkg/wrapperapi`.
- Follow the existing error idiom (`github.com/bborbe/errors`), never `fmt.Errorf`, never a bare `return err`.
- Every exported identifier needs a GoDoc comment starting with its name.
- No network or filesystem in tests: `httptest` only.
</constraints>

<verification>
Run `ROOTDIR=/workspace go test ./pkg/session` — must pass.
Run `ROOTDIR=/workspace make precommit` — must pass.

Before you finish: re-run both commands and confirm they pass, then walk each numbered requirement above against the code you wrote and confirm it is satisfied.
</verification>
