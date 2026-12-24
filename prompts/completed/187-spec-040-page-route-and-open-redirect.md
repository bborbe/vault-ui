---
status: completed
spec: [040-page-view]
summary: Verified the page route and /open redirect implementation, made the page content API return 405 for non-GET verbs, added missing AC2/AC8 test coverage, and added a CHANGELOG Unreleased entry.
execution_id: cb3e7327-b492-5126-bd4c-9f1649aa3a10-exec-187-spec-040-page-route-and-open-redirect
dark-factory-version: dev
created: "2026-12-24T02:15:00Z"
queued: "2026-12-24T02:39:05Z"
started: "2026-12-24T02:39:09Z"
completed: "2026-12-24T02:47:12Z"
branch: test/spec-040-order-v2run1j
task: cb3e7327-b492-5126-bd4c-9f1649aa3a10
---

# Serve the page route and the /open compatibility redirect

<summary>
- A vault page is reachable over HTTP from the board's router
- Obsidian-style links (`/open?vault=X&file=Y`) redirect to the in-app page route
- A link to a missing page or an unknown vault answers "not found", not a server error
- Both new addresses refuse every write verb
- The static board tree still answers paths the page routes do not claim
- Existing board addresses keep answering unchanged
- The new routes are registered before the catch-all that serves the static tree
</summary>

<objective>
Expose the rendered vault page over HTTP through the page route and answer Obsidian's `vault`/`file` parameters at `/open` with a `302` redirect to the in-app route, with both registrations placed before the static catch-all and read-only.
</objective>

<context>
Read these before writing anything.

- `pkg/handler/router.go` — `CreateHTTPRouter(b board.Board, m mutations.Service, staticFS fs.FS, hub *events.Hub, pages pageview.Service, reconciler reconcile.Client, poller RowStatePoller) http.Handler`; `router.SkipClean(true)`; current tail:
  ```go
  router.Methods(http.MethodGet).Path("/api/pages/{vault}/{path:.+}").Handler(NewPageContentHandler(pages))
  router.Path("/v/{vault}/page/{path:.+}").Handler(NewIndexHandler(staticFS))
  router.Path("/open").Handler(NewOpenHandler(pages))
  router.PathPrefix("/").Handler(NewStaticHandler(staticFS))
  ```
  The `/v/...` and `/open` registrations deliberately claim every method so a non-GET request reaches the handler and gets `405` instead of being swallowed by the catch-all.
- `pkg/handler/api_pages.go` — `NewPageContentHandler(pages pageview.Service) http.Handler`: GET `/api/pages/{vault}/{path}`, `mux.Vars` `vault`/`path`, `pages.RenderBody`, `NotFoundError` → `writeNotFound`, other error → `glog.Errorf` + `writeDetail(resp, http.StatusInternalServerError, "Internal Server Error")`, success → `writeJSON(resp, http.StatusOK, page)`.
- `pkg/handler/page.go` — `NewOpenHandler(pages pageview.Service) http.Handler`: non-GET → `writeDetail(resp, http.StatusMethodNotAllowed, "Method Not Allowed")`; reads `query.Get("vault")` and `query.Get("file")`; `pages.Exists`; `NotFoundError` → `writeNotFound`; `!ok` → `writeNotFound`; other error → `glog.Errorf("open page %s/%s: %v", vault, file, err)` + 500; success → `http.Redirect(resp, req, pageview.PageURL(vault, file), http.StatusFound)`.
- `pkg/handler/static.go` — `NewIndexHandler(fsys fs.FS) http.Handler` (serves `index.html` for the SPA shell, 405 on non-GET) and `NewStaticHandler(fsys fs.FS) http.Handler`.
- `pkg/handler/api_common.go` — `writeNotFound(resp)`, `writeDetail(resp, status, detail)`, `writeJSON(resp, status, value)`.
- `pkg/handler/page_test.go` — `newPageTestRouter(t, vaultDir)`, `pageTestSource`, `newPageFixture`, `doPageRequest`, fixture pages (`Alpha.md`, `Beta.md`, `Gamma.md`, `Delta.md`, `Links.md`, `Echo.md`, `24 Goals/Some Goal.md`).
- `pkg/handler/api_test.go` — `fakeBoard`, `newRouterWithMutations(fake, m)` with `fstest.MapFS{"index.html", "app.js", "style.css"}`; `pkg/handler/api_reconcile_test.go`, `session_tab_test.go`, `queued_writes_test.go` — the other `CreateHTTPRouter` call sites.
- `pkg/factory/api.go` — the only production `CreateHTTPRouter` call site, inside `CreateAPIHandler`.
- `pkg/pageview/pageview.go` — `pageview.PageURL(vaultName, pagePath string) string`, `pageview.Service`, `pageview.NotFoundError`.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-http-handler-refactoring-guide.md`, `/home/node/.claude/plugins/marketplaces/coding/docs/go-glog-guide.md`, `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`.

<!-- OPEN QUESTION for the reviewer at audit time: the approved spec expects GET /v/{vault}/page/{path} to return a server-rendered HTML document (doctype, meta charset, /style.css link, container, backlinks section, Obsidian link) whose body contains the renderer output verbatim. On this branch /v/{vault}/page/{path} serves the React SPA shell via NewIndexHandler, and the rendered body is JSON at GET /api/pages/{vault}/{path} (api.PageResponse); the React page view landed after the spec was approved. Confirm whether the SPA shell plus the JSON data route is the accepted implementation. Do NOT delete the SPA route or the React page view in this prompt. -->

The branch may already carry this change in a later architecture. If the route registrations and handlers already satisfy a requirement below, verify them against the code and do NOT rewrite working code; implement only what is missing or divergent.

The repo's `.dark-factory.yaml` sets `hideGit: true`, which masks `.git` in this container. Prefix a direct `go` command with `GOFLAGS=-buildvcs=false`.
</context>

<requirements>
1. **Keep the router signature stable.** Do not change `CreateHTTPRouter`'s parameter list. If a signature change is unavoidable, update every call site in the same prompt: `pkg/factory/api.go` (`CreateAPIHandler`) and the handler tests `api_test.go`, `api_reconcile_test.go`, `session_tab_test.go`, `queued_writes_test.go`, `page_test.go`. Keep `router.SkipClean(true)` so a traversal request reaches the handler instead of being normalized by the mux.

2. **Registration order.** Both new routes must be registered before `router.PathPrefix("/")`, because that catch-all serves the static tree and would otherwise swallow every page path:
   - `router.Methods(http.MethodGet).Path("/api/pages/{vault}/{path:.+}").Handler(NewPageContentHandler(pages))`
   - `router.Path("/v/{vault}/page/{path:.+}").Handler(NewIndexHandler(staticFS))` — or the server-rendered page handler if the reviewer confirms the HTML route in the open question above
   - `router.Path("/open").Handler(NewOpenHandler(pages))`
   The `{path:.+}` pattern must match nested paths such as `24 Goals/Some Goal.md`. The `/v/...` and `/open` registrations claim every method so write verbs reach their handler and get `405`; the static catch-all stays last.

3. **`/open` answers Obsidian's parameters with a redirect.** `NewOpenHandler`:
   - refuses any method other than `GET` with `405` (`writeDetail(resp, http.StatusMethodNotAllowed, "Method Not Allowed")`);
   - reads `vault` and `file` with `req.URL.Query().Get(...)`, so a `file` value containing a space and a slash arrives decoded (`24%20Goals%2FSome%20Goal.md` → `24 Goals/Some Goal.md`);
   - calls `pages.Exists(ctx, vault, file)`; a `pageview.NotFoundError`, a `false` result, and an unknown vault (which `Exists` reports as `false, nil`) all answer `404` (`writeNotFound`), never `500`;
   - any other error is logged with `glog.Errorf("open page %s/%s: %v", vault, file, err)` and answers `500`;
   - on success redirects with `http.Redirect(resp, req, pageview.PageURL(vault, file), http.StatusFound)`.

4. **Page route behavior.**
   - `GET /api/pages/{vault}/{path}` is the current tree's data route: `mux.Vars` `vault`/`path` → `pages.RenderBody` → `200` JSON `api.PageResponse` with `Title`, `Body` (rendered HTML, never raw markdown), `ObsidianURL` and `Backlinks`; `NotFoundError` → `404`; other error → logged `500`. It serves `GET` only.
   - `GET /v/{vault}/page/{path}` serves the SPA shell (`200`, `text/html; charset=utf-8`) in the current architecture. If the server-rendered document route is confirmed, the body must contain the renderer output verbatim and the document wrapper (doctype, `<meta charset="utf-8">`, `/style.css`, container, escaped `obsidian://open?...` link).
   - No route lists a directory. Empty and folder paths are covered by prompt 3.

5. **Tests in `pkg/handler/page_test.go`** — plain `testing` functions in package `handler_test`, named `TestPage…` or `TestOpen…`, driven through the real `handler.CreateHTTPRouter` with `httptest` and the fixture vault. Add the missing coverage and keep the existing tests passing (`TestPageRouteServesSPAShell`, `TestPageRouteRefusesNonGet`, `TestPageContentAPIReturnsRenderedBody`, `TestPageContentAPIEscapesScript`, `TestPageContentAPIMissingPageIsNotFound`, `TestPageRouteFallsBackToStaticTree`, and the `TestOpen*` tests):
   - **AC2:** `GET /api/pages/private-personal/Alpha.md` returns `200`; the decoded `api.PageResponse.Body` contains `<table>` and the callout title `Important Title`; `Beta.md` returns `200` with a different body; `POST`, `PUT`, `PATCH` and `DELETE` on `/v/private-personal/page/Alpha.md` and on `/api/pages/private-personal/Alpha.md` each return `405`.
   - **AC6:** `GET /open?vault=private-personal&file=Alpha.md` → `302` with `Location: /v/private-personal/page/Alpha.md`; `file=Missing.md` → `404`; `vault=nonexistent&file=Alpha.md` → `404`; `POST` → `405`; `GET /open?vault=private-personal&file=24%20Goals%2FSome%20Goal.md` → `302` with `Location: /v/private-personal/page/24%20Goals/Some%20Goal.md`.
   - **AC8:** a path no page route claims (for example `GET /app.js` via `newRouterWithMutations`, whose `fstest.MapFS` carries `app.js`) returns the static tree's response; an existing route (`GET /api/tasks` or `GET /api/vaults`) still reaches `fakeBoard` and returns its response.

6. **Self-check before finishing.** Re-run `<verification>` and confirm it passes; walk each numbered requirement and AC2, AC6, AC8 against the change and name the test that establishes each.
</requirements>

<constraints>
- Both new routes are read-only: `GET` only; every other method is `405`.
- An unknown vault and a missing page are `404`, never `500`; only an unexpected read or render error is `500`, logged with the vault and path.
- No new configuration key. The vault set is the one already configured.
- No change to the card link builder, the board's list responses, or any existing route.
- No caching of rendered pages or page bodies.
- Go error wrapping follows the repo's `github.com/bborbe/errors` convention; no `fmt.Errorf`.
- Do not modify `Makefile` or `.github/workflows/ci.yml`.
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.
</constraints>

<verification>
- `GOFLAGS=-buildvcs=false make precommit` — must exit 0.
- `GOFLAGS=-buildvcs=false go test ./pkg/handler/... -run 'Page|Open' -v` — must exit 0 and its output must quote the 302 `Location`, the 404 cases, the 405 method matrix and the static-fallback response.
- `awk '/PathPrefix\("\/"\)/ { static=NR } /Path\("\/open"\)/ { open=NR } /Path\("\/v\// { page=NR } END { exit !(open && page && static && open < static && page < static) }' pkg/handler/router.go` — must exit 0: both registrations sit above the static catch-all.
</verification>
