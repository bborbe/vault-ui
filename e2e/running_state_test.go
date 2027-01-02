// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build e2e

package e2e

import (
	"github.com/mxschmitt/playwright-go"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// Scenario: each non-terminal card shows ONE derived operational status (the
// raw wanted/session state cluster is gone), with a mismatch exception written
// in words when the page requests a run and no session is live.
var _ = Describe("Scenario: cards show one derived operational status", func() {
	It("renders the derived status and the mismatch exception on the fixture cards", func() {
		page := newPage("/")
		defer func() { _ = page.Close() }()

		// Running wanted: the page wants a session running and none is live, so
		// the card shows Inactive with the mismatch exception in words.
		Eventually(func() bool {
			return countOf(page, ".task-card:has-text('Running Wanted Fixture Task')") == 1 &&
				countOf(page, ".task-card:has-text('Running Wanted Fixture Task') [data-operational-status][data-status-key=\"idle\"]") == 1 &&
				countOf(page, ".task-card:has-text('Running Wanted Fixture Task') .card-exception-mismatch") == 1
		}, "15s", "500ms").Should(BeTrue(), "the running-wanted card shows the idle status and a mismatch exception")

		Eventually(func() string {
			label, err := page.Locator(
				".task-card:has-text('Running Wanted Fixture Task') .card-exception-mismatch",
			).InnerText()
			if err != nil {
				return ""
			}
			return label
		}, "15s", "500ms").Should(Equal("Should be running · not live"))

		// Stopped wanted: the page says stop and no session is live, so the two
		// agree and no mismatch exception appears.
		Eventually(func() bool {
			return countOf(page, ".task-card:has-text('Stopped Wanted Fixture Task')") == 1 &&
				countOf(page, ".task-card:has-text('Stopped Wanted Fixture Task') [data-operational-status][data-status-key=\"ready\"]") == 1 &&
				countOf(page, ".task-card:has-text('Stopped Wanted Fixture Task') .card-exception-mismatch") == 0
		}, "15s", "500ms").Should(BeTrue(), "the stopped-wanted card shows Ready and no mismatch exception")

		// Sessionless: the page carries no running key, so the card is Ready
		// with no mismatch.
		Eventually(func() bool {
			return countOf(page, ".task-card:has-text('Sessionless Fixture Task')") == 1 &&
				countOf(page, ".task-card:has-text('Sessionless Fixture Task') [data-operational-status][data-status-key=\"ready\"]") == 1 &&
				countOf(page, ".task-card:has-text('Sessionless Fixture Task') .card-exception-mismatch") == 0
		}, "15s", "500ms").Should(BeTrue(), "the sessionless card shows Ready and no mismatch exception")

		// The raw badge cluster the redesign replaced is gone from every card.
		for _, sel := range []string{".wanted-state", ".session-state", ".pending-marker", ".live-badge", ".starting-badge", ".activity-age"} {
			Expect(countOf(page, ".task-card "+sel)).To(Equal(0), "the old badge %s must not render", sel)
		}
	})

	It("renders the session toggle from running and never disables it on a non-live card", func() {
		page := newPage("/")
		defer func() { _ = page.Close() }()

		// Running wanted, no live session: the toggle reads Stop, is pressed and
		// is enabled — a session that is not live never disables it.
		Eventually(func() bool {
			return countOf(page, ".task-card:has-text('Running Wanted Fixture Task') .session-toggle[aria-pressed=\"true\"][data-running=\"running\"]:not([disabled])") == 1
		}, "15s", "500ms").Should(BeTrue(), "the running-wanted toggle is pressed and enabled")

		// Stopped wanted: the toggle reads Start and is not pressed.
		Eventually(func() bool {
			return countOf(page, ".task-card:has-text('Stopped Wanted Fixture Task') .session-toggle[aria-pressed=\"false\"][data-running=\"stopped\"]:not([disabled])") == 1
		}, "15s", "500ms").Should(BeTrue(), "the stopped-wanted toggle is unpressed and enabled")

		// Sessionless: no running key, Start offered, enabled.
		Eventually(func() bool {
			return countOf(page, ".task-card:has-text('Sessionless Fixture Task') .session-toggle[aria-pressed=\"false\"][data-running=\"unset\"]:not([disabled])") == 1
		}, "15s", "500ms").Should(BeTrue(), "the sessionless toggle is unpressed and enabled")
	})

	It("opens the diagnostic popover with its labelled rows", func() {
		page := newPage("/")
		defer func() { _ = page.Close() }()

		card := page.Locator(".task-card").Filter(playwright.LocatorFilterOptions{HasText: "Sessionless Fixture Task"})
		Eventually(func() int {
			count, err := card.Count()
			if err != nil {
				return 0
			}
			return count
		}, "15s", "500ms").Should(Equal(1))

		Expect(card.Locator("[data-operational-status]").Click()).To(Succeed())
		Eventually(func() int { return countOf(page, ".operational-popover .operational-popover-row") }, "5s", "200ms").
			Should(Equal(7))
		text, err := page.Locator(".operational-popover").InnerText()
		Expect(err).NotTo(HaveOccurred())
		for _, label := range []string{"Requested", "Observed", "Last activity", "Mode", "Wait reason", "Transcript", "Session host"} {
			Expect(text).To(ContainSubstring(label))
		}
	})
})
