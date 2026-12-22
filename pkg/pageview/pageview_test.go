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
// the whole fixture vault. Every read re-scans the directory, so a file written
// after construction is visible without rebuilding the source.
type fixtureSource struct {
	dir    string
	bodies map[string]string
	byName map[string]string
}

// newFixtureSource indexes dir once so a spec can build the same link and embed
// maps the service sees, then each Page and Backlinks read re-scans dir.
func newFixtureSource(tb testHelper, dir string) *fixtureSource {
	tb.Helper()
	bodies, byName, err := scanFixture(dir)
	if err != nil {
		tb.Fatalf("index fixture vault: %v", err)
	}
	return &fixtureSource{dir: dir, bodies: bodies, byName: byName}
}

// scanFixture walks dir and returns every markdown page by relative path and by
// bare page name. It builds fresh maps so concurrent reads share no state.
func scanFixture(dir string) (map[string]string, map[string]string, error) {
	bodies := map[string]string{}
	byName := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".md") {
			return nil
		}
		rel, relErr := filepath.Rel(dir, p)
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
	bodies, byName, err := scanFixture(f.dir)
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
	bodies, _, err := scanFixture(f.dir)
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

// countingSource wraps a PageSource and records every Page and Backlinks call.
// It is safe for concurrent use so the concurrency spec can count reads.
type countingSource struct {
	mu    sync.Mutex
	inner pageview.PageSource
	calls []recordedCall
}

func (c *countingSource) Page(
	ctx context.Context,
	vaultName string,
	pagePath string,
) (*vaultapi.Page, error) {
	c.mu.Lock()
	c.calls = append(c.calls, recordedCall{"Page", vaultName, pagePath})
	c.mu.Unlock()
	return c.inner.Page(ctx, vaultName, pagePath)
}

func (c *countingSource) Backlinks(
	ctx context.Context,
	vaultName string,
	pagePath string,
) ([]vaultapi.Backlink, error) {
	c.mu.Lock()
	c.calls = append(c.calls, recordedCall{"Backlinks", vaultName, pagePath})
	c.mu.Unlock()
	return c.inner.Backlinks(ctx, vaultName, pagePath)
}

func (c *countingSource) recorded() []recordedCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]recordedCall, len(c.calls))
	copy(out, c.calls)
	return out
}

func (c *countingSource) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = nil
}

// backlinksSection returns the backlinks section of a rendered document.
func backlinksSection(doc string) string {
	start := strings.Index(doc, `<section class="backlinks">`)
	if start < 0 {
		return ""
	}
	end := strings.Index(doc[start:], "</section>")
	if end < 0 {
		return doc[start:]
	}
	return doc[start : start+end]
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

var _ = Describe("Render", func() {
	It("renders the released renderer output verbatim in the document", func() {
		dir := newFixture(GinkgoT())
		source := newFixtureSource(GinkgoT(), dir)
		service := pageview.NewService(fixtureVaults{dir: dir}, source)
		ctx := context.Background()

		got, err := service.Render(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())

		want, err := markdown.New(
			markdown.WithResolver(markdown.ResolverFunc(func(target string) (string, bool) {
				rel, ok := source.byName[target]
				if !ok {
					return "", false
				}
				return pageview.PageURL(vaultName, rel), true
			})),
			markdown.WithPages(markdown.PagesFunc(func(name string) (string, bool) {
				rel, ok := source.byName[name]
				if !ok {
					return "", false
				}
				return source.bodies[rel], true
			})),
		).Render(ctx, fixtureAlpha)
		Expect(err).NotTo(HaveOccurred())

		Expect(got).To(ContainSubstring(want))
		Expect(got).To(ContainSubstring("<table>"))
		Expect(got).To(ContainSubstring("Important Title"))
		Expect(got).NotTo(ContainSubstring("| --- |"))
	})

	It("links existing wikilinks and leaves missing ones plain", func() {
		service := newService(GinkgoT(), newFixture(GinkgoT()))
		ctx := context.Background()

		alpha, err := service.Render(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(alpha).To(ContainSubstring(`href="/v/private-personal/page/Beta.md"`))

		delta, err := service.Render(ctx, vaultName, "Delta.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(delta).To(ContainSubstring("Nope"))
		Expect(delta).NotTo(ContainSubstring(`href="/v/private-personal/page/Nope.md"`))
	})

	It("reads the page and its backlinks once per render and caches nothing", func() {
		dir := newFixture(GinkgoT())
		counting := &countingSource{inner: newFixtureSource(GinkgoT(), dir)}
		ctx := context.Background()

		first := pageview.NewService(fixtureVaults{dir: dir}, counting)
		_, err := first.Render(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(counting.recorded()).To(Equal([]recordedCall{
			{"Page", vaultName, "Alpha.md"},
			{"Backlinks", vaultName, "Alpha.md"},
		}))

		counting.reset()
		second := pageview.NewService(fixtureVaults{dir: dir}, counting)
		_, err = second.Render(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(counting.recorded()).To(Equal([]recordedCall{
			{"Page", vaultName, "Alpha.md"},
			{"Backlinks", vaultName, "Alpha.md"},
		}))
	})

	It("inlines an embedded page and differs from a renderer without embeds", func() {
		dir := newFixture(GinkgoT())
		source := newFixtureSource(GinkgoT(), dir)
		service := pageview.NewService(fixtureVaults{dir: dir}, source)
		ctx := context.Background()

		got, err := service.Render(ctx, vaultName, "Gamma.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(ContainSubstring("Beta body text."))

		control, err := markdown.New().Render(ctx, source.bodies["Gamma.md"])
		Expect(err).NotTo(HaveOccurred())
		Expect(control).NotTo(ContainSubstring("Beta body text."))
		Expect(got).NotTo(Equal(control))
	})

	It("lists backlinks and picks up pages created after the service is built", func() {
		dir := newFixture(GinkgoT())
		service := newService(GinkgoT(), dir)
		ctx := context.Background()

		alpha, err := service.Render(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		alphaSection := backlinksSection(alpha)
		Expect(alphaSection).To(ContainSubstring(
			`<a href="/v/private-personal/page/Links.md">Links</a>`,
		))
		Expect(alphaSection).NotTo(ContainSubstring(`/page/Beta.md`))
		Expect(alphaSection).NotTo(ContainSubstring(`/page/Delta.md`))

		beta, err := service.Render(ctx, vaultName, "Beta.md")
		Expect(err).NotTo(HaveOccurred())
		betaSection := backlinksSection(beta)
		Expect(betaSection).To(ContainSubstring(
			`<a href="/v/private-personal/page/Alpha.md">Alpha</a>`,
		))
		Expect(betaSection).To(ContainSubstring(
			`<a href="/v/private-personal/page/Gamma.md">Gamma</a>`,
		))
		Expect(betaSection).NotTo(ContainSubstring(`/page/Delta.md`))

		delta, err := service.Render(ctx, vaultName, "Delta.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(backlinksSection(delta)).NotTo(ContainSubstring("Nope"))

		// Write Epsilon after the fixture source was built: the next render must
		// see it, so a name-keyed table over the fixed fixture cannot pass.
		err = os.WriteFile(
			filepath.Join(dir, "Epsilon.md"),
			[]byte("---\ntitle: Epsilon\n---\n\n# Epsilon\n\n[[Alpha]]\n"),
			0o600,
		)
		Expect(err).NotTo(HaveOccurred())

		alphaAgain, err := service.Render(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(backlinksSection(alphaAgain)).To(ContainSubstring(
			`<a href="/v/private-personal/page/Epsilon.md">Epsilon</a>`,
		))
	})

	It("wraps the body in a complete HTML document", func() {
		service := newService(GinkgoT(), newFixture(GinkgoT()))
		got, err := service.Render(context.Background(), vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(ContainSubstring("<!doctype html>"))
		Expect(got).To(ContainSubstring(`<html lang="en">`))
		Expect(got).To(ContainSubstring(`<meta charset="utf-8">`))
		Expect(got).To(ContainSubstring(`<title>Alpha</title>`))
		Expect(got).To(ContainSubstring(`/style.css`))
		Expect(got).To(ContainSubstring(`<main class="page-view">`))
		Expect(got).To(ContainSubstring(`<section class="backlinks">`))
		Expect(got).To(ContainSubstring("Open in Obsidian"))
		Expect(html.UnescapeString(got)).To(ContainSubstring(
			"obsidian://open?vault=private-personal&file=Alpha.md",
		))
		Expect(got).NotTo(ContainSubstring("#ZgotmplZ"))
	})

	It("maps a vault-service not-found to a page NotFoundError", func() {
		source := errorSource{err: vaultapi.NotFoundError{Message: "not found"}}
		service := pageview.NewService(fixtureVaults{dir: GinkgoT().TempDir()}, source)
		_, err := service.Render(context.Background(), vaultName, "Alpha.md")
		Expect(err).To(HaveOccurred())
		var notFound pageview.NotFoundError
		Expect(stderrors.As(err, &notFound)).To(BeTrue())
		Expect(err.Error()).To(HavePrefix("Page not found: "))
	})

	It("wraps a generic read error and does not classify it as not-found", func() {
		source := errorSource{err: stderrors.New("permission denied")}
		service := pageview.NewService(fixtureVaults{dir: GinkgoT().TempDir()}, source)
		_, err := service.Render(context.Background(), vaultName, "Alpha.md")
		Expect(err).To(HaveOccurred())
		var notFound pageview.NotFoundError
		Expect(stderrors.As(err, &notFound)).To(BeFalse())
		Expect(err.Error()).To(ContainSubstring("read page"))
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
		_, err := service.Render(context.Background(), vaultName, "Alpha.md")
		Expect(err).To(HaveOccurred())
		var notFound pageview.NotFoundError
		Expect(stderrors.As(err, &notFound)).To(BeFalse())
		Expect(err.Error()).To(ContainSubstring("read backlinks"))
	})

	It("keeps Exists error contract for generic failures and unknown vaults", func() {
		ctx := context.Background()
		generic := pageview.NewService(
			fixtureVaults{dir: GinkgoT().TempDir()},
			errorSource{err: stderrors.New("boom")},
		)
		_, err := generic.Exists(ctx, vaultName, "Alpha.md")
		Expect(err).To(HaveOccurred())

		ok, err := newService(GinkgoT(), newFixture(GinkgoT())).Exists(ctx, "unknown", "Alpha.md")
		Expect(ok).To(BeFalse())
		Expect(err).To(HaveOccurred())
		var notFound pageview.NotFoundError
		Expect(stderrors.As(err, &notFound)).To(BeTrue())
	})

	DescribeTable("refuses invalid paths before any read",
		func(pagePath string) {
			dir := newFixture(GinkgoT())
			counting := &countingSource{inner: newFixtureSource(GinkgoT(), dir)}
			service := pageview.NewService(fixtureVaults{dir: dir}, counting)
			_, err := service.Render(context.Background(), vaultName, pagePath)
			Expect(err).To(HaveOccurred())
			var notFound pageview.NotFoundError
			Expect(stderrors.As(err, &notFound)).To(BeTrue())
			Expect(counting.recorded()).To(BeEmpty())
		},
		Entry("empty path", ""),
		Entry("non markdown", "Alpha"),
		Entry("folder path", "24 Goals/"),
		Entry("traversal", "../../../../etc/passwd"),
		Entry("traversal markdown", "../../../../etc/passwd.md"),
	)

	It("reports a missing vault root as not found without reading", func() {
		missing := filepath.Join(GinkgoT().TempDir(), "missing")
		counting := &countingSource{inner: newFixtureSource(GinkgoT(), newFixture(GinkgoT()))}
		service := pageview.NewService(fixtureVaults{dir: missing}, counting)
		_, err := service.Render(context.Background(), vaultName, "Alpha.md")
		Expect(err).To(HaveOccurred())
		var notFound pageview.NotFoundError
		Expect(stderrors.As(err, &notFound)).To(BeTrue())
		Expect(counting.recorded()).To(BeEmpty())
	})

	It("renders a self-link as a normal link without recursion", func() {
		source := &recordingSource{
			page: &vaultapi.Page{
				Name:    "Alpha",
				Content: "# Alpha\n\n[[Alpha]]\n",
				Links:   map[string]string{"Alpha": "Alpha.md"},
				Embeds:  map[string]string{"Alpha": "# Alpha\n"},
			},
		}
		service := pageview.NewService(fixtureVaults{}, source)
		got, err := service.Render(context.Background(), vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(ContainSubstring(
			`<a class="wikilink" href="/v/private-personal/page/Alpha.md">Alpha</a>`,
		))
	})

	It("serves a very large page whole with no truncation", func() {
		marker := "END-OF-VERY-LARGE-PAGE"
		content := "# Big\n\n" + strings.Repeat("lorem ipsum ", 20000) + "\n\n" + marker + "\n"
		source := &recordingSource{
			page: &vaultapi.Page{
				Name:    "Big",
				Content: content,
				Links:   map[string]string{},
				Embeds:  map[string]string{},
			},
		}
		service := pageview.NewService(fixtureVaults{}, source)
		got, err := service.Render(context.Background(), vaultName, "Big.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(ContainSubstring(marker))
	})

	It("makes independent reads for concurrent renders", func() {
		dir := newFixture(GinkgoT())
		counting := &countingSource{inner: newFixtureSource(GinkgoT(), dir)}
		service := pageview.NewService(fixtureVaults{dir: dir}, counting)
		ctx := context.Background()

		const renders = 8
		var wg sync.WaitGroup
		errs := make(chan error, renders)
		for i := 0; i < renders; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				got, err := service.Render(ctx, vaultName, "Alpha.md")
				if err == nil && !strings.Contains(got, "Alpha") {
					err = stderrors.New("missing page content")
				}
				errs <- err
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			Expect(err).NotTo(HaveOccurred())
		}

		calls := counting.recorded()
		Expect(calls).To(HaveLen(renders * 2))
		pageCalls := 0
		backlinkCalls := 0
		for _, call := range calls {
			switch call.method {
			case "Page":
				pageCalls++
			case "Backlinks":
				backlinkCalls++
			}
		}
		Expect(pageCalls).To(Equal(renders))
		Expect(backlinkCalls).To(Equal(renders))
	})
})
