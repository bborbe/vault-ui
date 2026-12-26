// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/mxschmitt/playwright-go"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// Flagging re-orders the lane: the card moves up, the lane must not.
var _ = Describe("the lane's scroll position", func() {
	It("stays where it is when a card is flagged", func() {
		const total = 30
		title := func(i int) string { return fmt.Sprintf("Lane Scroll %02d", i) }
		for i := 0; i < total; i++ {
			path := filepath.Join(vaultPath, "25 Tasks", title(i)+".md")
			body := "---\npage_type: task\nstatus: in_progress\nphase: ai_review\npriority: 2\n---\nTags: [[Task]]\n\n---\n\nLane scroll fixture.\n"
			Expect(os.WriteFile(path, []byte(body), 0o600)).To(Succeed())
			DeferCleanup(func() { _ = os.Remove(path) })
		}

		page := newPage("/?view=tasks&status=in_progress")
		defer func() { _ = page.Close() }()
		fixtures := "#cards-ai_review .task-card:has(.task-title-link:text-matches('^Lane Scroll'))"
		Eventually(func() int { return countOf(page, fixtures) }, "15s", "250ms").Should(Equal(total))

		lane := page.Locator("#cards-ai_review")
		number := func(script string, arg any) int {
			value, err := lane.Evaluate(script, arg)
			ExpectWithOffset(1, err).NotTo(HaveOccurred())
			var n int
			_, err = fmt.Sscan(fmt.Sprint(value), &n)
			ExpectWithOffset(1, err).NotTo(HaveOccurred())
			return n
		}
		scrollTop := func() int { return number(`l => Math.round(l.scrollTop)`, nil) }
		index := func(name string) int {
			return number(`(l, name) => [...l.querySelectorAll(".task-card")].findIndex(
				c => c.querySelector(".task-title-link").textContent.trim() === name)`, name)
		}

		target := title(20)
		// Put the target near the top of the visible lane, then let the browser
		// paint, so it has picked the anchor it would follow.
		number(`(l, name) => { const c = [...l.querySelectorAll(".task-card")].find(
			c => c.querySelector(".task-title-link").textContent.trim() === name);
			l.scrollTop += c.getBoundingClientRect().top - l.getBoundingClientRect().top - 20;
			return new Promise(done => requestAnimationFrame(() => requestAnimationFrame(() => done(0)))) }`, target)
		before := scrollTop()
		Expect(before).To(BeNumerically(">", 500), "the lane is scrolled")
		Expect(index(target)).To(BeNumerically(">", 0))

		card := page.Locator(fmt.Sprintf(".task-card:has(.task-title-link:text-is('%s'))", target))
		// A real write takes a moment, and by then the mouse has left the card.
		// Both matter: a card that moves while it is hovered changes its
		// transform, which suppresses the browser's scroll anchoring and hides
		// the jump this spec guards against.
		Expect(page.Route("**/api/tasks/**", func(route playwright.Route) {
			if route.Request().Method() == "PATCH" {
				time.Sleep(700 * time.Millisecond)
			}
			_ = route.Continue()
		})).To(Succeed())
		Expect(card.Locator(".flag-btn").First().Click()).To(Succeed())
		Expect(page.Mouse().Move(0, 0)).To(Succeed())

		Eventually(func() int { return index(target) }, "15s", "100ms").Should(Equal(0), "the card moves up")
		Consistently(scrollTop, "2s", "200ms").Should(Equal(before), "the lane does not")
	})
})
