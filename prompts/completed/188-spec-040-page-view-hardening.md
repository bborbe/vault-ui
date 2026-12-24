---
status: completed
spec: [040-page-view]
summary: 'Added the missing page-route hardening tests and extended CHANGELOG Unreleased. Req1 TestPageTraversalCostsZeroReads (404 + zero Page/Backlinks reads; pageview traversal entry kept); Req2 TestPageSymlinkEscapeIsNotFound plus pageview spec ''maps a symlink-escape not-found...'' (seam guard kept); Req3 TestPageRouteEmptyPathIsNotFound, TestPageContentAPIFolderPathIsNotFound, TestPageContentAPIUnknownVaultIsNotFound; Req4 TestPageRouteRefusesNonGet, TestPageContentAPIRefusesNonGet, TestOpenRefusesNonGet (POST/PUT/PATCH/DELETE); Req5 TestPageContentAPIEscapesScript (no <script>, no alert(1), drop marker); Req6 TestPageStaticFallback, TestPageExistingRoutesUnchanged (/api/vaults and /api/tasks); Req7 router additions are only the three page/open registrations at lines 140, 147, 148 before router.PathPrefix("/"), with all existing route lines untouched; Req8 make precommit exited 0 and the single vault-markdown v0.1.2 pin check passed. Open questions confirmed as current accepted tree: GET /v/private-personal/page/24%20Goals/ still returns the 200 SPA shell, the renderer drops raw HTML to the ''<!-- raw HTML omitted -->'' marker, the symlink guard stays in vault-api, and the router has no /ws registration.'
execution_id: cb3e7327-b492-5126-bd4c-9f1649aa3a10-exec-188-spec-040-page-view-hardening
dark-factory-version: dev
created: "2026-12-24T02:20:00Z"
queued: "2026-12-24T02:49:07Z"
started: "2026-12-24T02:49:10Z"
completed: "2026-12-24T02:54:17Z"
branch: test/spec-040-order-v2run1j
task: cb3e7327-b492-5126-bd4c-9f1649aa3a10
---

# Lock the page route's read-only and traversal guarantees

<summary>
- A path that tries to escape the vault is refused without reading any page
- A page read that reports not-found through a symlink is answered as "not found"
- An empty path, a folder path and an unknown vault all answer "not found"
- Every page address refuses every write verb
- A page body containing a script tag cannot execute or appear raw
- A path the page routes do not claim still reaches the board's static tree
- The board's existing addresses keep answering
- The renderer stays pinned to one released version
</summary>

<objective>
Harden the page route and the `/open` compatibility redirect against traversal, symlink escape, unknown vaults and write verbs, prove page content cannot inject executable HTML, and prove the new routes did not disturb the static tree or any existing address.
</objective>

<context>
Read these before writing anything.

- `pkg/handler/page_test.go` — the existing `TestPage*` / `TestOpen*` tests, `newPageTestRouter`, `pageTestSource`, `newPageFixture`, `doPageRequest`.
- `pkg/handler/router.go` — the route registrations, `router.SkipClean(true)`, and the static catch-all `router.PathPrefix("/")`.
- `pkg/handler/static.go` — `NewStaticHandler`, `NewIndexHandler`, `canonicalName`.
- `pkg/handler/api_test.go` — `fakeBoard`, `newRouterWithMutations` (its `fstest.MapFS` carries `index.html`, `app.js`, `style.css`), `doGet`.
- `pkg/pageview/pageview.go` — `splitPagePath` rejects an empty path, a leading `/`, a non-`.md` path and any empty, `.` or `..` segment before any `Page` call; `readPage` maps `vaultapi.NotFoundError` to `pageview.NotFoundError`.
- `pkg/pageview/pageview_test.go` and `pkg/pageview/pageview_seam_test.go` — the fixture vault, `recordingSource`, and the guard that `pageview.go` contains no `os.ReadFile`, `filepath.WalkDir`, `markdown.Backlinks` or `indexTTL`.
- `pkg/vaultapi/client.go` — `Client.Page` and `Client.Backlinks` escape each path segment and preserve slashes; the symlink-out-of-vault guard lives in the vault-api service, not in vault-ui.
- `docs/page-index.md` — the vault-cli index contract; note that `pkg/pageindex` no longer exists in vault-ui.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-security-linting.md` and `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`.

<!-- OPEN QUESTION for the reviewer at audit time: (a) the spec's AC7 expects GET /v/private-personal/page/../../../../etc/passwd and /v/private-personal/page/24%20Goals/ to return 404 from the page route; on this branch /v/{vault}/page/{path:.+} is the React SPA shell (NewIndexHandler) and returns 200 for any matching path, while the traversal and folder refusal happens at the data route GET /api/pages/{vault}/{path}. (b) the spec says the renderer escapes a body-level script tag to text; the current goldmark configuration drops raw HTML and emits the raw-HTML-omitted comment marker (asserted by TestPageContentAPIEscapesScript). (c) the spec assumes a local symlink guard; the guard moved to vault-api and the local symlink test was deleted. (d) the spec's AC8 names GET /ws; the current router has no /ws registration. Confirm the current-tree guarantees are the accepted ones; do not re-add a local file read, do not add a /ws route, and do not break SPA deep links. -->

The branch may already carry this change in a later architecture. If the hardening and tests already satisfy a requirement below, verify them against the code and do NOT rewrite working code; implement only what is missing or divergent.

The repo's `.dark-factory.yaml` sets `hideGit: true`, which masks `.git` in this container. Prefix a direct `go` command with `GOFLAGS=-buildvcs=false`.
</context>

<requirements>
1. **Traversal costs zero reads.** Add a test wrapping the page service's `PageSource` in a counting double that records `Page` and `Backlinks` calls, and build the real router over it. Request `GET /api/pages/private-personal/../../../../etc/passwd` (with `SkipClean(true)` the traversal reaches the handler) and assert `404` and **zero** `Page` and zero `Backlinks` calls. Do not assert only the status: the zero-read count is the point. Keep the existing `pageview_test.go` traversal entry for `../../../../etc/passwd`.

2. **Symlink escape is refused by the read seam.** The out-of-vault symlink guard is owned by vault-api; `pkg/pageview` must not read files. Add a test where a `PageSource` returns `vaultapi.NotFoundError` for a symlink-escape page path (for example `escape.md`) and assert `RenderBody` returns a `pageview.NotFoundError` and the route answers `404`. Keep `pageview_seam_test.go`'s guard that `pageview.go` contains no `os.ReadFile` and no `filepath.WalkDir`.

3. **Empty, folder and unknown-vault paths are 404.** Add tests asserting:
   - `GET /v/private-personal/page/` returns `404` (the `{path:.+}` route does not match an empty path and the static handler has no such file);
   - `GET /api/pages/private-personal/24%20Goals/` returns `404` — create a `24 Goals` folder with at least one page in the fixture so this is a real folder, and assert it never renders a listing;
   - `GET /api/pages/nonexistent/Alpha.md` returns `404`, not `500`.
   Record in the completion report that `GET /v/private-personal/page/24%20Goals/` currently returns the `200` SPA shell; that is the open question above and must not be changed without reviewer confirmation.

4. **The full method matrix is refused on every route.** Add tests asserting `POST`, `PUT`, `PATCH` and `DELETE` each return `405` for `/v/private-personal/page/Alpha.md`, for `/open?vault=private-personal&file=Alpha.md`, and for `/api/pages/private-personal/Alpha.md`.

5. **A body-level script is not executable.** `GET /api/pages/private-personal/Echo.md` (whose body holds a raw `<script>alert(1)</script>`) returns `200`; the decoded `Body` contains no literal `<script>` element and no executable `alert(1)` text. Keep `TestPageContentAPIEscapesScript` asserting the renderer's drop marker; the guarantee is "not executable, not raw". If the renderer is ever changed to emit escaped text instead, assert that text rather than the marker.

6. **Static fallback and existing routes still answer.** Add `TestPageStaticFallback` requesting `GET /app.js` through `newRouterWithMutations` and asserting `200` with the static file's content. Add `TestPageExistingRoutesUnchanged` asserting `GET /api/tasks` (and/or `GET /api/vaults`) still reaches `fakeBoard` and returns its response. Record in the completion report that the current router has no `/ws` registration (see the open question).

7. **Router changes are additive.** Read `pkg/handler/router.go` and confirm the only route additions are the page and `/open` registrations, that no existing route line was modified or removed, and that both sit before `router.PathPrefix("/")`. List the route lines you see in the completion report.

8. **Self-check before finishing.** Re-run `<verification>` and confirm it passes; walk each numbered requirement and AC7 and AC8 against the change and name the test that establishes each.
</requirements>

<constraints>
- The routes are read-only: `GET` only; every other method is `405`.
- Path traversal and symlink escape are the primary risk. Every page read goes through the vault-api read seam; the route and service must not open files themselves, and a traversal must be refused before any read.
- An unknown vault is a `404`, never a `500`.
- There is no directory listing: a folder path returns `404` from the data route, never an index of names.
- Page content is untrusted markdown; the renderer output is the only HTML served unescaped, and the handler must not splice the raw path, vault name or file content into a response unescaped.
- No change to the card link builder, the board's list responses, or any existing route. No caching.
- `github.com/bborbe/vault-markdown` stays pinned at one released version; do not add a second require line.
- Go error wrapping follows the repo's `github.com/bborbe/errors` convention; no `fmt.Errorf`.
- Do not modify `Makefile` or `.github/workflows/ci.yml`.
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.
</constraints>

<verification>
- `GOFLAGS=-buildvcs=false make precommit` — must exit 0.
- `GOFLAGS=-buildvcs=false go test ./pkg/handler/... ./pkg/pageview/... -run 'Page|Open' -v` — must exit 0 and its output must quote the traversal and unknown-vault 404 cases, the 405 method matrix, the script-escaping assertion, the static-fallback response and the existing-route response.
- `test "$(grep -cE '^[[:space:]]+github\.com/bborbe/vault-markdown v[0-9]' go.mod)" = "1"` — must exit 0: exactly one renderer pin line.
</verification>
