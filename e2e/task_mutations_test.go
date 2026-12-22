// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build e2e

package e2e

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/mxschmitt/playwright-go"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// The board posts to /api/tasks/{id}/running?vault=… and
// /api/tasks/{id}/reconcile?vault=… — query-bearing URLs. A glob like
// "**/api/tasks/*/running" does not match the query string, so the stub would
// never engage and the click would reach the real handler. A regexp is what
// actually matches.
var (
	runningRoutePattern   = regexp.MustCompile(`.*/api/tasks/[^/]+/running.*`)
	reconcileRoutePattern = regexp.MustCompile(`.*/api/tasks/[^/]+/reconcile.*`)
	jumpRoutePattern      = regexp.MustCompile(`.*/api/tasks/[^/]+/jump.*`)
)

var _ = Describe("Scenario 002: the session toggle and jumping to a task session", func() {
	It("renders the running toggle and posts the running write then the reconcile nudge", func() {
		page := newPage("/")
		defer func() { _ = page.Close() }()
		checkStubs := stubSessionRoutes(page)

		rec := &recorder{}
		page.OnRequest(func(req playwright.Request) {
			switch {
			case runningRoutePattern.MatchString(req.URL()):
				rec.add("running:" + req.Method())
			case reconcileRoutePattern.MatchString(req.URL()):
				rec.add("reconcile:" + req.Method())
			case strings.Contains(req.URL(), "/run"):
				rec.add("run:" + req.Method())
			}
		})

		card := page.Locator(".task-card").Filter(
			playwright.LocatorFilterOptions{HasText: "Sessionless Fixture Task"})
		Eventually(func() int {
			count, err := card.Count()
			if err != nil {
				return 0
			}
			return count
		}, "15s", "500ms").Should(Equal(1))

		toggle := card.Locator(".session-toggle")
		label, err := toggle.InnerText()
		Expect(err).NotTo(HaveOccurred())
		Expect(label).To(ContainSubstring("Start"),
			"a card with no running key offers Start on the toggle")

		Expect(toggle.Click()).To(Succeed())
		// The nudge waits until the read-back shows the write.
		Eventually(rec.joined, "15s", "200ms").Should(ContainSubstring("reconcile:POST"))
		Expect(rec.joined()).To(ContainSubstring("running:PATCH"))
		Expect(rec.joined()).To(ContainSubstring("reconcile:POST"))
		Expect(rec.joined()).NotTo(ContainSubstring("run:"),
			"the toggle must not call the direct run route")
		checkStubs()
	})

	It("runs a card on the operator's flag and ends it with one Unflag and stop write", func(ctx SpecContext) {
		// Its own card: other specs leave the shared sessionless card flagged.
		const title = "Flag Runs Fixture Task"
		Expect(writeFixtureTask(ctx, vaultPath, title)).To(Succeed())

		page := newPage("/")
		defer func() { _ = page.Close() }()
		checkStubs := stubSessionRoutes(page)

		rec := &recorder{}
		page.OnRequest(func(req playwright.Request) {
			switch {
			case flagRoutePattern.MatchString(req.URL()):
				body, _ := req.PostData()
				rec.add("flag:" + body)
			case runningRoutePattern.MatchString(req.URL()) && req.Method() == "PATCH":
				rec.add("running")
			case reconcileRoutePattern.MatchString(req.URL()):
				rec.add("reconcile")
			}
		})

		card := page.Locator(".task-card").Filter(
			playwright.LocatorFilterOptions{HasText: title})
		label := func() string {
			text, err := card.Locator(".session-toggle").InnerText()
			if err != nil {
				return err.Error()
			}
			return strings.TrimSpace(text)
		}
		Eventually(label, "15s", "500ms").Should(Equal("Start"))

		const flagOn = `flag:{"kind":"task","flag":true}`
		Expect(card.Locator(".flag-btn").Click()).To(Succeed())
		Eventually(rec.joined, "15s", "200ms").Should(Equal(flagOn + "; reconcile"))
		Eventually(label, "10s", "200ms").Should(Equal("Unflag and stop"))

		Expect(card.Locator(".session-toggle").Click()).To(Succeed())
		Eventually(rec.joined, "15s", "200ms").Should(Equal(
			flagOn + `; reconcile; flag:{"kind":"task","flag":false,"running":false}; reconcile`))
		Eventually(label, "10s", "200ms").Should(Equal("Start"))
		checkStubs()
	})

	It("renders no jump control on a sessionless task", func() {
		page := newPage("/")
		defer func() { _ = page.Close() }()
		checkStubs := stubSessionRoutes(page)

		card := page.Locator(".task-card").Filter(
			playwright.LocatorFilterOptions{HasText: "Sessionless Fixture Task"})
		Eventually(func() int {
			count, err := card.Count()
			if err != nil {
				return 0
			}
			return count
		}, "15s", "500ms").Should(Equal(1))

		jumps, err := card.Locator(".jump-btn").Count()
		Expect(err).NotTo(HaveOccurred())
		Expect(jumps).To(Equal(0),
			"app.js renders the jump control only for a live task with a resolved pane")
		checkStubs()
	})

	It("does not fabricate a jump control from a stubbed reconcile", func() {
		page := newPage("/")
		defer func() { _ = page.Close() }()
		checkStubs := stubSessionRoutes(page)

		Eventually(func() int { return countOf(page, ".session-toggle") }, "15s", "500ms").
			Should(BeNumerically(">", 0))
		Expect(page.Locator(".session-toggle").First().Click()).To(Succeed())

		// The stub answers 200 but creates no session and resolves no pane, so
		// the board must not start offering a jump target it does not have.
		Consistently(func() int {
			return countOf(page, ".jump-btn")
		}, "3s", "500ms").Should(Equal(0))
		checkStubs()
	})

	It("does not claim a session it did not create", func() {
		page := newPage("/")
		defer func() { _ = page.Close() }()
		checkStubs := stubSessionRoutes(page)

		rec := &recorder{}
		page.OnRequest(func(req playwright.Request) {
			if reconcileRoutePattern.MatchString(req.URL()) {
				rec.add(req.URL())
			}
		})

		Eventually(func() int { return countOf(page, ".session-toggle") }, "15s", "500ms").
			Should(BeNumerically(">", 0))
		Expect(page.Locator(".session-toggle").First().Click()).To(Succeed())
		Eventually(func() int { return rec.len() }, "10s", "200ms").Should(BeNumerically(">=", 1))

		// A stubbed 200 reports success but starts nothing, so a live status
		// here is a shown-versus-actual defect, not a slow start.
		Expect(countOf(page, "[data-status-key=\"live\"]")).To(Equal(0),
			"a stubbed reconcile must not render a live session")
		checkStubs()
	})

	It("renders every card with a title", func() {
		page := newPage("/")
		defer func() { _ = page.Close() }()

		Eventually(func() int { return countOf(page, ".task-card") }, "15s", "500ms").
			Should(BeNumerically(">", 0))

		cards := page.Locator(".task-card")
		total, err := cards.Count()
		Expect(err).NotTo(HaveOccurred())
		for i := 0; i < total; i++ {
			title, err := cards.Nth(i).InnerText()
			Expect(err).NotTo(HaveOccurred())
			Expect(strings.TrimSpace(title)).NotTo(BeEmpty(),
				"a card rendered with no text is a rendering defect")
		}
	})
})

// recorder collects strings from a Playwright dispatch goroutine. Playwright
// runs callbacks off the test goroutine, so the slice needs its own lock —
// and no Ginkgo assertion may be made from inside a callback.
type recorder struct {
	mu    sync.Mutex
	items []string
}

// add appends one value under the lock.
func (r *recorder) add(value string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.items = append(r.items, value)
}

// len reports how many values were recorded.
func (r *recorder) len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.items)
}

// first returns the first recorded value, or "".
func (r *recorder) first() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.items) == 0 {
		return ""
	}
	return r.items[0]
}

// joined renders the recorded values for a failure message.
func (r *recorder) joined() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.items, "; ")
}

// stubSessionRoutes fulfils the running, reconcile and jump routes so the suite
// never writes the fixture vault or nudges a real wrapper — that keeps
// `vault-cli` and `claude` off the harness's requirements and leaves nothing for
// AfterSuite to clean up. It returns a checker for any fulfil error, because a
// Ginkgo assertion cannot be made from inside the Playwright callback.
func stubSessionRoutes(page playwright.Page) func() {
	errs := &recorder{}
	restore := &fixturePages{original: map[string][]byte{}}
	fulfilJSON := func(status int, body string) func(playwright.Route) {
		return func(route playwright.Route) {
			if err := route.Fulfill(playwright.RouteFulfillOptions{
				Status:      playwright.Int(status),
				ContentType: playwright.String("application/json"),
				Body:        playwright.String(body),
			}); err != nil {
				errs.add(err.Error())
			}
		}
	}
	runningHandler := func(route playwright.Route) {
		// Only the write is stubbed. The read-back shares the route and goes to the
		// server, so a click counts as landed only when the page really shows it.
		if route.Request().Method() == "GET" {
			if err := route.Continue(); err != nil {
				errs.add(err.Error())
			}
			return
		}
		if err := restore.applyRunningWrite(route); err != nil {
			errs.add(err.Error())
		}
		fulfilJSON(202,
			`{"status":"success","task_id":"x","running":true,"running_set":true}`)(route)
	}
	ExpectWithOffset(1, page.Route(runningRoutePattern, runningHandler)).To(Succeed())
	flagHandler := func(route playwright.Route) {
		if err := restore.applyFlagWrite(route); err != nil {
			errs.add(err.Error())
		}
		fulfilJSON(202, `{"status":"success","task_id":"x"}`)(route)
	}
	ExpectWithOffset(1, page.Route(flagRoutePattern, flagHandler)).To(Succeed())
	ExpectWithOffset(1, page.Route(reconcileRoutePattern, fulfilJSON(200,
		`{"result":"opened","action":"open","detail":"created session s1","session_id":"s1"}`))).To(Succeed())
	ExpectWithOffset(1, page.Route(jumpRoutePattern, fulfilJSON(200, `{"ok":true}`))).To(Succeed())
	DeferCleanup(func() {
		Expect(restore.restoreAll()).To(Succeed())
	})

	return func() {
		ExpectWithOffset(1, errs.len()).To(Equal(0),
			"route fulfil failed: %s", errs.joined())
	}
}

// fixturePages remembers the original bytes of every fixture page the running
// stub modifies, so DeferCleanup can put them back even after a failed spec.
type fixturePages struct {
	mu       sync.Mutex
	original map[string][]byte
}

// applyRunningWrite lands a stubbed running PATCH on the fixture page so the
// board's read-back sees the written value.
func (f *fixturePages) applyRunningWrite(route playwright.Route) error {
	req := route.Request()
	if req.Method() != "PATCH" {
		return nil
	}
	id, running, err := parseRunningRequest(req)
	if err != nil {
		return err
	}
	return f.rewrite(id, map[string]string{"running": strconv.FormatBool(running)})
}

// applyFlagWrite lands a stubbed flag PATCH on the fixture page the way
// vault-api does: the operator's flag brings its provenance and
// `running: true`, and `running` moves on an unflag only when the request
// names it.
func (f *fixturePages) applyFlagWrite(route playwright.Route) error {
	req := route.Request()
	id, err := requestTaskID(req, "flag")
	if err != nil {
		return err
	}
	var body struct {
		Flag    bool  `json:"flag"`
		Running *bool `json:"running"`
	}
	if err := req.PostDataJSON(&body); err != nil {
		return fmt.Errorf("decode flag body: %w", err)
	}
	fields := map[string]string{"flag": strconv.FormatBool(body.Flag), "flag_set_by": ""}
	if body.Flag {
		fields["flag_set_by"] = "operator"
		fields["running"] = "true"
	} else if body.Running != nil {
		fields["running"] = strconv.FormatBool(*body.Running)
	}
	return f.rewrite(id, fields)
}

// rewrite sets the frontmatter fields on one fixture task page in one file
// write, remembering the original bytes.
func (f *fixturePages) rewrite(id string, fields map[string]string) error {
	path := filepath.Join(vaultPath, "25 Tasks", id+".md")
	f.mu.Lock()
	defer f.mu.Unlock()
	original, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read fixture page %s: %w", path, err)
	}
	updated := string(original)
	for key, value := range fields {
		if updated, err = setFrontmatterField(updated, key, value); err != nil {
			return fmt.Errorf("rewrite frontmatter %s: %w", path, err)
		}
	}
	if _, seen := f.original[path]; !seen {
		f.original[path] = original
	}
	if err := writeFileAtomic(path, []byte(updated)); err != nil {
		return fmt.Errorf("write fixture page %s: %w", path, err)
	}
	return nil
}

func (f *fixturePages) restoreAll() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for path, original := range f.original {
		if err := writeFileAtomic(path, original); err != nil {
			return fmt.Errorf("restore fixture page %s: %w", path, err)
		}
	}
	return nil
}

// requestTaskID reads the task id out of a /api/tasks/{id}/{action} request.
func requestTaskID(req playwright.Request, action string) (string, error) {
	parsed, err := url.Parse(req.URL())
	if err != nil {
		return "", fmt.Errorf("parse %s url: %w", action, err)
	}
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(parts) < 4 || parts[len(parts)-1] != action {
		return "", fmt.Errorf("unexpected %s path %q", action, parsed.Path)
	}
	id, err := url.PathUnescape(parts[len(parts)-2])
	if err != nil {
		return "", fmt.Errorf("unescape task id: %w", err)
	}
	return id, nil
}

func parseRunningRequest(req playwright.Request) (string, bool, error) {
	id, err := requestTaskID(req, "running")
	if err != nil {
		return "", false, err
	}
	var body struct {
		Running bool `json:"running"`
	}
	if err := req.PostDataJSON(&body); err != nil {
		return "", false, fmt.Errorf("decode running body: %w", err)
	}
	return id, body.Running, nil
}

// setFrontmatterField replaces the key's line in the page frontmatter, or
// inserts it before the closing delimiter when the key is absent.
func setFrontmatterField(content, key, value string) (string, error) {
	lines := strings.Split(content, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return "", fmt.Errorf("page has no frontmatter")
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return "", fmt.Errorf("page frontmatter is not terminated")
	}
	entry := fmt.Sprintf("%s: %s", key, value)
	replaced := false
	for i := 1; i < end; i++ {
		name, _, ok := strings.Cut(lines[i], ":")
		if !ok || strings.TrimSpace(name) != key {
			continue
		}
		lines[i] = entry
		replaced = true
		break
	}
	if !replaced {
		updated := make([]string, 0, len(lines)+1)
		updated = append(updated, lines[:end]...)
		updated = append(updated, entry)
		updated = append(updated, lines[end:]...)
		lines = updated
	}
	return strings.Join(lines, "\n"), nil
}

// writeFileAtomic writes data to a temp file in the same folder and renames it
// into place so concurrent readers never see a truncated frontmatter.
func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".fixture-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	remove := true
	defer func() {
		if remove {
			_ = os.Remove(name)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	remove = false
	return nil
}
