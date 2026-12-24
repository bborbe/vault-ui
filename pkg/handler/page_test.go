// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler_test

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/board"
	"github.com/bborbe/vault-ui/pkg/events"
	"github.com/bborbe/vault-ui/pkg/handler"
	"github.com/bborbe/vault-ui/pkg/pageview"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

const pageTestVault = "private-personal"

const alphaSource = `---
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

const betaSource = "---\ntitle: Beta\n---\n\n# Beta\n\nBeta body text.\n"

// pageTestVaults is a board.VaultsProvider over one fixture vault.
type pageTestVaults struct{ dir string }

func (v pageTestVaults) Vaults(context.Context) ([]board.Vault, error) {
	return []board.Vault{{
		Name:      pageTestVault,
		VaultName: pageTestVault,
		Path:      v.dir,
	}}, nil
}

// newPageFixture writes the fixture vault and returns its directory.
func newPageFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"Alpha.md": alphaSource,
		"Beta.md":  betaSource,
		"Gamma.md": "---\ntitle: Gamma\n---\n\n# Gamma\n\n![[Beta]]\n",
		"Delta.md": "---\ntitle: Delta\n---\n\n# Delta\n\n[[Nope]]\n",
		"Links.md": "---\ntitle: Links\n---\n\n# Links\n\n[[Alpha]]\n",
		"Echo.md":  "---\ntitle: Echo\n---\n\n# Echo\n\n<script>alert(1)</script>\n",
		filepath.Join("24 Goals", "Some Goal.md"): "---\ntitle: Some Goal\n---\n\n# Some Goal\n",
	}
	for name, content := range files {
		full := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatalf("create fixture dir: %v", err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatalf("write fixture %s: %v", name, err)
		}
	}
	return dir
}

// pageTestSource is a PageSource over the fixture vault. It stands in for the
// vault service: a page read answers the body plus the link and embed maps the
// renderer needs, and backlinks are not exercised by these route specs.
type pageTestSource struct{ dir string }

func (s pageTestSource) Page(
	_ context.Context,
	_ string,
	pagePath string,
) (*vaultapi.Page, error) {
	raw, err := os.ReadFile(filepath.Join(s.dir, filepath.FromSlash(pagePath)))
	if err != nil {
		return nil, vaultapi.NotFoundError{Message: "page not found: " + pagePath}
	}
	links := map[string]string{}
	embeds := map[string]string{}
	_ = filepath.WalkDir(s.dir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".md") {
			return nil
		}
		rel, relErr := filepath.Rel(s.dir, p)
		if relErr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		name := strings.TrimSuffix(d.Name(), ".md")
		links[name] = rel
		if body, readErr := os.ReadFile(p); readErr == nil {
			embeds[name] = string(body)
		}
		return nil
	})
	return &vaultapi.Page{
		Vault:   pageTestVault,
		Path:    pagePath,
		Name:    strings.TrimSuffix(path.Base(pagePath), ".md"),
		Content: string(raw),
		Links:   links,
		Embeds:  embeds,
	}, nil
}

func (s pageTestSource) Backlinks(
	context.Context, string, string,
) ([]vaultapi.Backlink, error) {
	return nil, nil
}

// newPageTestRouter builds the real router with a real page service over the
// fixture vault.
func newPageTestRouter(t *testing.T, vaultDir string) http.Handler {
	t.Helper()
	return newPageTestRouterWithSource(t, vaultDir, pageTestSource{dir: vaultDir})
}

// newPageTestRouterWithSource builds the real router over a supplied
// PageSource, so a test can observe or refuse the reads the page service makes.
func newPageTestRouterWithSource(
	t *testing.T,
	vaultDir string,
	source pageview.PageSource,
) http.Handler {
	t.Helper()
	pages := pageview.NewService(pageTestVaults{dir: vaultDir}, source)
	staticFS := fstest.MapFS{
		"index.html": {Data: []byte("<html>index</html>")},
	}
	return handler.CreateHTTPRouter(
		&fakeBoard{}, &fakeMutations{}, staticFS, events.NewHub(), pages, nil, nil,
	)
}

// countingPageSource wraps a PageSource and counts every Page and Backlinks
// call, so a refused path can be proven to cost zero reads.
type countingPageSource struct {
	inner         pageview.PageSource
	pageCalls     int
	backlinkCalls int
}

func (c *countingPageSource) Page(
	ctx context.Context, vaultName, pagePath string,
) (*vaultapi.Page, error) {
	c.pageCalls++
	return c.inner.Page(ctx, vaultName, pagePath)
}

func (c *countingPageSource) Backlinks(
	ctx context.Context, vaultName, pagePath string,
) ([]vaultapi.Backlink, error) {
	c.backlinkCalls++
	return c.inner.Backlinks(ctx, vaultName, pagePath)
}

// symlinkEscapeSource stands in for the vault service refusing a page reached
// through a symlink out of the vault: the guard lives in vault-api, so the page
// view sees a not-found and the route must answer 404.
type symlinkEscapeSource struct{}

func (symlinkEscapeSource) Page(
	_ context.Context, _ string, pagePath string,
) (*vaultapi.Page, error) {
	return nil, vaultapi.NotFoundError{Message: "symlink escapes vault: " + pagePath}
}

func (symlinkEscapeSource) Backlinks(
	context.Context, string, string,
) ([]vaultapi.Backlink, error) {
	return nil, nil
}

func doPageRequest(
	router http.Handler, method, target string,
) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(method, target, nil))
	return recorder
}

func TestPageRouteServesSPAShell(t *testing.T) {
	vaultDir := newPageFixture(t)
	router := newPageTestRouter(t, vaultDir)

	recorder := doPageRequest(
		router, http.MethodGet, "/v/private-personal/page/Alpha.md",
	)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if contentType := recorder.Header().Get("Content-Type"); contentType != "text/html; charset=utf-8" {
		t.Fatalf("Content-Type = %q", contentType)
	}
	if body := recorder.Body.String(); body != "<html>index</html>" {
		t.Fatalf("page route body = %q, want the SPA shell", body)
	}
}

func TestPageRouteRefusesNonGet(t *testing.T) {
	vaultDir := newPageFixture(t)
	router := newPageTestRouter(t, vaultDir)

	for _, method := range []string{
		http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete,
	} {
		recorder := doPageRequest(router, method, "/v/private-personal/page/Alpha.md")
		if recorder.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s status = %d, want 405", method, recorder.Code)
		}
	}
}

func TestPageContentAPIReturnsRenderedBody(t *testing.T) {
	vaultDir := newPageFixture(t)
	router := newPageTestRouter(t, vaultDir)

	recorder := doPageRequest(router, http.MethodGet, "/api/pages/private-personal/Alpha.md")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	var page api.PageResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if page.Title != "Alpha" {
		t.Fatalf("title = %q, want Alpha", page.Title)
	}
	if !strings.Contains(page.Body, "<table>") {
		t.Fatalf("body has no rendered table:\n%s", page.Body)
	}
	if !strings.Contains(page.Body, "Important Title") {
		t.Fatalf("body has no callout title:\n%s", page.Body)
	}
	if !strings.HasPrefix(page.ObsidianURL, "obsidian://open?") {
		t.Fatalf("obsidian_url = %q, want an obsidian://open? hand-off", page.ObsidianURL)
	}

	beta := doPageRequest(router, http.MethodGet, "/api/pages/private-personal/Beta.md")
	if beta.Code != http.StatusOK {
		t.Fatalf("beta status = %d, want 200", beta.Code)
	}
	var betaPage api.PageResponse
	if err := json.Unmarshal(beta.Body.Bytes(), &betaPage); err != nil {
		t.Fatalf("decode beta: %v", err)
	}
	if page.Body == betaPage.Body {
		t.Fatalf("alpha and beta bodies are identical")
	}
}

func TestPageContentAPIRefusesNonGet(t *testing.T) {
	vaultDir := newPageFixture(t)
	router := newPageTestRouter(t, vaultDir)

	for _, method := range []string{
		http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete,
	} {
		recorder := doPageRequest(
			router, method, "/api/pages/private-personal/Alpha.md",
		)
		if recorder.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s status = %d, want 405", method, recorder.Code)
		}
	}
}

func TestPageContentAPIEscapesScript(t *testing.T) {
	vaultDir := newPageFixture(t)
	router := newPageTestRouter(t, vaultDir)

	recorder := doPageRequest(router, http.MethodGet, "/api/pages/private-personal/Echo.md")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	var page api.PageResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if strings.Contains(page.Body, "<script>alert(1)</script>") {
		t.Fatalf("body carries an executable script tag:\n%s", page.Body)
	}
	if strings.Contains(page.Body, "<script") {
		t.Fatalf("body carries a literal script element:\n%s", page.Body)
	}
	if strings.Contains(page.Body, "alert(1)") {
		t.Fatalf("body carries the script text:\n%s", page.Body)
	}
	if !strings.Contains(page.Body, "<!-- raw HTML omitted -->") {
		t.Fatalf("body does not record that the raw HTML was dropped:\n%s", page.Body)
	}
}

func TestPageContentAPIMissingPageIsNotFound(t *testing.T) {
	vaultDir := newPageFixture(t)
	router := newPageTestRouter(t, vaultDir)

	recorder := doPageRequest(router, http.MethodGet, "/api/pages/private-personal/Missing.md")
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", recorder.Code)
	}
}

func TestPageTraversalCostsZeroReads(t *testing.T) {
	vaultDir := newPageFixture(t)
	source := &countingPageSource{inner: pageTestSource{dir: vaultDir}}
	router := newPageTestRouterWithSource(t, vaultDir, source)

	recorder := doPageRequest(
		router, http.MethodGet,
		"/api/pages/private-personal/../../../../etc/passwd",
	)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body = %q", recorder.Code, recorder.Body.String())
	}
	if source.pageCalls != 0 || source.backlinkCalls != 0 {
		t.Fatalf(
			"traversal caused reads: Page=%d Backlinks=%d, want 0 and 0",
			source.pageCalls, source.backlinkCalls,
		)
	}
}

func TestPageSymlinkEscapeIsNotFound(t *testing.T) {
	vaultDir := newPageFixture(t)
	router := newPageTestRouterWithSource(t, vaultDir, symlinkEscapeSource{})

	recorder := doPageRequest(router, http.MethodGet, "/api/pages/private-personal/escape.md")
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body = %q", recorder.Code, recorder.Body.String())
	}
}

func TestPageRouteEmptyPathIsNotFound(t *testing.T) {
	vaultDir := newPageFixture(t)
	router := newPageTestRouter(t, vaultDir)

	recorder := doPageRequest(router, http.MethodGet, "/v/private-personal/page/")
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body = %q", recorder.Code, recorder.Body.String())
	}
}

func TestPageContentAPIFolderPathIsNotFound(t *testing.T) {
	vaultDir := newPageFixture(t)
	router := newPageTestRouter(t, vaultDir)

	recorder := doPageRequest(
		router, http.MethodGet, "/api/pages/private-personal/24%20Goals/",
	)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body = %q", recorder.Code, recorder.Body.String())
	}
	if strings.Contains(recorder.Body.String(), "Some Goal") {
		t.Fatalf("folder path rendered a listing:\n%s", recorder.Body.String())
	}
}

func TestPageContentAPIUnknownVaultIsNotFound(t *testing.T) {
	vaultDir := newPageFixture(t)
	router := newPageTestRouter(t, vaultDir)

	recorder := doPageRequest(router, http.MethodGet, "/api/pages/nonexistent/Alpha.md")
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404, not 500; body = %q", recorder.Code, recorder.Body.String())
	}
}

func TestPageRouteFallsBackToStaticTree(t *testing.T) {
	vaultDir := newPageFixture(t)
	router := newPageTestRouter(t, vaultDir)

	recorder := doPageRequest(router, http.MethodGet, "/")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "index") {
		t.Fatalf("static fallback body = %q", recorder.Body.String())
	}
}

func TestPageStaticFallback(t *testing.T) {
	router := newRouterWithMutations(&fakeBoard{}, &fakeMutations{})

	recorder := doPageRequest(router, http.MethodGet, "/app.js")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if body := recorder.Body.String(); body != "console.log('app')" {
		t.Fatalf("static fallback body = %q, want app.js", body)
	}
}

func TestPageExistingRoutesUnchanged(t *testing.T) {
	fake := &fakeBoard{
		vaults:   []api.VaultResponse{},
		taskBody: board.TaskListBody{Identity: []byte(`{"tasks":[]}`)},
	}
	router := newRouterWithMutations(fake, &fakeMutations{})

	vaults := doPageRequest(router, http.MethodGet, "/api/vaults")
	if vaults.Code != http.StatusOK {
		t.Fatalf("/api/vaults status = %d, want 200", vaults.Code)
	}
	if body := vaults.Body.String(); body != "[]" {
		t.Fatalf("/api/vaults body = %q, want []", body)
	}

	tasks := doPageRequest(router, http.MethodGet, "/api/tasks")
	if tasks.Code != http.StatusOK {
		t.Fatalf("/api/tasks status = %d, want 200", tasks.Code)
	}
	if body := tasks.Body.String(); body != `{"tasks":[]}` {
		t.Fatalf("/api/tasks body = %q, want the board response", body)
	}
}

func TestOpenRedirectsObsidianParameters(t *testing.T) {
	vaultDir := newPageFixture(t)
	router := newPageTestRouter(t, vaultDir)

	recorder := doPageRequest(
		router, http.MethodGet, "/open?vault=private-personal&file=Alpha.md",
	)
	if recorder.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", recorder.Code)
	}
	if location := recorder.Header().Get("Location"); location != "/v/private-personal/page/Alpha.md" {
		t.Fatalf("Location = %q", location)
	}
}

func TestOpenMissingPageIsNotFound(t *testing.T) {
	vaultDir := newPageFixture(t)
	router := newPageTestRouter(t, vaultDir)

	recorder := doPageRequest(
		router, http.MethodGet, "/open?vault=private-personal&file=Missing.md",
	)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("missing page status = %d, want 404", recorder.Code)
	}
}

func TestOpenUnknownVaultIsNotFound(t *testing.T) {
	vaultDir := newPageFixture(t)
	router := newPageTestRouter(t, vaultDir)

	recorder := doPageRequest(
		router, http.MethodGet, "/open?vault=nonexistent&file=Alpha.md",
	)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("unknown vault status = %d, want 404", recorder.Code)
	}
}

func TestOpenRefusesNonGet(t *testing.T) {
	vaultDir := newPageFixture(t)
	router := newPageTestRouter(t, vaultDir)

	for _, method := range []string{
		http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete,
	} {
		recorder := doPageRequest(
			router, method, "/open?vault=private-personal&file=Alpha.md",
		)
		if recorder.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s status = %d, want 405", method, recorder.Code)
		}
	}
}

func TestOpenRedirectsEncodedNestedPath(t *testing.T) {
	vaultDir := newPageFixture(t)
	router := newPageTestRouter(t, vaultDir)

	recorder := doPageRequest(
		router, http.MethodGet,
		"/open?vault=private-personal&file=24%20Goals%2FSome%20Goal.md",
	)
	if recorder.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", recorder.Code)
	}
	want := "/v/private-personal/page/24%20Goals/Some%20Goal.md"
	if location := recorder.Header().Get("Location"); location != want {
		t.Fatalf("Location = %q, want %q", location, want)
	}
}
