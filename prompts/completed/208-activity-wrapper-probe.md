---
status: completed
summary: Added activity.NewWrapperProbe, a claude-wrapper-backed TranscriptMtimeGetter that degrades every absence/failure to nil, with httptest-based tests and a changelog entry
execution_id: vault-ui-wrapper-session-state-exec-208-activity-wrapper-probe
dark-factory-version: v0.201.3
created: "2026-12-10T00:45:00Z"
queued: "2026-12-10T07:59:14Z"
started: "2026-12-10T08:13:37Z"
completed: "2026-12-10T08:17:03Z"
branch: dark-factory/208-activity-wrapper-probe
---

# Serve the transcript mtime from claude-wrapper

<summary>
- The board can ask claude-wrapper when a session last wrote to its transcript
- That answer replaces vault-ui's own scan of the harness transcript directory
- The probe has the same shape callers already inject, so no call site changes
- An unknown session, a null timestamp and an unreachable wrapper all answer "no activity", never an error
- The old filesystem implementation stays in place in this prompt; it is removed once its last caller moves
</summary>

<objective>
Add a claude-wrapper-backed implementation of the transcript-mtime probe, so the board's activity date can come from the wrapper instead of a `filepath.Glob` over `~/.claude/projects`. This prompt adds the probe and its tests; it rewires nothing.
</objective>

<context>
Read `docs/dod.md` for the Definition of Done.
Read `docs/liveness-classification.md` — it defines the transcript-mtime / activity-date contract this probe feeds, and the wrapper's role as the authoritative source.

Read `pkg/activity/activity.go` — `TranscriptMtimeGetter` is the seam every caller already injects:
```go
type TranscriptMtimeGetter func(ctx context.Context, sessionID, projectDir, projectsRoot string) *libtime.DateTime
```
`ComputeActivityDateWith` takes it as its `probe` argument and treats a nil result as "no transcript activity". `pkg/board/board.go`'s `transcriptProbe()` supplies it, and `pkg/sessionsnapshot/snapshot.go` carries the same seam as `Probe`.

Read `pkg/wrapperapi/client.go` — the `Activity(ctx, sessionID)` method returns the struct whose `TranscriptMtime` is a `*string` holding an RFC3339 timestamp, or nil when the session has no transcript. `IsNotFound` reports `("not_found", true)` for an unknown session.

The `projectDir` and `projectsRoot` arguments stay in the signature — callers already pass them, and the wrapper-backed probe ignores both because the wrapper resolves the transcript itself.
</context>

<requirements>
1. In `pkg/activity/activity.go`, add `NewWrapperProbe(client wrapperapi.Client) TranscriptMtimeGetter`.

2. The returned probe must:
   - return nil immediately when `sessionID` is empty;
   - call `client.Activity(ctx, sessionID)`;
   - return nil when `wrapperapi.IsNotFound(err)` reports true (it returns `(string, bool)`: `if _, ok := wrapperapi.IsNotFound(err); ok`) — an unknown session is an expected absence, not an error;
   - return nil and log at `glog.V(4)` when the call fails for any other reason (the seam's signature carries no error, so a wrapper outage must degrade to "no activity" rather than break the board);
   - return nil when `TranscriptMtime` is nil or empty;
   - otherwise parse the timestamp with `time.Parse(time.RFC3339, …)`, and on a parse failure log at `glog.V(4)` and return nil;
   - return the parsed time as UTC in a `libtime.DateTime`.

3. Do NOT delete or change `TranscriptMtime`, `DefaultProjectsRoot`, `DefaultRegistryRoot`, `ReadRegistrySessionIDs`, `TranscriptIndex` or `NewTranscriptIndex` in this prompt. They still have callers; removing them is a later prompt.

4. Add tests in `pkg/activity/activity_test.go` (same Ginkgo/Gomega suite) using `httptest.NewServer` — never the filesystem. Cover:
   - a `transcript_mtime` of `2026-12-09T23:31:05+01:00` yields a probe result equal to that instant;
   - `"transcript_mtime": null` yields nil;
   - a `404` `{"error":{"code":"Not Found","message":"session \"x\" not found"}}` yields nil and no error path is taken;
   - an unparseable `transcript_mtime` yields nil;
   - a `500` yields nil (the board must keep rendering);
   - an empty `sessionID` makes no HTTP call — assert the test server received zero requests.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Do NOT modify any file outside `pkg/activity/`, except the single `## Unreleased` entry in `CHANGELOG.md` that `docs/dod.md` requires.
- Import `github.com/bborbe/vault-ui/pkg/wrapperapi` — it exists after the previous prompt.
- Follow the existing error idiom (`github.com/bborbe/errors`), never `fmt.Errorf`, never a bare `return err`.
- Every exported identifier needs a GoDoc comment starting with its name.
- No network or filesystem in tests: `httptest` only.
</constraints>

<verification>
Run `ROOTDIR=/workspace go test ./pkg/activity` — must pass.
Run `ROOTDIR=/workspace make precommit` — must pass.

Before you finish: re-run both commands and confirm they pass, then walk each numbered requirement above against the code you wrote and confirm it is satisfied.
</verification>
