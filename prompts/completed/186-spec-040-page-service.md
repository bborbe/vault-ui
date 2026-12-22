---
status: completed
spec: [040-page-view]
summary: Added pageview.Service.Render returning a complete HTML document via the released vault-markdown renderer, sharing one read/render path with RenderBody, with tests and CHANGELOG entry; make precommit passes.
execution_id: b22141ce-cd1e-511d-b16b-84ded05102db-exec-186-spec-040-page-service
dark-factory-version: dev
created: "2026-12-22T16:00:23Z"
queued: "2026-12-22T16:13:14Z"
started: "2026-12-22T16:13:18Z"
completed: "2026-12-22T16:19:36Z"
branch: test/spec-040-order-v2run1g
task: b22141ce-cd1e-511d-b16b-84ded05102db
---

# Render a vault page as an HTML document with the released vault-markdown library

<summary>

- A vault page can be rendered as a complete HTML document inside vault-ui instead of handing off to Obsidian
- Tables, callouts and embedded pages become real HTML elements, not raw markdown
- Wikilinks to existing pages become links inside the app; links to missing pages stay plain text
- A backlinks section lists the pages that link to the one being read, including pages created after the service is built
- The document carries a doctype, a charset meta tag, a link to the stylesheet, a content container and an "Open in Obsidian" hand-off link
- Every render reads the page and its backlinks fresh through the vault service; nothing is cached
- A path that escapes the vault, names a folder, is empty or is not markdown is refused before any read
- An unknown vault, a missing page or a missing vault root is reported as not found; a read or render failure propagates as an error
- The existing JSON page-content response and its hold badge continue to work unchanged
- The released renderer is the only thing that renders the page, and its output is inserted verbatim

</summary>

<objective>

Add a document-rendering read to the existing page service so a vault page can be served as a self-contained HTML document, reusing the existing vault-service page-read seam, the existing renderer adapters and the released `github.com/bborbe/vault-markdown` renderer. This is the integration only: the renderer itself is consumed at its released tag, unchanged.

</objective>

<context>

There is no `CLAUDE.md` in this repo. Read these before changing anything (all paths are repo-relative):

- `pkg/pageview/pageview.go` — the existing service. It declares `PageSource` (`Page` + `Backlinks`), `NotFoundError`, `Service` (`RenderBody` + `Exists`), `PageURL`, `NewService`, `NewServiceWithHolds`, and the helpers `resolveVault`, `splitPagePath`, `readPage`, `newRenderer`, `sanitizedHold`, `holdFor`. Keep every existing public name and signature; this prompt adds `Render` and the document wrapper.
- `pkg/pageview/pageview_test.go`, `pkg/pageview/pageview_seam_test.go`, `pkg/pageview/pageview_hold_test.go`, `pkg/pageview/pageview_suite_test.go` — the existing Ginkgo suite (`TestPageView` is the suite entry point). Extend these specs; do not add a second suite.
- `pkg/vaultapi/client.go` — the page-read seam this service consumes. Verified API:
  ```go
  type Page struct {
      Vault   string            `json:"vault"`
      Path    string            `json:"path"`
      Name    string            `json:"name"`
      Content string            `json:"content"`
      Links   map[string]string `json:"links"`
      Embeds  map[string]string `json:"embeds"`
  }

  type Backlink struct {
      Path string `json:"path"`
      Name string `json:"name"`
  }

  type NotFoundError struct{ Message string }

  func (e NotFoundError) Error() string { return e.Message }

  Page(ctx context.Context, vaultName string, pagePath string) (*Page, error)
  Backlinks(ctx context.Context, vaultName string, pagePath string) ([]Backlink, error)
  ```
  `Links` maps a wikilink target name to that target's vault-relative path; `Embeds` maps an embedded page name to its body. A missing page or unknown vault comes back as `vaultapi.NotFoundError`.
- `pkg/board/board.go` — `type Vault struct { Name string; VaultName string; Path string; TasksFolder string; GoalsFolder string; TopicsFolder string; ClaudeScript string }` and `type VaultsProvider interface { Vaults(ctx context.Context) ([]Vault, error) }`.
- `pkg/board/helpers.go` — `func ObsidianURL(vaultName, filePath string) string` builds the exact `obsidian://open?vault=...&file=...` shape the board's cards already emit. `pkg/pageview` already calls it with `vault.VaultName`.
- `pkg/api/api.go` — `PageResponse` (`Title string`, `Body string`, `ObsidianURL string`, `Backlinks []PageBacklink`, `Hold *HoldResponse`) and `PageBacklink` (`Name string`, `URL string`).
- `pkg/handler/api_pages.go` — the existing `NewPageContentHandler` calls `pages.RenderBody(...)`. It must keep compiling and behaving identically; do not change it.
- `docs/page-index.md` — the spec cites it as the page-index contract; in this tree the `pkg/pageindex` package it describes is gone and page reads go through `vaultapi.Client` (`Page` + `Backlinks`) behind `PageSource`. Do not reintroduce `pkg/pageindex` or read vault files from this package.
- `docs/dod.md` — definition of done (`CHANGELOG.md` entry under `## Unreleased`).

Verified library API (`github.com/bborbe/vault-markdown` v0.1.2, read from the module source in the Go module cache):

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

There is **no** package-level `Render`. `Renderer.Render` renders the full raw source (frontmatter included) through the resolver and pages adapters. Raw HTML in the source is dropped by goldmark's safe default (a body-level `<script>` becomes `<!-- raw HTML omitted -->`, never an executable element). A `> [!type] Title` callout renders `<div class="callout" data-callout="type">` with `<p class="callout-title">Title</p>`. A resolved wikilink renders `<a class="wikilink" href="...">label</a>`; a missing target renders `<span class="wikilink missing">label</span>`. A line holding only `![[page]]` is replaced by that page's body, one level deep; with `WithPages` omitted the embed is dropped.

Coding-plugin guides (in-container paths):

- `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md` — `github.com/bborbe/errors`; no `fmt.Errorf`.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md` — Ginkgo v2 / Gomega, external test package, `Describe`/`It`/`DescribeTable`.
- `/home/node/.claude/plugins/marketplaces/coding/docs/go-glog-guide.md` — warning logging.
- `/home/node/.claude/plugins/marketplaces/coding/docs/changelog-guide.md` — `## Unreleased` entry format.

<!--
Open questions for the reviewer (spec vs current repository), not execution instructions:

- Spec AC1 and Constraints pin `github.com/bborbe/vault-markdown` at v0.1.0, but `go.mod` already pins v0.1.2 (bumped for frontmatter wikilink rendering). This prompt keeps v0.1.2 and does not downgrade; confirm AC1's pin text should be updated.
- Spec assumes `pkg/pageindex` with `ListPages`/`ReadPage`. That package no longer exists in this tree; page reads go through vault-api via `PageSource` (`Page` + `Backlinks`), and `docs/page-index.md` still describes the deleted package. AC3's "one ListPages per folder and one ReadPage per page" maps to "one `Page` call and one `Backlinks` call per render, zero for invalid input". Confirm.
- Spec DB5/DB8 and AC1/AC2 expect `GET /v/{vault}/page/{path}` to return a server-rendered HTML document. This tree currently serves the React SPA shell there and renders the body from `GET /api/pages/{vault}/{path}` (React `PageView`). Prompt 2 replaces the `/v` handler with the server-rendered document per the spec Goal/ACs, keeps `/api/pages` unchanged, and treats updating the React client and e2e lane as the separate frontend deliverable (spec Assumptions). Confirm at audit.
- Spec AC7's symlink-out-of-vault guard now lives in vault-api behind the `PageSource` seam; this package's own contribution is path validation before any seam call. Prompt 3 pins the NotFound -> 404 mapping and a double mirroring the guard.
- Spec AC8 says a body-level `<script>` renders "escaped — appears as text". The pinned renderer (goldmark safe default) drops raw HTML and records `<!-- raw HTML omitted -->`; tests assert no executable script element rather than requiring escaped script text.
- Spec DB8 says "a link to the existing static stylesheet". This requirement uses `/style.css` as the spec and the existing handler test fixtures spell it; the current Vite build emits hashed assets under `/assets/`. Confirm whether a stable stylesheet asset is expected.
- Spec Failure Mode "vault root is missing or unmounted" is adapted to `os.Stat` on the configured `Vault.Path` when non-empty; the actual page read remains vault-api's.
- Spec's Post-Deploy operator probes (curl, launchctl, deploy_check) are on the spec's operator verification ladder and are intentionally not in this prompt's container-only verification.
-->

</context>

<requirements>

1. **Confirm the dependency pin.** `go.mod` must carry exactly one line matching `github.com/bborbe/vault-markdown v0.1.2`:
   ```bash
   grep -n 'github.com/bborbe/vault-markdown v0.1.2' go.mod
   ```
   If the module is absent, add it with the `GOPRIVATE` prefix (the Go proxy and checksum database still serve cached "not found" results for this module):
   ```bash
   GOPRIVATE=github.com/bborbe/vault-markdown go get github.com/bborbe/vault-markdown@v0.1.2
   GOPRIVATE=github.com/bborbe/vault-markdown go mod tidy
   ```
   Do not edit `Makefile` or `.github/workflows/ci.yml`; both already export `GOPRIVATE` and are landed directly on the branch.

2. **Extend `Service` without breaking existing callers.** In `pkg/pageview/pageview.go`, keep `RenderBody`, `Exists`, `PageSource`, `NotFoundError`, `PageURL`, `NewService`, `NewServiceWithHolds` and their signatures unchanged, and add `Render`:
   ```go
   type Service interface {
       RenderBody(ctx context.Context, vaultName string, pagePath string) (api.PageResponse, error)
       Render(ctx context.Context, vaultName string, pagePath string) (string, error)
       Exists(ctx context.Context, vaultName string, pagePath string) (bool, error)
   }
   ```
   `Render` returns the complete HTML document as a string. `RenderBody` continues to return `api.PageResponse` for `GET /api/pages/{vault}/{path}` and the hold specs.

3. **Share one render path between `Render` and `RenderBody`.** Extract an internal helper that performs the resolve, validate, read, render and backlink steps once so neither method reads a page twice and both classify errors and build the renderer identically. The helper returns the resolved vault, the pages directory and page name, the rendered HTML and the backlink slice so `RenderBody` keeps its hold logic without re-reading. The sequence:
   a. Resolve `vaultName` against `s.vaults.Vaults(ctx)` with `strings.EqualFold` against `Vault.Name` or `Vault.VaultName` (existing `resolveVault`). A `Vaults` error is wrapped with `errors.Wrap(ctx, err, "load vaults")`. An unknown name logs one `glog.Warningf("unknown vault: %s", vaultName)` and returns `NotFoundError{Message: "Unknown vault: " + vaultName}`.
   b. If the resolved vault's `Path` is non-empty, `os.Stat(vault.Path)` must succeed and report a directory. If it fails or is not a directory, log one `glog.Warningf` naming the vault, its path and the requested `pagePath`, and return `NotFoundError{Message: "Page not found: " + pagePath}`. Use only `os.Stat`, never `os.ReadFile` or `filepath.WalkDir`. Apply the same check in `Exists` before its page read so `/open` answers 404 for a missing vault root.
   c. Validate `pagePath` **before any seam call** via existing `splitPagePath`: non-empty, no leading `/`, ends in `.md`, every `/`-separated segment non-empty and not `.` or `..`, last segment minus `.md` non-empty. A failure returns `NotFoundError{Message: "Page not found: " + pagePath}`.
   d. `page, err := s.pages.Page(ctx, vault.Name, pagePath)`. A `vaultapi.NotFoundError` (classify with `stderrors.As`) maps to `NotFoundError{Message: "Page not found: " + pagePath}` with no error log above `V(2)`. Any other error is wrapped with `errors.Wrap(ctx, err, "read page")` and is **not** a `NotFoundError` (the handler turns it into a 500).
   e. Render with the existing `newRenderer(vault.Name, pagePath, name, page)` and `renderer.Render(ctx, page.Content)` — pass the full raw source, frontmatter included. A render error is wrapped with `errors.Wrap(ctx, err, "render page")` and returned so the handler answers 500 with no partial body. The resolver maps a wikilink target to `PageURL(vault.Name, page.Links[target])`, and maps the requested page's own name to its own `PageURL`; a missing target is unresolved. The pages adapter returns `page.Content` for the requested page's own name and `page.Embeds[name]` otherwise. Do not special-case self-links or cycles; the renderer bounds embed expansion.
   f. `links, err := s.pages.Backlinks(ctx, vault.Name, pagePath)`; a backlink error is wrapped with `errors.Wrap(ctx, err, "read backlinks")` and fails the render. This is the only read the render performs beyond the page read: `Render` makes exactly one `Page` call and one `Backlinks` call, and never calls `markdown.Backlinks`, `os.ReadFile` or `filepath.WalkDir`.
   g. Build the document with `buildDocument(ctx, vault, pagePath, name, rendered, links)` returning `(string, error)`; a template execution error is wrapped with `errors.Wrap(ctx, err, "build document")` and returned so the handler answers 500 with no partial body.

4. **Document wrapper (DB8).** Use `html/template`. The document must carry `<!doctype html>`, `<html lang="en">`, `<head>` with `<meta charset="utf-8">`, `<title>` of the page name, `<link rel="stylesheet" href="/style.css">`, and a `<body>` containing a `<main class="page-view">` container, an "Open in Obsidian" anchor, the rendered body, and a `<section class="backlinks">` with one `<li>` per backlink (an empty list when there are none). Template data:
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
   - `ObsidianURL` **must** be `template.URL(board.ObsidianURL(vault.VaultName, pagePath))`. A plain `string` makes `html/template` refuse the `obsidian://` scheme and emit `#ZgotmplZ`; `template.URL` renders the hand-off link as `obsidian://open?vault=...&amp;file=...`.
   - `Body` is `template.HTML(rendered)` — only the renderer output is inserted as HTML.
   - Every other value (page name, backlink names and hrefs) is escaped by the template. Never splice the raw path, vault name or file content into the document.
   - Each backlink entry's `Name` is the basename of the backlink path with `.md` removed; its `URL` is `PageURL(vault.Name, link.Path)`. Skip an entry whose basename equals the requested page's name (a self-link is not a backlink).

5. **Tests in `pkg/pageview/pageview_test.go`** (`package pageview_test`; keep the single Ginkgo suite entry `TestPageView` in `pageview_suite_test.go`). Keep all existing specs passing, and make `fixtureSource` re-scan the fixture directory per call: `newFixtureSource` currently walks the directory once in the constructor and caches `bodies`/`byName`; change `Page` and `Backlinks` so a file written after construction is visible. Cover:
   - **AC1:** `service.Render(ctx, vaultName, "Alpha.md")` contains, verbatim, the string produced by `markdown.New(...).Render(ctx, alphaSource)` over the same resolver/pages mappings the service uses (map `target == "Alpha"` to its own `PageURL`; otherwise `page.Links[target]`; pages return `page.Content` for `Alpha` and `page.Embeds[name]` otherwise). The document contains `<table>`, the callout title `Important Title`, and does **not** contain the raw `| --- |`.
   - **AC3:** Alpha's document contains `href="/v/private-personal/page/Beta.md"`; Delta's document contains the text `Nope` and no anchor whose href is `/v/private-personal/page/Nope.md`. Wrap the fixture source in a recording `PageSource` and assert exactly one `Page` call and one `Backlinks` call per `Render`, with no second read of the same page; render twice through two freshly constructed services to prove nothing is cached between renders.
   - **AC4:** Gamma's document contains `Beta body text.`; a negative control that renders Gamma's source with `markdown.New()` (no `WithPages`) differs from the service output and omits `Beta body text.`.
   - **AC5:** In Alpha's document, the `<section class="backlinks">` section names `Links` (an anchor whose href is `/v/private-personal/page/Links.md`) and names no page that does not link to it; Beta's section names `Alpha` and `Gamma` and not `Delta`; Delta's `Render` returns no error and its backlinks section names no backlink for `Nope` (no anchor to `/v/private-personal/page/Nope.md`). Then write `Epsilon.md` linking `Alpha` after the fixture is built and assert Alpha's next `Render` lists `Epsilon` — a name-keyed table over the fixed fixture cannot satisfy this.
   - Document wrapper: `<!doctype html>`, `<meta charset="utf-8">`, `/style.css`, `<main class="page-view">`, `<section class="backlinks">`, and after `html.UnescapeString` the string `obsidian://open?vault=private-personal&file=Alpha.md`; the output contains no `#ZgotmplZ`.
   - Error mapping for `Render`: a `vaultapi.NotFoundError` from `Page` maps to `pageview.NotFoundError` whose message starts `Page not found: `; a generic `Page` error is wrapped and is **not** a `pageview.NotFoundError`; a `Backlinks` error fails `Render`; `Exists` keeps its current contract (`true` for an existing page, `(false, nil)` for a missing page, error for a generic failure or unknown vault).
   - Path validation before any read: a counting `PageSource` records **zero** `Page` and zero `Backlinks` calls for `""`, `"Alpha"`, `"24 Goals/"`, `"../../../../etc/passwd"` and `"../../../../etc/passwd.md"`, each returning a `pageview.NotFoundError`.
   - Missing vault root: with a `VaultsProvider` whose vault `Path` is a non-existent directory, `Render` returns a `pageview.NotFoundError` without calling the `PageSource`.
   - Failure modes: a page linking to itself (`[[Alpha]]`) renders as a normal link with no recursion; no size limit or truncation is added (a very large page is served whole); concurrent renders each call `Page` and `Backlinks` independently with no lock or shared cache.
   - Seam assertion: keep the spec that reads `pageview.go` with `os.ReadFile` and asserts it contains none of `filepath.WalkDir`, `os.ReadFile`, `markdown.Backlinks`, `indexTTL`.
   - Keep the existing `RenderBody`, hold, `PageURL`, cross-folder, no-frontmatter and quoted/unquoted frontmatter specs.

6. **CHANGELOG.** Add one bullet under the existing `## Unreleased` heading in `CHANGELOG.md` describing the server-rendered page document: rendered in-process with the released `github.com/bborbe/vault-markdown` renderer, wrapped in a document with the stylesheet and Obsidian hand-off, with wikilinks, embeds and a backlinks section from the vault service; every render reads fresh and caches nothing.

7. **Self-check before finishing.** Re-run the verification below and confirm it passes; walk each numbered requirement and AC1, AC3, AC4, AC5 against the change.

</requirements>

<constraints>

- `github.com/bborbe/vault-markdown` stays pinned at its released tag in `go.mod` (`v0.1.2`; the spec's AC1 text names `v0.1.0` — see the open question). Its public API is `New(opts ...Option) Renderer`, `WithResolver(Resolver) Option`, `WithPages(Pages) Option`, `Renderer.Render(ctx, src) (string, error)` and `Backlinks(pages map[string]string, target string) []string`. There is **no** package-level `Render`. No renderer change; the library is consumed as-is.
- No caching of rendered pages or page bodies. Every render reads fresh, so an edit is visible on the next request.
- No editing, no write verbs, no mutations of any kind. This package only reads.
- No new configuration key. The vault set is the one already configured.
- No standalone viewer binary and no new process.
- No change to the card link builder, the board's list responses, or any existing route. The existing JSON page-content response and its hold badge continue to work unchanged.
- No change to vault-cli and no vault-cli version bump.
- No styling work beyond what the existing static stylesheet already provides for a rendered document.
- `make precommit` must stay green; the e2e lane (`make e2e`) is not part of this spec.
- Go error wrapping follows the repo's `github.com/bborbe/errors` convention; no `fmt.Errorf`.
- Do not modify `Makefile` or `.github/workflows/ci.yml`; they already export `GOPRIVATE` and are landed directly on the branch, not by a prompt.
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.

</constraints>

<verification>

Run from the repo root; each must exit 0:

```bash
ROOTDIR=/workspace make precommit
GOPRIVATE=github.com/bborbe/vault-markdown go test ./... -run 'Page|Open' -count=1
test "$(grep -c 'github.com/bborbe/vault-markdown v0.1.2' go.mod)" = "1"
! grep -qE 'filepath\.WalkDir|os\.ReadFile|markdown\.Backlinks' pkg/pageview/pageview.go
```

`make precommit` — format, vet and `go test -race ./...` plus the frontend checks must pass. If `make` fails with a VCS-stamping error because `.dark-factory.yaml` sets `hideGit: true`, run `GOFLAGS=-buildvcs=false ROOTDIR=/workspace make precommit`. The direct `go test` needs the `GOPRIVATE` prefix because the environment does not inherit the `Makefile` export. The `grep -c` asserts exactly one pin line; the `! grep` asserts no direct file read or local backlink scan was introduced into the service.

</verification>
