---
status: draft
spec: [040-page-view]
created: "2026-12-22T10:14:00Z"
branch: test/spec-040-order-v2run1b
task: bb8e503e-ab5f-5165-abbf-9759892d03e1
---

# Lock the page route's read-only, traversal and escaping guarantees

<summary>

- A path that tries to escape the vault is refused without reading any page
- A link that resolves outside the vault through a symlink is refused the same way
- An empty path, a folder path and an unknown vault all answer "not found"
- Both new addresses refuse every write verb, not just the one the earlier tests checked
- A page body containing a script tag cannot execute it
- A read or render failure answers "server error" with no partial page
- A path the page routes do not claim still reaches the board's static tree
- The board's existing addresses and the JSON page-content route keep answering
- The renderer stays pinned to the released version and the new route stays ahead of the catch-all

</summary>

<objective>

Harden the page and compatibility routes against traversal, symlink escape and write verbs, prove page content cannot inject executable HTML, prove read and render failures answer 500 without a partial body, and prove the new routes did not disturb the static tree or any existing address.

</objective>

<context>

There is no `CLAUDE.md` in this repo. Read these before writing anything.

Project files:

- `pkg/handler/page.go` (prompt 2) — `NewPageHandler` and `NewOpenHandler`, and the method check that answers `405`.
- `pkg/handler/router.go` — the page and `/open` registrations sit before `router.PathPrefix("/")`; `router.SkipClean(true)` lets a traversal reach the handler.
- `pkg/pageview/pageview.go` (prompt 1) — `Service`, `NotFoundError`, `PageURL`, `Render`, and the path validation (`splitPagePath`) that rejects `..`/`.`/empty segments before any seam call. The vault-root check uses `os.Stat` on the configured vault root; the page read itself goes through `pkg/vaultapi.Client`.
- `pkg/handler/page_test.go` (prompt 2) — the fixture vault, `pageTestSource`, `newPageTestRouter`, `doPageRequest`, `newPageFixture`, and the route tests to extend rather than duplicate.
- `pkg/handler/api_test.go` — `fakeBoard`, `fakeMutations`, the `fstest.MapFS` static tree (`index.html`, `app.js`, `style.css`), and the router helpers.
- `pkg/handler/static.go` — the static handler and its `canonicalName` guard.
- `pkg/vaultapi/client.go` — `Page`, `Backlinks`, and `vaultapi.NotFoundError`; the vault service owns the symlink-out-of-vault guard and reports a missing page or an escaped symlink as `NotFoundError`.
- `github.com/bborbe/vault-markdown` v0.1.2 — renders through goldmark with its safe default, so a raw `<script>` in a page body is dropped and replaced by `<!-- raw HTML omitted -->`, never emitted as an executable element. Assert the security property (no executable `<script>` element reaches the response), not a particular escaping form.
- Coding-plugin guides (in-container paths):
  - `/home/node/.claude/plugins/marketplaces/coding/docs/go-security-linting.md`
  - `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`

The verification filter selects top-level tests named `TestPage...` or `TestOpen...`. The handler package already owns exactly one Ginkgo `RunSpecs` (under `TestSuite`), so add plain-`testing` functions, not a second suite.

<!--
Reviewer note (open questions, not execution instructions):
- Spec AC7 pins a symlink-escape 404 against a local file read. The read and its
  guard now live in vault-api; `pkg/pageview` maps vault-api's `NotFoundError` to
  404. The symlink test below models the vault-api contract in the fixture source
  and asserts the route's mapping, while the traversal test proves the page view's
  own pre-read path validation (zero reads).
- Spec AC8's `git diff origin/master -- pkg/handler/router.go` check and the
  post-deploy probe are operator-side rungs on the spec's Verification ladder (the
  container has `.git` masked). This prompt proves the equivalent in-container
  properties with the static-fallback and existing-route tests.
- Spec AC1's pin line is `github.com/bborbe/vault-markdown v0.1.2` on this branch
  (the spec text says v0.1.0; `go.mod` pins v0.1.2).
-->

</context>

<requirements>

1. **Traversal costs zero reads.** Add a `TestPageTraversalRefused` test in `pkg/handler/page_test.go`. Wrap `pageTestSource` in a counting `pageview.PageSource` that increments a `Page` counter and a `Backlinks` counter before delegating; build the router with `pageview.NewService(pageTestVaults{...}, counter)` and the real `handler.CreateHTTPRouter`. Assert `GET /v/private-personal/page/../../../../etc/passwd` returns `404` and the double recorded **zero** `Page` and zero `Backlinks` calls. Do not assert only the status: the zero-read count is the point.

2. **Symlink escape is refused.** Extend `pageTestSource.Page` so a requested path that is a symlink resolving outside the fixture vault directory returns `vaultapi.NotFoundError` (model the vault-api guard; add a comment that the production guard is vault-api's). Add `TestPageSymlinkEscapeRefused`: create a file outside the fixture vault and a symlink inside the fixture pointing at it (for example `escape.md`), request `GET /v/private-personal/page/escape.md`, and assert `404`.

3. **Empty, folder and unknown-vault paths are 404.** Add tests asserting:
   - `GET /v/private-personal/page/` returns `404`;
   - `GET /v/private-personal/page/24%20Goals/` returns `404` — the fixture already holds `24 Goals/Some Goal.md`, so this is a real folder and the response is never a listing;
   - `GET /v/nonexistent/page/Alpha.md` returns `404`, not `500`.

4. **The full method matrix is refused on both routes.** Add or extend tests so `POST`, `PUT`, `PATCH` and `DELETE` each return `405` for `/v/private-personal/page/Alpha.md` and for `/open?vault=private-personal&file=Alpha.md`.

5. **Body-level script cannot execute.** Add `TestPageEscapesScript`: `GET /v/private-personal/page/Echo.md` returns `200` and the body contains no executable `<script` element and no executable `alert(1)`; assert on the body, not the frontmatter (frontmatter is stripped and would prove nothing). Do not assert a particular escaping form; the renderer drops raw HTML to `<!-- raw HTML omitted -->`.

6. **Static fallback still works.** Ensure the page test router's `fstest.MapFS` includes `app.js` (and `index.html`); add `TestPageStaticFallback` asserting `GET /app.js` returns `200` with the static script body and `GET /` returns the static index. This proves the new routes were registered before the catch-all and did not shadow it.

7. **Existing addresses still answer.** Add `TestPageExistingRoutesUnchanged` asserting `GET /api/tasks` (or `GET /api/vaults`) still reaches the fake board and returns `200`, and `GET /api/pages/private-personal/Alpha.md` still returns `200` JSON decodable as `api.PageResponse` with `<table>` in its body. Keep the existing `TestPageContentAPI...` tests passing.

8. **Read and render failures answer 500 with no partial body.** Add tests:
   - A `pageview.PageSource` whose `Page` returns a generic (non-not-found) error, e.g. `stderrors.New("permission denied")`: `GET /v/private-personal/page/Alpha.md` returns `500`, and the body does not contain any rendered page content (no `<table>`, no `Alpha` heading).
   - A `PageSource` whose `Page` returns a page with malformed YAML frontmatter that makes `markdown.Render` fail (e.g. content `"---\nfoo: [unclosed\n---\n\nBody.\n"`): the same request returns `500` with no partial body.
   Use names like `TestPageReadErrorIsInternalServerError` and `TestPageRenderErrorIsInternalServerError`.

9. **Self-check before finishing.** Re-run the verification below and confirm it passes; walk each numbered requirement and AC7, AC8 against the change.

</requirements>

<constraints>

- The routes are read-only: `GET` only; every other method is `405`, on both the page route and `/open`.
- Path traversal and symlink escape are the primary risk. Every read goes through the page service's path validation before any vault-service call; the route must not open files itself, and a traversal must be refused before any `Page`/`Backlinks` call.
- An unknown vault is a `404`, never a `500`.
- There is no directory listing: a folder path returns `404`, never an index of names.
- Page content is untrusted markdown; the handler must not splice the raw path, vault name or file content into the document unescaped. The renderer escapes/drops body-level HTML, and the document wrapper escapes every value except the renderer output.
- A read or render failure answers `500` with the error logged and the path named; no partial body.
- No change to the card link builder, the board's list responses, or any existing route (including `GET /api/pages/{vault}/{path}`).
- No caching, no live refresh over SSE or WebSocket, no editing or write verbs, no renderer change, no standalone viewer process, no styling work beyond the existing static stylesheet.
- A very large page is served whole: no size limit and no truncation.
- Concurrent requests read independently: no lock, no shared cache, no package-level mutable state, no `go func()`.
- Go error wrapping follows the repo's `github.com/bborbe/errors` convention; no `fmt.Errorf`.
- If a direct `go` command fails on `sum.golang.org` for `github.com/bborbe/vault-markdown`, prefix it with `GOPRIVATE=github.com/bborbe/vault-markdown` and re-run; the `Makefile` and `.github/workflows/ci.yml` already export it.
- Do not modify `Makefile` or `.github/workflows/ci.yml`.
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.

</constraints>

<verification>

Run from the repo root; each must exit 0:

- `make precommit`
- `GOPRIVATE=github.com/bborbe/vault-markdown go test ./pkg/handler/ -count=1`
- `GOPRIVATE=github.com/bborbe/vault-markdown go test ./... -run 'Page|Open' -count=1`
- `test "$(grep -c 'github.com/bborbe/vault-markdown v0.1.2' go.mod)" = "1"`
- `test "$(grep -n 'NewPageHandler(pages)' pkg/handler/router.go | head -1 | cut -d: -f1)" -lt "$(grep -n 'PathPrefix("/")' pkg/handler/router.go | cut -d: -f1)"`

`make precommit` runs format, vet and `go test -race ./...`. The ordering check asserts the page registration sits before the catch-all. The direct `go test` commands carry the `GOPRIVATE` prefix because the shell does not inherit the `Makefile` export.

</verification>
