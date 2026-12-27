// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build e2e

package e2e

import (
	"encoding/json"
	"regexp"
	"sync/atomic"

	"github.com/mxschmitt/playwright-go"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// Scenario: the operator moves a busy headless session to a terminal from the
// card menu. The page has no `running` key, so the switch writes it too. The
// session fields and the write routes are stubbed in the browser: the fixture has
// no claude-wrapper, and no real session may move here.
var _ = Describe("Scenario: switch a session's mode from its card", func() {
	It("looks clickable, switches from the menu and shows the switch until it is done", func() {
		const title = "Sessionless Fixture Task"
		page, err := browser.NewPage()
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = page.Close() }()

		var wanted, switched atomic.Bool
		mode := func() string {
			if wanted.Load() {
				return "interactive"
			}
			return "headless"
		}
		Expect(page.Route(regexp.MustCompile(`/api/tasks(\?.*)?$`), func(route playwright.Route) {
			defer GinkgoRecover()
			response, err := route.Fetch()
			Expect(err).NotTo(HaveOccurred())
			body, err := response.Body()
			Expect(err).NotTo(HaveOccurred())
			var rows []map[string]any
			Expect(json.Unmarshal(body, &rows)).To(Succeed())
			for _, row := range rows {
				if row["title"] != title {
					continue
				}
				row["claude_session_id"] = "s-1"
				row["session_state"] = "live"
				row["session_type"] = "headless"
				if switched.Load() {
					row["session_type"] = "interactive"
				}
				row["role"] = "agent"
				// The page has no `running` key until the switch writes it.
				row["running"] = wanted.Load()
				row["running_set"] = wanted.Load()
				row["mode"] = mode()
			}
			Expect(route.Fulfill(playwright.RouteFulfillOptions{Response: response, Body: mustJSON(rows)})).
				To(Succeed())
		})).To(Succeed())
		rec := &recorder{}
		Expect(page.Route(regexp.MustCompile(`/api/tasks/[^/]+/(mode|running|reconcile)\?`), func(route playwright.Route) {
			defer GinkgoRecover()
			body := map[string]any{"running": wanted.Load(), "running_set": wanted.Load(), "mode": mode()}
			switch route.Request().Method() {
			case "PATCH":
				sent, err := route.Request().PostData()
				Expect(err).NotTo(HaveOccurred())
				Expect(sent).To(MatchJSON(`{"mode": "interactive", "running": true}`))
				rec.add("PATCH:mode")
				wanted.Store(true)
				body = map[string]any{"status": "success", "task_id": "t", "mode": "interactive"}
			case "POST":
				rec.add("POST:reconcile")
				body = map[string]any{"result": "refused:busy-target", "detail": "busy-target: mid-turn"}
			}
			Expect(route.Fulfill(playwright.RouteFulfillOptions{
				ContentType: playwright.String("application/json"), Body: mustJSON(body),
			})).To(Succeed())
		})).To(Succeed())

		_, err = page.Goto(baseURL+"/", playwright.PageGotoOptions{WaitUntil: playwright.WaitUntilStateLoad})
		Expect(err).NotTo(HaveOccurred())
		card := page.Locator(".task-card").Filter(playwright.LocatorFilterOptions{HasText: title})
		pill := card.Locator(".mode-control")
		Eventually(pill.InnerText, "15s", "200ms").Should(ContainSubstring("headless"))
		shot(card, "mode-rest")

		style := func(selector string) string {
			value, err := card.Locator(selector).Evaluate(
				`e => { const s = getComputedStyle(e); return s.cursor + "|" + s.backgroundColor + "|" + s.borderColor; }`, nil)
			Expect(err).NotTo(HaveOccurred())
			return value.(string)
		}
		pillRest, badgeRest := style(".mode-control"), style(".role-badge")
		Expect(pillRest).To(HavePrefix("pointer|"))
		Expect(badgeRest).NotTo(HavePrefix("pointer|"))
		Expect(pill.Hover()).To(Succeed())
		Expect(style(".mode-control")).NotTo(Equal(pillRest))
		shot(card, "mode-hover")
		Expect(card.Locator(".role-badge").Hover()).To(Succeed())
		Expect(style(".role-badge")).To(Equal(badgeRest))
		Expect(style(".mode-control")).To(Equal(pillRest))
		Expect(card.Locator(".flag-btn").Focus()).To(Succeed())
		Expect(page.Keyboard().Press("Tab")).To(Succeed())
		Expect(style(".mode-control")).NotTo(Equal(pillRest))

		indicator := func() int { return countOf(page, ".card-exception-switching") }
		Expect(indicator()).To(Equal(0))
		Expect(card.Locator(".menu-btn").Click()).To(Succeed())
		Expect(page.Locator(".task-menu-item", playwright.PageLocatorOptions{HasText: "Switch to interactive"}).Click()).
			To(Succeed())
		Eventually(rec.joined, "10s", "100ms").Should(Equal("PATCH:mode; POST:reconcile"))
		Eventually(func() int { return countOf(page, "text=Waiting for the current turn to end") }, "5s", "100ms").
			Should(Equal(1))
		Expect(countOf(page, "text=Fleet refused")).To(Equal(0))
		Eventually(indicator, "5s", "100ms").Should(Equal(1))
		Expect(card.Locator(".card-exception-switching").InnerText()).To(Equal("switching to interactive…"))
		shot(card, "mode-switching")
		// The toast is gone after four seconds; the card must still say it.
		Consistently(indicator, "6s", "500ms").Should(Equal(1))
		Expect(countOf(page, "text=Waiting for the current turn to end")).To(Equal(0))

		switched.Store(true)
		_, err = page.Reload()
		Expect(err).NotTo(HaveOccurred())
		Eventually(pill.InnerText, "15s", "200ms").Should(ContainSubstring("interactive"))
		Expect(indicator()).To(Equal(0))
		shot(card, "mode-switched")
	})
})
