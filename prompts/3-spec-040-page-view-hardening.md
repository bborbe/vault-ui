---
status: draft
spec: [040-page-view]
created: "2026-12-22T12:20:00Z"
branch: test/spec-040-order-v2run1d
task: 8cf4a587-6352-51bc-962a-e14a1a8190ab
---

# Lock the page routes' read-only, traversal, escaping and no-regression guarantees

<summary>
- Traversal requests to both page routes are refused with 404 and zero page-service reads
- Empty, folder and non-markdown page paths are refused with 404, never a directory listing
- Unknown vaults and missing pages are 404, while unreadable pages are 500 with no partial body
- A symlink refusal from the vault service maps to 404
- A body-level script tag never renders as an executable element
- The board's existing list routes and the static tree keep answering
- Existing route registrations stay ahead of the static catch-all
</summary>

<objective>
Harden and prove the page view boundary against traversal, directory listing, write verbs, HTML injection and regressions, and make the SPA page-shell route reject invalid vault-relative page paths before serving the shell. Depends on prompts 1 and 2.
</objective>

<context>
Read these before changing anything:

- `pkg/pageview/pageview.go` — `splitPagePath`, `RenderBody`, `Exists`, `NotFoundError`.
- `pkg/pageview/pageview_test.go` — existing traversal `DescribeTable` and error-mapping specs.
- `pkg/handler/static.go` — `NewIndexHandler(fsys fs.FS) http.Handler` (serves `index.html`, answers non-GET with 405), `canonicalName`.
- `pkg/handler/router.go` — `/api/pages/{vault}/{path:.+}`, `/v/{vault}/page/{path:.+}`, `/open` before `PathPrefix("/")`.
- `pkg/handler/page.go`, `pkg/handler/api_pages.go`, `pkg/handler/api_common.go`.
- `pkg/handler/page_test.go` — `pageTestVaults`, `newPageFixture`, `pageTestSource`, `newPageTestRouter`, `doPageRequest`.
- `pkg/handler/api_test.go` — `fakeBoard`, `newStubPageService`, `newRouter`.
- `pkg/board/board.go` — `Board` interface (`ListVaults`, `ListTasksBody`, `ListGoals`, `ListTopics`).
- `pkg/vaultapi/client.go` — `Page`, `Backlink`, `NotFoundError`.
- Coding guides (in-container paths): `/home/node/.claude/plugins/marketplaces/coding/docs/go-security-linting.md`, `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`, `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md`.

Open questions for the reviewer (spec vs current repository):

<!-- OPEN QUESTION: Spec AC7 expects GET /v/nonexistent/page/Alpha.md to return 404. The SPA shell handler has no configured-vault set and serves index.html for any valid vault name; the client then shows the error from GET /api/pages. This prompt enforces syntactic path validation on the shell route (traversal, folder, empty and non-markdown paths become 404) but leaves unknown-vault on /v to the client unless the reviewer wants an extra vault lookup. -->
<!-- OPEN QUESTION: Spec AC7 expects a symlink inside the vault pointing outside it to return 404 via the page read guard. That guard now lives in vault-api (the PageSource seam); the repo test pins only that vault-api's NotFoundError maps to 404. -->
</context>

<requirements>
1. Add `ValidPagePath` to `pkg/pageview/pageview.go` and use it in both places:
   ```go
   // ValidPagePath reports whether pagePath is a vault-relative markdown path the
   // page routes may serve: non-empty, not absolute, ending in .md with a
   // non-empty name, and with no empty, "." or ".." segment.
   func ValidPagePath(pagePath string) bool {
       if pagePath == "" || strings.HasPrefix(pagePath, "/") || !strings.HasSuffix(pagePath, ".md") {
           return false
       }
       segments := strings.Split(pagePath, "/")
       for _, segment := range segments {
           if segment == "" || segment == "." || segment == ".." {
               return false
           }
       }
       return segments[len(segments)-1] != ".md"
   }
   ```
   Refactor `splitPagePath` to start with `if !ValidPagePath(pagePath) { return "", "", NotFoundError{Message: "Page not found: " + pagePath} }` and keep its existing dir/name split and error behavior.

2. In `pkg/handler/static.go`, update `NewIndexHandler` so it refuses an invalid page path before reading `index.html`:
   - Keep the method check first: non-GET/non-HEAD returns `writeDetail(resp, http.StatusMethodNotAllowed, "Method Not Allowed")`.
   - Read `pagePath := mux.Vars(req)["path"]`; if `!pageview.ValidPagePath(pagePath)`, call `writeNotFound(resp)` and return.
   - Only then read and serve `index.html`.
   Add the `github.com/gorilla/mux` and `github.com/bborbe/vault-ui/pkg/pageview` imports. Update the function doc comment to state that a non-markdown or escaping path is refused with 404. Do not change `NewStaticHandler` or `canonicalName`.

3. Add Ginkgo specs in `pkg/pageview/pageview_test.go` (a `DescribeTable` for `ValidPagePath`, with `Entry` cases) asserting true for `Alpha.md` and `24 Goals/Some Goal.md`; false for `""`, `/Alpha.md`, `Alpha`, `.md`, `24 Goals/`, `../Alpha.md`, `a/../Alpha.md` and `a//b.md`.

4. Add handler hardening tests in `pkg/handler/page_test.go` (plain `testing`, `package handler_test`, names `TestPage...`/`TestOpen...`):
   - Define a `countingPageSource` wrapper around `pageTestSource` that increments counters in `Page` and `Backlinks`; define a helper `newPageTestRouterWithPages(pages pageview.Service) http.Handler` that builds `handler.CreateHTTPRouter(&fakeBoard{}, &fakeMutations{}, fstest.MapFS{"index.html": {Data: []byte("<html>index</html>")}}, events.NewHub(), pages, nil, nil)`.
   - `TestPageTraversalRefusedWithZeroReads`: build the router over a counting source and fixture vault. Assert `GET /api/pages/private-personal/../../../../etc/passwd` returns `404`, `GET /v/private-personal/page/../../../../etc/passwd` returns `404`, and after both requests the counting source recorded zero `Page` calls and zero `Backlinks` calls.
   - `TestPageInvalidPathsAreNotFound`: assert `404` for `GET /api/pages/private-personal/` (empty path), `GET /api/pages/private-personal/24%20Goals/` (folder path, never a listing), `GET /api/pages/private-personal/Alpha` (non-markdown), `GET /v/private-personal/page/24%20Goals/`, and `GET /v/private-personal/page/Alpha`; assert no response body contains the fixture page text `Important Title`.
   - `TestPageUnknownVaultIsNotFound`: `GET /api/pages/nonexistent/Alpha.md` returns `404` and `GET /open?vault=nonexistent&file=Alpha.md` returns `404`.
   - `TestPageSymlinkEscapeIsNotFound`: with a `PageSource` double whose `Page` returns `vaultapi.NotFoundError{Message: "symlink outside vault"}` for `escape.md`, assert `GET /api/pages/private-personal/escape.md` returns `404` and `GET /open?vault=private-personal&file=escape.md` returns `404`. Add a comment in the test that the symlink-out-of-vault guard lives in vault-api behind the `PageSource` seam, so this test pins the 404 mapping.
   - `TestPageInternalErrorIs500`: with a `PageSource` whose `Page` returns a generic error (`stderrors.New("permission denied")`), assert `GET /api/pages/private-personal/Alpha.md` returns `500` and the body contains `Internal Server Error` and not `Important Title`; with a source whose `Page` succeeds but `Backlinks` returns a generic error, assert `500`.
   - Keep `TestPageContentAPIEscapesScript` and confirm it asserts `GET /api/pages/private-personal/Echo.md` returns 200, the decoded `body` contains no `<script>` substring and no `alert(1)` text, and it records the renderer's raw-HTML-omitted marker. Do not assert escaped script text.
   - `TestPageExistingRoutesUnchanged`: build the router with a `fakeBoard` carrying at least one vault, task body, goal and topic; request `GET /api/vaults`, `GET /api/tasks`, `GET /api/goals` and `GET /api/topics`; assert each returns `200`. Use the existing `fakeBoard` fields (`vaults`, `taskBody`, `goals`, `topics`).
   - Keep `TestPageStaticFallbackServesUnclaimedPath` from prompt 2; do not duplicate it.

5. No new config key; no caching; no renderer change; no new dependency.

6. Self-check before finishing: run the verification below and confirm every command exits 0; walk the spec's AC7, AC8 and Failure Modes (unknown vault 404, missing page 404, traversal zero reads, unreadable page 500, renderer error 500, folder path 404) against the change.
</requirements>

<constraints>
- Read-only: GET only; every other method is `405` on `/api/pages/{vault}/{path}`, `/v/{vault}/page/{path}` and `/open`.
- Path traversal and symlink escape are the primary risk. Every read goes through `pkg/pageview`'s `ValidPagePath` and the `PageSource` seam; the handler must not open files itself, and a traversal must be refused before any page-service call.
- An unknown vault is a `404`, never `500`; a missing page is `404`; an unreadable page or failed render is `500` with no partial body.
- There is no directory listing: a folder path returns `404`, never an index of names.
- Page content is untrusted markdown; the handler must not splice the raw path, vault name or file content into a response unescaped.
- New routes stay registered before `router.PathPrefix("/")`; `router.SkipClean(true)` stays in force.
- No change to the card link builder, the board's list responses, or any existing route.
- No new configuration key; no caching; no renderer change; `go.mod` stays on `github.com/bborbe/vault-markdown v0.1.2`.
- Go error wrapping follows the repo's `github.com/bborbe/errors` convention; no `fmt.Errorf`.
- Do not modify `Makefile`, `.github/workflows/` or `e2e/`.
- Existing tests must still pass.
- Do NOT commit — dark-factory handles git.
</constraints>

<verification>
Run from the repo root; each must exit 0:
```bash
export PATH=/usr/local/go/bin:$PATH
export GOPRIVATE=github.com/bborbe/vault-markdown
make precommit
go test ./pkg/pageview/ -count=1
go test ./pkg/handler/ -run 'Page|Open' -count=1
go test ./... -run 'Page|Open' -count=1
```
</verification>
