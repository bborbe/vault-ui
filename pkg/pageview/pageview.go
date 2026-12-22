// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package pageview renders a vault page to HTML in-process, reusing the
// released github.com/bborbe/vault-markdown renderer. The page body, its
// wikilink targets and its embeds come from the vault service, and so do its
// backlinks: a render costs two small reads and never scans the vault.
package pageview

import (
	"bytes"
	"context"
	"html/template"
	"net/url"
	"os"
	"path"
	"strings"

	stderrors "errors"

	"github.com/bborbe/errors"
	markdown "github.com/bborbe/vault-markdown"
	"github.com/golang/glog"

	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/board"
	"github.com/bborbe/vault-ui/pkg/openable"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// PageSource is the vault-service read seam. It is satisfied by
// vaultapi.Client, so the service holds no index and reads no file.
type PageSource interface {
	Page(ctx context.Context, vaultName string, pagePath string) (*vaultapi.Page, error)
	Backlinks(ctx context.Context, vaultName string, pagePath string) ([]vaultapi.Backlink, error)
}

// NotFoundError reports a vault, path or page the route cannot serve as a 404.
// It is returned as a value so callers can classify it with stderrors.As.
type NotFoundError struct{ Message string }

// Error implements error.
func (e NotFoundError) Error() string { return e.Message }

// Service renders a page and reports whether one exists.
type Service interface {
	// RenderBody returns the page title, rendered body HTML, Obsidian hand-off,
	// backlinks and hold badge for a vault-relative page path.
	RenderBody(ctx context.Context, vaultName string, pagePath string) (api.PageResponse, error)
	// Render returns the complete HTML document for a vault-relative page path.
	Render(ctx context.Context, vaultName string, pagePath string) (string, error)
	// Exists reports whether the page can be served.
	Exists(ctx context.Context, vaultName string, pagePath string) (bool, error)
}

// PageURL returns /v/{vault}/page/{path} with each path segment escaped and the
// slashes between segments preserved.
func PageURL(vaultName, pagePath string) string {
	segments := strings.Split(pagePath, "/")
	escaped := make([]string, len(segments))
	for i, segment := range segments {
		escaped[i] = url.PathEscape(segment)
	}
	return "/v/" + url.PathEscape(vaultName) + "/page/" + strings.Join(escaped, "/")
}

// NewService returns the page-rendering service over the vault set and the
// vault-service page read seam.
func NewService(vaults board.VaultsProvider, pages PageSource) Service {
	return NewServiceWithHolds(vaults, pages, nil)
}

// NewServiceWithHolds is NewService plus claude-wrapper's hold reasons: a task,
// goal or topic page the wrapper holds renders the same reason badge its board
// card shows. A nil holds renders no badge.
func NewServiceWithHolds(
	vaults board.VaultsProvider,
	pages PageSource,
	holds openable.Lookup,
) Service {
	return &service{vaults: vaults, pages: pages, holds: holds}
}

type service struct {
	vaults board.VaultsProvider
	pages  PageSource
	holds  openable.Lookup
}

// renderedPage is the shared output of the vault resolution, page read, render
// and backlink read both Render and RenderBody build on.
type renderedPage struct {
	vault     board.Vault
	dir       string
	name      string
	rendered  string
	backlinks []api.PageBacklink
}

// Render returns the complete HTML document for a vault-relative page path. It
// reads the page and its backlinks fresh from the vault service and caches
// nothing.
func (s *service) Render(
	ctx context.Context,
	vaultName string,
	pagePath string,
) (string, error) {
	page, err := s.renderPage(ctx, vaultName, pagePath)
	if err != nil {
		return "", err
	}
	return buildDocument(ctx, page.vault, pagePath, page.name, page.rendered, page.backlinks)
}

// RenderBody resolves the vault and path, reads the page and returns its title
// and rendered body HTML without the document wrapper. The React page view
// renders the body itself.
func (s *service) RenderBody(
	ctx context.Context,
	vaultName string,
	pagePath string,
) (api.PageResponse, error) {
	page, err := s.renderPage(ctx, vaultName, pagePath)
	if err != nil {
		return api.PageResponse{}, err
	}
	return api.PageResponse{
		Title:       page.name,
		Body:        page.rendered,
		ObsidianURL: board.ObsidianURL(page.vault.VaultName, pagePath),
		Backlinks:   page.backlinks,
		Hold:        sanitizedHold(s.holdFor(page.vault, page.dir, page.name)),
	}, nil
}

// renderPage resolves the vault and path, verifies the vault root, reads the
// page and its backlinks and renders the body through the released renderer.
// It performs exactly one Page read and one Backlinks read.
func (s *service) renderPage(
	ctx context.Context,
	vaultName string,
	pagePath string,
) (*renderedPage, error) {
	vault, err := s.resolveVault(ctx, vaultName)
	if err != nil {
		return nil, err
	}
	if err := checkVaultRoot(vault, pagePath); err != nil {
		return nil, err
	}
	dir, name, err := splitPagePath(pagePath)
	if err != nil {
		return nil, err
	}
	page, err := s.readPage(ctx, vault, pagePath)
	if err != nil {
		return nil, err
	}
	rendered, err := newRenderer(vault.Name, pagePath, name, page).Render(ctx, page.Content)
	if err != nil {
		return nil, errors.Wrap(ctx, err, "render page")
	}
	links, err := s.pages.Backlinks(ctx, vault.Name, pagePath)
	if err != nil {
		return nil, errors.Wrap(ctx, err, "read backlinks")
	}
	backlinks := make([]api.PageBacklink, 0, len(links))
	for _, link := range links {
		linkName := strings.TrimSuffix(path.Base(link.Path), ".md")
		if linkName == name {
			continue
		}
		backlinks = append(backlinks, api.PageBacklink{
			Name: linkName,
			URL:  PageURL(vault.Name, link.Path),
		})
	}
	return &renderedPage{
		vault:     vault,
		dir:       dir,
		name:      name,
		rendered:  rendered,
		backlinks: backlinks,
	}, nil
}

// checkVaultRoot reports whether the configured vault directory is present
// when a path is configured. A missing or non-directory root is a 404 for the
// requested page; the page read itself stays with the vault service.
func checkVaultRoot(vault board.Vault, pagePath string) error {
	if vault.Path == "" {
		return nil
	}
	info, err := os.Stat(vault.Path)
	if err != nil || !info.IsDir() {
		glog.Warningf("vault %s root %s unavailable for page %s", vault.Name, vault.Path, pagePath)
		return NotFoundError{Message: "Page not found: " + pagePath}
	}
	return nil
}

// document is the data model for the server-rendered page document.
type document struct {
	Title       string
	ObsidianURL template.URL
	Body        template.HTML
	Backlinks   []backlink
}

// backlink is one rendered backlinks entry in the document.
type backlink struct {
	Name string
	URL  string
}

// pageTemplate wraps the renderer output in a complete HTML document. The
// renderer output is the only value inserted as raw HTML.
var pageTemplate = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>{{.Title}}</title>
<link rel="stylesheet" href="/style.css">
</head>
<body>
<main class="page-view">
<a class="open-in-obsidian" href="{{.ObsidianURL}}">Open in Obsidian</a>
{{.Body}}
<section class="backlinks">
<h2>Backlinks</h2>
<ul>
{{range .Backlinks}}<li><a href="{{.URL}}">{{.Name}}</a></li>
{{end}}</ul>
</section>
</main>
</body>
</html>
`))

// buildDocument wraps the rendered body in the page document template.
func buildDocument(
	ctx context.Context,
	vault board.Vault,
	pagePath string,
	name string,
	rendered string,
	links []api.PageBacklink,
) (string, error) {
	backlinks := make([]backlink, 0, len(links))
	for _, link := range links {
		backlinks = append(backlinks, backlink{Name: link.Name, URL: link.URL})
	}
	data := document{
		Title:       name,
		ObsidianURL: template.URL(board.ObsidianURL(vault.VaultName, pagePath)),
		Body:        template.HTML(rendered),
		Backlinks:   backlinks,
	}
	var buf bytes.Buffer
	if err := pageTemplate.Execute(&buf, data); err != nil {
		return "", errors.Wrap(ctx, err, "render document")
	}
	return buf.String(), nil
}

// sanitizedHold returns a copy of hold with PRURL dropped unless it is http(s),
// so a hostile value cannot become a script href in the page view.
func sanitizedHold(hold *api.HoldResponse) *api.HoldResponse {
	if hold == nil || hold.PRURL == nil {
		return hold
	}
	parsed, err := url.Parse(*hold.PRURL)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		clone := *hold
		clone.PRURL = nil
		return &clone
	}
	return hold
}

// holdFor resolves the page's kind from the folder it lives in and returns the
// wrapper's hold for it, or nil for a page outside the task, goal and topic
// folders or one the wrapper does not hold.
func (s *service) holdFor(vault board.Vault, dir, name string) *api.HoldResponse {
	if s.holds == nil {
		return nil
	}
	var kind string
	switch {
	case dir != "" && dir == vault.TasksFolder:
		kind = "task"
	case dir != "" && dir == vault.GoalsFolder:
		kind = "goal"
	case dir != "" && dir == vault.TopicsFolder:
		kind = "topic"
	default:
		return nil
	}
	if hold := s.holds.Hold(vault.VaultName, kind, name); hold != nil {
		return hold
	}
	if vault.Name != vault.VaultName {
		return s.holds.Hold(vault.Name, kind, name)
	}
	return nil
}

// Exists resolves the vault and path, then asks the vault service for the page
// once. A missing page is (false, nil); any other failure is returned.
func (s *service) Exists(
	ctx context.Context,
	vaultName string,
	pagePath string,
) (bool, error) {
	vault, err := s.resolveVault(ctx, vaultName)
	if err != nil {
		return false, err
	}
	if _, _, err := splitPagePath(pagePath); err != nil {
		return false, err
	}
	if _, err := s.readPage(ctx, vault, pagePath); err != nil {
		var notFound NotFoundError
		if stderrors.As(err, &notFound) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// readPage asks the vault service for one page. A not-found is mapped to the
// package's NotFoundError; any other error is returned wrapped and is not a
// NotFoundError.
func (s *service) readPage(
	ctx context.Context,
	vault board.Vault,
	pagePath string,
) (*vaultapi.Page, error) {
	page, err := s.pages.Page(ctx, vault.Name, pagePath)
	if err != nil {
		var notFound vaultapi.NotFoundError
		if stderrors.As(err, &notFound) {
			return nil, NotFoundError{Message: "Page not found: " + pagePath}
		}
		return nil, errors.Wrap(ctx, err, "read page")
	}
	return page, nil
}

// resolveVault finds a configured vault by name. An unknown name is a 404.
func (s *service) resolveVault(
	ctx context.Context,
	vaultName string,
) (board.Vault, error) {
	vaults, err := s.vaults.Vaults(ctx)
	if err != nil {
		return board.Vault{}, errors.Wrap(ctx, err, "load vaults")
	}
	for _, vault := range vaults {
		// The board's Obsidian deep links carry the vault's display name
		// (VaultName), while the config key is Name. The page route must accept
		// both, case-insensitively, or a card's in-app link and a real
		// obsidian:// link both 404 for every vault whose display name differs
		// from its key.
		if strings.EqualFold(vault.Name, vaultName) || strings.EqualFold(vault.VaultName, vaultName) {
			return vault, nil
		}
	}
	glog.Warningf("unknown vault: %s", vaultName)
	return board.Vault{}, NotFoundError{Message: "Unknown vault: " + vaultName}
}

// newRenderer builds the vault-markdown renderer over the page's link and embed
// maps, so a link to a page in any folder resolves. The requested page is
// preferred for its own link target and embed source.
func newRenderer(
	vaultName string,
	pagePath string,
	pageName string,
	page *vaultapi.Page,
) markdown.Renderer {
	return markdown.New(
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
}

// splitPagePath validates the vault-relative path before any read and splits it
// into the pages directory and the bare page name.
func splitPagePath(pagePath string) (string, string, error) {
	if pagePath == "" || strings.HasPrefix(pagePath, "/") || !strings.HasSuffix(pagePath, ".md") {
		return "", "", NotFoundError{Message: "Page not found: " + pagePath}
	}
	segments := strings.Split(pagePath, "/")
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." {
			return "", "", NotFoundError{Message: "Page not found: " + pagePath}
		}
	}
	name := strings.TrimSuffix(segments[len(segments)-1], ".md")
	if name == "" {
		return "", "", NotFoundError{Message: "Page not found: " + pagePath}
	}
	return strings.Join(segments[:len(segments)-1], "/"), name, nil
}
