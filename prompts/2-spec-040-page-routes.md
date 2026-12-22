---
status: draft
spec: [040-page-view]
created: "2026-12-22T10:12:00Z"
branch: test/spec-040-order-v2run1b
task: bb8e503e-ab5f-5165-abbf-9759892d03e1
---

# Serve the rendered page route and keep the `/open` compatibility redirect

<summary>

- Opening a page at its own in-app address returns the rendered HTML document directly
- Requests for any page are answered only for reads; every other verb is refused
- A compatibility address answers the same parameters as an Obsidian link and redirects to the in-app page
- Links that already exist keep working without editing them
- An unknown vault or a missing page answers "not found", never a server error
- The new addresses are registered ahead of the catch-all that serves the board, so the board still loads
- The page is served with an HTML content type and the renderer's output goes straight to the response
- The existing JSON page-content route and the board's other addresses are untouched

</summary>

<objective>

Expose the document-rendering service over HTTP: a read-only page route at `/v/{vault}/page/{path}` that writes the rendered document, and the existing `/open` compatibility redirect, both registered before the static catch-all so the board keeps serving.

</objective>

<context>

There is no `CLAUDE.md` in this repo. Read these before writing anything.

Project files:

- `pkg/handler/router.go` — `CreateHTTPRouter` already takes `pages pageview.Service`. `router.SkipClean(true)` is in force, and `router.PathPrefix("/")` is the catch-all that serves the static tree and must stay last. Currently `/v/{vault}/page/{path:.+}` is registered to `NewIndexHandler(staticFS)` and `/open` to `NewOpenHandler(pages)`.
- `pkg/handler/page.go` — currently defines only `NewOpenHandler(pages pageview.Service)`. This prompt adds `NewPageHandler` here.
- `pkg/handler/api_common.go` — `writeDetail(resp, status, detail)`, `writeNotFound(resp)`, and the `stderrors.As` error-classification pattern.
- `pkg/handler/api_pages.go` — `NewPageContentHandler(pages)` serves `GET /api/pages/{vault}/{path}` JSON from `pages.RenderBody`; keep it and its route unchanged.
- `pkg/handler/static.go` — `NewStaticHandler` and `NewIndexHandler`; leave `NewIndexHandler` defined (no need to delete it), but the page route no longer uses it.
- `pkg/pageview` (prompt 1) — `Service` now has `Render(ctx, vaultName, pagePath) (string, error)`, `RenderBody(...) (api.PageResponse, error)`, `Exists(ctx, vaultName, pagePath) (bool, error)`, `NotFoundError`, and `PageURL(vaultName, pagePath) string`.
- `pkg/factory/api.go` — `CreateAPIHandler` already builds `pages := pageview.NewServiceWithHolds(vaults, vaultSource.Client(), holds)` and passes it to `handler.CreateHTTPRouter`. No factory change is needed; `CreateHTTPRouter`'s signature does not change.
- `pkg/handler/api_test.go` (`newRouterWithMutations`), `pkg/handler/api_reconcile_test.go`, `pkg/handler/api_stop_test.go`, `pkg/handler/queued_writes_test.go`, `pkg/handler/page_test.go` — every `CreateHTTPRouter` call site. Because the signature does not change, all remain valid; verify they compile.
- `pkg/handler/page_test.go` — existing route tests: `newPageFixture`, `pageTestSource`, `newPageTestRouter`, `doPageRequest`, `TestPageRouteServesSPAShell`, `TestPageContentAPI...`, `TestOpen...`, `TestPageRouteFallsBackToStaticTree`. This prompt updates the SPA-shell test and extends the page-route coverage.
- `README.md` — the `### GET /v/{vault}/page/{path}` section currently documents the SPA shell; update it for the rendered document.
- `github.com/gorilla/mux` — `mux.Vars(req)` reads the path variables; `{path:.+}` captures a path containing slashes.
- Coding-plugin guides (in-container paths):
  - `/home/node/.claude/plugins/marketplaces/coding/docs/go-http-handler-refactoring-guide.md`
  - `/home/node/.claude/plugins/marketplaces/coding/docs/go-json-error-handler-guide.md`
  - `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`
  - `/home/node/.claude/plugins/marketplaces/coding/docs/changelog-guide.md`

Why the handlers check the method themselves: the static catch-all is registered without a method restriction and matches every path and verb. A `POST` to a page address would otherwise reach the catch-all and answer the static 404 unless the page route claims the path first for **all** methods and refuses non-GET itself. Register the page and `/open` routes without `.Methods(...)` and enforce GET-only inside the handler.

<!--
Reviewer note (open questions, not execution instructions): the spec's Goal says
`GET /v/{vault}/page/{path}` returns the rendered page. On this branch that path
currently serves the React SPA shell (`NewIndexHandler(staticFS)`) and the React
client renders `/api/pages/{vault}/{path}` JSON. This prompt replaces the handler
at `/v/{vault}/page/{path}` with the server-rendered document, which changes a
route that already exists (a tension with the spec Non-goal "no change to any
existing route"). The `/api/pages/{vault}/{path}` route, `RenderBody`, and the
React page view are kept unchanged so the frontend deliverable can decide
whether its client-side route still uses `/v/...` or a new path. Confirm at audit
whether the React deep link should keep working or the frontend deliverable owns
that change. Also, the spec was written before `/api/pages` existed; the existing
JSON route is preserved.
-->

</context>

<requirements>

1. **Add `NewPageHandler` to `pkg/handler/page.go`** (keep `NewOpenHandler` unchanged). Imports: `stderrors "errors"`, `net/http`, `"github.com/golang/glog"`, `"github.com/gorilla/mux"`, `"github.com/bborbe/vault-ui/pkg/pageview"`.
   ```go
   // NewPageHandler returns the GET /v/{vault}/page/{path} handler. It claims every
   // method so a non-GET request is answered 405 here instead of falling through to
   // the static catch-all, which matches every verb.
   func NewPageHandler(pages pageview.Service) http.Handler {
       return http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
           if req.Method != http.MethodGet {
               writeDetail(resp, http.StatusMethodNotAllowed, "Method Not Allowed")
               return
           }
           vars := mux.Vars(req)
           vault := vars["vault"]
           pagePath := vars["path"]
           doc, err := pages.Render(req.Context(), vault, pagePath)
           if err != nil {
               var nf pageview.NotFoundError
               if stderrors.As(err, &nf) {
                   writeNotFound(resp)
                   return
               }
               glog.Errorf("render page %s/%s: %v", vault, pagePath, err)
               writeDetail(resp, http.StatusInternalServerError, "Internal Server Error")
               return
           }
           resp.Header().Set("Content-Type", "text/html; charset=utf-8")
           resp.WriteHeader(http.StatusOK)
           _, _ = resp.Write([]byte(doc))
       })
   }
   ```
   - On error: a `pageview.NotFoundError` answers `404` via `writeNotFound`; any other error logs with `glog.Errorf` naming vault and path and answers `500` via `writeDetail` with **no partial body**.
   - On success: set `Content-Type: text/html; charset=utf-8`, write `200`, then write `doc`. This is the call site AC1 cites: the string returned by `Render` goes straight to the response writer.

2. **Keep `NewOpenHandler` and verify its contract.** It already refuses non-GET with `405`, reads `vault` and `file` from `req.URL.Query()` (already percent-decoded, so `24%20Goals%2FSome%20Goal.md` arrives as `24 Goals/Some Goal.md`), calls `pages.Exists`, answers `404` for `(false, nil)`, `500` for a non-not-found error, and redirects `302` to `pageview.PageURL(vault, file)`. Do not change its behavior; the existing `/open` tests must keep passing.

3. **Register the page route in `pkg/handler/router.go`.** Replace the registration line
   ```go
   router.Path("/v/{vault}/page/{path:.+}").Handler(NewIndexHandler(staticFS))
   ```
   with
   ```go
   router.Path("/v/{vault}/page/{path:.+}").Handler(NewPageHandler(pages))
   ```
   and update the adjacent comment so it describes the rendered page rather than the SPA shell. Keep `router.Path("/open").Handler(NewOpenHandler(pages))`, keep `router.Methods(http.MethodGet).Path("/api/pages/{vault}/{path:.+}").Handler(NewPageContentHandler(pages))`, and keep both page and `/open` registrations before `router.PathPrefix("/")`. Do not add `.Methods(...)` to the page or `/open` route (the handler's method check answers `405`). Do not modify any other route registration line or the `CreateHTTPRouter` signature.

4. **Update route tests in `pkg/handler/page_test.go`** (`package handler_test`; the handler package already owns exactly one Ginkgo `RunSpecs` under `TestSuite`, so add plain-`testing` functions named `TestPage...` or `TestOpen...`, not a second suite). Reuse `newPageFixture`, `pageTestSource`, `newPageTestRouter`, `doPageRequest`. Extend the static `fstest.MapFS` in `newPageTestRouter` to include `"app.js"` alongside `"index.html"` (and `"style.css"` if useful). Cover:
   - Replace `TestPageRouteServesSPAShell` with a test (e.g. `TestPageRouteRendersDocument`) asserting `GET /v/private-personal/page/Alpha.md` returns `200`, `Content-Type: text/html; charset=utf-8`, the body contains `<!doctype html>`, `<table>`, the callout title `Important Title`, and does **not** equal the SPA shell `"<html>index</html>"` or contain the raw `| --- |`.
   - **AC1 (route level):** the `GET /v/private-personal/page/Alpha.md` body contains, verbatim, the string produced by:
     ```go
     markdown.New(
         markdown.WithResolver(markdown.ResolverFunc(func(target string) (string, bool) {
             if target == "Beta" {
                 return "/v/private-personal/page/Beta.md", true
             }
             return "", false
         })),
         markdown.WithPages(markdown.PagesFunc(func(string) (string, bool) { return "", false })),
     ).Render(ctx, alphaSource)
     ```
     `alphaSource` is already defined in `page_test.go`; the document wrapper surrounds the renderer output.
   - **AC2:** `GET /v/private-personal/page/Alpha.md` returns `200` with `<table>` and the callout title; `GET /v/private-personal/page/Beta.md` returns `200` with a **different** body; `POST`, `PUT`, `PATCH` and `DELETE` to `/v/private-personal/page/Alpha.md` each return `405`.
   - **AC6:** keep the existing `TestOpen...` tests passing and ensure they cover: `GET /open?vault=private-personal&file=Alpha.md` returns `302` with `Location: /v/private-personal/page/Alpha.md`; `GET /open?vault=private-personal&file=Missing.md` returns `404`; `GET /open?vault=nonexistent&file=Alpha.md` returns `404` (not `500`); `POST` (and `PUT`, `PATCH`, `DELETE`) to `/open?vault=private-personal&file=Alpha.md` returns `405`; `GET /open?vault=private-personal&file=24%20Goals%2FSome%20Goal.md` returns `302` with `Location: /v/private-personal/page/24%20Goals/Some%20Goal.md`.
   - Keep `TestPageRouteFallsBackToStaticTree` (a request for a path no page route claims still reaches the static handler, e.g. `GET /` returns the static index and `GET /app.js` returns the static script).
   - Keep the existing `/api/pages` tests (`TestPageContentAPIReturnsRenderedBody`, `TestPageContentAPIEscapesScript`, `TestPageContentAPIMissingPageIsNotFound`) passing unchanged.

5. **Verify every `CreateHTTPRouter` call site compiles** (`grep -rn 'CreateHTTPRouter' pkg/ main.go`): `pkg/factory/api.go`, `pkg/handler/api_test.go`, `pkg/handler/api_reconcile_test.go`, `pkg/handler/api_stop_test.go`, `pkg/handler/queued_writes_test.go`, `pkg/handler/page_test.go`. No signature change means no call-site edits are required; do not change `CreateAPIHandler`.

6. **Update `README.md`.** Rewrite the `### GET /v/{vault}/page/{path}` section to describe the server-rendered HTML document (doctype, charset, stylesheet link, rendered body, backlinks section, open-in-Obsidian link), read-only `GET`, `404` for unknown vault / missing page / escaped path, and `405` for other verbs. Keep the `### GET /api/pages/{vault}/{path}` and `### GET /open` sections accurate.

7. **Self-check before finishing.** Re-run the verification below and confirm it passes; walk each numbered requirement and AC1, AC2, AC6 against the change.

</requirements>

<constraints>

- The route is read-only: it serves `GET` and nothing else; every other method is `405`. The `/open` route obeys the same rule.
- The new routes must be registered in `pkg/handler/router.go` before `router.PathPrefix("/")`; that catch-all serves the static tree and would otherwise swallow every page path.
- `router.SkipClean(true)` is in force: a traversal request reaches the handler instead of being normalized by the mux, so the `404` comes from the page service's read guard, not from path cleaning.
- An unknown vault is a `404`, never a `500`.
- No new configuration key. The vault set is the one already configured.
- No change to the card link builder, the board's list responses, or any existing route (the `/api/pages/{vault}/{path}` JSON route and `/open` behavior stay unchanged; `/v/{vault}/page/{path}` moves from the SPA shell to the rendered document per the spec Goal).
- No caching, no live refresh over SSE or WebSocket, no editing or write verbs, no renderer change, no standalone viewer process, no styling work beyond the existing static stylesheet.
- A very large page is served whole: no size limit and no truncation.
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
- `test "$(grep -n 'NewPageHandler(pages)' pkg/handler/router.go | head -1 | cut -d: -f1)" -lt "$(grep -n 'PathPrefix("/")' pkg/handler/router.go | cut -d: -f1)"`
- `test "$(grep -c 'github.com/bborbe/vault-markdown v0.1.2' go.mod)" = "1"`

`make precommit` runs format, vet and `go test -race ./...`. The ordering check asserts the page registration sits before the catch-all. The direct `go test` commands carry the `GOPRIVATE` prefix because the shell does not inherit the `Makefile` export.

</verification>
