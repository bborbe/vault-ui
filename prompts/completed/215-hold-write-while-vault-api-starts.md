---
status: completed
summary: Held queued frontmatter writes that meet vault-api's 503 starting boot gate until /readiness reports ready (bounded at 15 minutes), classifying it as transient and publishing a distinct starting-timeout failure reason, with docs and changelog updated
execution_id: vault-ui-write-hold-exec-215-hold-write-while-vault-api-starts
dark-factory-version: v0.201.3
created: "2026-12-14T10:00:00Z"
queued: "2026-12-14T11:20:44Z"
started: "2026-12-14T11:21:43Z"
completed: "2026-12-14T11:28:57Z"
branch: dark-factory/215-hold-write-while-vault-api-starts
---

# Hold a board write while vault-api is starting

<summary>
- A queued frontmatter write issued while vault-api is still building its first index is no longer silently lost.
- vault-api's boot answer — `503 {"status":"starting"}` — is recognised as "not ready yet" rather than as a refusal.
- A write that meets the boot gate waits for vault-api to report itself ready, then applies, instead of dying after ~3 seconds.
- The wait is bounded; a boot that never finishes reports a distinct failure reason rather than silence.
- An ordinary refusal is still never retried — only the boot answer waits.
- The request path is unchanged: the board still answers `202` the moment the write is queued.
- The write-queue contract doc and the changelog are updated with the new behaviour.
- Unit specs prove the classification, the hold, the bound, the failure reason and the factory wiring — so a classification-only change cannot pass.
</summary>

<objective>
Stop the board from losing an operator's write when it lands during vault-api's cold start: hold the queued write until vault-api's `/readiness` reports ready (bounded), instead of treating the boot gate's `503 {"status":"starting"}` as a terminal apply failure after the route has already answered `202`.
</objective>

<context>
Read `docs/optimistic-writes.md` (the write-queue contract this change amends) and `docs/dod.md` (the validation criteria) before writing code. The relevant coding guides are in the container at `/home/node/.claude/plugins/marketplaces/coding/docs/`: `go-error-wrapping-guide.md` (sentinel + `errors.Wrapf`), `go-context-cancellation-in-loops.md` (the hold is a polling loop), `go-testing-guide.md` (external vs internal test package), and `changelog-guide.md`.

The chain: the mutating route answers `202` after `mutations.enqueueWrite` → `queue.applyOne` applies it → the write reaches vault-api through `vaultapi.Writer`.

- `pkg/queue/queue.go` — `Write` (the struct `Apply`/`Retryable`/`Failed` fields), `writeAttempts` = 3, `writeBackoffBase` = 1 s, `IsTransient`, `applyOne`, `shouldRetry`, `sleepCtx`.
- `pkg/vaultapi/write.go` — `WriteError{Code int; Body string}`, and `writeInto`, which returns it for any non-2xx answer after draining the body into `[]byte`.
- `pkg/vaultapi/client.go` — `isStartingBody(*http.Response)` (returns false unless the status is 503, then reads `{"status":"starting"}`), `startingStatus`, `StatusError{Code; Starting}`, `IsStarting`, and `ReadinessClient` / `Readiness{Ready bool; Vault string; UnavailableVaults []string}` with `func (c *client) Readiness(ctx) (Readiness, error)`.
  - **`Readiness` answers an ERROR while vault-api boots.** Its doc comment states a 503 comes back as a `StatusError`, and `client.go`'s `get` builds `StatusError{Code: 503, Starting: true}` for it. "Not ready yet" is therefore `IsStarting(err) == true`, not `Readiness{Ready:false}`.
- `pkg/mutations/mutations.go` — `enqueueWrite` (sets `Retryable: queue.IsTransient`) and `failureReason`.
- `pkg/factory/mutations.go` — `defaultWriter = sync.OnceValue(func() vaultapi.Writer { return vaultapi.NewWriter(vaultapi.ConfigFromEnv()) })`. The dynamic type is `*client` (which implements `ReadinessClient`), but the static type is `vaultapi.Writer`, so reaching the readiness method needs a checked type assertion — the pattern at `pkg/vaultapi/source.go` (`client.(ReadinessClient)`) is the exemplar.
- `pkg/factory/api.go` — `queue.NewQueue()`.

Today `IsTransient` matches only `context.DeadlineExceeded`, a `net.Error` timeout, and two net/http timeout text markers. A `503 starting` matches none, so `applyOne` classifies it as a refusal, retries zero times, and publishes `write_failed` — after the route answered `202`.
</context>

<requirements>
1. **Mark the boot answer on the write path.** Add a `Starting bool` field to `vaultapi.WriteError` (`pkg/vaultapi/write.go`). Set it in `writeInto` **only when `response.StatusCode == http.StatusServiceUnavailable` and the body matches**, mirroring `isStartingBody`'s own gate — a `400` whose body happens to contain `{"status":"starting"}` must not be marked. Reuse the existing `startingStatus` constant; do not duplicate the literal `"starting"`. `isStartingBody` consumes `resp.Body` through a JSON decoder and `writeInto` has already drained the body into `[]byte`, so factor the body check into a shared helper (e.g. `isStartingBodyBytes([]byte) bool`) that both call.

2. **Classify it in the queue.** Add an unexported `isStarting(err error) bool` to `pkg/queue` (mirroring `vaultapi.IsStarting`: `errors.As` on `vaultapi.WriteError` and read `Starting`). Extend `IsTransient` to return true when `isStarting(err)` holds, so the existing `Retryable: queue.IsTransient` wiring carries the classification. Keep it unexported — nothing outside `pkg/queue` calls it.

3. **Add a bounded hold to `Write`.** Add an optional field to `queue.Write`:
   `Ready func(ctx context.Context) (bool, error)` — reports whether vault-api is ready; a nil value disables the hold (the safe default for a caller that has not wired one).

4. **Hold in `applyOne`.** When an apply fails with `isStarting(err)` and `write.Ready != nil`, do not spend the 3-attempt backoff. Instead poll `write.Ready` on a short interval (2 s) until it returns true, then re-apply once and continue the normal loop from that result.
   - Extract the wait into an unexported helper so the bound is a **parameter**, not a constant read inside it:
     `holdUntilReady(ctx context.Context, ready func(context.Context) (bool, error), max time.Duration) error`
     and pass a package constant `writeHoldMax = 15 * time.Minute` from `applyOne`.
   - Clamp each poll sleep to the remaining bound, so a hold cannot overshoot by a full interval and a short bound still expires promptly.
   - A non-nil error from `ready` means "not ready yet" — keep polling until the bound, which is the backstop; do not abort on the first poll error. The error is never acted on, so a future reader must not assume it fails fast; say exactly that in `holdUntilReady`'s doc comment.
   - Honour `ctx` cancellation throughout (`sleepCtx` already exists), including a non-blocking `ctx` check at the top of each poll iteration; a cancelled `ctx` returns the wrapped `ctx.Err()`, not `ErrStartingTimeout`, so a shutdown is never reported as a boot timeout.
   - Export one sentinel from `pkg/queue`: `var ErrStartingTimeout = stderrors.New("vault-api did not become ready")`, carrying a doc comment in `ErrClosed`'s style, and return it (wrapped) from `holdUntilReady` on expiry, so `applyOne`'s existing failure path carries it — do not invent a second reporting channel.
   - **Why 15 minutes:** the cold-start duration is unmeasured — vault task `5E7B367C-9BD9-4194-BE04-D34C4ECF4871` asserts ~8 minutes with no logged start→ready read, and pins a 12-minute stub window for its verification. The bound sits above both deliberately, because a held write blocks that vault's entire FIFO for its duration — a shorter bound would fail the very boot it exists to survive. State this reasoning in the `writeHoldMax` comment, and carry the cold-start duration into `docs/optimistic-writes.md` in requirement 8 so it is not prompt-only.

5. **A distinct failure reason.** In `failureReason` (`pkg/mutations/mutations.go`), return `"starting-timeout"` when `errors.Is(err, queue.ErrStartingTimeout)` — a typed sentinel on both sides, never a string match. Keep every other case on today's path. Add a spec in `pkg/mutations` asserting `failureReason(errors.Wrapf(ctx, queue.ErrStartingTimeout, "apply task write")) == "starting-timeout"` and that a `409 approval_required` still yields its `HTTPError` detail.

6. **Wire `Ready`.** Add an optional `Readiness vaultapi.ReadinessClient` field to `mutations.Deps`. In `enqueueWrite`, declare `var ready func(context.Context) (bool, error)` and assign it only when `s.deps.Readiness != nil`; pass `Ready: ready`. The closure must **not** be a bare `Readiness.Ready`:
   ```go
   readiness := s.deps.Readiness
   ready = func(ctx context.Context) (bool, error) {
       r, err := readiness.Readiness(ctx)
       if err != nil {
           if vaultapi.IsStarting(err) { return false, nil } // booting is "not yet", not a failure
           return false, err
       }
       return r.Ready, nil
   }
   ```
   A nil dep leaves `Ready` nil, so no hold runs; the write stays on the normal three-attempt transient path (the `Ready == nil` bullet in requirement 7), **not** today's single-attempt refusal path — requirement 2 changes `IsTransient` for every caller. Wire it where `pkg/factory/mutations.go` builds the mutations `Deps`, using a checked assertion `rc, ok := defaultWriter().(vaultapi.ReadinessClient)` (a direct conversion does not compile — the static type is `vaultapi.Writer`). Add a `pkg/mutations` spec that drives the closure against an `httptest` server answering `503 {"status":"starting"}`, with `Deps.Readiness` set to `vaultapi.New(vaultapi.Config{BaseURL: server.URL}).(vaultapi.ReadinessClient)` — never through `defaultWriter()`, whose `sync.OnceValue` is bound at first use and cannot be re-pointed per spec. (httptest + 503, as in `pkg/vaultapi/starting_internal_test.go`, which carries the `{"status":"starting"}` body — `readiness_internal_test.go`'s 503 uses a different body.) Assert it returns `(false, nil)`, not an error.

7. **Unit specs** (Ginkgo/Gomega + counterfeiter; an `httptest` server is the only network allowed):
   - `IsTransient(WriteError{Code: 503, Starting: true})` is true; `IsTransient(WriteError{Code: 503})` is false; `IsTransient(WriteError{Code: 409, Body: "approval_required"})` is false.
   - Hold behaviour: an `Apply` that returns the starting error twice then succeeds is applied and **not** reported through `Failed`, while a fake `Ready` reports false on its first call and true on every later call.
   - Bounded expiry: add `pkg/queue/hold_internal_test.go` (package `queue` — the `_internal_test.go` pattern already used in `pkg/board` and `pkg/factory`) and call `holdUntilReady` with a 50 ms bound: a `Ready` that never turns true returns `ErrStartingTimeout`. Also assert `holdUntilReady` returns `context.Canceled` (wrapped) on `ctx` cancellation. Do **not** test *expiry* by driving `applyOne` — it passes the fixed `writeHoldMax` (15 min), so that path cannot finish in 50 ms under the suite's 60 s timeout. The hold's *success* path is still driven through `applyOne` by the hold-behaviour bullet above, whose fake `Ready` turns true on its second call. Separately, assert that `applyOne` reports `Failed` once (not twice) when its `Apply` returns a wrapped `ErrStartingTimeout`, which is the same failure path the expiry feeds.
   - A write with `Ready == nil` does not hold: it spends the normal three attempts (1 s + 2 s backoff, because `IsTransient` now classifies the starting error as transient) and then reports `Failed` once — the nil default must not hang and must not wait.
   - An ordinary refusal with `Ready` set never calls it: `applyOne` with `Write{Ready: fake, Retryable: queue.IsTransient}` whose `Apply` returns `WriteError{Code: 409}` calls `fake` zero times and reports `Failed` once.
   - Write-path contract: extend `TestWriterReportsRefusal` in `pkg/vaultapi/write_internal_test.go` (or add a sibling `DescribeTable` beside `pkg/vaultapi/starting_internal_test.go`) so a `503` carrying `{"status":"starting"}` yields `WriteError.Starting == true` and a `400` carrying the same body yields `false`. Nothing else proves `writeInto` marks the boot answer — a `Starting` that is never set leaves every other spec green.
   - A wiring spec proves the whole chain, not just a type assertion. (a) **Factory hop:** in `pkg/factory`, pass a `pkg/queue/mocks.Queue` fake to `factory.CreateAPIHandler` in place of `startWriteQueue()` (add a **sibling** helper beside `pkg/factory/api_test.go`'s `newTestAPIHandlerWithManager` and leave that helper alone — two existing specs drive it with the real queue and depend on it applying the write ("a mutation must wake the stream", the flag route; "streams a write_failed event when vault-cli refuses a queued write", the phase route), so a mock there breaks both. Alias the import, e.g. `queuemocks` — `pkg/factory/api_test.go` already imports vault-cli's `mocks`), drive one queued frontmatter-write route (e.g. `PATCH /api/tasks/{id}/phase`) through the handler, and assert the captured `queue.Write.Ready != nil`. Assert nothing about the closure's return value here: `CreateMutationService` builds it from `defaultWriter()`, a process-wide `sync.OnceValue` bound to `VAULT_API_URL` at first use, so a `pkg/factory` spec cannot point it at an `httptest` server without consuming the Once first — and Ginkgo shuffles top-level containers, so any other `CreateAPIHandler` spec that runs first locks the base URL to `127.0.0.1:9091` and the assertion fails with a dial error. This hop is the only test that proves `CreateMutationService` sets `Readiness:` in its `mutations.Deps` literal; the type assertion proves only that `defaultWriter()` implements the interface. (b) **Mutations hop:** a `pkg/mutations` spec builds a service with `Deps.Readiness` set and a fake `WriteQueue`, enqueues through a real route, and asserts the captured `queue.Write.Ready != nil` and `(false, nil)`. (a) and (b) are different hops — (b) alone leaves a missing `Readiness:` field in `CreateMutationService` green, because it sets `Deps.Readiness` directly.
   - A spec asserts `enqueueWrite` with `Deps.Readiness` nil captures a `queue.Write` whose `Ready == nil` (the nil-dep guard must not build a closure over a nil interface).

8. **Docs and changelog.** Update `docs/optimistic-writes.md` § Failure and revert: a `503 {"status":"starting"}` is no longer a refusal — it is held until `/readiness` reports ready, bounded at 15 minutes, and its expiry publishes `reason: starting-timeout`; state that every other refusal is still never retried and that the hold blocks that vault's FIFO for its duration. Add a `CHANGELOG.md` bullet under `## Unreleased` starting with a conventional prefix (`fix:`) — create that heading above the newest version section if it is absent at the branch head — and listing the change set in the repo's existing `Change set: <paths>` style (`pkg/vaultapi/write.go`, `pkg/vaultapi/client.go`, `pkg/queue/queue.go`, `pkg/mutations/mutations.go`, `pkg/factory/mutations.go`, `docs/optimistic-writes.md`). Also carry the cold-start duration and the 15-minute bound into that doc section, and correct the four comments this change makes false: `pkg/queue/queue.go`'s "short enough that a write still lands inside SC3's 30 s window" (near `writeBackoffBase`), "A refusal is never retried: the answer would be identical" (above `applyOne`), and `IsTransient`'s own doc "A refusal is not transient … so an HTTP refusal is never retried"; plus `pkg/mutations/mutations.go`'s `enqueueWrite` doc "the queue never retries".
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.
- No real subprocess or Claude API calls in tests; an `httptest` server is the only network allowed, as in `pkg/vaultapi/readiness_internal_test.go`.
- The request path must keep answering `202` on enqueue; this change is entirely inside the consumer.
- An ordinary refusal (e.g. `409 approval_required`) must never wait — only the boot answer does.
- The six process-spawning routes (run / take-over / execute-command) stay synchronous and are out of scope; only queued frontmatter writes are held.
- Repo-relative paths only.
- Before finishing, re-run `<verification>` and confirm it passes; walk each requirement against the change.
</constraints>

<verification>
Run `make precommit` — must pass.
</verification>
