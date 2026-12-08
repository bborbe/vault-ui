---
status: completed
summary: Replaced the hand-rolled pprof registration with libhttp.RegisterPprofIfLoopbackRequest, deleted the local endpoint list, kept the 2-minute write timeout, and added a router test asserting loopback 200 and remote/X-Forwarded-For 404.
execution_id: vault-ui-gated-exec-206-pprof-gated-registration
dark-factory-version: v0.201.1
created: "2026-12-08T14:28:56Z"
queued: "2026-12-08T14:28:56Z"
started: "2026-12-08T14:29:52Z"
completed: "2026-12-08T14:32:10Z"
branch: dark-factory/206-pprof-gated-registration
---

# Replace the hand-rolled pprof with the gated helper

<summary>
- The admin router mounts the profiling endpoints through the shared library helper instead of a local copy
- The endpoints answer on loopback and 404 to every other caller, where they are currently reachable from any interface
- The local copy of the endpoint list is deleted, so the paths are declared in one place
- The write timeout that lets a 30 s profile finish is kept
- A test asserts the loopback 200 and the remote 404 against the production router
</summary>

<objective>
`vault-ui` serves `:9090` on every interface and mounts its profiling endpoints with no gate at all, so `/debug/pprof/cmdline` publishes the process's argv — which can carry a vault path or a token — to anything that can reach the port. The library now ships a registration that gates per request; this replaces the local copy with it. The endpoints stay reachable on loopback, which is where a profile is actually taken, and everything else gets a 404.
</objective>

<context>
Read `README.md` for the project's conventions (check for a `CLAUDE.md` first and follow it if present).

Read these files before writing anything:
- `pkg/factory/factory.go` — `registerPprof` (around line 113) and its call inside `CreateHTTPServer` (around line 137), plus the `libhttp.NewServer` call that sets a 2-minute write timeout for profiles.
- `pkg/factory/factory_test.go` — the existing test style and any router assertions already there.
- `go.mod` — the `github.com/bborbe/http` pin (currently `v1.26.34`).
- `docs/dod.md` — the Definition of Done this prompt is judged against.

The helper is `libhttp.RegisterPprofIfLoopbackRequest(router *mux.Router) bool` in `github.com/bborbe/http` v1.29.0. Read its source once the dependency is bumped — `$(go env GOMODCACHE)/github.com/bborbe/http@v1.29.0/http_pprof-gated.go` — rather than relying on this description. The per-request form is the right one here: this server binds `:9090` on every interface, so a bind-time gate would mount nothing.
</context>

<requirements>
1. Bump `github.com/bborbe/http` to `v1.29.0` in `go.mod` and run `go mod tidy`.

2. Delete the local `registerPprof` function and its `net/http/pprof` import.

3. In `CreateHTTPServer`, replace the `registerPprof(router)` call with `libhttp.RegisterPprofIfLoopbackRequest(router)`. Keep its position — after the admin routes and before `libhttp.NewServer`.

4. Keep the `libhttp.NewServer` write-timeout option and its comment exactly as they are: a 30 s profile must still finish inside the server timeout. Do not drop or shorten it.

5. Add a test in `pkg/factory/factory_test.go` that builds the production admin router and asserts the gate both ways:
   - `GET /debug/pprof/` with `RemoteAddr` `127.0.0.1:1234` answers `200`;
   - the same request with `RemoteAddr` `203.0.113.5:1234` answers `404`;
   - the same remote request carrying `X-Forwarded-For: 127.0.0.1` still answers `404`.
   Set `RemoteAddr` explicitly on every case — `httptest.NewRequest` defaults it to `192.0.2.1:1234`, which is not loopback, so an unset field silently exercises only the reject path. If the router is not reachable from the test without starting a real listener, extract the router construction into a small helper and call it from both `CreateHTTPServer` and the test, changing nothing about what it does.

6. Add a `- feat:` bullet under the `## Unreleased` heading in `CHANGELOG.md`; create the heading only if it is absent, and never add a second one. Assert with `grep -c '^## Unreleased$' CHANGELOG.md` that the count is `1`.

7. Run `make precommit` and confirm it passes; walk each numbered requirement against the change.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Do not change any other route, handler or behaviour.
- Existing tests must still pass unchanged.
- All paths are repo-relative; no absolute or home-relative paths.
- Do not add a `//nolint` without an explanation on the same line.
- Do not run `go mod vendor`.
</constraints>

<verification>
Run `make precommit` — must pass.
</verification>
