---
status: completed
spec: [040-page-view]
summary: Added NewPageHandler serving the rendered HTML document at /v/{vault}/page/{path}, swapped the route registration ahead of the static catch-all while keeping /open, updated route tests, README and CHANGELOG.
execution_id: ac247e68-677e-58f6-92f4-ed02fb88330b-exec-187-spec-040-page-route-and-open
dark-factory-version: dev
created: "2026-12-23T20:30:00Z"
queued: "2026-12-23T20:35:25Z"
started: "2026-12-23T23:38:50Z"
completed: "2026-12-23T23:45:59Z"
branch: test/spec-040-order-v2run1h
task: d15d89a0-94ca-5479-8866-b9c69feb7b1c
---

# Serve the rendered page route and keep the /open compatibility redirect

<summary>

- Opening a page at its own in-app address returns the rendered HTML document directly
- The document carries its doctype, charset, stylesheet link, content container and Obsidian hand-off
- Requests for any page are answered only for reads; every other verb is refused with 405
- A compatibility address answers the same parameters as an Obsidian link and redirects to the in-app page
- Links that already exist keep working without editing them
- An unknown vault or a missing page answers "not found", never a server error
- The new addresses are registered ahead of the catch-all that serves the board, so the board still loads
- The page body is served with an HTML content type and the renderer's output goes straight to the response
- The existing JSON page-content route and the board's other addresses are untouched

</summary>

<objective>

Expose the document-rendering service over HTTP: a read-only page route at `/v/{vault}/page/{path}` that writes the rendered document, and the existing `/open` compatibility redirect, both registered before the static catch-all so the board keeps serving. This prompt depends on `1-spec-040-page-service.md`, which adds `Service.Render` returning the complete HTML document.

</objective>

<context>

There is no `CLAUDE.md` in this repo. Read these before changing anything (all paths are repo-relative):

- `pkg/handler/router.go` — `CreateHTTPRouter(b board.Board, m mutations.Service, staticFS fs.FS, hub *events.Hub, pages pageview.Service, reconciler reconcile.Client, poller RowStatePoller) http.Handler`. `router.SkipClean(true)` is in force, and `router.PathPrefix("/")` is the catch-all that serves the static tree and must stay last. Currently `/v/{vault}/page/{path:.+}` is registered to `NewIndexHandler(staticFS)` and `/open` to `NewOpenHandler(pages)`; `GET /api/pages/{vault}/{path:.+}` is registered to `NewPageContentHandler(pages)`.
- `pkg/handler/page.go` — currently defines only `NewOpenHandler(pages pageview.Service) http.Handler`. This prompt adds `NewPageHandler` here.
- `pkg/handler/api_common.go` — `writeDetail(resp http.ResponseWriter, status int, detail string)`, `writeNotFound(resp http.ResponseWriter)`, `writeJSON(resp http.ResponseWriter, status int, value any)`, and the `stderrors.As` error-classification pattern.
- `pkg/handler/api_pages.go` — `NewPageContentHandler(pages pageview.Service) http.Handler` serves `GET /api/pages/{vault}/{path}` JSON from `pages.RenderBody`; keep it and its route unchanged.
- `pkg/handler/static.go` — `NewStaticHandler(fsys fs.FS) http.Handler` and `NewIndexHandler(fsys fs.FS) http.Handler`; leave `NewIndexHandler` defined (it is exported), but the page route no longer uses it.
- `pkg/pageview/pageview.go` (prompt 1) — `Service` now has `Render(ctx, vaultName, pagePath) (string, error)`, `RenderBody(...) (api.PageResponse, error)`, `Exists(ctx, vaultName, pagePath) (bool, error)`, `NotFoundError`, and `PageURL(vaultName, pagePath) string`.
- `pkg/factory/api.go` — `CreateAPIHandler` already builds `pages := pageview.NewServiceWithHolds(vaults, vaultSource.Client(), holds)` and passes it to `handler.CreateHTTPRouter`. No factory change is needed; `CreateHTTPRouter`'s signature does not change.
- `pkg/handler/api_test.go`, `pkg/handler/api_reconcile_test.go`, `pkg/handler/queued_writes_test.go`, `pkg/handler/page_test.go` — every `CreateHTTPRouter` call site. Because the signature does not change, all remain valid; verify they compile.
- `pkg/handler/page_test.go` — existing route tests and helpers: `pageTestVaults`, `newPageFixture` (writes `Alpha.md`, `Beta.md`, `Gamma.md`, `Delta.md`, `Links.md`, `Echo.md` and `24 Goals/Some Goal.md`), `pageTestSource` (`Page` + `Backlinks`), `newPageTestRouter`, `doPageRequest`, `TestPageRouteServesSPAShell`, `TestPageRouteRefusesNonGet`, `TestPageContentAPI...`, `TestOpen...`, `TestPageRouteFallsBackToStaticTree`. This prompt updates the SPA-shell test and extends the page-route coverage.
- `README.md` — the `### GET /v/{vault}/page/{path}` section currently documents the SPA shell; update it for the rendered document. Leave the `### GET /api/pages/{vault}/{path}` and `### GET /open` sections accurate.
- `github.com/gorilla/mux` — `mux.Vars(req)` reads the path variables; `{path:.+}` captures a path containing slashes.
- Coding-plugin guides (in-container paths):
  - `/home/node/.claude/plugins/marketplaces/coding/docs/go-http-handler-refactoring-guide.md`
  - `/home/node/.claude/plugins/marketplaces/coding/docs/go-json-error-handler-guide.md`
  - `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`
  - `/home/node/.claude/plugins/marketplaces/coding/docs/changelog-guide.md`

Why the handlers check the method themselves: the static catch-all is registered without a method restriction and matches every path and verb. A `POST` to a page address would otherwise reach the catch-all and answer the static 404 unless the page route claims the path first for **all** methods and refuses non-GET itself. Register the page and `/open` routes without `.Methods(...)` and enforce GET-only inside the handler.

<!--
Reviewer notes (spec vs current repository), not execution instructions:

- Spec Goal/DB8/AC1/AC2 expect `GET /v/{vault}/page/{path}` to return the rendered HTML document. On this branch that path currently serves the React SPA shell (`NewIndexHandler(staticFS)`) and the React client renders `GET /api/pages/{vault}/{path}` JSON. This prompt replaces the handler at `/v/{vault}/page/{path}` with the server-rendered document per the spec Goal/ACs, keeps the `/api/pages/{vault}/{path}` route, `RenderBody` and the React page view unchanged, and treats updating the React client and the e2e lane as the separate frontend deliverable (spec Assumptions). Confirm at audit whether the React deep link should keep working or the frontend deliverable owns that change. Note the spec Non-goal "no change to any existing route" conflicts with the Goal here; the Goal and AC1/AC2 are load-bearing.
- Spec AC8 names `GET /ws` among the existing routes. This router exposes SSE at `GET /api/events`, not `/ws`. The no-regression test covers `/api/vaults`, `/api/tasks`, `/api/goals`, `/api/topics` and `/api/pages/{vault}/{path}`. Confirm.
- Spec AC1 and Constraints pin `github.com/bborbe/vault-markdown` at v0.1.0, but `go.mod` pins v0.1.2; these prompts keep v0.1.2 and do not downgrade.
- Spec assumes `pkg/pageindex` with `ListPages`/`ReadPage`; that package no longer exists. Page reads go through vault-api via `pkg/pageview.PageSource`; `docs/page-index.md` still describes the deleted package.
- The `/api/pages/{vault}/{path}` route is registered with `.Methods(http.MethodGet)`, so a non-GET request falls through to the static catch-all and answers 404 rather than 405. This prompt leaves that existing route unchanged because the spec's read-only rule names the page route and `/open`; confirm if the reviewer wants 405 there too.
- Spec AC8 says a body-level `<script>` renders "escaped — appears as text". The pinned renderer drops raw HTML and emits `<!-- raw HTML omitted -->`; tests assert no executable script element.
- Spec's Post-Deploy operator probes (curl, launchctl, deploy_check) are on the spec's operator verification ladder and are intentionally not in this prompt's container-only verification.
-->

</context>

<requirements>

1. **Add `NewPageHandler` to `pkg/handler/page.go`** (keep `NewOpenHandler` unchanged). Imports: `stderrors "errors"`, `net/http`, `"github.com/golang/glog"`, `"github.com/gorilla/mux"`, `"github.com/bborbe/vault-ui/pkg/pageview"`.
   ```go
   // NewPageHandler returns the GET /v/{vault}/page/{path} handler. It claims
   // every method so a non-GET request is answered 405 here instead of falling
   // through to the static catch-all, which matches every verb.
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
   No partial body on the 500. The `resp.Write([]byte(doc))` line is the call site the spec's AC1 cites: the string returned by `Render` goes straight to the response writer.

2. **Swap the page route registration in `CreateHTTPRouter`** (`pkg/handler/router.go`):
   old:
   ```go
   router.Path("/v/{vault}/page/{path:.+}").Handler(NewIndexHandler(staticFS))
   ```
   new:
   ```go
   router.Path("/v/{vault}/page/{path:.+}").Handler(NewPageHandler(pages))
   ```
   Keep `router.Path("/open").Handler(NewOpenHandler(pages))` unchanged. Both registrations stay after the existing `/api/...` routes and immediately before `router.PathPrefix("/").Handler(NewStaticHandler(staticFS))`. Do not add `.Methods(...)` — the handler's method check answers `405`; the catch-all would otherwise swallow non-GET requests. Do not modify any other existing route line. Update the comment above the page route so it describes the rendered document, not the SPA shell.

3. **Keep `/open` behavior unchanged.** `NewOpenHandler` reads `vault := req.URL.Query().Get("vault")` and `file := req.URL.Query().Get("file")` (already percent-decoded, so `24%20Goals%2FSome%20Goal.md` arrives as `24 Goals/Some Goal.md`), calls `pages.Exists(req.Context(), vault, file)`, maps `pageview.NotFoundError` and `!ok` to `writeNotFound`, maps any other error to a logged `500`, and redirects with `http.Redirect(resp, req, pageview.PageURL(vault, file), http.StatusFound)`. Keep the `TestOpen...` tests passing.

4. **Keep `/api/pages/{vault}/{path}` unchanged.** `NewPageContentHandler` in `pkg/handler/api_pages.go`, its `.Methods(http.MethodGet)` registration, and `pages.RenderBody` stay as they are; the existing `TestPageContentAPI...` tests must keep passing.

5. **Update and add route tests** in `pkg/handler/page_test.go` (plain `testing`, `package handler_test`; name each test `TestPage...` or `TestOpen...` so `-run 'Page|Open'` selects it; the package already owns one Ginkgo `RunSpecs` under `TestSuite`, so do not add a second suite):
   - Replace `TestPageRouteServesSPAShell` with `TestPageRouteRendersDocument`. `GET /v/private-personal/page/Alpha.md` returns `200`, `Content-Type: text/html; charset=utf-8`; the body contains `<!doctype html>`, `<table>`, the callout title `Important Title`, `/style.css`, `<main class="page-view">`, and, verbatim, the string produced by `markdown.New(markdown.WithResolver(...), markdown.WithPages(...)).Render(ctx, alphaSource)` over the fixture mappings (build the expected renderer with the fixture page's `Links`/`Embeds`, mapping the page's own name to its own `PageURL`); the body does **not** contain the raw `| --- |`. `GET /v/private-personal/page/Beta.md` returns `200` with a **different** body.
   - Add `TestPageRouteMissingPageIsNotFound`: `GET /v/private-personal/page/Missing.md` returns `404`.
   - Add `TestPageRouteUnknownVaultIsNotFound`: `GET /v/nonexistent/page/Alpha.md` returns `404` (not `500`).
   - Keep `TestPageRouteRefusesNonGet`: `POST`, `PUT`, `PATCH` and `DELETE` to `/v/private-personal/page/Alpha.md` each return `405`.
   - Keep `TestOpenRedirectsObsidianParameters` (`302` with `Location: /v/private-personal/page/Alpha.md`), `TestOpenMissingPageIsNotFound` (`404`), `TestOpenUnknownVaultIsNotFound` (`404`), `TestOpenRedirectsEncodedNestedPath` (`302` with `Location: /v/private-personal/page/24%20Goals/Some%20Goal.md`).
   - Keep `TestPageRouteFallsBackToStaticTree` and the `TestPageContentAPI...` tests.
   - Add `"app.js": {Data: []byte("console.log('app')")}` and `"style.css": {Data: []byte("body{}")}` to the `fstest.MapFS` built by `newPageTestRouter` so later hardening tests can prove an unclaimed path still reaches the static handler.

6. **Update `README.md`.** Rewrite the `### GET /v/{vault}/page/{path}` section to document the server-rendered HTML document (doctype, charset, `/style.css`, rendered body with tables/callouts/embeds/wikilinks, backlinks section, Obsidian hand-off, `GET` only, every other verb `405`). Leave the `### GET /api/pages/{vault}/{path}` and `### GET /open` sections accurate.

7. **CHANGELOG.** Add one bullet under the existing `## Unreleased` heading in `CHANGELOG.md` describing the server-rendered page route and the `/open` compatibility redirect.

8. **Self-check before finishing.** Re-run the verification below and confirm every command exits 0; walk each numbered requirement and the spec's AC2, AC6, DB6, DB7 and DB8 against the change.

</requirements>

<constraints>

- The page route is read-only: it serves `GET` and nothing else; every other method is `405`. The `/open` route obeys the same rule.
- The new routes must be registered in `pkg/handler/router.go` before `router.PathPrefix("/")`; that catch-all serves the static tree and would otherwise swallow every page path.
- `router.SkipClean(true)` is in force: a traversal request reaches the handler instead of being normalized by the mux, so the `404` comes from the page service's read guard, not from path cleaning.
- An unknown vault is a `404`, never a `500`; a missing page is a `404`.
- No change to the card link builder, the board's list responses, or any existing route — except `/v/{vault}/page/{path}`, which the spec's Goal requires to return the rendered document (see the open question). The existing JSON `/api/pages/{vault}/{path}` route is kept unchanged.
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
test "$(grep -nF 'Handler(NewPageHandler(pages))' pkg/handler/router.go | head -1 | cut -d: -f1)" -lt "$(grep -nF 'router.PathPrefix("/")' pkg/handler/router.go | cut -d: -f1)"
test "$(grep -nF 'Handler(NewOpenHandler(pages))' pkg/handler/router.go | head -1 | cut -d: -f1)" -lt "$(grep -nF 'router.PathPrefix("/")' pkg/handler/router.go | cut -d: -f1)"
! grep -qF 'Handler(NewIndexHandler(staticFS))' pkg/handler/router.go
```

`make precommit` must pass. If `make` fails with a VCS-stamping error because `.dark-factory.yaml` sets `hideGit: true`, run `GOFLAGS=-buildvcs=false ROOTDIR=/workspace make precommit`. The direct `go test` needs the `GOPRIVATE` prefix because the environment does not inherit the `Makefile` export. The two ordering checks assert the page and `/open` registrations sit before the catch-all line; the last check asserts the page route no longer serves the SPA shell.

</verification>
