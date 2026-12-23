// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"

	"github.com/mxschmitt/playwright-go"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// Scenario: the terminal tab of a running session can be closed and opened again
// from its card. The session fields and both routes are stubbed in the browser:
// the fixture has no claude-wrapper, and no real terminal may move here.
var _ = Describe("Scenario: detach and reattach a session's terminal tab", func() {
	It("swaps Detach for Reattach and back, and shows a refusal's reason", func() {
		const title = "Sessionless Fixture Task"
		page, err := browser.NewPage()
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = page.Close() }()

		var attached, refuse atomic.Bool
		attached.Store(true)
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
				row["session_type"] = "interactive"
				row["detachable"] = true
				row["jump_pane"] = nil
				if attached.Load() {
					row["jump_pane"] = "7"
				}
			}
			// RouteFulfillOptions.Body is `any`: bytes here and a string below both compile.
			Expect(route.Fulfill(playwright.RouteFulfillOptions{Response: response, Body: mustJSON(rows)})).
				To(Succeed())
		})).To(Succeed())
		rec := &recorder{}
		Expect(page.Route(regexp.MustCompile(`/api/tasks/[^/]+/(attach|detach)\?`), func(route playwright.Route) {
			defer GinkgoRecover()
			action := "attach"
			if strings.Contains(route.Request().URL(), "/detach?") {
				action = "detach"
			}
			rec.add(route.Request().Method() + ":" + action)
			options := playwright.RouteFulfillOptions{Status: playwright.Int(204)}
			if refuse.Load() {
				options = playwright.RouteFulfillOptions{
					Status: playwright.Int(409), ContentType: playwright.String("application/json"),
					Body: `{"detail":"the session is not running any more"}`,
				}
			} else {
				attached.Store(action == "attach")
			}
			Expect(route.Fulfill(options)).To(Succeed())
		})).To(Succeed())

		card := page.Locator(".task-card").Filter(playwright.LocatorFilterOptions{HasText: title})
		buttons := func() string {
			texts, err := card.Locator(".jump-btn, .session-tab-btn").AllInnerTexts()
			if err != nil {
				return err.Error()
			}
			return strings.Join(texts, ",")
		}
		load := func() {
			_, err := page.Goto(baseURL+"/", playwright.PageGotoOptions{WaitUntil: playwright.WaitUntilStateLoad})
			Expect(err).NotTo(HaveOccurred())
		}

		load()
		Eventually(buttons, "15s", "200ms").Should(Equal("Jump,Detach"))
		// Every control must lie inside the card: a cut-off button is still "visible" to
		// a selector, and cannot be read or clicked by the operator.
		inside, err := card.Evaluate(`card => {
			const box = card.getBoundingClientRect();
			return [...card.querySelectorAll("button")].every((b) => {
				const r = b.getBoundingClientRect();
				return r.left >= box.left && r.right <= box.right && r.bottom <= box.bottom;
			});
		}`, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(inside).To(BeTrue(), "a control is cut off at the card edge")
		shot(card, "tab-open")
		Expect(card.Locator(".detach-btn").Click()).To(Succeed())
		Eventually(func() int { return countOf(page, "text=Tab closed. The session keeps running.") }, "5s", "100ms").
			Should(Equal(1))
		shot(card, "detached-toast")

		load()
		Eventually(buttons, "15s", "200ms").Should(Equal("Reattach"))
		Expect(card.Locator(".mode-badge").InnerText()).To(ContainSubstring("no tab"))
		shot(card, "no-tab")
		refuse.Store(true)
		Expect(card.Locator(".attach-btn").Click()).To(Succeed())
		Eventually(func() int { return countOf(page, "text=the session is not running any more") }, "5s", "100ms").
			Should(Equal(1))
		refuse.Store(false)
		Expect(card.Locator(".attach-btn").Click()).To(Succeed())
		Eventually(rec.joined, "5s", "100ms").Should(ContainSubstring("POST:attach"))

		load()
		Eventually(buttons, "15s", "200ms").Should(Equal("Jump,Detach"))
	})
})

func mustJSON(value any) []byte {
	raw, err := json.Marshal(value)
	Expect(err).NotTo(HaveOccurred())
	return raw
}

// shot saves a screenshot when SESSION_TAB_SHOTS names a directory, for a look at
// the layout.
func shot(card playwright.Locator, name string) {
	dir := os.Getenv("SESSION_TAB_SHOTS")
	if dir == "" {
		return
	}
	_, err := card.Screenshot(playwright.LocatorScreenshotOptions{
		Path: playwright.String(filepath.Join(dir, name+".png")),
	})
	Expect(err).NotTo(HaveOccurred())
}
