---
status: completed
spec: [040-page-view]
summary: Added page-view contract specs covering renderer-verbatim output, zero-read seam validation, embed negative control, live backlinks, exact Obsidian hand-off and the frontend page view, plus a CHANGELOG entry.
execution_id: 8cf4a587-6352-51bc-962a-e14a1a8190ab-exec-186-spec-040-page-service
dark-factory-version: dev
created: "2026-12-22T12:20:00Z"
queued: "2026-12-22T11:44:25Z"
started: "2026-12-22T11:44:29Z"
completed: "2026-12-22T11:51:22Z"
branch: test/spec-040-order-v2run1d
task: 8cf4a587-6352-51bc-962a-e14a1a8190ab
---

# Harden the page-rendering service and pin the vault-markdown render contract

<summary>
- The page-rendering service is proved to return the released vault-markdown renderer's HTML verbatim
- Tables and callouts render as HTML elements, not raw markdown
- Wikilinks to existing pages become in-app links; a missing target stays plain text
- Embeds are inlined only when the pages adapter is supplied, proved by a negative control
- Backlinks list exactly the linking pages, including a page created after the service was built
- Invalid vaults and paths cost zero page-service reads
- The Obsidian hand-off URL and backlinks render in the page view
- No caching, no new configuration and no change to the renderer pin
</summary>

<objective>
Prove and, where a test exposes a gap, fix `pkg/pageview` so `RenderBody` returns the released `github.com/bborbe/vault-markdown` renderer's output over the `PageSource` seam, with resolver-driven wikilinks, embed inlining and current backlinks. This is the foundation prompt: the route prompts build on the `Service` interface this package exposes.
</objective>

<context>
Read these before changing anything:

- `pkg/pageview/pageview.go` — `PageSource`, `NotFoundError`, `Service`, `PageURL`, `NewService`, `NewServiceWithHolds`, `RenderBody`, `Exists`, `newRenderer`, `splitPagePath`.
- `pkg/pageview/pageview_test.go` — fixture vault, `fixtureVaults`, `fixtureSource`, `newFixture`, `newService`, existing Ginkgo specs.
- `pkg/pageview/pageview_seam_test.go` — `recordingSource` and the seam specs.
- `pkg/pageview/pageview_suite_test.go` — `TestPageView` suite entry point.
- `pkg/vaultapi/client.go` — `Page` (`Vault`, `Path`, `Name`, `Content`, `Links map[string]string`, `Embeds map[string]string`), `Backlink` (`Path`, `Name`), `NotFoundError{Message string}`.
- `pkg/api/api.go` — `PageResponse` (`Title`, `Body`, `ObsidianURL`, `Backlinks []PageBacklink`, `Hold`) and `PageBacklink` (`Name`, `URL`).
- `pkg/board/board.go` — `Vault` (`Name`, `VaultName`, `Path`) and `VaultsProvider`.
- `pkg/board/helpers.go` — `ObsidianURL(vaultName, filePath string) string`.
- `docs/page-index.md` — the spec's cited page-index contract (see open questions below).
- `frontend/index.html`, `frontend/src/PageView.tsx`, `frontend/src/PageView.test.tsx` — the document wrapper and page view that consume `PageResponse`.
- Coding guides (in-container paths): `/home/node/.claude/plugins/marketplaces/coding/docs/go-testing-guide.md` (Ginkgo v2/Gomega, `DescribeTable`/`Entry`, no stdlib table tests), `/home/node/.claude/plugins/marketplaces/coding/docs/go-error-wrapping-guide.md` (`github.com/bborbe/errors`, no `fmt.Errorf`).

Open questions for the reviewer (spec vs current repository):

<!-- OPEN QUESTION: Spec AC1 and Constraints pin github.com/bborbe/vault-markdown at v0.1.0, but go.mod already pins v0.1.2 (bumped for frontmatter wikilink rendering). These prompts keep v0.1.2 and do not downgrade; confirm AC1's pin text should be updated. -->
<!-- OPEN QUESTION: Spec assumes pkg/pageindex with ListPages/ReadPage. That package no longer exists in this tree: page reads go through vault-api via PageSource (Page + Backlinks). AC3's "one ListPages and one ReadPage per page" is adapted to "one Page and one Backlinks per render, zero for invalid input". Confirm. -->
<!-- OPEN QUESTION: Spec DB8/AC2 describe GET /v/{vault}/page/{path} returning a server-rendered HTML document. This tree serves the React SPA shell there and renders the body from GET /api/pages/{vault}/{path} (React PageView). These prompts keep the SPA architecture; confirm. -->
<!-- OPEN QUESTION: Spec says a body-level script tag "appears as text"; the pinned renderer drops raw HTML and records a raw-HTML-omitted marker. These prompts assert no executable script element rather than requiring escaped script text. -->
</context>

<requirements>
1. Keep the exported API and signatures unchanged:
   ```go
   type PageSource interface {
       Page(ctx context.Context, vaultName string, pagePath string) (*vaultapi.Page, error)
       Backlinks(ctx context.Context, vaultName string, pagePath string) ([]vaultapi.Backlink, error)
   }

   type NotFoundError struct{ Message string }

   func (e NotFoundError) Error() string { return e.Message }

   type Service interface {
       RenderBody(ctx context.Context, vaultName string, pagePath string) (api.PageResponse, error)
       Exists(ctx context.Context, vaultName string, pagePath string) (bool, error)
   }

   func PageURL(vaultName, pagePath string) string
   func NewService(vaults board.VaultsProvider, pages PageSource) Service
   func NewServiceWithHolds(vaults board.VaultsProvider, pages PageSource, holds openable.Lookup) Service
   ```
   Do not add caching, a new config key, or a dependency change. Keep `go.mod`'s `github.com/bborbe/vault-markdown v0.1.2` line unchanged.

2. Add an AC1 renderer-identity spec to `pkg/pageview/pageview_test.go` (Ginkgo `It` inside the existing `Describe("Page view", ...)` or a new `Describe`):
   - Build the fixture with `newFixture(GinkgoT())` and the real service with `newService(GinkgoT(), dir)`.
   - Compute the expected HTML independently through the library:
     ```go
     renderer := markdown.New(
         markdown.WithResolver(markdown.ResolverFunc(func(target string) (string, bool) {
             switch target {
             case "Alpha":
                 return pageview.PageURL(vaultName, "Alpha.md"), true
             case "Beta":
                 return pageview.PageURL(vaultName, "Beta.md"), true
             }
             return "", false
         })),
         markdown.WithPages(markdown.PagesFunc(func(name string) (string, bool) {
             switch name {
             case "Alpha":
                 return fixtureAlpha, true
             case "Beta":
                 return "---\ntitle: Beta\n---\n\n# Beta\n\nBeta body text.\n", true
             }
             return "", false
         })),
     )
     want, err := renderer.Render(context.Background(), fixtureAlpha)
     Expect(err).NotTo(HaveOccurred())
     got, err := service.RenderBody(context.Background(), vaultName, "Alpha.md")
     Expect(err).NotTo(HaveOccurred())
     Expect(got.Body).To(ContainSubstring(want))
     Expect(got.Body).To(ContainSubstring("<table>"))
     Expect(got.Body).NotTo(ContainSubstring("| --- |"))
     ```
   The assertion is `ContainSubstring(want)`: the renderer's output must appear verbatim. A service that echoes raw markdown fails.

3. Extend the seam specs in `pkg/pageview/pageview_seam_test.go` (Ginkgo) for AC3:
   - Keep the existing spec that a render performs exactly one `Page` and one `Backlinks` call on two freshly constructed services, in that order.
   - Add a spec that an invalid vault or path makes zero `Page` and zero `Backlinks` calls. For each case `{vault: vaultName, path: "../../../../etc/passwd"}`, `{vault: vaultName, path: ""}`, `{vault: vaultName, path: "24 Goals/"}`, `{vault: vaultName, path: "Alpha"}` (no `.md`), and `{vault: "nonexistent", path: "Alpha.md"}`: `RenderBody` returns an error classified by `var nf pageview.NotFoundError; Expect(stderrors.As(err, &nf)).To(BeTrue())`, and `source.calls` stays empty. Also assert `Exists` returns an error classified as `pageview.NotFoundError` for the invalid-path and unknown-vault cases with zero calls.
   - Do not change the existing source assertion that forbids `filepath.WalkDir`, `os.ReadFile`, `markdown.Backlinks` and `indexTTL` in `pageview.go`.

4. Add an AC4 embed negative-control spec to `pkg/pageview/pageview_test.go`:
   - Render `Gamma.md` through the service; assert the body contains `"Beta body text."`.
   - Render the same `Gamma.md` source (`"---\ntitle: Gamma\n---\n\n# Gamma\n\n![[Beta]]\n"`) directly with `markdown.New(markdown.WithResolver(...))` **without** `markdown.WithPages`; assert that output does not contain `"Beta body text."` and differs from the service body.
   - Do not weaken the assertion: a renderer that ignores `WithPages` must fail this spec.

5. Add AC5 backlinks specs to `pkg/pageview/pageview_test.go`:
   - `Alpha.md` backlinks contain exactly the name `Links` (`Expect(names).To(ConsistOf("Links"))`).
   - `Beta.md` backlinks contain exactly `Alpha` and `Gamma` and not `Delta`.
   - `Delta.md` renders without error and has an empty backlinks slice.
   - Dynamic fixture: add a `liveFixtureSource` type in `pkg/pageview/pageview_test.go` whose `Page` and `Backlinks` read the fixture directory on **every** call (walking `dir` each call to build the links/embeds maps and the backlink map keyed by vault-relative path, using `markdown.Backlinks` for the inbound set, exactly as `fixtureSource` does at construction time). Build a service over it, write `Epsilon.md` containing `[[Alpha]]` into the fixture directory **after** the service is constructed, then call `RenderBody(ctx, vaultName, "Alpha.md")` again and assert the backlinks contain both `Links` and `Epsilon`. A fixed name-keyed table built once cannot pass this spec.

6. Add an AC1/DB8 hand-off spec to `pkg/pageview/pageview_test.go`: for `Alpha.md`, assert `got.ObsidianURL` equals `"obsidian://open?vault=private-personal&file=Alpha.md"`.

7. Add a frontend wrapper spec to `frontend/src/PageView.test.tsx` (Vitest/Testing Library) proving DB8's consumer renders the hand-off and backlinks: mock a `PageResponse` with `obsidian_url: "obsidian://open?vault=private-personal&file=Alpha.md"` and `backlinks: [{name: "Links", url: "/v/private-personal/page/Links.md"}]`; render `<PageView vault="private-personal" path="Alpha.md" />`; assert `.obsidian-link` has that `href`, `.page-view` exists, and `.backlinks` contains a link with text `Links` and `href="/v/private-personal/page/Links.md"`. Do not change `PageView.tsx` or styling.

8. Error mapping stays covered: keep the existing specs for `vaultapi.NotFoundError` mapping to `pageview.NotFoundError`, a generic `Page` error being wrapped and not a `NotFoundError`, a `Backlinks` error failing `RenderBody`, and `Exists` returning `(false, nil)` for a missing page. If a spec reveals a defect in `pageview.go`, fix it with `github.com/bborbe/errors` wrapping; do not change behavior otherwise.

9. Self-check before finishing: run the verification below and confirm every command exits 0; walk each numbered requirement and the spec's AC1, AC3, AC4, AC5 and DB8 against the change.
</requirements>

<constraints>
- `github.com/bborbe/vault-markdown` stays pinned at `v0.1.2` in `go.mod`; no dependency bump, no downgrade, no renderer change.
- `pkg/pageview` reads only through the `PageSource` seam; no direct file reads, no `filepath.WalkDir`, no `markdown.Backlinks` call in `pageview.go` (test fakes may use `markdown.Backlinks`).
- No caching of rendered pages or page bodies; every `RenderBody` calls `Page` and `Backlinks` once.
- No new configuration key; the vault set is the one already configured.
- Read-only: no write verbs and no mutations.
- Do not change existing exported signatures in `pkg/pageview`; no new dependency.
- Go error wrapping follows the repo's `github.com/bborbe/errors` convention; no `fmt.Errorf`.
- Do not modify `Makefile` or `.github/workflows/`; they already export `GOPRIVATE`.
- Do not modify `e2e/`; the e2e lane belongs to the spec's verification ladder.
- Existing tests must still pass.
- Do NOT commit — dark-factory handles git.
</constraints>

<verification>
Run from the repo root; each must exit 0:
```bash
export PATH=/usr/local/go/bin:$PATH
export GOPRIVATE=github.com/bborbe/vault-markdown
make precommit
go test ./pkg/pageview/ -count=1
go test ./... -run 'Page|Open' -count=1
```
</verification>
