// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build e2e

package e2e

import (
	"path/filepath"
	"time"

	"github.com/mxschmitt/playwright-go"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// The deferred-visibility rule must read the same in all three views. The live
// vault carries no deferred topics, so the assertion runs against the seeded
// fixtures: inside-window present and marked `upcoming`, past present and not,
// far-future present and marked `deferred` with its own date, undated present
// and not.
//
// The fixtures are not torn down here: other specs assert against the same
// vault, and Ginkgo orders specs across files arbitrarily. The teardown is
// proved in TestDeferredFixturesAreRemovable (harness_test.go), which runs
// without a browser and on its own temp vault.
var _ = Describe("deferred visibility across the three views", func() {
	views := []struct{ url, card, dir string }{
		{"/?view=tasks", ".task-card", "25 Tasks"},
		{"/?view=goals", ".goal-card", "24 Goals"},
		{"/?view=topics", ".topic-card", "23 Topics"},
	}

	for _, view := range views {
		view := view
		It("applies the cases in "+view.url, func() {
			page := newPage(view.url)
			defer func() { _ = page.Close() }()

			Eventually(func() int { return countOf(page, view.card) }, "15s", "500ms").
				Should(BeNumerically(">", 0), "the board fetches asynchronously")

			card := func(title string) playwright.Locator {
				return page.Locator(view.card, playwright.PageLocatorOptions{HasText: title})
			}

			inside := card("Defer Fixture Inside Window")
			Eventually(func() int {
				count, err := inside.Count()
				Expect(err).NotTo(HaveOccurred())
				return count
			}, "10s", "200ms").Should(Equal(1), "a defer inside the window is visible")
			insideClass, err := inside.GetAttribute("class")
			Expect(err).NotTo(HaveOccurred())
			Expect(insideClass).To(ContainSubstring("upcoming"), "an in-window defer is marked upcoming")
			insideBadge, err := inside.Locator(".deferred-badge").Count()
			Expect(err).NotTo(HaveOccurred())
			Expect(insideBadge).To(Equal(1), "an inside-window defer renders the badge — it is not deferred-only")

			past := card("Defer Fixture Past")
			Expect(past.Count()).To(Equal(1), "a past defer is visible")
			pastClass, err := past.GetAttribute("class")
			Expect(err).NotTo(HaveOccurred())
			Expect(pastClass).NotTo(ContainSubstring("upcoming"), "a past defer is not upcoming")
			pastBadge, err := past.Locator(".deferred-badge").Count()
			Expect(err).NotTo(HaveOccurred())
			Expect(pastBadge).To(Equal(0), "a past defer renders no badge")

			undated := card("Defer Fixture Undated")
			Expect(undated.Count()).To(Equal(1), "an undated row is visible")

			far := card("Defer Fixture Far Future")
			Eventually(func() int {
				count, err := far.Count()
				Expect(err).NotTo(HaveOccurred())
				return count
			}, "10s", "200ms").Should(Equal(1), "a defer beyond the window is visible")
			farClass, err := far.GetAttribute("class")
			Expect(err).NotTo(HaveOccurred())
			Expect(farClass).To(ContainSubstring("deferred"), "a far-future defer is marked deferred")
			farBadge, err := far.Locator(".deferred-badge").InnerText()
			Expect(err).NotTo(HaveOccurred())
			rawDefer := stubFrontmatter(
				filepath.Join(vaultPath, view.dir, "Defer Fixture Far Future.md"),
			)["defer_date"]
			Expect(rawDefer).NotTo(BeEmpty(), "the far-future fixture carries a defer_date")
			deferDate, err := time.Parse(time.RFC3339, rawDefer)
			Expect(err).NotTo(HaveOccurred())
			deferDate = deferDate.Local()
			want := "Until " + deferDate.Format("Mon 2 Jan")
			if deferDate.Year() != time.Now().Year() {
				want += deferDate.Format(" 2006")
			}
			Expect(farBadge).To(Equal(want), "the card writes the defer date in words")
		})
	}
})
