---
status: approved
spec: [040-page-view]
created: "2026-12-09T06:11:00Z"
queued: "2026-12-09T05:04:20Z"
branch: test/spec-040-order-run2
task: d0d5af94-1f5f-40b8-85ed-1f86fa265c9b
---

# Serve the page route and the `/open` compatibility redirect

<summary>

- A page can be opened at its own in-app address and rendered inside vault-ui
- The page route answers reads only; every other verb is refused
- A compatibility address answers the same parameters as an Obsidian link and redirects to the in-app page
- Links that already exist keep working without editing them
- The new addresses are registered ahead of the catch-all that serves the board, so the board still loads
- The rendered page body is delivered to the client with its title, Obsidian hand-off link and backlinks
- An unknown vault or a missing page answers "not found", never a server error
- The board's existing addresses are untouched

</summary>

<objective>

Expose the page-rendering service over HTTP: a page-content route, a read-only SPA-shell page route, and a compatibility redirect that answers Obsidian's `vault`/`file` parameters — all registered before the static catch-all so the board keeps serving. Covers the spec's Desired Behavior 6-8 and Acceptance Criteria AC2 and AC6.

</objective>

<context>

There is no `CLAUDE.md` in this repo — the Go binary is the live service.

<!-- RECONCILIATION (spec vs current master) — REVIEW AT AUDIT:
     The approved spec was rebuilt from an older revision and its body is stale.
     This prompt targets the CURRENT master architecture:
       - GET /v/{vault}/page/{path} serves the SPA shell (NewIndexHandler), and
         the rendered body is fetched as JSON from GET /api/pages/{vault}/{path}
         and rendered by the React page view. AC2's "the HTTP body contains
         <table>" is therefore asserted on the /api/pages JSON body, not on the
         /v shell (which is a static index.html and contains no page).
       - The read seam is pkg/vaultapi (pkg/pageindex was deleted); prompt 1
         provides the pageview.Service consumed here.
     If these handlers and routes already exist on the branch (they do on
     master), treat the requirements as the contract to verify and adjust.
-->

Read these before writing anything:

- `pkg/handler/router.go` — `CreateHTTPRouter(b board.Board, m mutations.Service, staticFS fs.FS, hub *events.Hub, pages pageview.Service, stopper stop.Client) http.Handler`; `router.SkipClean(true)` is in force, and `router.PathPrefix("/")` is the catch-all that serves the static tree and must stay last.
- `pkg/handler/api_common.go` — `writeJSON`, `writeDetail`, `writeNotFound`, and the `stderrors.As` error-classification pattern.
- `pkg/handler/static.go` — `NewIndexHandler(fsys fs.FS) http.Handler` serves `index.html` for every `/v/...` path and answers `405` to a non-GET; `NewStaticHandler(fsys fs.FS) http.Handler` serves the tree at `/`.
- `pkg/handler/api_pages.go` — `NewPageContentHandler(pages pageview.Service) http.Handler` (GET `/api/pages/{vault}/{path:.+}`, JSON `api.PageResponse`).
- `pkg/handler/page.go` — `NewOpenHandler(pages pageview.Service) http.Handler` (GET `/open?vault=&file=`, 302 or 404, 405 for non-GET).
- `pkg/pageview/pageview.go` (from prompt 1) — `Service`, `NotFoundError`, `PageURL`, `RenderBody`, `Exists`.
- `pkg/api/api.go` — `api.PageResponse{Title, Body, ObsidianURL string; Backlinks []PageBacklink; Hold *HoldResponse}` and `api.PageBacklink{Name, URL string}`.
- `pkg/factory/api.go` — the single `CreateHTTPRouter` call site (verified: `grep -rn 'CreateHTTPRouter' pkg/ main.go` returns only `pkg/handler/router.go` and `pkg/factory/api.go`); `pages := pageview.NewServiceWithHolds(vaults, vaultSource.Client(), holds)` sits just above it.
- `pkg/handler/page_test.go` — the existing route tests and the `pageTestVaults`/`pageTestSource`/`newPageTestRouter` helpers to extend (stdlib `testing` + `httptest`, matching this file).
- Coding-plugin guides in the container: `/home/node/.claude/plugins/marketplaces/coding/docs/go-http-handler-refactoring-guide.md` (handlers live in `pkg/handler/`, wired by `Create*` in `pkg/factory/`) and `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`.

</context>

<requirements>

1. **Page-content handler** in `pkg/handler/api_pages.go`:
   ```go
   func NewPageContentHandler(pages pageview.Service) http.Handler
   ```
   GET only. Read `mux.Vars(req)["vault"]` and `["path"]`, call `pages.RenderBody(req.Context(), vault, pagePath)`. A `pageview.NotFoundError` (via `stderrors.As`) writes `writeNotFound(resp)`; any other error logs with `glog.Errorf` and writes `writeDetail(resp, http.StatusInternalServerError, "Internal Server Error")`; success writes `writeJSON(resp, http.StatusOK, page)`.

2. **Open compatibility handler** in `pkg/handler/page.go`:
   ```go
   func NewOpenHandler(pages pageview.Service) http.Handler
   ```
   Claim every method and refuse non-GET with `writeDetail(resp, http.StatusMethodNotAllowed, "Method Not Allowed")`. Read `req.URL.Query().Get("vault")` and `.Get("file")`, call `pages.Exists(ctx, vault, file)`. On `pageview.NotFoundError` or `!ok`, `writeNotFound(resp)`; on any other error, log and write `500`; on success `http.Redirect(resp, req, pageview.PageURL(vault, file), http.StatusFound)`. `PageURL` escapes the `file` segments, so an encoded `24%20Goals%2FSome%20Goal.md` becomes `/v/<vault>/page/24%20Goals/Some%20Goal.md`.

3. **Router registration** in `pkg/handler/router.go` — add a `pages pageview.Service` parameter to `CreateHTTPRouter` (positioned after `hub *events.Hub` and before `stopper stop.Client`), then register, **before** `router.PathPrefix("/")` and while `router.SkipClean(true)` stays in force:
   ```go
   router.Methods(http.MethodGet).Path("/api/pages/{vault}/{path:.+}").
       Handler(NewPageContentHandler(pages))

   // The page route serves the SPA shell; the client router renders the page
   // from /api/pages/{vault}/{path}. Registered without a method restriction so
   // a non-GET request is refused by the handler with 405 rather than swallowed
   // by the catch-all below, which matches every path and verb.
   router.Path("/v/{vault}/page/{path:.+}").Handler(NewIndexHandler(staticFS))
   router.Path("/open").Handler(NewOpenHandler(pages))
   ```
   Leave every existing route line unchanged; only add these three registrations and the parameter.

4. **Factory wiring** in `pkg/factory/api.go`: build the service once with `pages := pageview.NewServiceWithHolds(vaults, vaultSource.Client(), holds)` (keep the hold badge; use `pageview.NewService(vaults, vaultSource.Client())` only if the hold lookup is not in scope in that function) and pass `pages` to `handler.CreateHTTPRouter(...)`. This is the only `CreateHTTPRouter` call site; update it in the same change so the package compiles.

5. **Tests** in `pkg/handler/page_test.go` (stdlib `testing` + `httptest`, reuse `newPageTestRouter`, `doPageRequest`, `pageTestVaults`, `pageTestSource`). Cover:
   - **AC2:** `GET /api/pages/private-personal/Alpha.md` returns `200`; decode `api.PageResponse`; `Body` contains `<table>` and the callout's title text; `Beta.md` returns `200` with a **different** `Body`; `POST /v/private-personal/page/Alpha.md` (and `PUT`/`PATCH`/`DELETE`) returns `405`.
   - **AC6:** `GET /open?vault=private-personal&file=Alpha.md` returns `302` with `Location: /v/private-personal/page/Alpha.md`; `GET /open?vault=private-personal&file=Missing.md` returns `404`; `GET /open?vault=nonexistent&file=Alpha.md` returns `404`; `POST /open?...` returns `405`; `GET /open?vault=private-personal&file=24%20Goals%2FSome%20Goal.md` returns `302` with `Location: /v/private-personal/page/24%20Goals/Some%20Goal.md`.
   - **SPA shell:** `GET /v/private-personal/page/Alpha.md` returns `200` with `Content-Type: text/html; charset=utf-8` and the fixture `index.html` body.

</requirements>

<constraints>

- Both routes serve `GET` only; `POST`/`PUT`/`PATCH`/`DELETE` are `405` on `/v/.../page/...` and `/open`.
- The three new registrations MUST sit before `router.PathPrefix("/")`; the catch-all serves the static tree and would otherwise swallow every page path.
- `router.SkipClean(true)` stays in force; do not remove it.
- No change to any existing route, the board's list responses, or the static tree.
- No new configuration key; the vault set is the one already configured.
- Go error wrapping follows the repo's `github.com/bborbe/errors` convention; no `fmt.Errorf`.
- Preserve the existing hold-badge wiring in the factory; do not drop it.
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.

</constraints>

<verification>

```bash
make precommit
go test ./... -run 'Page|Open'
```

`make precommit` — format, vet and `go test -race ./...` must pass. The focused `go test` runs the `TestPage…`/`TestOpen…` route tests and the `TestPageView` suite.

</verification>
