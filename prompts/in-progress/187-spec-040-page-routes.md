---
status: approved
spec: [040-page-view]
created: "2026-12-22T12:20:00Z"
queued: "2026-12-22T11:48:08Z"
branch: test/spec-040-order-v2run1d
task: 8cf4a587-6352-51bc-962a-e14a1a8190ab
---

# Serve the page-content route, the in-app page deep link and the /open redirect

<summary>
- A page's rendered body is served by the page-content route and carries tables and callouts as HTML
- The in-app page address serves the application shell so the client renders the page
- A compatibility address answers Obsidian's vault and file parameters with a 302 to the in-app page
- Every page route accepts reads only; write verbs answer 405 instead of falling through to the static handler
- An unknown vault or missing page answers 404, never 500
- The page routes are registered ahead of the catch-all, so an unclaimed path still reaches the static tree
- The board's existing addresses stay untouched
</summary>

<objective>
Expose the page view over HTTP with GET-only semantics: `GET /api/pages/{vault}/{path}` (rendered body JSON), `GET /v/{vault}/page/{path}` (SPA shell for the client router), and `GET /open?vault=&file=` (302 redirect to the in-app page). All must be registered before the static catch-all and answer non-GET with 405. This prompt depends on prompt 1's `pkg/pageview.Service`.
</objective>

<context>
Read these before changing anything:

- `pkg/handler/router.go` — `CreateHTTPRouter`; page registrations near the end, before `router.PathPrefix("/")`; `router.SkipClean(true)`; the `/api/pages` route is currently registered with `.Methods(http.MethodGet)`, which lets a non-GET request fall through to the catch-all.
- `pkg/handler/api_pages.go` — `NewPageContentHandler(pages pageview.Service) http.Handler`.
- `pkg/handler/page.go` — `NewOpenHandler(pages pageview.Service) http.Handler` (shows the in-handler method check).
- `pkg/handler/static.go` — `NewIndexHandler(fsys fs.FS) http.Handler`, `NewStaticHandler(fsys fs.FS) http.Handler`.
- `pkg/handler/page_test.go` — `pageTestVaults`, `newPageFixture`, `pageTestSource`, `newPageTestRouter`, `doPageRequest`, existing `TestPage...`/`TestOpen...` tests.
- `pkg/handler/api_test.go` — `fakeBoard`, `newStubPageService`, the static `fstest.MapFS` with `app.js`/`style.css`.
- `pkg/handler/api_common.go` — `writeJSON`, `writeDetail`, `writeNotFound`, error classification with `stderrors.As`.
- `pkg/api/api.go` — `PageResponse` JSON tags (`title`, `body`, `obsidian_url`, `backlinks`, `hold`).
- `pkg/pageview/pageview.go` — `Service`, `NotFoundError`, `PageURL`, `Exists`.
- `frontend/src/main.tsx` and `frontend/src/api.ts` — the client route `/v/{vault}/page/{path}` and `PAGE_URL` `/api/pages/{vault}/{path}` that consume these routes.
- Coding guides (in-container paths): `/home/node/.claude/plugins/marketplaces/coding/docs/go-http-handler-refactoring-guide.md`, `/home/node/.claude/plugins/marketplaces/coding/docs/go-json-error-handler-guide.md`, `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`.

Open questions for the reviewer (spec vs current repository):

<!-- OPEN QUESTION: Spec AC2/Goal expect GET /v/{vault}/page/{path} to return the rendered HTML body containing a table. This tree serves the SPA shell there and renders the body from GET /api/pages/{vault}/{path} (React PageView). The rendered-body assertions are therefore pinned on /api/pages/{vault}/{path}, and /v/{vault}/page/{path} is pinned as the SPA shell. Confirm. -->
<!-- OPEN QUESTION: Spec AC8 names GET /ws among the existing routes. This router exposes GET /api/events (SSE), not /ws. The no-regression test covers /api/vaults, /api/tasks, /api/goals and /api/topics. Confirm. -->
</context>

<requirements>
1. Make the `/api/pages` registration answer non-GET itself, and keep all three page registrations in this order and shape, all before `router.PathPrefix("/").Handler(NewStaticHandler(staticFS))`:
   ```go
   router.Path("/api/pages/{vault}/{path:.+}").Handler(NewPageContentHandler(pages))

   router.Path("/v/{vault}/page/{path:.+}").Handler(NewIndexHandler(staticFS))
   router.Path("/open").Handler(NewOpenHandler(pages))

   router.PathPrefix("/").Handler(NewStaticHandler(staticFS))
   ```
   Remove `.Methods(http.MethodGet)` from the `/api/pages` registration. The catch-all is registered without a method restriction and matches every path and verb; a route restricted to GET lets a `POST` fall through to `NewStaticHandler`, which answers 404, instead of 405. Do not add `.Methods(...)` to the `/v` or `/open` routes for the same reason. Do not modify any other existing route line.

2. Add the method check at the top of `NewPageContentHandler` in `pkg/handler/api_pages.go`, matching `NewOpenHandler`:
   ```go
   if req.Method != http.MethodGet {
       writeDetail(resp, http.StatusMethodNotAllowed, "Method Not Allowed")
       return
   }
   ```
   Keep the existing `mux.Vars` lookup, `RenderBody` call and `NotFoundError`/500 classification unchanged.

3. Extend `pkg/handler/page_test.go` (plain `testing`, `package handler_test`, names `TestPage...`/`TestOpen...` so `-run 'Page|Open'` selects them; do not add a second Ginkgo suite):
   - `TestPageContentAPIReturnsRenderedBody` (exists): keep the assertions that `GET /api/pages/private-personal/Alpha.md` returns 200, `body` contains `<table>` and the callout title `Important Title`, and `Beta.md` returns 200 with a different body. Add: `page.Body` does not contain the raw table separator `| --- |`, and `page.ObsidianURL` is `obsidian://open?vault=private-personal&file=Alpha.md`.
   - `TestPageContentAPIMethodsRefused`: `POST`, `PUT`, `PATCH`, `DELETE` to `/api/pages/private-personal/Alpha.md` each return `405`.
   - `TestPageContentAPIUnknownVaultIsNotFound`: `GET /api/pages/nonexistent/Alpha.md` returns `404`.
   - `TestOpenRefusesNonGet` (exists): extend its loop to `POST`, `PUT`, `PATCH` and `DELETE` on `/open?vault=private-personal&file=Alpha.md`, each returning `405`.
   - Keep `TestOpenRedirectsObsidianParameters` (302 with `Location: /v/private-personal/page/Alpha.md`), `TestOpenMissingPageIsNotFound`, `TestOpenUnknownVaultIsNotFound`, `TestOpenRedirectsEncodedNestedPath` (302 with `Location: /v/private-personal/page/24%20Goals/Some%20Goal.md`), `TestPageRouteServesSPAShell` (200, `Content-Type: text/html; charset=utf-8`, body `<html>index</html>`) and `TestPageRouteRefusesNonGet` (405 for all four verbs).
   - `TestPageStaticFallbackServesUnclaimedPath`: add `"app.js": {Data: []byte("console.log('app')")}` to the `fstest.MapFS` built by `newPageTestRouter`; request `GET /app.js`; assert `200` and body `console.log('app')`, proving a path no page route claims still reaches the static handler.
   - `TestPageRoutesRegisteredBeforeStaticCatchAll`: read `router.go` from the package directory with `os.ReadFile("router.go")` and assert the first index of each of `/api/pages/{vault}/{path:.+}`, `/v/{vault}/page/{path:.+}` and `"/open"` is greater than or equal to 0 and less than the index of `PathPrefix("/")`.

4. Keep error mapping intact: an unknown vault and a missing page are `404` (not `500`); a generic page-service error is `500` (covered in prompt 3). Do not change `NewOpenHandler` behavior.

5. No new config key; no change to existing routes; no caching; no renderer change.

6. Self-check before finishing: run the verification below and confirm every command exits 0; walk the spec's AC2 (adapted to `/api/pages`), AC6, Desired Behavior 7 and AC8 route-ordering against the change.
</requirements>

<constraints>
- Read-only: GET only; every other method is `405` on `/api/pages/{vault}/{path}`, `/v/{vault}/page/{path}` and `/open`.
- New routes must be registered before `router.PathPrefix("/")`; the catch-all serves the static tree.
- `router.SkipClean(true)` is in force; do not add path cleaning in the mux.
- An unknown vault is `404`, never `500`; a missing page is `404`.
- No change to the card link builder, the board's list responses, or any existing route.
- No new configuration key; the vault set is the one already configured.
- No caching of rendered pages or page bodies; no renderer change; `go.mod` stays on `github.com/bborbe/vault-markdown v0.1.2`.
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
go test ./pkg/handler/ -run 'Page|Open' -count=1
go test ./... -run 'Page|Open' -count=1
```
</verification>
