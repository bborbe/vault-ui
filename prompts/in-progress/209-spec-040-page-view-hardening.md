---
status: approved
spec: [040-page-view]
created: "2026-12-09T06:12:00Z"
queued: "2026-12-09T05:07:20Z"
branch: test/spec-040-order-run2
task: d0d5af94-1f5f-40b8-85ed-1f86fa265c9b
---

# Lock the page route's read-only, traversal and no-regression guarantees

<summary>

- A path that tries to escape the vault is refused as not-found without reading any page
- An empty path, a folder path and an unknown vault all answer "not found"
- Both new addresses refuse every write verb, not just the one the earlier tests checked
- A page body containing a script tag renders it inert, never as an executable element
- A path the page routes do not claim still reaches the board's static tree
- The board's existing addresses keep answering
- The renderer stays pinned to the released version
- The guard is the point: a traversal request costs zero page reads

</summary>

<objective>

Harden the page and compatibility routes against traversal and write verbs, prove page content cannot inject HTML, and prove the new routes did not disturb the static tree or any existing address. Covers the spec's Acceptance Criteria AC7 and AC8 and the remaining boundary half of AC2. This prompt is primarily test/hardening work; make a code fix only where a listed guarantee does not already hold.

</objective>

<context>

There is no `CLAUDE.md` in this repo — the Go binary is the live service.

<!-- RECONCILIATION (spec vs current master) — REVIEW AT AUDIT:
     The approved spec was rebuilt from an older revision and its body is stale.
     Two boundary facts differ from the spec text and shape the tests below:
       1. The path guard lives in pkg/pageview.splitPagePath and runs before any
          vault-service call, on GET /api/pages/{vault}/{path} — the surface
          that renders a page. GET /v/{vault}/page/{path} is a static SPA shell
          (index.html) that reads no file for any path, so a traversal there
          returns 200 with the shell and no page read; assert the 404 + zero
          reads on /api/pages, and assert the /v shell reads nothing.
       2. Symlink-out-of-vault refusal now lives in the vault-api service behind
          vaultapi.Client.Page (it returns vaultapi.NotFoundError). The page-view
          layer proves only that a NotFoundError from the seam maps to 404.
     If the implementation from prompts 1-2 already satisfies a requirement,
     keep it and add the test; do not weaken the guard.
-->

Read these before writing anything:

- `pkg/pageview/pageview.go` — `splitPagePath` (rejects empty, leading `/`, non-`.md`, and `.`/`..`/empty segments before any read), `readPage` (maps `vaultapi.NotFoundError` to `pageview.NotFoundError`), `NotFoundError`.
- `pkg/pageview/pageview_seam_test.go` — `recordingSource` (records every `Page`/`Backlinks` call) for asserting zero reads on a rejected path.
- `pkg/handler/page_test.go` — `newPageTestRouter`, `doPageRequest`, `pageTestVaults`, `pageTestSource`, and the `newPageFixture` fixture vault (Alpha/Beta/Gamma/Delta/Links/Echo and `24 Goals/Some Goal.md`).
- `pkg/handler/static.go` — `NewStaticHandler` (serves the tree, refuses a path that escapes it) and `NewIndexHandler` (serves `index.html`, `405` on non-GET).
- `pkg/handler/router.go` — the page and `/open` registrations sit before `router.PathPrefix("/")`; `router.SkipClean(true)` lets a traversal reach the handler instead of being mux-normalized.
- Coding-plugin guide in the container: `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`.

</context>

<requirements>

1. **Traversal and bad-path refusal at the rendering surface.** Add handler tests (stdlib `testing`) hitting `GET /api/pages/private-personal/<path>` for:
   - `../../../../etc/passwd` → `404`, and a `pageview.PageSource` double that records calls sees **zero** `Page` and zero `Backlinks` calls (the guard runs before the seam).
   - `../../../../etc/passwd` written as a path that reaches the route (mux `SkipClean(true)` keeps the raw path) — if the route does not match, the catch-all's `404` is equally acceptable; assert the final status is `404` either way.
   - empty path (`/api/pages/private-personal/`) → `404`.
   - folder path (`/api/pages/private-personal/24%20Goals/`) → `404`, never a listing.
   - unknown vault (`/api/pages/nonexistent/Alpha.md`) → `404`, not `500`.

2. **The SPA shell reads no page.** Add a test that `GET /v/private-personal/page/../../../../etc/passwd` returns the static `index.html` shell (status `200`, `Content-Type: text/html; charset=utf-8`) and that the recording `PageSource` saw **zero** `Page`/`Backlinks` calls — proving the shell never renders or reads a page for any path.

3. **Symlink mapping.** At the pageview level, add a spec proving a `PageSource` whose `Page` returns `vaultapi.NotFoundError` (what vault-api returns for a file that is a symlink resolving outside the vault) yields `pageview.NotFoundError`, so the route answers `404`. State in a comment that the symlink guard itself lives in vault-api's `ReadPage`; this layer only maps its not-found.

4. **Full write-verb matrix.** Add tests asserting `POST`, `PUT`, `PATCH` and `DELETE` each return `405` on:
   - `/v/private-personal/page/Alpha.md` (served by `NewIndexHandler`), and
   - `/open?vault=private-personal&file=Alpha.md` (served by `NewOpenHandler`).

5. **HTML injection is inert.** Add a test that `GET /api/pages/private-personal/Echo.md` returns `200` and the `api.PageResponse.Body` contains neither `<script>alert(1)</script>` nor the text `alert(1)`, and contains `<!-- raw HTML omitted -->` (goldmark drops raw HTML on the body surface; frontmatter would prove nothing, so assert on the body). Do not splice the raw path, vault name or file content into any response unescaped.

6. **No regression on the static tree and existing routes.** Keep and/or add:
   - `GET /` returns `200` with the static `index.html` body (a path no page route claims still reaches the catch-all).
   - The existing `/api/tasks`, `/api/goals`, `/api/topics`, `/api/events` and `/ws` routes keep their current behavior — these are already covered by the package's existing handler tests; do not change their registrations.

7. **Fix only real gaps.** If a listed guarantee already holds, add the test and leave the code. If a guarantee fails, fix the smallest responsible place (the `splitPagePath` guard, the `readPage` mapping, or a handler's method check) without weakening any other guarantee.

</requirements>

<constraints>

- The path guard is the point: a traversal request must cost zero page reads; the route must never open files itself — it reads only through the vault-service seam.
- Read-only: the routes accept `GET` only; `POST`/`PUT`/`PATCH`/`DELETE` are `405`.
- No directory listing: a folder path is `404`, never an index of names.
- No information disclosure: only pages inside a configured vault are served; never `.bolt` stores, the page cache, or anything outside the vault.
- Page content is untrusted markdown; the renderer's safe default (raw HTML dropped) is the escaping guarantee, and the handler must not splice raw path/vault/content into a response.
- The renderer stays pinned at `github.com/bborbe/vault-markdown v0.1.2`; do not change the pin.
- No new configuration key; the vault set is the one already configured.
- Go error wrapping follows the repo's `github.com/bborbe/errors` convention; no `fmt.Errorf`.
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.

</constraints>

<verification>

```bash
make precommit
go test ./... -run 'Page|Open'
```

`make precommit` — format, vet and `go test -race ./...` must pass. The focused `go test` runs the hardening cases (`TestPage…`/`TestOpen…`) and the `TestPageView` suite, including the new traversal, method-matrix and escaping tests.

</verification>
