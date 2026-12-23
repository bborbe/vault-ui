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
// the whole fixture vault. Each read re-scans the directory so a file written
// after construction is visible on the next render.
type fixtureSource struct {
	dir string
}

// newFixtureSource validates the fixture vault and returns a PageSource over
// it.
func newFixtureSource(tb testHelper, dir string) *fixtureSource {
	tb.Helper()
	source := &fixtureSource{dir: dir}
	if _, _, err := source.scan(); err != nil {
		tb.Fatalf("index fixture vault: %v", err)
	}
	return source
}

// scan reads every markdown page under the fixture directory by relative path
// and by bare page name.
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

// countingSource wraps a PageSource and records every call it receives, so a
// spec can assert a refused path costs no vault read.
type countingSource struct {
	inner pageview.PageSource
	calls []recordedCall
}

func (c *countingSource) Page(
	ctx context.Context,
	vaultName string,
	pagePath string,
) (*vaultapi.Page, error) {
	c.calls = append(c.calls, recordedCall{"Page", vaultName, pagePath})
	return c.inner.Page(ctx, vaultName, pagePath)
}

func (c *countingSource) Backlinks(
	ctx context.Context,
	vaultName string,
	pagePath string,
) ([]vaultapi.Backlink, error) {
	c.calls = append(c.calls, recordedCall{"Backlinks", vaultName, pagePath})
	return c.inner.Backlinks(ctx, vaultName, pagePath)
}

// backlinksSection returns the document's backlinks section, so assertions do
// not match a wikilink in the page body.
func backlinksSection(tb testHelper, doc string) string {
	tb.Helper()
	start := strings.Index(doc, `<section class="backlinks">`)
	if start < 0 {
		tb.Fatalf("backlinks section missing in document: %s", doc)
	}
	end := strings.Index(doc[start:], "</section>")
	if end < 0 {
		tb.Fatalf("backlinks section unclosed in document: %s", doc)
	}
	return doc[start : start+end]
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

		// An unknown vault and an invalid path are also (false, nil).
		ok, err = service.Exists(ctx, "nonexistent", "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(ok).To(BeFalse())

		ok, err = service.Exists(ctx, vaultName, "")
		Expect(err).NotTo(HaveOccurred())
		Expect(ok).To(BeFalse())

		// A generic read failure is returned as an error.
		failing := pageview.NewService(
			fixtureVaults{dir: GinkgoT().TempDir()},
			errorSource{err: stderrors.New("permission denied")},
		)
		ok, err = failing.Exists(ctx, vaultName, "Alpha.md")
		Expect(err).To(HaveOccurred())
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

var _ = Describe("Page document", func() {
	It("renders the page through the released renderer verbatim", func() {
		dir := newFixture(GinkgoT())
		service := newService(GinkgoT(), dir)
		ctx := context.Background()
		got, err := service.Render(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())

		source := newFixtureSource(GinkgoT(), dir)
		page, err := source.Page(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		expected, err := markdown.New(
			markdown.WithResolver(markdown.ResolverFunc(func(target string) (string, bool) {
				rel, ok := page.Links[target]
				if !ok {
					return "", false
				}
				return pageview.PageURL(vaultName, rel), true
			})),
			markdown.WithPages(markdown.PagesFunc(func(name string) (string, bool) {
				body, ok := page.Embeds[name]
				return body, ok
			})),
		).Render(ctx, page.Content)
		Expect(err).NotTo(HaveOccurred())

		Expect(got).To(ContainSubstring(expected))
		Expect(got).To(ContainSubstring("<table>"))
		Expect(got).To(ContainSubstring("Important Title"))
		Expect(got).NotTo(ContainSubstring("| --- |"))
	})

	It("links an existing wikilink and leaves a missing one plain", func() {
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

	It("makes exactly one Page and one Backlinks call per Render and caches nothing", func() {
		dir := newFixture(GinkgoT())
		ctx := context.Background()

		source := &countingSource{inner: newFixtureSource(GinkgoT(), dir)}
		first := pageview.NewService(fixtureVaults{dir: dir}, source)
		_, err := first.Render(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(source.calls).To(Equal([]recordedCall{
			{"Page", vaultName, "Alpha.md"},
			{"Backlinks", vaultName, "Alpha.md"},
		}))

		source.calls = nil
		second := pageview.NewService(fixtureVaults{dir: dir}, source)
		_, err = second.Render(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(source.calls).To(Equal([]recordedCall{
			{"Page", vaultName, "Alpha.md"},
			{"Backlinks", vaultName, "Alpha.md"},
		}))
	})

	It("inlines an embedded page and differs from the bare renderer", func() {
		dir := newFixture(GinkgoT())
		service := newService(GinkgoT(), dir)
		ctx := context.Background()

		got, err := service.Render(ctx, vaultName, "Gamma.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(ContainSubstring("Beta body text."))

		raw, err := os.ReadFile(filepath.Join(dir, "Gamma.md"))
		Expect(err).NotTo(HaveOccurred())
		bare, err := markdown.New().Render(ctx, string(raw))
		Expect(err).NotTo(HaveOccurred())
		Expect(got).NotTo(Equal(bare))
		Expect(bare).NotTo(ContainSubstring("Beta body text."))
	})

	It("lists the pages that link to the requested page", func() {
		service := newService(GinkgoT(), newFixture(GinkgoT()))
		ctx := context.Background()

		alpha, err := service.Render(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		alphaSection := backlinksSection(GinkgoT(), alpha)
		Expect(alphaSection).To(ContainSubstring(`href="/v/private-personal/page/Links.md"`))
		Expect(alphaSection).To(ContainSubstring(">Links</a>"))
		Expect(alphaSection).NotTo(ContainSubstring(">Beta</a>"))
		Expect(alphaSection).NotTo(ContainSubstring(">Delta</a>"))
		Expect(alphaSection).NotTo(ContainSubstring(">Gamma</a>"))
		Expect(alphaSection).NotTo(ContainSubstring(">Echo</a>"))

		beta, err := service.Render(ctx, vaultName, "Beta.md")
		Expect(err).NotTo(HaveOccurred())
		betaSection := backlinksSection(GinkgoT(), beta)
		Expect(betaSection).To(ContainSubstring(`href="/v/private-personal/page/Alpha.md"`))
		Expect(betaSection).To(ContainSubstring(`href="/v/private-personal/page/Gamma.md"`))
		Expect(betaSection).NotTo(ContainSubstring(`href="/v/private-personal/page/Delta.md"`))

		delta, err := service.Render(ctx, vaultName, "Delta.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(backlinksSection(GinkgoT(), delta)).NotTo(ContainSubstring("Nope"))
	})

	It("lists a backlink written after the fixture was built", func() {
		dir := newFixture(GinkgoT())
		service := newService(GinkgoT(), dir)
		ctx := context.Background()

		before, err := service.Render(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(backlinksSection(GinkgoT(), before)).NotTo(ContainSubstring("Epsilon"))

		err = os.WriteFile(
			filepath.Join(dir, "Epsilon.md"),
			[]byte("# Epsilon\n\n[[Alpha]]\n"),
			0o600,
		)
		Expect(err).NotTo(HaveOccurred())

		after, err := service.Render(ctx, vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		afterSection := backlinksSection(GinkgoT(), after)
		Expect(afterSection).To(ContainSubstring(`href="/v/private-personal/page/Epsilon.md"`))
		Expect(afterSection).To(ContainSubstring(">Epsilon</a>"))
	})

	It("wraps the page in a complete HTML document", func() {
		service := newService(GinkgoT(), newFixture(GinkgoT()))
		got, err := service.Render(context.Background(), vaultName, "Alpha.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(ContainSubstring("<!doctype html>"))
		Expect(got).To(ContainSubstring(`<html lang="en">`))
		Expect(got).To(ContainSubstring(`<meta charset="utf-8">`))
		Expect(got).To(ContainSubstring(`<link rel="stylesheet" href="/style.css">`))
		Expect(got).To(ContainSubstring(`<main class="page-view">`))
		Expect(got).To(ContainSubstring(`<section class="backlinks">`))
		Expect(got).To(ContainSubstring("<title>Alpha</title>"))
		Expect(got).NotTo(ContainSubstring("#ZgotmplZ"))
		Expect(html.UnescapeString(got)).To(ContainSubstring(
			"obsidian://open?vault=private-personal&file=Alpha.md",
		))
	})

	It("does not emit a raw script element", func() {
		service := newService(GinkgoT(), newFixture(GinkgoT()))
		got, err := service.Render(context.Background(), vaultName, "Echo.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(got).NotTo(ContainSubstring("<script>"))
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
	})

	DescribeTable("refuses an invalid path before any vault read",
		func(pagePath string) {
			dir := newFixture(GinkgoT())
			source := &countingSource{inner: newFixtureSource(GinkgoT(), dir)}
			service := pageview.NewService(fixtureVaults{dir: dir}, source)
			_, err := service.Render(context.Background(), vaultName, pagePath)
			Expect(err).To(HaveOccurred())
			var notFound pageview.NotFoundError
			Expect(stderrors.As(err, &notFound)).To(BeTrue())
			Expect(source.calls).To(BeEmpty())
		},
		Entry("empty path", ""),
		Entry("non markdown", "Alpha"),
		Entry("folder path", "24 Goals/"),
		Entry("traversal", "../../../../etc/passwd"),
		Entry("traversal markdown", "../../../../etc/passwd.md"),
	)

	It("returns NotFoundError without a vault read when the vault root is missing", func() {
		dir := filepath.Join(GinkgoT().TempDir(), "missing")
		source := &countingSource{inner: newFixtureSource(GinkgoT(), newFixture(GinkgoT()))}
		service := pageview.NewService(fixtureVaults{dir: dir}, source)
		_, err := service.Render(context.Background(), vaultName, "Alpha.md")
		Expect(err).To(HaveOccurred())
		var notFound pageview.NotFoundError
		Expect(stderrors.As(err, &notFound)).To(BeTrue())
		Expect(source.calls).To(BeEmpty())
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
