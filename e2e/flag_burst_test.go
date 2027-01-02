// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build e2e

package e2e

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/mxschmitt/playwright-go"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// flagBurstProbe records, inside the page, how long each flag write waits for
// its answer and every toast shown. The time a request spends queued for a free
// browser connection is part of its fetch, so it is counted.
const flagBurstProbe = `
window.__flagWrites = [];
window.__toasts = [];
const plainFetch = window.fetch;
window.fetch = async (...args) => {
	const isFlagWrite = (args[1] || {}).method === "PATCH" && String(args[0]).includes("/flag");
	const started = performance.now();
	const response = await plainFetch(...args);
	if (isFlagWrite) window.__flagWrites.push(Math.round(performance.now() - started));
	return response;
};
new MutationObserver((changes) => {
	for (const change of changes) for (const node of change.addedNodes) {
		if (node.classList && node.classList.contains("toast")) window.__toasts.push(node.textContent);
	}
}).observe(document, { childList: true, subtree: true });
`

// A browser opens at most six HTTP/1.1 connections to one host, and the event
// stream keeps one of them. A request that stays open until a session has
// started therefore blocks the board after about five clicks.
var _ = Describe("Scenario: flagging many cards while sessions start slowly", func() {
	It("answers every flag write at once and still reports every start", func(ctx SpecContext) {
		const cards = 10
		const sessionStart = 30 * time.Second
		armStubReconcileDelay(sessionStart)
		stubStoresFlags.Store(true)

		titles := make([]string, 0, cards)
		messages := make([]any, 0, cards)
		for i := range cards {
			title := fmt.Sprintf("Burst Fixture Task %02d", i)
			message := "created session for " + title
			if i%2 == 1 {
				title += stubRefusedSuffix
				message = "Fleet refused: no slot for " + title
			}
			titles = append(titles, title)
			messages = append(messages, message)
			Expect(writeFixtureTask(ctx, vaultPath, title)).To(Succeed())
		}

		// A page opened while the cards are still arriving can miss one, so the
		// board has to serve them all first.
		Eventually(func() int {
			resp, err := http.Get(baseURL + "/api/tasks")
			if err != nil {
				return 0
			}
			defer func() { _ = resp.Body.Close() }()
			body, _ := io.ReadAll(resp.Body)
			served := 0
			for _, title := range titles {
				if strings.Contains(string(body), `"`+title+`"`) {
					served++
				}
			}
			return served
		}, "15s", "250ms").Should(Equal(cards))

		page := newPage("/")
		defer func() { _ = page.Close() }()
		Expect(page.AddInitScript(playwright.Script{Content: playwright.String(flagBurstProbe)})).To(Succeed())
		_, err := page.Reload()
		Expect(err).NotTo(HaveOccurred())
		for _, title := range titles {
			Eventually(func() int {
				return countOf(page, ".task-card:has(.task-title-link:text-is('"+title+"'))")
			}, "15s", "250ms").Should(Equal(1), title)
		}

		began := time.Now()
		for _, title := range titles {
			Expect(page.Locator(
				".task-card:has(.task-title-link:text-is('" + title + "')) .flag-btn",
			).Click()).To(Succeed())
			time.Sleep(300 * time.Millisecond)
		}
		clicking := time.Since(began)

		recorded := func(name string) func() []any {
			return func() []any {
				value, err := page.Evaluate("window." + name)
				if err != nil {
					return nil
				}
				list, _ := value.([]any)
				return list
			}
		}
		Eventually(recorded("__flagWrites"), "90s", "250ms").Should(HaveLen(cards))
		writes := recorded("__flagWrites")()
		fmt.Fprintf(GinkgoWriter, "clicked %d cards in %s; flag writes answered after (ms): %v\n",
			cards, clicking.Round(time.Millisecond), writes)
		Expect(clicking).To(BeNumerically("<=", 5*time.Second))
		for _, ms := range writes {
			Expect(ms).To(BeNumerically("<=", 1000), "flag writes answered after (ms): %v", writes)
		}

		Eventually(recorded("__toasts"), "75s", "500ms").Should(ContainElements(messages...))
	})
})
