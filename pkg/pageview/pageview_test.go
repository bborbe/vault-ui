// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package pageview_test

import (
	"context"
	stderrors "errors"
	"html"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	markdown "github.com/bborbe/vault-markdown"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/board"
	"github.com/bborbe/vault-ui/pkg/pageview"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

const vaultName = "private-personal"

const fixtureAlpha = `---
title: Alpha
---

# Alpha

| Name | Value |
| --- | --- |
| one | 1 |

> [!note] Important Title
> The callout body.

See [[Beta]].
`

type fixtureVaults struct{ dir string }

func (v fixtureVaults) Vaults(context.Context) ([]board.Vault, error) {
	return []board.Vault{{
		Name:      vaultName,
		VaultName: vaultName,
		Path:      v.dir,
	}}, nil
}

// displayNameVaults separates the config key (Name) from the display name
// (VaultName), which is what a real vault config produces and what the board's
// Obsidian deep links carry.
type displayNameVaults struct{ dir string }

func (v displayNameVaults) Vaults(context.Context) ([]board.Vault, error) {
	return []board.Vault{{
		Name:      "fixture",
		VaultName: "Fixture",
		Path:      v.dir,
	}}, nil
}

// testHelper is the slice of testing.TB GinkgoT implements.
type testHelper interface {
	Helper()
	TempDir() string
	Fatalf(format string, args ...any)
}

// fixtureSource is a PageSource over a fixture vault on disk. It stands in for
// the vault service: a Page read answers the body plus the link and embed maps
// the renderer needs, and a Backlinks read answers the inbound set computed over
// the whole fixture vault. Both reads re-scan the directory so a page written
// after construction is visible.
type fixtureSource struct {
	dir string
}

// newFixtureSource returns a source over dir. The directory is scanned on every
// read, not once here, so a file written later is seen.
func newFixtureSource(tb testHelper, dir string) *fixtureSource {
	tb.Helper()
	return &fixtureSource{dir: dir}
}

func (f *fixtureSource) scan() (map[string]string, map[string]string, error) {
	bodies := map[string]string{}
	byName := map[string]string{}
	err := filepath.WalkDir(f.dir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".md") {
			return nil
		}
		rel, relErr := filepath.Rel(f.dir, p)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		raw, readErr := os.ReadFile(p)
		if readErr != nil {
			return readErr
		}
		bodies[rel] = string(raw)
		byName[strings.TrimSuffix(d.Name(), ".md")] = rel
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return bodies, byName, nil
}

func (f *fixtureSource) Page(_ context.Context, _ string, pagePath string) (*vaultapi.Page, error) {
	bodies, byName, err := f.scan()
	if err != nil {
		return nil, err
	}
	body, ok := bodies[pagePath]
	if !ok {
		return nil, vaultapi.NotFoundError{Message: "page not found: " + pagePath}
	}
	links := make(map[string]string, len(byName))
	embeds := make(map[string]string, len(byName))
	for name, rel := range byName {
		links[name] = rel
		embeds[name] = bodies[rel]
	}
	return &vaultapi.Page{
		Vault:   vaultName,
		Path:    pagePath,
		Name:    strings.TrimSuffix(path.Base(pagePath), ".md"),
		Content: body,
		Links:   links,
		Embeds:  embeds,
	}, nil
}

func (f *fixtureSource) Backlinks(
	_ context.Context,
	_ string,
	pagePath string,
) ([]vaultapi.Backlink, error) {
	bodies, _, err := f.scan()
	if err != nil {
		return nil, err
	}
	if _, ok := bodies[pagePath]; !ok {
		return nil, vaultapi.NotFoundError{Message: "page not found: " + pagePath}
	}
	name := strings.TrimSuffix(path.Base(pagePath), ".md")
	rels := markdown.Backlinks(bodies, name)
	out := make([]vaultapi.Backlink, 0, len(rels))
	for _, rel := range rels {
		out = append(out, vaultapi.Backlink{
			Path: rel,
			Name: strings.TrimSuffix(path.Base(rel), ".md"),
		})
	}
	return out, nil
}

// newFixture writes the shared fixture vault and returns its directory.
func newFixture(tb testHelper) string {
	tb.Helper()
	dir := tb.TempDir()
	files := map[string]string{
		"Alpha.md": fixtureAlpha,
		"Beta.md":  "---\ntitle: Beta\n---\n\n# Beta\n\nBeta body text.\n",
		"Gamma.md": "---\ntitle: Gamma\n---\n\n# Gamma\n\n![[Beta]]\n",
		"Delta.md": "---\ntitle: Delta\n---\n\n# Delta\n\n[[Nope]]\n",
		"Links.md": "---\ntitle: Links\n---\n\n# Links\n\n[[Alpha]]\n",
		"Echo.md":  "---\ntitle: Echo\n---\n\n# Echo\n\n<script>alert(1)</script>\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			tb.Fatalf("write fixture %s: %v", name, err)
		}
	}
	return dir
}

// newService builds the real service over a fixture PageSource.
func newService(tb testHelper, dir string) pageview.Service {
	tb.Helper()
	return pageview.NewService(fixtureVaults{dir: dir}, newFixtureSource(tb, dir))
}

// errorSource fails every page read with a generic (non-not-found) error.
type errorSource struct{ err error }

func (e errorSource) Page(context.Context, string, string) (*vaultapi.Page, error) {
	return nil, e.err
}

func (e errorSource) Backlinks(context.Context, string, string) ([]vaultapi.Backlink, error) {
	return nil, e.err
}

// backlinkErrorSource serves a page but fails the backlink read.
type backlinkErrorSource struct {
	page *vaultapi.Page
	err  error
}

func (b backlinkErrorSource) Page(context.Context, string, string) (*vaultapi.Page, error) {
	return b.page, nil
}

func (b backlinkErrorSource) Backlinks(context.Context, string, string) ([]vaultapi.Backlink, error) {
	return nil, b.err
}

// newFolderFixture writes a fixture vault whose pages live in separate folders,
// so cross-folder resolution and backlinks are exercised without a browser.
func newFolderFixture(tb testHelper) string {
	tb.Helper()
	dir := tb.TempDir()
	files := map[string]string{
		filepath.Join("24 Goals", "Cross Folder Goal.md"):   "---\npage_type: goal\n---\n\n# Goal\n\nSee [[Cross Folder Task]].\n",
		filepath.Join("25 Tasks", "Cross Folder Task.md"):   "---\npage_type: task\n---\n\n# Task\n\nTask body marker.\n",
		filepath.Join("50 Knowledge Base", "Plain Page.md"): "# Plain Page\n\nNo frontmatter body marker.\n",
	}
	for rel, content := range files {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			tb.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			tb.Fatalf("write %s: %v", rel, err)
		}
	}
	return dir
}

var _ = Describe("Page view", func() {
	// The card and obsidian:// links both carry the display name, so the
	// resolver must accept it as well as the config key, in any case.
	DescribeTable("resolves the vault by display name or config key",
		func(name string) {
			dir := newFixture(GinkgoT())
			service := pageview.NewService(displayNameVaults{dir: dir}, newFixtureSource(GinkgoT(), dir))
			_, err := service.RenderBody(context.Background(), name, "Alpha.md")
			Expect(err).NotTo(HaveOccurred())
		},
		Entry("config key", "fixture"),
		Entry("display name", "Fixture"),
		Entry("uppercase display name", "FIXTURE"),
	)

	It("renders wikilinks and backlinks", func() {
		service := newService(GinkgoT(), newFixture(GinkgoT()))
		ctx := context.Background()

		alpha, err := service.RenderBody(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(alpha.Body).To(ContainSubstring(`<a class="wikilink" href="/v/private-personal/page/Beta.md">`))
		Expect(alpha.Body).To(ContainSubstring("<table>"))
		Expect(alpha.Backlinks).To(HaveLen(1))
		Expect(alpha.Backlinks[0].URL).To(ContainSubstring("/page/Links.md"))

		beta, err := service.RenderBody(ctx, vaultName, "Beta.md")
		Expect(err).NotTo(HaveOccurred())
		betaURLs := make([]string, 0, len(beta.Backlinks))
		for _, backlink := range beta.Backlinks {
			betaURLs = append(betaURLs, backlink.URL)
		}
		Expect(betaURLs).To(ConsistOf(
			ContainSubstring("/page/Alpha.md"),
			ContainSubstring("/page/Gamma.md"),
		))
	})

	// The page opened at its properties table and read as an untitled
	// fragment. Obsidian shows the file name as a heading above the
	// properties, and the hand-off is an icon beside it, not a toolbar.
	It("returns the page name as the title with the Obsidian hand-off", func() {
		service := newService(GinkgoT(), newFixture(GinkgoT()))
		got, err := service.RenderBody(context.Background(), vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(got.Title).To(Equal("Alpha"))
		Expect(got.ObsidianURL).To(HavePrefix("obsidian://open?"))
	})

	It("inlines an embedded page", func() {
		service := newService(GinkgoT(), newFixture(GinkgoT()))
		gamma, err := service.RenderBody(context.Background(), vaultName, "Gamma.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(gamma.Body).To(ContainSubstring("Beta body text."))
	})

	It("leaves a missing link as plain text", func() {
		service := newService(GinkgoT(), newFixture(GinkgoT()))
		delta, err := service.RenderBody(context.Background(), vaultName, "Delta.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(delta.Body).To(ContainSubstring("Nope"))
		Expect(delta.Body).NotTo(ContainSubstring(`href="/v/private-personal/page/Nope.md"`))
	})

	// The traversal case stays here even though the symlink guard moved to the
	// vault service: path validation still happens before any read.
	DescribeTable("returns a NotFoundError",
		func(vault, pagePath string) {
			service := newService(GinkgoT(), newFixture(GinkgoT()))
			_, err := service.RenderBody(context.Background(), vault, pagePath)
			Expect(err).To(HaveOccurred())
			var notFound pageview.NotFoundError
			Expect(stderrors.As(err, &notFound)).To(BeTrue())
		},
		Entry("unknown vault", "nonexistent", "Alpha.md"),
		Entry("empty path", vaultName, ""),
		Entry("non markdown", vaultName, "Alpha"),
		Entry("traversal", vaultName, "../../../../etc/passwd"),
		Entry("folder path", vaultName, "24 Goals/"),
	)

	It("reports whether a page exists", func() {
		service := newService(GinkgoT(), newFixture(GinkgoT()))
		ctx := context.Background()

		ok, err := service.Exists(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(ok).To(BeTrue())

		// A missing page is (false, nil): the vault service's not-found is
		// mapped rather than propagated.
		ok, err = service.Exists(ctx, vaultName, "Missing.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(ok).To(BeFalse())
	})

	It("maps a vault-service not-found to a page NotFoundError", func() {
		source := errorSource{err: vaultapi.NotFoundError{Message: "not found"}}
		service := pageview.NewService(fixtureVaults{dir: GinkgoT().TempDir()}, source)
		_, err := service.RenderBody(context.Background(), vaultName, "Alpha.md")
		Expect(err).To(HaveOccurred())
		var notFound pageview.NotFoundError
		Expect(stderrors.As(err, &notFound)).To(BeTrue())
		Expect(err.Error()).To(ContainSubstring("Page not found: "))
	})

	It("wraps a generic read error and does not classify it as not-found", func() {
		source := errorSource{err: stderrors.New("permission denied")}
		service := pageview.NewService(fixtureVaults{dir: GinkgoT().TempDir()}, source)
		_, err := service.RenderBody(context.Background(), vaultName, "Alpha.md")
		Expect(err).To(HaveOccurred())
		var notFound pageview.NotFoundError
		Expect(stderrors.As(err, &notFound)).To(BeFalse())
	})

	It("fails the render when the backlink read fails", func() {
		source := backlinkErrorSource{
			page: &vaultapi.Page{
				Name:    "Alpha",
				Content: "# Alpha\n",
				Links:   map[string]string{},
				Embeds:  map[string]string{},
			},
			err: stderrors.New("vault-api unreachable"),
		}
		service := pageview.NewService(fixtureVaults{dir: GinkgoT().TempDir()}, source)
		_, err := service.RenderBody(context.Background(), vaultName, "Alpha.md")
		Expect(err).To(HaveOccurred())
	})

	It("renders a page without frontmatter", func() {
		service := newService(GinkgoT(), newFolderFixture(GinkgoT()))
		got, err := service.RenderBody(context.Background(), vaultName, "50 Knowledge Base/Plain Page.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(got.Body).To(ContainSubstring("No frontmatter body marker."))
		Expect(got.Body).NotTo(ContainSubstring("parse frontmatter"))
	})

	It("resolves a wikilink to a page in another folder", func() {
		service := newService(GinkgoT(), newFolderFixture(GinkgoT()))
		got, err := service.RenderBody(context.Background(), vaultName, "24 Goals/Cross Folder Goal.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(got.Body).To(ContainSubstring(`href="/v/private-personal/page/25%20Tasks/Cross%20Folder%20Task.md"`))
	})

	It("lists a backlink from another folder", func() {
		service := newService(GinkgoT(), newFolderFixture(GinkgoT()))
		got, err := service.RenderBody(context.Background(), vaultName, "25 Tasks/Cross Folder Task.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(got.Backlinks).To(HaveLen(1))
		Expect(got.Backlinks[0].Name).To(Equal("Cross Folder Goal"))
		Expect(got.Backlinks[0].URL).To(ContainSubstring("/page/24%20Goals/Cross%20Folder%20Goal.md"))
	})
})

var _ = Describe("Frontmatter metadata table", func() {
	// A quoted-scalar frontmatter wikilink must render as a real anchor through
	// this package's resolver, not as literal [[...]] text.
	It("renders a quoted frontmatter wikilink as an anchor", func() {
		source := &recordingSource{
			page: &vaultapi.Page{
				Name:    "Goal",
				Content: "---\ngoals: '[[Target Goal]]'\n---\n\nBody.",
				Links:   map[string]string{"Target Goal": "24 Goals/Target Goal.md"},
				Embeds:  map[string]string{},
			},
		}
		service := pageview.NewService(fixtureVaults{}, source)

		got, err := service.RenderBody(context.Background(), vaultName, "Goal.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(got.Body).To(ContainSubstring(
			`<td>goals</td><td><a class="wikilink" href="/v/private-personal/page/24%20Goals/Target%20Goal.md">Target Goal</a></td>`,
		))
	})

	// An unquoted multi-link frontmatter value previously failed the whole page
	// with a YAML parse error. It must now render both links.
	It("renders an unquoted multi-link frontmatter value", func() {
		source := &recordingSource{
			page: &vaultapi.Page{
				Name:    "Tags",
				Content: "---\ntags: [[Go]] [[Trading]]\n---\n\nBody.",
				Links:   map[string]string{"Go": "Go.md", "Trading": "Trading.md"},
				Embeds:  map[string]string{},
			},
		}
		service := pageview.NewService(fixtureVaults{}, source)

		got, err := service.RenderBody(context.Background(), vaultName, "Tags.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(got.Body).To(ContainSubstring(
			`<a class="wikilink" href="/v/private-personal/page/Go.md">Go</a>`,
		))
		Expect(got.Body).To(ContainSubstring(
			`<a class="wikilink" href="/v/private-personal/page/Trading.md">Trading</a>`,
		))
	})
})

// trackingSource wraps a PageSource and records every call. The mutex makes it
// safe for the concurrent-render spec.
type trackingSource struct {
	inner pageview.PageSource
	mu    sync.Mutex
	calls []recordedCall
}

func (t *trackingSource) record(method, vaultName, pagePath string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.calls = append(t.calls, recordedCall{method: method, vault: vaultName, pagePath: pagePath})
}

func (t *trackingSource) Page(
	ctx context.Context,
	vaultName string,
	pagePath string,
) (*vaultapi.Page, error) {
	t.record("Page", vaultName, pagePath)
	return t.inner.Page(ctx, vaultName, pagePath)
}

func (t *trackingSource) Backlinks(
	ctx context.Context,
	vaultName string,
	pagePath string,
) ([]vaultapi.Backlink, error) {
	t.record("Backlinks", vaultName, pagePath)
	return t.inner.Backlinks(ctx, vaultName, pagePath)
}

func (t *trackingSource) snapshot() []recordedCall {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]recordedCall, len(t.calls))
	copy(out, t.calls)
	return out
}

func (t *trackingSource) reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.calls = nil
}

// backlinksSection returns the backlinks section of a rendered document.
func backlinksSection(doc string) string {
	const open = `<section class="backlinks">`
	start := strings.Index(doc, open)
	if start < 0 {
		return ""
	}
	rest := doc[start:]
	end := strings.Index(rest, "</section>")
	if end < 0 {
		return rest
	}
	return rest[:end]
}

// missingRootVaults configures a vault whose configured root does not exist.
type missingRootVaults struct{ dir string }

func (v missingRootVaults) Vaults(context.Context) ([]board.Vault, error) {
	return []board.Vault{{
		Name:      vaultName,
		VaultName: vaultName,
		Path:      v.dir,
	}}, nil
}

var _ = Describe("Page document rendering", func() {
	ctx := context.Background()

	It("contains the renderer output verbatim with tables and callouts", func() {
		dir := newFixture(GinkgoT())
		source := newFixtureSource(GinkgoT(), dir)
		service := pageview.NewService(fixtureVaults{dir: dir}, source)

		doc, err := service.Render(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())

		page, err := source.Page(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		expected, err := markdown.New(
			markdown.WithResolver(markdown.ResolverFunc(func(target string) (string, bool) {
				if target == "Alpha" {
					return pageview.PageURL(vaultName, "Alpha.md"), true
				}
				rel, ok := page.Links[target]
				if !ok {
					return "", false
				}
				return pageview.PageURL(vaultName, rel), true
			})),
			markdown.WithPages(markdown.PagesFunc(func(name string) (string, bool) {
				if name == "Alpha" {
					return page.Content, true
				}
				body, ok := page.Embeds[name]
				return body, ok
			})),
		).Render(ctx, fixtureAlpha)
		Expect(err).NotTo(HaveOccurred())

		Expect(doc).To(ContainSubstring(expected))
		Expect(doc).To(ContainSubstring("<table>"))
		Expect(doc).To(ContainSubstring("Important Title"))
		Expect(doc).NotTo(ContainSubstring("| --- |"))
	})

	It("resolves wikilinks and leaves missing targets as plain text", func() {
		service := newService(GinkgoT(), newFixture(GinkgoT()))

		alpha, err := service.Render(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(alpha).To(ContainSubstring(`href="/v/private-personal/page/Beta.md"`))

		delta, err := service.Render(ctx, vaultName, "Delta.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(delta).To(ContainSubstring("Nope"))
		Expect(delta).NotTo(ContainSubstring(`href="/v/private-personal/page/Nope.md"`))
	})

	It("makes exactly one Page and one Backlinks call per render and caches nothing", func() {
		dir := newFixture(GinkgoT())
		source := &trackingSource{inner: newFixtureSource(GinkgoT(), dir)}

		first := pageview.NewService(fixtureVaults{dir: dir}, source)
		_, err := first.Render(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(source.snapshot()).To(Equal([]recordedCall{
			{"Page", vaultName, "Alpha.md"},
			{"Backlinks", vaultName, "Alpha.md"},
		}))

		source.reset()
		second := pageview.NewService(fixtureVaults{dir: dir}, source)
		_, err = second.Render(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(source.snapshot()).To(Equal([]recordedCall{
			{"Page", vaultName, "Alpha.md"},
			{"Backlinks", vaultName, "Alpha.md"},
		}))
	})

	It("inlines an embedded page while the bare renderer drops it", func() {
		dir := newFixture(GinkgoT())
		service := newService(GinkgoT(), dir)

		doc, err := service.Render(ctx, vaultName, "Gamma.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(doc).To(ContainSubstring("Beta body text."))

		gammaSource := "---\ntitle: Gamma\n---\n\n# Gamma\n\n![[Beta]]\n"
		control, err := markdown.New().Render(ctx, gammaSource)
		Expect(err).NotTo(HaveOccurred())
		Expect(control).NotTo(ContainSubstring("Beta body text."))
		Expect(doc).NotTo(Equal(control))
	})

	It("lists backlinks in the document", func() {
		dir := newFixture(GinkgoT())
		service := newService(GinkgoT(), dir)

		alpha, err := service.Render(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		alphaBacklinks := backlinksSection(alpha)
		Expect(alphaBacklinks).To(ContainSubstring(`href="/v/private-personal/page/Links.md"`))
		Expect(alphaBacklinks).NotTo(ContainSubstring("/page/Beta.md"))
		Expect(alphaBacklinks).NotTo(ContainSubstring("/page/Gamma.md"))
		Expect(alphaBacklinks).NotTo(ContainSubstring("/page/Delta.md"))
		Expect(alphaBacklinks).NotTo(ContainSubstring("/page/Echo.md"))

		beta, err := service.Render(ctx, vaultName, "Beta.md")
		Expect(err).NotTo(HaveOccurred())
		betaBacklinks := backlinksSection(beta)
		Expect(betaBacklinks).To(ContainSubstring(`href="/v/private-personal/page/Alpha.md"`))
		Expect(betaBacklinks).To(ContainSubstring(`href="/v/private-personal/page/Gamma.md"`))
		Expect(betaBacklinks).NotTo(ContainSubstring("/page/Delta.md"))

		delta, err := service.Render(ctx, vaultName, "Delta.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(backlinksSection(delta)).NotTo(ContainSubstring("/page/Nope.md"))
	})

	It("sees a page created after the fixture is built", func() {
		dir := newFixture(GinkgoT())
		service := newService(GinkgoT(), dir)

		before, err := service.Render(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(backlinksSection(before)).NotTo(ContainSubstring("Epsilon"))

		epsilon := "---\ntitle: Epsilon\n---\n\n# Epsilon\n\n[[Alpha]]\n"
		Expect(os.WriteFile(filepath.Join(dir, "Epsilon.md"), []byte(epsilon), 0o600)).To(Succeed())

		after, err := service.Render(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(backlinksSection(after)).To(ContainSubstring(`href="/v/private-personal/page/Epsilon.md"`))
	})

	It("wraps the body in a complete HTML document", func() {
		service := newService(GinkgoT(), newFixture(GinkgoT()))
		doc, err := service.Render(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(doc).To(ContainSubstring("<!doctype html>"))
		Expect(doc).To(ContainSubstring(`<meta charset="utf-8">`))
		Expect(doc).To(ContainSubstring("/style.css"))
		Expect(doc).To(ContainSubstring(`<main class="page-view">`))
		Expect(doc).To(ContainSubstring(`<section class="backlinks">`))
		Expect(html.UnescapeString(doc)).To(ContainSubstring(
			"obsidian://open?vault=private-personal&file=Alpha.md",
		))
		Expect(doc).NotTo(ContainSubstring("#ZgotmplZ"))
	})

	It("maps a vault-service not-found to a NotFoundError on Render", func() {
		source := errorSource{err: vaultapi.NotFoundError{Message: "not found"}}
		service := pageview.NewService(fixtureVaults{dir: GinkgoT().TempDir()}, source)
		_, err := service.Render(ctx, vaultName, "Alpha.md")
		Expect(err).To(HaveOccurred())
		var notFound pageview.NotFoundError
		Expect(stderrors.As(err, &notFound)).To(BeTrue())
		Expect(err.Error()).To(HavePrefix("Page not found: "))
	})

	It("wraps a generic read error and does not classify it as not-found on Render", func() {
		source := errorSource{err: stderrors.New("permission denied")}
		service := pageview.NewService(fixtureVaults{dir: GinkgoT().TempDir()}, source)
		_, err := service.Render(ctx, vaultName, "Alpha.md")
		Expect(err).To(HaveOccurred())
		var notFound pageview.NotFoundError
		Expect(stderrors.As(err, &notFound)).To(BeFalse())
	})

	It("fails Render when the backlink read fails", func() {
		source := backlinkErrorSource{
			page: &vaultapi.Page{
				Name:    "Alpha",
				Content: "# Alpha\n",
				Links:   map[string]string{},
				Embeds:  map[string]string{},
			},
			err: stderrors.New("vault-api unreachable"),
		}
		service := pageview.NewService(fixtureVaults{dir: GinkgoT().TempDir()}, source)
		_, err := service.Render(ctx, vaultName, "Alpha.md")
		Expect(err).To(HaveOccurred())
	})

	It("keeps the Exists contract", func() {
		dir := newFixture(GinkgoT())
		service := newService(GinkgoT(), dir)

		ok, err := service.Exists(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(ok).To(BeTrue())

		ok, err = service.Exists(ctx, vaultName, "Missing.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(ok).To(BeFalse())

		generic := pageview.NewService(fixtureVaults{dir: dir}, errorSource{err: stderrors.New("boom")})
		_, err = generic.Exists(ctx, vaultName, "Alpha.md")
		Expect(err).To(HaveOccurred())

		_, err = service.Exists(ctx, "nonexistent", "Alpha.md")
		Expect(err).To(HaveOccurred())
	})

	DescribeTable("validates the path before any read",
		func(pagePath string) {
			dir := newFixture(GinkgoT())
			source := &trackingSource{inner: errorSource{err: stderrors.New("should not be called")}}
			service := pageview.NewService(fixtureVaults{dir: dir}, source)
			_, err := service.Render(ctx, vaultName, pagePath)
			Expect(err).To(HaveOccurred())
			var notFound pageview.NotFoundError
			Expect(stderrors.As(err, &notFound)).To(BeTrue())
			Expect(source.snapshot()).To(BeEmpty())
		},
		Entry("empty", ""),
		Entry("not markdown", "Alpha"),
		Entry("folder path", "24 Goals/"),
		Entry("traversal", "../../../../etc/passwd"),
		Entry("traversal markdown", "../../../../etc/passwd.md"),
	)

	It("returns NotFound without reading when the vault root is missing", func() {
		missing := filepath.Join(GinkgoT().TempDir(), "does-not-exist")
		source := &trackingSource{inner: errorSource{err: stderrors.New("should not be called")}}
		service := pageview.NewService(missingRootVaults{dir: missing}, source)

		_, err := service.Render(ctx, vaultName, "Alpha.md")
		Expect(err).To(HaveOccurred())
		var notFound pageview.NotFoundError
		Expect(stderrors.As(err, &notFound)).To(BeTrue())
		Expect(source.snapshot()).To(BeEmpty())
	})

	It("renders a self-link without recursion", func() {
		dir := GinkgoT().TempDir()
		self := "---\ntitle: Self\n---\n\n# Self\n\nSee [[Self]].\n"
		Expect(os.WriteFile(filepath.Join(dir, "Self.md"), []byte(self), 0o600)).To(Succeed())
		service := newService(GinkgoT(), dir)

		doc, err := service.Render(ctx, vaultName, "Self.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(doc).To(ContainSubstring(`<a class="wikilink" href="/v/private-personal/page/Self.md">Self</a>`))
	})

	It("serves a very large page whole", func() {
		dir := GinkgoT().TempDir()
		large := strings.Repeat("x", 200000)
		content := "# Big\n\n" + large + "\n\nEND MARKER\n"
		Expect(os.WriteFile(filepath.Join(dir, "Big.md"), []byte(content), 0o600)).To(Succeed())
		service := newService(GinkgoT(), dir)

		doc, err := service.Render(ctx, vaultName, "Big.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(doc).To(ContainSubstring(large))
		Expect(doc).To(ContainSubstring("END MARKER"))
	})

	It("reads independently on concurrent renders", func() {
		dir := newFixture(GinkgoT())
		source := &trackingSource{inner: newFixtureSource(GinkgoT(), dir)}
		service := pageview.NewService(fixtureVaults{dir: dir}, source)

		const workers = 8
		var wg sync.WaitGroup
		errs := make(chan error, workers)
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := service.Render(ctx, vaultName, "Alpha.md")
				errs <- err
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			Expect(err).NotTo(HaveOccurred())
		}

		calls := source.snapshot()
		Expect(calls).To(HaveLen(workers * 2))
		pageCalls := 0
		backlinkCalls := 0
		for _, call := range calls {
			Expect(call.pagePath).To(Equal("Alpha.md"))
			switch call.method {
			case "Page":
				pageCalls++
			case "Backlinks":
				backlinkCalls++
			}
		}
		Expect(pageCalls).To(Equal(workers))
		Expect(backlinkCalls).To(Equal(workers))
	})
})

var _ = Describe("PageURL", func() {
	DescribeTable("escapes each segment and preserves the slashes",
		func(pagePath, want string) {
			Expect(pageview.PageURL(vaultName, pagePath)).To(Equal(want))
		},
		Entry("simple", "Beta.md", "/v/private-personal/page/Beta.md"),
		Entry("nested", "24 Goals/Some Goal.md", "/v/private-personal/page/24%20Goals/Some%20Goal.md"),
	)
})

// The symlink-escape test is deleted with the file read: the vault service now
// owns the guard and refuses to serve a page reached through a symlink. The
// traversal case above still covers the page view's own path validation.
