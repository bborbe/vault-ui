// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mxschmitt/playwright-go"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// The flag route carries a query string, so a glob like "**/flag" would not
// match it; a regexp is what engages the stub.
var flagRoutePattern = regexp.MustCompile(`.*/api/tasks/[^/]+/flag.*`)

var _ = Describe("Scenario: the header sync badge", func() {
	It("counts an accepted write until the file's own echo lands", func(ctx SpecContext) {
		const title = "Badge Fixture Task"
		Expect(writeFixtureTask(ctx, vaultPath, title)).To(Succeed())
		// The page stays for the rest of the suite, like the other mid-run
		// fixture writes: a spec that removes a row would move the row count
		// under the outage spec, which anchors a server-side baseline and
		// compares a later DOM count against it.

		page := newPage("/")
		defer func() { _ = page.Close() }()

		// The 202 accepts the write and the stub never answers with a frame of
		// its own: only a change to the fixture file reaches the board, through
		// the watcher, as the write's echo.
		errs := &recorder{}
		Expect(page.Route(flagRoutePattern, func(route playwright.Route) {
			if err := route.Fulfill(playwright.RouteFulfillOptions{
				Status:      playwright.Int(202),
				ContentType: playwright.String("application/json"),
				Body:        playwright.String(`{"flag":true}`),
			}); err != nil {
				errs.add(err.Error())
			}
		})).To(Succeed())

		card := page.Locator(".task-card").Filter(playwright.LocatorFilterOptions{HasText: title})
		Eventually(func() int {
			count, err := card.Count()
			if err != nil {
				return 0
			}
			return count
		}, "15s", "500ms").Should(Equal(1))

		Expect(card.Locator(".flag-btn").First().Click()).To(Succeed())

		// The badge counts the write from its 202: the file has not changed yet,
		// so the board still has a pending action to show.
		Eventually(func() string {
			text, err := page.Locator(".sync-badge").InnerText()
			if err != nil {
				return ""
			}
			return text
		}, "10s", "200ms").Should(ContainSubstring("1"))
		Expect(countOf(page, ".sync-badge")).To(Equal(1),
			"the badge must be visible while the write is unconfirmed")

		// The file's own change is the echo, and it ends the pending entry.
		// vault-api writes the operator's provenance and the wanted state with it.
		written := strings.Replace(flaggedTaskBody(title, true),
			"flag: true\n", "flag: true\nflag_set_by: operator\nrunning: true\n", 1)
		Expect(written).To(ContainSubstring("running: true"))
		Expect(os.WriteFile(
			filepath.Join(vaultPath, "25 Tasks", title+".md"),
			[]byte(written),
			0o600,
		)).To(Succeed())
		Eventually(func() int {
			return countOf(page, ".sync-badge")
		}, "15s", "500ms").Should(Equal(0),
			"the badge must clear once the file carries the written value")

		Expect(errs.len()).To(Equal(0), "route fulfil failed: %s", errs.joined())
	})

	It("clears a write whose echo lands after the overlay expired", func(ctx SpecContext) {
		const title = "Late Badge Fixture Task"
		Expect(writeFixtureTask(ctx, vaultPath, title)).To(Succeed())

		page := newPage("/")
		defer func() { _ = page.Close() }()

		errs := &recorder{}
		Expect(page.Route(flagRoutePattern, func(route playwright.Route) {
			if err := route.Fulfill(playwright.RouteFulfillOptions{
				Status:      playwright.Int(202),
				ContentType: playwright.String("application/json"),
				Body:        playwright.String(`{"flag":true}`),
			}); err != nil {
				errs.add(err.Error())
			}
		})).To(Succeed())

		card := page.Locator(".task-card").Filter(playwright.LocatorFilterOptions{HasText: title})
		Eventually(func() int {
			return countOf(page, ".task-card:has-text('"+title+"')")
		}, "15s", "500ms").Should(Equal(1))
		Expect(card.Locator(".flag-btn").First().Click()).To(Succeed())
		Eventually(func() int {
			return countOf(page, ".sync-badge")
		}, "10s", "200ms").Should(Equal(1))

		// Past the overlay's 30 s TTL the write is expired but still counted.
		Consistently(func() int {
			return countOf(page, ".sync-badge")
		}, "35s", "1s").Should(Equal(1),
			"an expired write stays counted while its echo is outstanding")

		// The 15 s bound ends before the 60 s linger does, so only the echo can
		// clear the badge here.
		Expect(os.WriteFile(
			filepath.Join(vaultPath, "25 Tasks", title+".md"),
			[]byte(flaggedTaskBody(title, true)),
			0o600,
		)).To(Succeed())
		Eventually(func() int {
			return countOf(page, ".sync-badge")
		}, "15s", "500ms").Should(Equal(0),
			"a late echo must clear the badge, not orphan its row")

		Expect(errs.len()).To(Equal(0), "route fulfil failed: %s", errs.joined())
	})
})
