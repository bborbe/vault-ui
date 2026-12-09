---
status: completed
spec: [040-page-view]
summary: Verified the existing pkg/pageview service against spec 040's contract and extended its Ginkgo suite to cover AC1/AC4/AC5/AC7/AC8 with a re-reading fixture PageSource, and added a CHANGELOG Unreleased entry.
execution_id: d0d5af94-1f5f-40b8-85ed-1f86fa265c9b-exec-207-spec-040-page-service
dark-factory-version: dev
created: "2026-12-09T06:10:00Z"
queued: "2026-12-09T05:00:44Z"
started: "2026-12-09T05:00:49Z"
completed: "2026-12-09T05:12:15Z"
branch: test/spec-040-order-run2
task: d0d5af94-1f5f-40b8-85ed-1f86fa265c9b
---

# Render a vault page in-process with the released vault-markdown library

<summary>

- A vault page is rendered to HTML inside vault-ui instead of handing off to Obsidian
- Tables become real table elements and callouts become callout elements
- Embeds are inlined into the page that contains them
- A wikilink to a page that exists becomes a link back into the in-app page route
- A wikilink to a page that does not exist stays as plain text and the page still loads
- A backlinks section lists the pages that link to the one being viewed
- Every page read is on demand and nothing is cached, so an edit shows on the next request
- The released renderer is consumed as-is; the page is never parsed by hand
- Unknown vaults, missing pages and paths that try to escape the vault are refused as not-found

</summary>

<objective>

Build the in-process page-rendering service so a vault page can be read inside vault-ui without launching Obsidian, reusing the released `github.com/bborbe/vault-markdown` renderer and the vault service's on-demand page read. This is the integration only: the renderer itself is consumed at its released tag, unchanged. It covers the spec's Desired Behavior 1-5 and 8 and Acceptance Criteria AC1, AC3, AC4, AC5 (and the service half of AC7/AC8).

</objective>

<context>

There is no `CLAUDE.md` in this repo — the Go binary is the live service. The build/deploy truth is `docs/go-cutover.md` and `docs/launchd-service.md`.

<!-- RECONCILIATION (spec vs current master) — REVIEW AT AUDIT:
     The approved spec was rebuilt from an older revision and its body is stale
     in four places. This prompt targets the CURRENT master architecture:
       1. pkg/pageindex NO LONGER EXISTS (deleted in commit bf58dfd, replaced by
          the vault-api service). The on-demand page read seam is now
          pkg/vaultapi. AC3's "one ListPages + one ReadPage per folder" maps to
          exactly one Page call plus one Backlinks call per render.
       2. go.mod pins github.com/bborbe/vault-markdown v0.1.2, not v0.1.0.
       3. pkg/board exposes the EXPORTED board.ObsidianURL; the spec's
          unexported obsidianURL at helpers.go:136 no longer matches.
       4. The rendered body is served as JSON by GET /api/pages/{vault}/{path}
          and rendered by the React page view; GET /v/{vault}/page/{path}
          serves the SPA shell. Prompt 1 builds only the service.
     If this package already exists on the branch (it does on master), treat the
     requirements below as the contract to verify and adjust — do not overwrite
     working code blindly.
-->

Read these before writing anything:

- `pkg/pageview/pageview.go` — the existing service: `PageSource`, `Service`, `NotFoundError`, `PageURL`, `NewService`, `NewServiceWithHolds`, `RenderBody`, `Exists`, `splitPagePath`, `newRenderer`, `holdFor`, `sanitizedHold`. It is the target shape.
- `pkg/vaultapi/client.go` — the read seam. Verified signatures:
  ```go
  Page(ctx context.Context, vaultName string, pagePath string) (*Page, error)
  Backlinks(ctx context.Context, vaultName string, pagePath string) ([]Backlink, error)

  type Page struct {
      Vault   string            `json:"vault"`
      Path    string            `json:"path"`
      Name    string            `json:"name"`
      Content string            `json:"content"`
      Links   map[string]string `json:"links"`   // wikilink target -> vault-relative path
      Embeds  map[string]string `json:"embeds"`  // embed name -> body
  }
  type Backlink struct {
      Path string `json:"path"`
      Name string `json:"name"`
  }
  type NotFoundError struct{ Message string } // returned as a VALUE; classify with stderrors.As
  ```
- `pkg/api/api.go` — `api.PageResponse{Title, Body, ObsidianURL string; Backlinks []PageBacklink; Hold *HoldResponse}` and `api.PageBacklink{Name, URL string}` (verified).
- `pkg/board/board.go` — `board.Vault{Name, VaultName, Path, TasksFolder, GoalsFolder, TopicsFolder, ...}` and `board.VaultsProvider` (`Vaults(ctx) ([]Vault, error)`).
- `pkg/board/helpers.go` — `board.ObsidianURL(vaultName, filePath string) string` (exported wrapper over `obsidianURL`).
- `pkg/openable/holds.go` — `openable.Lookup` with `Hold(vault, kind, name string) *api.HoldResponse` (verified); used only to preserve the existing hold badge.
- `pkg/pageview/pageview_suite_test.go`, `pkg/pageview/pageview_test.go`, `pkg/pageview/pageview_seam_test.go` — the Ginkgo suite and fixture/recording doubles to extend.
- Coding-plugin guides in the container: `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md` (Ginkgo v2 / Gomega, external `pageview_test` package) and `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md` (`github.com/bborbe/errors`; no `fmt.Errorf`).

The released renderer's API (`github.com/bborbe/vault-markdown` v0.1.2), verified from the module cache:

```go
func New(opts ...Option) Renderer
func WithResolver(r Resolver) Option
func WithPages(p Pages) Option
type Resolver interface { Resolve(target string) (string, bool) }
type ResolverFunc func(target string) (string, bool)   // adapts a func to Resolver
type Pages interface { Page(name string) (string, bool) }
type PagesFunc func(name string) (string, bool)         // adapts a func to Pages
type Renderer interface { Render(ctx context.Context, source string) (string, error) }
func Backlinks(pages map[string]string, target string) []string
```

Behavior of that library, verified from its source: a resolved wikilink renders an anchor; a missing target renders as text with no page link; a line holding only `![[page]]` is replaced by that page's body and is dropped when `WithPages` is omitted; a `> [!type] Title` blockquote renders a callout element carrying the title; raw HTML in the body is dropped by goldmark's safe default (rendered as `<!-- raw HTML omitted -->`), so a body-level `<script>` is never executable.

</context>

<requirements>

1. **Pin the dependency at the version already in `go.mod`.** `go.mod` must contain exactly one line matching `github.com/bborbe/vault-markdown v0.1.2`. If the module is missing, run `GOPRIVATE=github.com/bborbe/vault-markdown go get github.com/bborbe/vault-markdown@v0.1.2` then `GOPRIVATE=github.com/bborbe/vault-markdown go mod tidy`. Do not edit `Makefile` or `.github/workflows/ci.yml`; they already export `GOPRIVATE` and are landed directly on the branch.

2. **Create package `pkg/pageview`** (file `pkg/pageview/pageview.go`) with the read seam and the typed 404:
   ```go
   // PageSource is the vault-service read seam. vaultapi.Client satisfies it.
   type PageSource interface {
       Page(ctx context.Context, vaultName string, pagePath string) (*vaultapi.Page, error)
       Backlinks(ctx context.Context, vaultName string, pagePath string) ([]vaultapi.Backlink, error)
   }

   // NotFoundError reports a vault, path or page the route cannot serve as a 404.
   type NotFoundError struct{ Message string }
   func (e NotFoundError) Error() string { return e.Message }
   ```
   Return `NotFoundError` as a **value**, not a pointer, so handlers classify it with `var nf pageview.NotFoundError; stderrors.As(err, &nf)`.

3. **Add the URL helper** shared by the resolver and the `/open` redirect so the two cannot drift:
   ```go
   // PageURL returns /v/{vault}/page/{path} with each path segment escaped and
   // the slashes between segments preserved.
   func PageURL(vaultName, pagePath string) string
   ```
   Split on `/`, `url.PathEscape` each segment, join with `/`. `PageURL("private-personal", "Beta.md")` is `/v/private-personal/page/Beta.md`; `PageURL("private-personal", "24 Goals/Some Goal.md")` is `/v/private-personal/page/24%20Goals/Some%20Goal.md`.

4. **Add the service** (verified signatures):
   ```go
   type Service interface {
       RenderBody(ctx context.Context, vaultName string, pagePath string) (api.PageResponse, error)
       Exists(ctx context.Context, vaultName string, pagePath string) (bool, error)
   }
   func NewService(vaults board.VaultsProvider, pages PageSource) Service
   ```

5. **`resolveVault`.** Iterate `Vaults(ctx)`; match when `strings.EqualFold(vault.Name, vaultName)` OR `strings.EqualFold(vault.VaultName, vaultName)` (the board's Obsidian deep links carry the display name `VaultName`, the config key is `Name`; both must resolve). No match returns `NotFoundError{Message: "Unknown vault: " + vaultName}`. A `Vaults` error is wrapped with `errors.Wrap(ctx, err, "load vaults")`.

6. **`splitPagePath` pre-read guard** — this is the only path check and must run before any `Page`/`Backlinks` call. Reject with `NotFoundError` when: `pagePath == ""`, it starts with `/`, it does not end in `.md`, or any `/`-separated segment is empty, `.` or `..`. Return `(dir, name, nil)` where `dir` is everything before the last `/` (`""` at the root) and `name` is the last segment minus `.md`.

7. **`RenderBody` sequence** (keep the read counts exact — one `Page`, one `Backlinks`):
   a. `resolveVault`.
   b. `splitPagePath`.
   c. `readPage(ctx, vault, pagePath)` — calls `s.pages.Page(ctx, vault.Name, pagePath)`; a `vaultapi.NotFoundError` (via `stderrors.As`) becomes `NotFoundError{Message: "Page not found: " + pagePath}`; any other error is wrapped with `errors.Wrap(ctx, err, "read page")` and is not a `NotFoundError`.
   d. Render: `newRenderer(vault.Name, pagePath, name, page).Render(ctx, page.Content)`; a render error is wrapped with `errors.Wrap(ctx, err, "render page")`.
   e. `s.pages.Backlinks(ctx, vault.Name, pagePath)`; wrap a failure with `errors.Wrap(ctx, err, "read backlinks")`.
   f. Map each `vaultapi.Backlink` to `api.PageBacklink{Name: strings.TrimSuffix(path.Base(link.Path), ".md"), URL: PageURL(vault.Name, link.Path)}`, skipping an entry whose trimmed name equals the page's own name. The slice must be non-nil (`make([]api.PageBacklink, 0, len(links))`).
   g. Return `api.PageResponse{Title: name, Body: rendered, ObsidianURL: board.ObsidianURL(vault.VaultName, pagePath), Backlinks: backlinks}` (plus `Hold` — see requirement 9).

8. **`newRenderer`** builds the renderer over the page's own link/embed maps (verified API):
   ```go
   markdown.New(
       markdown.WithResolver(markdown.ResolverFunc(func(target string) (string, bool) {
           if target == pageName {
               return PageURL(vaultName, pagePath), true
           }
           rel, ok := page.Links[target]
           if !ok {
               return "", false
           }
           return PageURL(vaultName, rel), true
       })),
       markdown.WithPages(markdown.PagesFunc(func(name string) (string, bool) {
           if name == pageName {
               return page.Content, true
           }
           body, ok := page.Embeds[name]
           return body, ok
       })),
   )
   ```
   Do not call `markdown.Backlinks` here: backlinks come from the vault service in step 7e.

9. **Preserve the existing hold badge (no regression).** The page view already carries claude-wrapper's hold badge: `NewServiceWithHolds(vaults, pages, holds openable.Lookup)`, `holdFor` (kind from `vault.TasksFolder`/`GoalsFolder`/`TopicsFolder`), and `sanitizedHold` (drops `Hold.PRURL` unless it parses to an `http`/`https` URL). Keep these unchanged; `NewService` delegates to `NewServiceWithHolds(vaults, pages, nil)`. Do not remove or weaken them.

10. **`Exists`** resolves the vault, runs `splitPagePath`, then calls `readPage` once. A `NotFoundError` from `readPage` returns `(false, nil)`; success returns `(true, nil)`; any other error returns `(false, err)`.

11. **Tests** — Ginkgo suite `TestPageView` in `pkg/pageview/pageview_suite_test.go`, specs in `pkg/pageview/pageview_test.go`, external package `pageview_test`. Build the fixture vault from the spec's fixture note: `Alpha.md` (a pipe table, a callout with a title, a `[[Beta]]` link), `Beta.md` (plain text), `Gamma.md` (an `![[Beta]]` embed), `Delta.md` (a `[[Nope]]` link to a missing page), `Links.md` (a `[[Alpha]]` link), `Echo.md` (a body-level raw `<script>`). Use a `PageSource` double that reads the fixture dir **on every call** and returns `vaultapi.Page{Content, Links, Embeds}` (links = name→vault-relative path, embeds = name→body) and computes `Backlinks` from the current files. Cover:
    - **AC1:** `RenderBody(...).Body` contains, verbatim, the string from `markdown.New(markdown.WithResolver(<same mapping>), markdown.WithPages(<same mapping>)).Render(ctx, alphaSource)`; the body contains `<table>` and does not contain the raw `| --- |`.
    - **AC3:** Alpha's body contains `href="/v/private-personal/page/Beta.md"`; Delta's body contains the text `Nope` but no anchor whose href is `/v/private-personal/page/Nope.md`. Wrap the seam in a recording double (`pkg/pageview/pageview_seam_test.go` already has `recordingSource`) and assert exactly one `Page` and one `Backlinks` call per `RenderBody`, including a second cold service.
    - **AC4:** Gamma's body contains Beta's body text; a negative control that renders Gamma's source with `markdown.New(...)` **without** `WithPages` omits Beta's body, so the two differ.
    - **AC5:** Alpha's backlinks name `Links` and no page that does not link to it; Beta's name `Alpha` and `Gamma` and not `Delta`; Delta returns no backlink for `Nope` and still succeeds; after writing `Epsilon.md` linking Alpha, Alpha's next `RenderBody` names `Epsilon`.
    - **AC7 (service half):** unknown vault, empty path, non-`.md` path, `../../../../etc/passwd`, and a folder path all return `NotFoundError`, and the traversal / non-`.md` / empty cases perform **zero** `Page`/`Backlinks` calls (assert with the recording double).
    - **AC8:** Echo's rendered body contains neither `<script>alert(1)</script>` nor `alert(1)`, and contains `<!-- raw HTML omitted -->` (goldmark's safe default drops raw HTML).
    - A generic `Page` error (a stub `PageSource`) propagates as a non-`NotFoundError`.

12. **Self-check.** Run the verification block below and walk each numbered requirement against the change.

</requirements>

<constraints>

- `github.com/bborbe/vault-markdown` is consumed at its released tag as-is (currently `v0.1.2`); there is no package-level `Render`, rendering goes through `markdown.New(...).Render`.
- The page read is the vault service's on-demand read; nothing is cached — every `RenderBody` makes exactly one `Page` and one `Backlinks` call, so an edit is visible on the next request.
- No new configuration key. The vault set is the one already configured.
- No renderer change; the library is the contract.
- Read-only: this package only reads. No write verbs, no mutations.
- Go error wrapping follows the repo's `github.com/bborbe/errors` convention; no `fmt.Errorf`.
- Do not remove or weaken existing page-view behavior (including the hold badge from `NewServiceWithHolds`/`openable.Lookup`).
- Do not edit `Makefile` or `.github/workflows/ci.yml`.
- No frontend change in this prompt; the React page view consumes the JSON this service produces.
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.

</constraints>

<verification>

```bash
make precommit
go test ./... -run 'Page|Open'
# The spec expected v0.1.0; current master pins v0.1.2. Assert the real pin:
grep -n 'github.com/bborbe/vault-markdown v0.1.2' go.mod
```

`make precommit` — format, vet and `go test -race ./...` must pass. The focused `go test` selects the Ginkgo `TestPageView` suite and every `TestPage…`/`TestOpen…` case.

</verification>
