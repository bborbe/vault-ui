---
status: completed
spec: [040-page-view]
summary: Added Service.Render and the html/template document wrapper with wikilinks, embeds, backlinks, Obsidian hand-off, fresh per-render reads, pre-read path/vault-root validation, tests, and a CHANGELOG entry.
execution_id: d15d89a0-94ca-5479-8866-b9c69feb7b1c-exec-186-spec-040-page-service
dark-factory-version: dev
created: "2026-12-23T20:30:00Z"
queued: "2026-12-23T20:29:57Z"
started: "2026-12-23T20:30:00Z"
completed: "2026-12-23T20:41:06Z"
branch: test/spec-040-order-v2run1h
task: d15d89a0-94ca-5479-8866-b9c69feb7b1c
---

# Render a vault page as an HTML document with the released vault-markdown library

<summary>

- A vault page can be rendered as a complete HTML document inside vault-ui instead of handing off to Obsidian
- Tables, callouts and embedded pages become real HTML elements, not raw markdown
- Wikilinks to existing pages become links into the in-app page route; links to missing pages stay plain text
- A backlinks section follows the page body, listing the pages that link to the one being read, including pages created after startup
- The document carries a doctype, a charset meta tag, a link to the existing stylesheet, a content container and an "open in Obsidian" hand-off link
- Every render reads the page and its backlinks fresh through the vault service; nothing is cached
- A path that escapes the vault, names a folder, is empty or is not markdown is refused before any vault read
- An unknown vault or a missing page is reported as not found; a read or render failure propagates as an error
- The existing JSON page-content response and its hold badge continue to work unchanged
- The released renderer is the only thing that renders the page, and its output is inserted verbatim

</summary>

<objective>

Add a document-rendering read to the page service so a vault page can be served as a self-contained HTML document, reusing the existing vault-service page read, the existing renderer adapters and the released `github.com/bborbe/vault-markdown` renderer. This is the foundation prompt: the route prompts build on `Service.Render` and the document wrapper defined here.

</objective>

<context>

There is no `CLAUDE.md` in this repo. Read these before writing anything (all paths are repo-relative):

- `pkg/pageview/pageview.go` — the existing page service. It declares `PageSource` (`Page` + `Backlinks`), `NotFoundError`, `Service` (`RenderBody` + `Exists`), `PageURL`, `NewService`, `NewServiceWithHolds`, and the helpers `resolveVault`, `splitPagePath`, `readPage`, `newRenderer`, `sanitizedHold`, `holdFor`. Keep every existing public name and signature; this prompt adds `Render` and the document wrapper.
- `pkg/pageview/pageview_test.go`, `pkg/pageview/pageview_seam_test.go`, `pkg/pageview/pageview_hold_test.go`, `pkg/pageview/pageview_suite_test.go` — the existing Ginkgo suite (`TestPageView` in `pageview_suite_test.go`). Extend these specs; do not add a second suite.
- `pkg/vaultapi/client.go` — the page-read seam this service consumes. Verified API:
  - `type Page struct { Vault string; Path string; Name string; Content string; Links map[string]string; Embeds map[string]string }`
  - `type Backlink struct { Path string; Name string }`
  - `type NotFoundError struct{ Message string }` with `func (e NotFoundError) Error() string`
  - `Page(ctx context.Context, vaultName string, pagePath string) (*Page, error)`
  - `Backlinks(ctx context.Context, vaultName string, pagePath string) ([]Backlink, error)`
  - `Links` maps a wikilink target name to that target's vault-relative path; `Embeds` maps an embedded page name to its body. A missing page or unknown vault comes back as `vaultapi.NotFoundError`.
- `pkg/board/board.go` — `type Vault struct { Name string; VaultName string; Path string; TasksFolder string; GoalsFolder string; TopicsFolder string; ClaudeScript string }` and `type VaultsProvider interface { Vaults(ctx context.Context) ([]Vault, error) }`.
- `pkg/board/helpers.go` — `func ObsidianURL(vaultName, filePath string) string` builds the exact `obsidian://open?vault=...&file=...` shape the board's cards already emit.
- `pkg/handler/api_pages.go` — the existing `GET /api/pages/{vault}/{path}` handler calls `pages.RenderBody(...)`. It must keep compiling and behaving identically; do not change it.
- `pkg/api/api.go` — `PageResponse` (`Title`, `Body`, `ObsidianURL`, `Backlinks`, `Hold`) and `PageBacklink` (`Name`, `URL`); `RenderBody` returns `PageResponse`.
- `pkg/pageview/pageview_test.go` — the fixture files already exist: `Alpha.md` (pipe table, callout titled `Important Title`, `[[Beta]]`), `Beta.md` (plain text `Beta body text.`), `Gamma.md` (`![[Beta]]`), `Delta.md` (`[[Nope]]`), `Links.md` (`[[Alpha]]`), `Echo.md` (body-level `<script>`), and in `newFolderFixture` a `24 Goals/Cross Folder Goal.md` / `25 Tasks/Cross Folder Task.md` / `50 Knowledge Base/Plain Page.md` set.
- `docs/dod.md` — definition of done (`CHANGELOG.md` entry under `## Unreleased`).
- `pkg/factory/api.go` — `CreateAPIHandler` already builds `pages := pageview.NewServiceWithHolds(vaults, vaultSource.Client(), holds)`; no factory change is needed for this prompt.

Verified library API (`github.com/bborbe/vault-markdown` v0.1.2, the version pinned in `go.mod`):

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

There is **no** package-level `Render`. `Renderer.Render` passes the full raw source (frontmatter included) through the resolver and pages adapters. Raw HTML in the source is dropped by goldmark's safe default (a body-level `<script>` becomes `<!-- raw HTML omitted -->`, never an executable element). A `> [!type] Title` callout renders as `<div class="callout" data-callout="type">` with `<p class="callout-title">Title</p>`. A resolved wikilink renders `<a class="wikilink" href="...">label</a>`; a missing target renders `<span class="wikilink missing">label</span>`. A line holding only `![[page]]` is replaced by that page's body, one level deep; with `WithPages` omitted the embed is dropped.

Coding-plugin guides (in-container paths):

- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md` — `github.com/bborbe/errors`; no `fmt.Errorf`.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md` — Ginkgo v2 / Gomega, external test package, `Describe`/`It`/`DescribeTable`.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-glog-guide.md` — warning logging.
- `/home/node/.claude/plugins/marketplaces/coding/docs/changelog-guide.md` — `## Unreleased` entry format.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-mod-dependency-fix-guide.md` — fetching a module the proxy/checksum database cannot serve.

<!--
Reviewer notes (spec vs current repository), not execution instructions:

- The spec was written against `pkg/pageindex` (`ListPages` + one `ReadPage` per page) and `github.com/bborbe/vault-markdown` v0.1.0. On this branch `pkg/pageindex` was deleted, page reads go through `pkg/vaultapi.Client` (`Page` + `Backlinks`), and `go.mod` pins vault-markdown at v0.1.2. Consequences: AC1's pin line is `v0.1.2`; AC3's "one ListPages per folder and one ReadPage per page" maps to "exactly one `Page` call and one `Backlinks` call per render, no second read, no caching"; AC7's symlink-out-of-vault guard lives in vault-api behind the `PageSource` seam (this package's own contribution is path validation before any seam call); `docs/page-index.md` still describes the deleted `pkg/pageindex` and is not the seam contract here.
- The spec's DB8 document wrapper says "a link to the existing static stylesheet". This prompt uses `/style.css` (the shape the spec and route tests spell); the current Vite build emits hashed assets and has no stable `/style.css`. Confirm at audit whether a stable stylesheet asset is expected or the hashed built stylesheet should be linked (styling work is a non-goal).
- Failure mode "vault root is missing or unmounted" is checked with `os.Stat` on the configured vault root, not a file read; vault-api still owns the page read and symlink guard.
- AC8 says a body-level `<script>` renders "escaped — appears as text". The pinned renderer drops raw HTML and emits `<!-- raw HTML omitted -->`; tests assert no executable script element.
- `pkg/handler/router.go` currently serves the React SPA shell at `/v/{vault}/page/{path}`; the following route prompt switches that path to the server-rendered document per the spec Goal/AC1/AC2. The existing `GET /api/pages/{vault}/{path}` JSON route and React page view are kept unchanged.
-->

</context>

<requirements>

1. **Confirm the dependency pin.** `go.mod` must carry exactly one line matching `github.com/bborbe/vault-markdown v0.1.2`:
   ```bash
   grep -n 'github.com/bborbe/vault-markdown v0.1.2' go.mod
   ```
   Do not change the pinned version and do not edit `Makefile` or `.github/workflows/ci.yml`; both already export `GOPRIVATE` and are landed directly on the branch. If a direct `go` command fails on `sum.golang.org` for this module, prefix it with `GOPRIVATE=github.com/bborbe/vault-markdown` and re-run.

2. **Extend `Service` without breaking existing callers.** In `pkg/pageview/pageview.go`, keep `RenderBody`, `Exists`, `PageSource`, `NotFoundError`, `PageURL`, `NewService`, `NewServiceWithHolds` and their signatures unchanged, and add `Render`:
   ```go
   type Service interface {
       RenderBody(ctx context.Context, vaultName string, pagePath string) (api.PageResponse, error)
       Render(ctx context.Context, vaultName string, pagePath string) (string, error)
       Exists(ctx context.Context, vaultName string, pagePath string) (bool, error)
   }
   ```
   `Render` returns the complete HTML document as a string. `RenderBody` continues to return `api.PageResponse` for `GET /api/pages/{vault}/{path}` and the hold tests.

3. **`Render(ctx, vaultName, pagePath)` sequence.** Share the read/render/backlink logic with `RenderBody` (factor one internal helper) so both paths classify errors and build the renderer identically. The sequence:
   a. Resolve `vaultName` against `s.vaults.Vaults(ctx)` with `strings.EqualFold` against `Vault.Name` or `Vault.VaultName` (existing `resolveVault`). A `Vaults` error is wrapped with `errors.Wrap(ctx, err, "load vaults")`. An unknown name logs one `glog.Warningf` naming the vault and returns `NotFoundError{Message: "Unknown vault: " + vaultName}`.
   b. If the resolved vault's `Path` is non-empty, `os.Stat(vault.Path)` must succeed and report a directory. If it fails or is not a directory, log one `glog.Warningf` naming the vault and the requested `pagePath`, and return `NotFoundError{Message: "Page not found: " + pagePath}`. This is the missing/unmounted vault-root failure mode; use only `os.Stat`, never `os.ReadFile` or `filepath.WalkDir`.
   c. Validate `pagePath` **before any seam call** (existing `splitPagePath`): non-empty, no leading `/`, ends in `.md`, every `/`-separated segment non-empty and not `.` or `..`, last segment minus `.md` non-empty. A failure returns `NotFoundError{Message: "Page not found: " + pagePath}`.
   d. `page, err := s.pages.Page(ctx, vault.Name, pagePath)`. A `vaultapi.NotFoundError` (classify with `stderrors.As`) maps to `NotFoundError{Message: "Page not found: " + pagePath}` with no error log above V(2). Any other error is wrapped with `errors.Wrap(ctx, err, "read page")` and is **not** a `NotFoundError` (the handler turns it into a 500).
   e. Render with the existing `newRenderer(vault.Name, pagePath, name, page)` and `renderer.Render(ctx, page.Content)` — pass the full raw source, frontmatter included. A render error is wrapped with `errors.Wrap(ctx, err, "render page")` and returned so the handler answers 500 with no partial body. The resolver maps a wikilink target to `PageURL(vault.Name, page.Links[target])`, and maps the requested page's own name to its own `PageURL`; a missing target is unresolved. The pages adapter returns `page.Content` for the requested page's own name and `page.Embeds[name]` otherwise. Do not special-case self-links or cycles; the renderer bounds embed expansion.
   f. `links, err := s.pages.Backlinks(ctx, vault.Name, pagePath)`; a backlink error is wrapped with `errors.Wrap(ctx, err, "read backlinks")` and fails the render. This is the single listing/read the render performs: `Render` makes exactly one `Page` call and one `Backlinks` call, and never calls `markdown.Backlinks`, `os.ReadFile` or `filepath.WalkDir`.
   g. Build the document with `buildDocument(ctx, vault, pagePath, name, rendered, links)`.

4. **Document wrapper.** Use `html/template`. The document must carry `<!doctype html>`, `<html lang="en">`, `<head>` with `<meta charset="utf-8">`, `<title>` of the page name, `<link rel="stylesheet" href="/style.css">`, and a `<body>` containing a `<main class="page-view">` container, an "Open in Obsidian" anchor, the rendered body, and a `<section class="backlinks">` with one `<li>` per backlink (an empty list when there are none). Template data:
   ```go
   type document struct {
       Title       string
       ObsidianURL template.URL
       Body        template.HTML
       Backlinks   []documentBacklink
   }

   type documentBacklink struct {
       Name string
       URL  string
   }
   ```
   - `ObsidianURL` **must** be `template.URL(board.ObsidianURL(vault.VaultName, pagePath))`. A plain `string` makes `html/template` refuse the `obsidian://` scheme and emit `#ZgotmplZ`, so the hand-off link would not work.
   - `Body` is `template.HTML(rendered)` — only the renderer output is inserted as HTML, verbatim.
   - Every other value (page name, backlink names and hrefs) is escaped by the template. Never splice the raw path, vault name or file content into the document.
   - Each backlink entry's `Name` is the basename of the backlink path with `.md` removed; its `URL` is `PageURL(vault.Name, link.Path)`. Skip an entry whose basename equals the requested page's name (a self-link is not a backlink).

5. **Tests in `pkg/pageview/pageview_test.go`** (`package pageview_test`; keep the single Ginkgo suite entry `TestPageView` in `pageview_suite_test.go`). Keep all existing specs passing. Make the fixture source dynamic enough for the backlinks spec: `fixtureSource` currently walks the directory once in `newFixtureSource`; change `Backlinks` (and `Page`'s link/embed maps if needed) to re-read the fixture directory per call so a file written after construction is visible. Cover:
   - **AC1:** `service.Render(ctx, vaultName, "Alpha.md")` contains, verbatim, the string produced by `markdown.New(markdown.WithResolver(...), markdown.WithPages(...)).Render(ctx, alphaSource)` over the fixture's `Links`/`Embeds` mappings. The document contains `<table>`, the callout title `Important Title`, and does **not** contain the raw `| --- |`.
   - **AC3:** Alpha's document contains `href="/v/private-personal/page/Beta.md"`; Delta's document contains the text `Nope` and no anchor whose href is `/v/private-personal/page/Nope.md`. Wrap the fixture source in a recording `PageSource` and assert exactly one `Page` call and one `Backlinks` call per `Render`, with no second read of the same page; render twice through two freshly constructed services to prove nothing is cached between renders.
   - **AC4:** Gamma's document contains `Beta body text.`; a negative control that renders Gamma's source with `markdown.New()` (no `WithPages`) differs from the service output and omits `Beta body text.`.
   - **AC5:** Alpha's backlinks section names `Links` (an anchor whose href is `/v/private-personal/page/Links.md`) and names no page that does not link to it; Beta's names `Alpha` and `Gamma` and not `Delta`; Delta's `Render` returns no error and lists no backlink for `Nope`. Then write `Epsilon.md` linking `Alpha` after the fixture is built and assert Alpha's next `Render` lists `Epsilon` — a name-keyed table over the fixed fixture cannot satisfy this.
   - Document wrapper: `<!doctype html>`, `<meta charset="utf-8">`, `/style.css`, `<main class="page-view">`, `<section class="backlinks">`, and after `html.UnescapeString` the string `obsidian://open?vault=private-personal&file=Alpha.md`; the output contains no `#ZgotmplZ`.
   - Error mapping: a `vaultapi.NotFoundError` from `Page` maps to `pageview.NotFoundError` whose message starts `Page not found: `; a generic `Page` error is wrapped and is **not** a `pageview.NotFoundError`; a `Backlinks` error fails `Render`; `Exists` keeps its current contract (`true` for an existing page, `(false, nil)` for missing/unknown/invalid, `(false, err)` for a generic error).
   - Path validation before any read: a counting `PageSource` records **zero** `Page` and zero `Backlinks` calls for `""`, `"Alpha"`, `"24 Goals/"`, `"../../../../etc/passwd"` and `"../../../../etc/passwd.md"`, each returning a `pageview.NotFoundError`.
   - Missing vault root: with a `VaultsProvider` whose vault `Path` is a non-existent directory, `Render` returns a `pageview.NotFoundError` without calling the `PageSource`.
   - Seam assertion: keep the spec in `pageview_seam_test.go` that reads `pageview.go` and asserts it contains none of `filepath.WalkDir`, `os.ReadFile`, `markdown.Backlinks`, `indexTTL`.
   - Keep the existing `RenderBody`, hold, `PageURL`, cross-folder, no-frontmatter and quoted-frontmatter specs.

6. **CHANGELOG.** Add one bullet under `## Unreleased` in `CHANGELOG.md` describing the server-rendered page document: the page is rendered in-process with the released `github.com/bborbe/vault-markdown` renderer, wrapped in a document with the stylesheet and Obsidian hand-off, with wikilinks, embeds and a backlinks section from the vault service; every render reads fresh and caches nothing.

7. **Self-check before finishing.** Re-run the verification below and confirm it passes; walk each numbered requirement and the spec's DB1–DB5, DB8, AC1, AC3, AC4 and AC5 against the change.

</requirements>

<constraints>

- `github.com/bborbe/vault-markdown` is pinned at `v0.1.2`. There is no package-level `Render`; rendering goes through `markdown.New(...).Render`. No renderer change; the library is consumed at its released tag as-is.
- Page reads go through `pkg/vaultapi.Client` (`Page` + `Backlinks`) behind `PageSource`. `pkg/pageview` must not open a file, walk a directory, or call `markdown.Backlinks` itself — the vault service owns the read, the listing and the symlink-out-of-vault guard.
- No caching of rendered pages or page bodies. Every render is two service reads, so an edit is visible on the next request.
- No live refresh over SSE or WebSocket; the page is rendered per request.
- No editing, no write verbs, no mutations of any kind. This package only reads.
- No new configuration key. The vault set is the one already configured.
- No change to vault-cli and no vault-cli version bump.
- No standalone viewer binary and no new process.
- No change to the card link builder, the board's list responses, or any existing route (including `GET /api/pages/{vault}/{path}`).
- No styling work beyond what the existing static stylesheet already provides.
- A very large page is served whole: add no size limit and no truncation.
- Concurrent requests read independently: no lock, no shared cache, no package-level mutable state, no `go func()`.
- Information disclosure: the route exposes only pages inside a configured vault, read-only; never serve `.bolt` stores, the page-index cache or anything outside the vault root; the route only ever asks for a `.md` page.
- Go error wrapping follows the repo's `github.com/bborbe/errors` convention; no `fmt.Errorf`.
- If a direct `go` command fails on `sum.golang.org` for `github.com/bborbe/vault-markdown`, prefix it with `GOPRIVATE=github.com/bborbe/vault-markdown` and re-run; the `Makefile` and `.github/workflows/ci.yml` already export it.
- Do not modify `Makefile` or `.github/workflows/ci.yml`.
- `make precommit` must stay green; the e2e lane (`make e2e`) is not part of this spec.
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.

</constraints>

<verification>

Run from the repo root; each must exit 0:

```bash
ROOTDIR=/workspace make precommit
GOPRIVATE=github.com/bborbe/vault-markdown go test ./pkg/pageview/ -count=1
GOPRIVATE=github.com/bborbe/vault-markdown go test ./... -run 'Page|Open' -count=1
test "$(grep -c 'github.com/bborbe/vault-markdown v0.1.2' go.mod)" = "1"
! grep -qE 'filepath\.WalkDir|os\.ReadFile|markdown\.Backlinks|indexTTL' pkg/pageview/pageview.go
```

`make precommit` runs format, vet and `go test -race ./...`. If `make` fails with a VCS-stamping error because `.dark-factory.yaml` sets `hideGit: true`, run `GOFLAGS=-buildvcs=false ROOTDIR=/workspace make precommit`. The direct `go test` commands carry the `GOPRIVATE` prefix because the shell does not inherit the `Makefile` export.

</verification>
