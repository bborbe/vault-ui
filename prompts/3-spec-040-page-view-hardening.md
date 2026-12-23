---
status: draft
spec: [040-page-view]
created: "2026-12-23T20:30:00Z"
branch: test/spec-040-order-v2run1h
task: d15d89a0-94ca-5479-8866-b9c69feb7b1c
---

# Lock the page route's read-only, traversal, escaping and no-regression guarantees

<summary>

- A path that tries to escape the vault is refused with 404 and zero page-service reads
- A link that resolves outside the vault through a symlink is refused the same way
- An empty path, a folder path, a non-markdown path and an unknown vault all answer "not found"
- Both new addresses refuse every write verb, not just one
- A page body containing a script tag never renders as an executable element
- A page read or render failure answers 500 with no partial body
- A path the page routes do not claim still reaches the board's static tree
- The board's existing list addresses keep answering
- The new routes stay registered ahead of the static catch-all
- The released renderer stays pinned

</summary>

<objective>

Harden and prove the page and compatibility routes against traversal, symlink escape, write verbs, HTML injection and regressions, and make the read-only rule cover every write verb. This prompt depends on `1-spec-040-page-service.md` (the document-rendering service) and `2-spec-040-page-route-and-open.md` (`NewPageHandler`, the `/v` registration and the `/open` redirect).

</objective>

<context>

There is no `CLAUDE.md` in this repo. Read these before changing anything (all paths are repo-relative):

- `pkg/handler/page.go` (prompt 2) — `NewPageHandler` and `NewOpenHandler`, and the method checks that answer `405`.
- `pkg/handler/router.go` — the `/v/{vault}/page/{path:.+}` and `/open` registrations sit before `router.PathPrefix("/")`; `router.SkipClean(true)` lets a traversal reach the handler.
- `pkg/pageview/pageview.go` (prompt 1) — `Service` (`Render`, `RenderBody`, `Exists`), `NotFoundError`, `PageURL`, the `splitPagePath` guard that rejects `.`/`..`/empty segments before any seam call, and the `os.Stat` vault-root check.
- `pkg/handler/page_test.go` — helpers and fixtures: `pageTestVaults`, `newPageFixture` (writes `Alpha.md`, `Beta.md`, `Gamma.md`, `Delta.md`, `Links.md`, `Echo.md` and `24 Goals/Some Goal.md`), `pageTestSource`, `newPageTestRouter`, `doPageRequest`, and the existing `TestPage...`/`TestOpen...` tests.
- `pkg/handler/api_test.go` — `fakeBoard`, `fakeMutations`, `newRouter`, `newRouterWithMutations`, `newStubPageService`, and the static `fstest.MapFS` with `index.html`, `app.js`, `style.css`.
- `pkg/handler/static.go` — `NewStaticHandler`, `canonicalName` (the static fallback guard).
- `pkg/vaultapi/client.go` — `Page`, `Backlink`, `NotFoundError{Message string}`.
- `pkg/api/api.go` — `PageResponse` (`Title`, `Body`, `ObsidianURL`, `Backlinks`, `Hold`) and `DetailResponse`.
- `pkg/board/board.go` — `Vault`, `VaultsProvider`.
- Coding-plugin guides (in-container paths): `/home/node/.claude/plugins/marketplaces/coding/docs/go-security-linting.md`, `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`, `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md`.

The verification filter selects top-level tests named `TestPage...` or `TestOpen...`. The package already owns exactly one Ginkgo `RunSpecs` (under `TestSuite`), so add plain-`testing` functions, not a second suite.

<!--
Reviewer notes (spec vs current repository), not execution instructions:

- Spec AC7 expects a symlink inside the vault pointing outside it, requested by name, to return 404 via the page read guard. That guard now lives in vault-api behind the `PageSource` seam; this prompt makes the handler test double mirror the guard (resolve with `filepath.EvalSymlinks`, refuse a target outside the vault root) and pins the `vaultapi.NotFoundError` -> 404 mapping.
- Spec AC8 says a body-level `<script>` tag renders "escaped — appears as text". The pinned renderer (goldmark safe default) drops raw HTML and emits `<!-- raw HTML omitted -->`, so the test asserts no executable script element rather than escaped script text.
- Spec AC8 names `GET /ws` among the existing routes. This router exposes SSE at `GET /api/events`, not `/ws`; the no-regression test covers `/api/vaults`, `/api/tasks`, `/api/goals`, `/api/topics` and `/api/pages/{vault}/{path}`.
- Spec AC8's `git diff origin/master -- pkg/handler/router.go` check cannot run inside the container (`.dark-factory.yaml` sets `hideGit: true`); this prompt verifies route order with a source read and existing-route tests instead, and leaves the git diff check on the spec's operator verification ladder.
- Spec AC1 and Constraints pin `github.com/bborbe/vault-markdown` at v0.1.0, but `go.mod` pins v0.1.2; these prompts keep v0.1.2 and do not downgrade.
- Spec's Post-Deploy probes (curl, launchctl, deploy_check) are operator-only and intentionally not in this prompt's container verification.
-->

</context>

<requirements>

1. **Traversal costs zero reads.** Add a `TestPageTraversalRefused` test. Wrap the page-source seam in a counting double (counts `Page` and `Backlinks` calls) and build the router over it. Assert `GET /v/private-personal/page/../../../../etc/passwd` returns `404` and the double recorded **zero** `Page` and zero `Backlinks` calls. Do not assert only the status: the zero-read count is the point. Repeat the assertion for `GET /v/private-personal/page/../../../../etc/passwd.md`.

2. **Symlink escape is refused.** In the handler test double `pageTestSource.Page`, mirror vault-api's symlink-out-of-vault guard before reading: join the requested path under the fixture root, resolve it with `filepath.EvalSymlinks`, resolve the fixture root the same way, and use `filepath.Rel` to confirm the resolved target stays inside the root (reject a relative path equal to `..` or starting with `..` plus the path separator). Any failure or escape returns `vaultapi.NotFoundError{Message: "page not found: " + pagePath}`. Add a `TestPageSymlinkOutsideVaultRefused` test that creates a file outside the fixture vault and a symlink inside it pointing at that file; request the symlink by name (e.g. `/v/private-personal/page/escape.md`) and assert `404`.

3. **Empty, folder, non-markdown and unknown-vault paths are 404.** Add tests asserting:
   - `GET /v/private-personal/page/` returns `404` (it does not match the page route and falls to the static handler);
   - `GET /v/private-personal/page/24%20Goals/` returns `404` — the fixture already holds `24 Goals/Some Goal.md`, so this is a real folder and the response never renders a listing;
   - `GET /v/private-personal/page/Alpha` (no `.md`) returns `404`.
   Keep the existing `TestPageRouteUnknownVaultIsNotFound` from prompt 2 asserting `GET /v/nonexistent/page/Alpha.md` returns `404`, not `500`.

4. **The full method matrix is refused on both routes.** `TestPageRouteRefusesNonGet` already asserts `POST`, `PUT`, `PATCH` and `DELETE` each return `405` for `/v/private-personal/page/Alpha.md`; extend `TestOpenRefusesNonGet` to assert the same four verbs each return `405` for `/open?vault=private-personal&file=Alpha.md`.

5. **Body-level script is escaped.** Add a `TestPageEscapesScript` test. `GET /v/private-personal/page/Echo.md` (whose body holds a raw `<script>` tag) returns `200`, must not contain a literal `<script>alert(1)</script>` element, must not contain an executable `<script>` tag, and must contain the renderer's dropped-raw-HTML marker `<!-- raw HTML omitted -->`. Assert on the body, not the frontmatter — frontmatter is stripped and would prove nothing.

6. **Read and render failures answer 500 with no partial body.** Add a test using a `pageview.Service` stub whose `Render` returns a generic (non-not-found) error; `GET /v/private-personal/page/Alpha.md` returns `500` and the response body is the JSON detail response, not a partially rendered HTML document (assert no `<!doctype html>` in the body). Add a second case where the stub's `Render` returns `pageview.NotFoundError`; the same request returns `404`. The stub must implement `Render`, `RenderBody` and `Exists` (e.g. `type failingPageService struct{ err error }` with `Render(ctx, vault, path) (string, error)`, `RenderBody(...) (api.PageResponse, error)` and `Exists(...) (bool, error)`).

7. **Static fallback still works.** Add a `TestPageStaticFallback` test (or extend `TestPageRouteFallsBackToStaticTree`). Request a path no page route claims (e.g. `GET /app.js` against the `fstest.MapFS` used by the handler tests) and assert it returns the static tree's response; request `/` and assert the static index response. This proves the new routes were registered before the catch-all and did not shadow it.

8. **Existing addresses still answer.** Add a `TestPageExistingRoutesUnchanged` test asserting `GET /api/vaults`, `GET /api/tasks`, `GET /api/goals` and `GET /api/topics` still reach the board fake and return its response (not `404`), and `GET /api/pages/private-personal/Alpha.md` still returns `200` with the JSON `PageResponse`, so the new routes did not intercept an existing path.

9. **Renderer pin assertion.** `go.mod` must still carry exactly one line matching `github.com/bborbe/vault-markdown v0.1.2`; do not downgrade it or change `Makefile` / `.github/workflows/ci.yml`.

10. **Self-check before finishing.** Re-run the verification below and confirm it passes; walk each numbered requirement and the spec's AC7 and AC8 against the change.

</requirements>

<constraints>

- The routes are read-only: `GET` only; every other method is `405`, on both the page route and `/open`.
- Path traversal and symlink escape are the primary risk. Every read goes through the page service's `PageSource`; the route must not open files itself, and a traversal must be refused before any storage call.
- An unknown vault is a `404`, never a `500`.
- There is no directory listing: a folder path returns `404`, never an index of names.
- Page content is untrusted markdown; the handler must not splice the raw path, vault name or file content into the document unescaped. The renderer escapes body-level HTML, and the document wrapper escapes every value except the renderer output.
- No change to the card link builder, the board's list responses, or any existing route. The existing JSON page-content response and its hold badge continue to work unchanged.
- No new configuration key. The vault set is the one already configured.
- No caching of rendered pages or page bodies; no renderer change; `go.mod` stays on `github.com/bborbe/vault-markdown v0.1.2`.
- No change to vault-cli and no vault-cli version bump.
- No standalone viewer binary and no new process.
- No styling work beyond the existing static stylesheet.
- `make precommit` must stay green; the e2e lane (`make e2e`) is not part of this spec.
- Go error wrapping follows the repo's `github.com/bborbe/errors` convention; no `fmt.Errorf`.
- Do not modify `Makefile` or `.github/workflows/ci.yml`.
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.

</constraints>

<verification>

Run from the repo root; each must exit 0:

```bash
ROOTDIR=/workspace make precommit
GOPRIVATE=github.com/bborbe/vault-markdown go test ./... -run 'Page|Open' -count=1
test "$(grep -c 'github.com/bborbe/vault-markdown v0.1.2' go.mod)" = "1"
test "$(grep -nF 'Handler(NewPageHandler(pages))' pkg/handler/router.go | head -1 | cut -d: -f1)" -lt "$(grep -nF 'router.PathPrefix("/")' pkg/handler/router.go | cut -d: -f1)"
test "$(grep -nF 'Handler(NewOpenHandler(pages))' pkg/handler/router.go | head -1 | cut -d: -f1)" -lt "$(grep -nF 'router.PathPrefix("/")' pkg/handler/router.go | cut -d: -f1)"
grep -q 'func TestPageTraversalRefused' pkg/handler/page_test.go
grep -q 'func TestPageSymlinkOutsideVaultRefused' pkg/handler/page_test.go
grep -q 'func TestPageEscapesScript' pkg/handler/page_test.go
```

`make precommit` must pass. If `make` fails with a VCS-stamping error because `.dark-factory.yaml` sets `hideGit: true`, run `GOFLAGS=-buildvcs=false ROOTDIR=/workspace make precommit`. The direct `go test` needs the `GOPRIVATE` prefix because the environment does not inherit the `Makefile` export. The ordering checks assert the page and `/open` registrations sit before the catch-all line; the final checks assert the named hardening tests exist.

</verification>
