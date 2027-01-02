// Copyright (c) 2027 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build e2e

package e2e

import (
	"encoding/json"
	"regexp"
	"strings"
	"sync/atomic"

	"github.com/mxschmitt/playwright-go"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// Scenario: the fleet refuses to close a session, and the operator forces it. The
// session fields and the write routes are stubbed in the browser: the fixture has
// no claude-wrapper, and no real session may end here.
var _ = Describe("Scenario: force a stop the fleet refused", func() {
	It("turns Stop into Force stop after the refusal, keeps it on reload and forces once", func() {
		const title = "Sessionless Fixture Task"
		page, err := browser.NewPage()
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = page.Close() }()

		var stopped, closed atomic.Bool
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
				row["flag"] = false
				row["flag_set_by"] = ""
				row["claude_session_id"] = "s-1"
				row["session_state"] = "live"
				if closed.Load() {
					row["session_state"] = "no session"
				}
				row["running"] = !stopped.Load()
				row["running_set"] = true
			}
			Expect(route.Fulfill(playwright.RouteFulfillOptions{Response: response, Body: mustJSON(rows)})).
				To(Succeed())
		})).To(Succeed())
		rec := &recorder{}
		Expect(page.Route(regexp.MustCompile(`/api/tasks/[^/]+/(running|reconcile)\?`), func(route playwright.Route) {
			defer GinkgoRecover()
			body := map[string]any{"running": !stopped.Load(), "running_set": true}
			switch route.Request().Method() {
			case "PATCH":
				stopped.Store(true)
				body = map[string]any{"status": "success", "task_id": "t", "running": false, "running_set": true}
			case "POST":
				sent, err := route.Request().PostData()
				Expect(err).NotTo(HaveOccurred())
				if strings.Contains(sent, `"now":true`) {
					rec.add("forced")
					closed.Store(true)
					body = map[string]any{"result": "closed"}
					break
				}
				rec.add("guarded")
				body = map[string]any{"result": "refused:gate-held", "detail": "holds an unanswered operator gate"}
			}
			Expect(route.Fulfill(playwright.RouteFulfillOptions{
				ContentType: playwright.String("application/json"), Body: mustJSON(body),
			})).To(Succeed())
		})).To(Succeed())

		_, err = page.Goto(baseURL+"/", playwright.PageGotoOptions{WaitUntil: playwright.WaitUntilStateLoad})
		Expect(err).NotTo(HaveOccurred())
		button := page.Locator(".task-card").
			Filter(playwright.LocatorFilterOptions{HasText: title}).
			Locator(".session-toggle")
		label := func() string {
			text, err := button.InnerText()
			if err != nil {
				return err.Error()
			}
			return strings.TrimSpace(text)
		}
		Eventually(label, "15s", "200ms").Should(Equal("Stop"))

		Expect(button.Dblclick()).To(Succeed())
		Eventually(label, "10s", "100ms").Should(Equal("Force stop"))
		Expect(rec.joined()).NotTo(ContainSubstring("forced"), "a double-click must not force")

		_, err = page.Reload()
		Expect(err).NotTo(HaveOccurred())
		Eventually(label, "15s", "200ms").Should(Equal("Force stop"))

		Expect(button.Click()).To(Succeed())
		Eventually(rec.joined, "10s", "100ms").Should(HaveSuffix("; forced"))
		Eventually(label, "10s", "100ms").Should(Equal("Start"))
		Expect(strings.Count(rec.joined(), "forced")).To(Equal(1))
	})
})
