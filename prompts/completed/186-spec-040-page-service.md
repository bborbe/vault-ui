---
status: completed
spec: [040-page-view]
summary: Verified the released vault-markdown page renderer integration and added the missing pageview test coverage (verbatim render, embed negative control, explicit backlinks, live no-cache fixture) plus a CHANGELOG entry; make precommit exits 0.
execution_id: cb3e7327-b492-5126-bd4c-9f1649aa3a10-exec-186-spec-040-page-service
dark-factory-version: dev
created: "2026-12-24T02:10:00Z"
queued: "2026-12-24T02:30:59Z"
started: "2026-12-24T02:31:04Z"
completed: "2026-12-24T02:37:54Z"
branch: test/spec-040-order-v2run1j
task: cb3e7327-b492-5126-bd4c-9f1649aa3a10
---

# Render a vault page in-process with the released vault-markdown library

<summary>
- A vault page is rendered to HTML inside vault-ui instead of handing off to Obsidian
- Tables, callouts and embeds become real HTML elements, not raw markdown
- Wikilinks to existing pages become links inside the app; links to missing pages stay as plain text
- A backlinks list names the pages that link to the one being viewed
- The "open in Obsidian" hand-off is built from the same URL form the board already uses
- Every page read goes through the vault-api page read; nothing is cached, so an edit shows on the next request
- The released renderer is the only thing that renders
- Existing page rendering tests keep passing
</summary>

<objective>
Ensure the page-rendering service renders a vault page to HTML through the released `github.com/bborbe/vault-markdown` renderer, with wikilink and embed adapters over the page read seam, backlinks and the Obsidian hand-off. This is integration only: the renderer is consumed at its released tag unchanged.
</objective>

<context>
Read these before writing anything.

- `pkg/pageview/pageview.go` — the current page-rendering service. Verified symbols:
  - `type PageSource interface { Page(ctx context.Context, vaultName string, pagePath string) (*vaultapi.Page, error); Backlinks(ctx context.Context, vaultName string, pagePath string) ([]vaultapi.Backlink, error) }`
  - `type Service interface { RenderBody(ctx context.Context, vaultName string, pagePath string) (api.PageResponse, error); Exists(ctx context.Context, vaultName string, pagePath string) (bool, error) }`
  - `func NewService(vaults board.VaultsProvider, pages PageSource) Service`
  - `func NewServiceWithHolds(vaults board.VaultsProvider, pages PageSource, holds openable.Lookup) Service`
  - `func PageURL(vaultName, pagePath string) string` — escapes each path segment and preserves the slashes between them
  - `type NotFoundError struct{ Message string }` with `Error() string`
  - `newRenderer(vaultName, pagePath, pageName string, page *vaultapi.Page) markdown.Renderer`
  - `splitPagePath(pagePath string) (dir, name string, err error)`
- `pkg/vaultapi/client.go` — `Page` struct with `Vault`, `Path`, `Name`, `Content` (string), `Links map[string]string` (wikilink target → vault-relative path), `Embeds map[string]string` (page name → body); `Backlink{Path, Name string}`; `NotFoundError{Message string}`; `Client.Page(ctx, vaultName, pagePath) (*Page, error)`; `Client.Backlinks(ctx, vaultName, pagePath) ([]Backlink, error)`.
- `pkg/api/api.go` — `PageResponse{Title, Body, ObsidianURL string; Backlinks []PageBacklink; Hold *HoldResponse}` and `PageBacklink{Name, URL string}`.
- `pkg/board/board.go` — `Vault{Name, VaultName, Path, TasksFolder, GoalsFolder, TopicsFolder, ClaudeScript string}` and `VaultsProvider.Vaults(ctx) ([]Vault, error)`.
- `pkg/board/helpers.go` — `ObsidianURL(vaultName, filePath string) string` delegates to `obsidianURL`, emitting `obsidian://open?vault=<pythonQuote(vault)>&file=<pythonQuote(file)>`.
- `pkg/pageview/pageview_test.go`, `pkg/pageview/pageview_seam_test.go`, `pkg/pageview/pageview_suite_test.go` — the Ginkgo suite (`TestPageView`), the fixture vault (`Alpha.md`, `Beta.md`, `Gamma.md`, `Delta.md`, `Links.md`, `Echo.md`), `fixtureSource`, `recordingSource`.
- `pkg/factory/api.go` — `CreateAPIHandler` wires `pages := pageview.NewServiceWithHolds(vaults, vaultSource.Client(), holds)`; the only production construction site.
- `github.com/bborbe/vault-markdown v0.1.2` (module cache) — verified API:
  ```go
  func New(opts ...Option) Renderer
  func WithResolver(r Resolver) Option
  func WithPages(p Pages) Option
  type Resolver interface { Resolve(target string) (string, bool) }
  type ResolverFunc func(target string) (string, bool)
  type Pages interface { Page(name string) (string, bool) }
  type PagesFunc func(name string) (string, bool)
  type Renderer interface { Render(ctx context.Context, source string) (string, error) }
  func Backlinks(pages map[string]string, target string) []string
  ```
  There is no package-level `Render`; rendering goes through `markdown.New(...).Render`.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md` and `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md`.

<!-- OPEN QUESTION for the reviewer at audit time: the approved spec cites pkg/pageindex (ReadPage/ListPages) and pins github.com/bborbe/vault-markdown v0.1.0. On this branch pkg/pageindex was deleted in commit bf58dfd (page bodies, links, embeds and backlinks now come from vault-api through pkg/vaultapi.Client), and go.mod pins v0.1.2 (bumped in a670b72). The spec's AC3 counting evidence (one ListPages per folder plus one ReadPage per page) and AC1 grep for v0.1.0 cannot be reproduced literally. These requirements are adapted to the current seam: one Page and one Backlinks call per render, already asserted in pageview_seam_test.go. Confirm this adaptation; do NOT recreate pkg/pageindex and do NOT downgrade the renderer. -->

The branch may already carry this change in a later architecture. If `pkg/pageview/pageview.go` and its tests already satisfy a requirement below, verify it against the code and do NOT rewrite working code; implement only what is missing or divergent.

The repo's `.dark-factory.yaml` sets `hideGit: true`, which masks `.git` in this container. Prefix a direct `go` command with `GOFLAGS=-buildvcs=false`.
</context>

<requirements>
1. **The released renderer is the only thing that renders.** `RenderBody` must render the page source through `newRenderer(...).Render(ctx, page.Content)` and put the returned string in `api.PageResponse.Body`; never echo raw markdown. `newRenderer` must call `markdown.New(markdown.WithResolver(...), markdown.WithPages(...))`. `go.mod` must carry exactly one `github.com/bborbe/vault-markdown` require line; leave the version as the branch pins it (`v0.1.2`). Do not add a package-level render wrapper.

2. **Wikilink resolver over the page read seam.** In `newRenderer`, pass a resolver that maps a target to the in-app page route:
   ```go
   markdown.WithResolver(markdown.ResolverFunc(func(target string) (string, bool) {
       if target == pageName {
           return PageURL(vaultName, pagePath), true
       }
       rel, ok := page.Links[target]
       if !ok {
           return "", false
       }
       return PageURL(vaultName, rel), true
   }))
   ```
   A missing target returns `("", false)`; the library renders it as plain text with no page link and the render still succeeds. The resolver must not list pages, read files or call the source: the one `Page` read supplies `Links`. A nil `Links` map is safe (map read on nil).

3. **Embed pages adapter.** Pass a pages source so `![[embed]]` is inlined:
   ```go
   markdown.WithPages(markdown.PagesFunc(func(name string) (string, bool) {
       if name == pageName {
           return page.Content, true
       }
       body, ok := page.Embeds[name]
       return body, ok
   }))
   ```
   With `WithPages` omitted the library drops the embed; the negative-control test in requirement 8 must prove the adapter is what inlines it. A nil `Embeds` map is safe.

4. **Backlinks section data.** `RenderBody` calls `s.pages.Backlinks(ctx, vault.Name, pagePath)` exactly once. Map each `vaultapi.Backlink` to `api.PageBacklink{Name: strings.TrimSuffix(path.Base(link.Path), ".md"), URL: PageURL(vault.Name, link.Path)}`; skip a link whose derived name equals the requested page name; always return a non-nil slice. A backlink read error is wrapped (`errors.Wrap(ctx, err, "read backlinks")`) and returned. Nothing is cached: a page that starts linking after the service is built appears on the next render.

5. **Vault resolution and path validation.** `resolveVault` accepts `vault.Name` or `vault.VaultName` with `strings.EqualFold`; an unknown vault returns `NotFoundError{Message: "Unknown vault: " + vaultName}`. `splitPagePath` rejects an empty path, a leading `/`, a missing `.md` suffix, and any empty, `.` or `..` segment before any `Page` call, returning `NotFoundError{Message: "Page not found: " + pagePath}`; a folder path such as `24 Goals/` is rejected. `readPage` maps `vaultapi.NotFoundError` to `pageview.NotFoundError`; any other error is wrapped with `errors.Wrap(ctx, err, "read page")` and is NOT a `NotFoundError`. A render error is wrapped with `errors.Wrap(ctx, err, "render page")`.

6. **Obsidian hand-off.** Set `ObsidianURL: board.ObsidianURL(vault.VaultName, pagePath)` — the display name the board's cards use. Do not change `obsidianURL`/`ObsidianURL`.

7. **Document wrapper.** `RenderBody` returns body HTML only (`api.PageResponse.Body`); the React page view wraps it. If a server-rendered document route is confirmed in prompt 2, its wrapper must carry a doctype, `<meta charset="utf-8">`, a link to the existing static stylesheet (`/style.css`), a container element and an "open in Obsidian" link built from `board.ObsidianURL`, with every non-renderer value HTML-escaped. Do not add a second wrapper around `Body`.

8. **Tests in `pkg/pageview/pageview_test.go`** (Ginkgo suite `TestPageView`, external package `pageview_test`). Add the missing coverage and keep the existing specs passing:
   - **AC1 render-verbatim:** render the fixture `Alpha.md` source with `markdown.New(markdown.WithResolver(...), markdown.WithPages(...)).Render(ctx, source)` using the same link/embed maps, and assert `service.RenderBody(...).Body` contains that output verbatim; the body contains `<table>` and does not contain the raw `| --- |` separator.
   - **AC3 wikilinks:** Alpha's body contains `href="/v/private-personal/page/Beta.md"`; Delta's body contains `Nope` and no `href="/v/private-personal/page/Nope.md"`; one `Page` and one `Backlinks` call per render (keep `pageview_seam_test.go` green).
   - **AC4 embeds:** Gamma's body contains `Beta body text.`; a negative control rendering Gamma with `markdown.New(markdown.WithResolver(...))` (no `WithPages`) differs from the service output and omits `Beta body text.`.
   - **AC5 backlinks:** Alpha's backlinks name `Links` and no page that does not link to it; Beta's name `Alpha` and `Gamma` and not `Delta`; Delta renders with no backlink for `Nope`; create `Epsilon.md` (linking `Alpha`) after the fixture is built and assert Alpha's next render lists `Epsilon` — use a live fixture source that re-walks the directory, not the frozen `fixtureSource`, so the assertion proves nothing is cached.
   - Obsidian hand-off: `ObsidianURL` starts with `obsidian://open?`.
   - `NotFoundError` for unknown vault, empty path, non-`.md` path, traversal (`../../../../etc/passwd`) and folder path (`24 Goals/`).

9. **Self-check before finishing.** Re-run `<verification>` and confirm it passes; walk each numbered requirement and AC1, AC3, AC4, AC5 against the change and name the test that establishes each.
</requirements>

<constraints>
- `github.com/bborbe/vault-markdown` is consumed at its released tag as-is; no renderer change. The branch pins `v0.1.2`; do not downgrade to `v0.1.0` (see the open question in `<context>`).
- `pkg/pageindex` no longer exists on this branch; do not recreate it. Page bodies, link maps, embed bodies and backlinks come from the vault-api read seam (`pkg/vaultapi.Client` via `PageSource`). `docs/page-index.md` describes the vault-cli index contract, not a local vault-ui index.
- No caching of rendered pages or page bodies. Every request reads fresh, so an edit is visible on the next request.
- No new configuration key. The vault set is the one already configured.
- No editing, no write verbs, no mutations. This package only reads.
- No change to the card link builder, the board's list responses, or any existing route.
- Go error wrapping follows the repo's `github.com/bborbe/errors` convention; no `fmt.Errorf`.
- Do not modify `Makefile` or `.github/workflows/ci.yml`; they already export `GOPRIVATE` for `github.com/bborbe/vault-markdown`.
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.
</constraints>

<verification>
- `GOFLAGS=-buildvcs=false make precommit` — format, vet and the full race test suite must exit 0.
- `GOFLAGS=-buildvcs=false go test ./pkg/pageview/... -run 'Page' -v` — must exit 0 and its output must quote the render-verbatim, wikilink, embed and backlink assertions.
- `test "$(grep -cE '^[[:space:]]+github\.com/bborbe/vault-markdown v[0-9]' go.mod)" = "1"` — must exit 0: exactly one renderer pin line.
- `grep -n 'github.com/bborbe/vault-markdown' go.mod` — quote the pinned version in the completion report (currently `v0.1.2`; see the open question).
</verification>
