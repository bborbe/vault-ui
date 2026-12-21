// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build e2e

package e2e

import (
	"regexp"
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
		Eventually(func() int { return rec.len() }, "10s", "200ms").Should(BeNumerically(">=", 2))
		Expect(rec.joined()).To(ContainSubstring("running:PATCH"))
		Expect(rec.joined()).To(ContainSubstring("reconcile:POST"))
		Expect(rec.joined()).NotTo(ContainSubstring("run:"),
			"the toggle must not call the direct run route")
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
	ExpectWithOffset(1, page.Route(runningRoutePattern, fulfilJSON(202,
		`{"status":"success","task_id":"x","running":true,"running_set":true}`))).To(Succeed())
	ExpectWithOffset(1, page.Route(reconcileRoutePattern, fulfilJSON(200,
		`{"result":"opened","action":"open","detail":"created session s1","session_id":"s1"}`))).To(Succeed())
	ExpectWithOffset(1, page.Route(jumpRoutePattern, fulfilJSON(200, `{"ok":true}`))).To(Succeed())

	return func() {
		ExpectWithOffset(1, errs.len()).To(Equal(0),
			"route fulfil failed: %s", errs.joined())
	}
}
