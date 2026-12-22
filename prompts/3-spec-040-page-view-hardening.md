---
status: draft
spec: [040-page-view]
created: "2026-12-22T15:30:00Z"
branch: test/spec-040-order-v2run1f
task: a7cb4906-850a-52da-afc5-17b98ff67375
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

Harden and prove the page and compatibility routes against traversal, symlink escape, write verbs, HTML injection and regressions, and make the read-only rule cover every write verb. This prompt depends on `1-spec-040-page-service.md` (the document-rendering service) and `2-spec-040-page-route-and-open-redirect.md` (`NewPageHandler`, the `/v` registration and the `/open` redirect).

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
Open questions for the reviewer (spec vs current repository), not execution instructions:

- Spec AC7 expects a symlink inside the vault pointing outside it, requested by name, to return 404 via the page read guard. That guard now lives in vault-api behind the `PageSource` seam; this prompt makes the handler test double mirror the guard (resolve with `filepath.EvalSymlinks`, refuse a target outside the vault root) and pins the `vaultapi.NotFoundError` -> 404 mapping.
- Spec AC8 says a body-level `<script>` tag renders "escaped — appears as text". The pinned renderer (goldmark safe default) drops raw HTML and emits `<!-- raw HTML omitted -->`, so the test asserts no executable script element rather than escaped script text.
- Spec AC8 names `GET /ws` among the existing routes. This router exposes SSE at `GET /api/events`, not `/ws`; the no-regression test covers `/api/vaults`, `/api/tasks`, `/api/goals`, `/api/topics` and the static `/`.
- Spec AC8's `git diff origin/master -- pkg/handler/router.go` check cannot run inside the container (`.dark-factory.yaml` sets `hideGit: true`); this prompt verifies route order with a source read and existing-route tests instead, and leaves the git diff check on the spec's operator verification ladder.
- Spec AC1 and Constraints pin `github.com/bborbe/vault-markdown` at v0.1.0, but `go.mod` pins v0.1.2; these prompts keep v0.1.2 and do not downgrade.
- Spec's Post-Deploy probes (curl, launchctl, deploy_check) are operator-only and intentionally not in this prompt's container verification.
-->

</context>

<requirements>

1. **Add a counting page-source double and router helper** in `pkg/handler/page_test.go`:
   ```go
   type countingPageSource struct {
       inner          pageview.PageSource
       pageCalls      int
       backlinksCalls int
   }

   func (c *countingPageSource) Page(
       ctx context.Context, vaultName string, pagePath string,
   ) (*vaultapi.Page, error) {
       c.pageCalls++
       return c.inner.Page(ctx, vaultName, pagePath)
   }

   func (c *countingPageSource) Backlinks(
       ctx context.Context, vaultName string, pagePath string,
   ) ([]vaultapi.Backlink, error) {
       c.backlinksCalls++
       return c.inner.Backlinks(ctx, vaultName, pagePath)
   }
   ```
   Add `newPageTestRouterWithSource(t *testing.T, vaultDir string, source pageview.PageSource) http.Handler` that builds `handler.CreateHTTPRouter(&fakeBoard{}, &fakeMutations{}, staticFS, events.NewHub(), pageview.NewService(pageTestVaults{dir: vaultDir}, source), nil, nil)`. Use the same `fstest.MapFS` (including `index.html`, `app.js`, `style.css`) as `newPageTestRouter`.

2. **Traversal costs zero reads.** Add `TestPageTraversalRefused` with a counting source over the fixture vault. Assert each of these returns `404`:
   - `GET /v/private-personal/page/../../../../etc/passwd`
   - `GET /v/private-personal/page/../../../../etc/passwd.md`
   - `GET /open?vault=private-personal&file=../../../../etc/passwd`
   After all requests, the counting source must have recorded **zero** `Page` calls and **zero** `Backlinks` calls. Do not assert only the status: the zero-read count is the point.

3. **Symlink escape is refused.** Extend `pageTestSource.Page` so it resolves the requested path with `filepath.EvalSymlinks` (after checking the file exists) and, when the resolved path is not inside `s.dir`, returns `vaultapi.NotFoundError{Message: "symlink outside vault"}` — mirroring vault-api's guard. Then add `TestPageSymlinkEscapeIsNotFound`: create a file outside the fixture vault and a symlink inside it pointing at that file (e.g. `escape.md` -> outside file); assert `GET /v/private-personal/page/escape.md` returns `404` and `GET /open?vault=private-personal&file=escape.md` returns `404`. Add a comment stating the symlink-out-of-vault guard lives in vault-api behind the `PageSource` seam in production.

4. **Empty, folder, non-markdown and unknown-vault paths are 404.** Add `TestPageInvalidPathsAreNotFound` asserting `404` for:
   - `GET /v/private-personal/page/` (empty path; falls through to the static handler)
   - `GET /v/private-personal/page/24%20Goals/` (folder path; also assert the response body does not contain `Some Goal` — never a directory listing)
   - `GET /v/private-personal/page/Alpha` (non-markdown)
   - `GET /v/nonexistent/page/Alpha.md` (unknown vault)
   - `GET /open?vault=nonexistent&file=Alpha.md` (unknown vault)
   Also assert `GET /v/private-personal/page/Alpha.md` over a vault whose configured `Path` is a non-existent directory returns `404` (the missing/unmounted vault-root failure mode).

5. **The full method matrix is refused on both routes.** Keep `TestPageRouteRefusesNonGet` covering `POST`, `PUT`, `PATCH` and `DELETE` on `/v/private-personal/page/Alpha.md`, each returning `405`. Extend `TestOpenRefusesNonGet` from `POST` to all four verbs on `/open?vault=private-personal&file=Alpha.md`, each returning `405`.

6. **Body-level script is not executable.** Add `TestPageEscapesScript`: `GET /v/private-personal/page/Echo.md` returns `200`; the body must not contain `<script` (case-insensitive) and must not contain an executable script element; assert the body contains `<!-- raw HTML omitted -->` (goldmark's safe default) or at minimum no `<script` element. Assert on the body, not the frontmatter — frontmatter is stripped and would prove nothing.

7. **Static fallback still works.** Add `TestPageStaticFallbackServesUnclaimedPath`: request `GET /app.js` against the page-test router (whose `fstest.MapFS` carries `app.js`); assert `200` and body `console.log('app')`. This proves the page routes were registered before the catch-all and did not shadow the static tree.

8. **Route order is pinned without git.** Add `TestPageRoutesRegisteredBeforeStaticCatchAll`: read `router.go` from the package directory with `os.ReadFile("router.go")`; assert the index of `Handler(NewPageHandler(pages))` and the index of `Handler(NewOpenHandler(pages))` are each `>= 0` and less than the index of `router.PathPrefix("/")`.

9. **Existing addresses still answer.** Add `TestPageExistingRoutesUnchanged`: using the existing `newRouter(&fakeBoard{})` helper (or the page-test router with the static tree), assert `GET /api/vaults`, `GET /api/tasks`, `GET /api/goals` and `GET /api/topics` each return `200` with `Content-Type: application/json`, and `GET /` returns `200` with the index body. This proves the new routes did not intercept any existing path.

10. **Read and render failures are 500 with no partial body.**
    - Add `TestPageReadErrorIs500`: wrap `pageTestSource` in a source whose `Page` returns a generic error (`stderrors.New("permission denied")`) for `Alpha.md`; assert `GET /v/private-personal/page/Alpha.md` returns `500`, the body contains `Internal Server Error`, and the body does not contain `Important Title` or `<table>`. Also assert `GET /open?vault=private-personal&file=Alpha.md` returns `500` when `Page` returns a generic error (the `Exists` path maps only `NotFoundError` to 404).
    - Add `TestPageRenderErrorIs500`: define a small fake implementing `pageview.Service` (`Render`, `RenderBody`, `Exists`) whose `Render` returns a generic error; build the router with it and assert `GET /v/private-personal/page/Alpha.md` returns `500` with no partial body. This pins the renderer-failure row of the spec's Failure Modes table.

11. **Keep existing coverage green.** `TestPageContentAPIReturnsRenderedBody`, `TestPageContentAPIEscapesScript`, `TestPageContentAPIMissingPageIsNotFound` and the `TestOpen...` redirect tests must keep passing; do not regress `/api/pages`.

12. **Self-check before finishing.** Re-run the verification below and confirm every command exits 0; walk each numbered requirement and the spec's AC7 and AC8 against the change.

</requirements>

<constraints>

- The routes are read-only: `GET` only; every other method is `405`, on both the page route and `/open`.
- Path traversal and symlink escape are the primary risk. Every read goes through the page service's `PageSource`; the route must not open files itself, and a traversal must be refused before any seam call (zero reads).
- An unknown vault is a `404`, never a `500`; a missing page is a `404`.
- There is no directory listing: a folder path returns `404`, never an index of names.
- Page content is untrusted markdown; the handler must not splice the raw path, vault name or file content into the document unescaped. The renderer escapes or drops body-level HTML, and the document wrapper escapes every value except the renderer output.
- No change to the card link builder, the board's list responses, or any existing route (other than the page route delivered by prompt 2).
- No new configuration key; no caching of rendered pages or page bodies; no renderer change; `go.mod` stays on `github.com/bborbe/vault-markdown v0.1.2`.
- No styling work beyond the existing static stylesheet.
- No change to vault-cli and no vault-cli version bump.
- No standalone viewer binary and no new process.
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
test "$(grep -nF 'Handler(NewPageHandler(pages))' pkg/handler/router.go | head -1 | cut -d: -f1)" -lt "$(grep -nF 'router.PathPrefix("/")' pkg/handler/router.go | cut -d: -f1)"
test "$(grep -nF 'Handler(NewOpenHandler(pages))' pkg/handler/router.go | head -1 | cut -d: -f1)" -lt "$(grep -nF 'router.PathPrefix("/")' pkg/handler/router.go | cut -d: -f1)"
test "$(grep -c 'github.com/bborbe/vault-markdown v0.1.2' go.mod)" = "1"
```

`make precommit` must pass. If `make` fails with a VCS-stamping error because `.dark-factory.yaml` sets `hideGit: true`, run `GOFLAGS=-buildvcs=false ROOTDIR=/workspace make precommit`. The direct `go test` needs the `GOPRIVATE` prefix because the environment does not inherit the `Makefile` export. The ordering checks re-assert both page registrations sit before the static catch-all; the last check re-asserts the renderer pin.

</verification>
