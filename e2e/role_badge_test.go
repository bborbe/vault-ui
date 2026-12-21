// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build e2e

package e2e

import (
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// The role badge and the Human chip answer one question the board could not:
// is this row the operator's work, or a fleet worker's? `assignee` cannot say,
// because a headless worker keeps the operator's name on the task it holds.
var _ = Describe("Scenario: the role badge and the Human quick filter", func() {
	It("renders the badge from the page's own role, and none when the page declares none", func() {
		page := newPage("/")
		defer func() { _ = page.Close() }()

		Eventually(func() int { return countOf(page, ".task-card") }, "15s", "500ms").
			Should(BeNumerically(">", 2), "the board fetches asynchronously")

		// Positive halves: each declared role renders its own badge.
		Eventually(func() int { return countOf(page, ".task-card .role-badge.role-human") },
			"10s", "300ms").Should(Equal(1))
		Expect(countOf(page, ".task-card .role-badge.role-agent")).To(Equal(1))

		human, err := page.Locator(".task-card .role-badge.role-human").InnerText()
		Expect(err).NotTo(HaveOccurred())
		Expect(human).To(ContainSubstring("human"))
		agent, err := page.Locator(".task-card .role-badge.role-agent").InnerText()
		Expect(err).NotTo(HaveOccurred())
		Expect(agent).To(ContainSubstring("agent"))

		// Absence half: the sessionless fixture declares no role, so exactly the
		// two declared badges exist on the board — a badge that always rendered
		// would make this count three.
		Expect(countOf(page, ".task-card .role-badge")).To(Equal(2))
	})

	It("filters to the human's own rows and excludes the ones that declare no role", func() {
		page := newPage("/")
		defer func() { _ = page.Close() }()

		Eventually(func() int { return countOf(page, ".task-card") }, "15s", "500ms").
			Should(BeNumerically(">", 2))

		// Control: with the chip off, both role fixtures are on the board.
		Expect(countOf(page, ".task-card")).To(BeNumerically(">", 2))

		Expect(page.Locator("#human-filter").Click()).To(Succeed())

		// Only the human's row survives; the agent's and the roleless one are gone.
		Eventually(func() int { return countOf(page, ".task-card") }, "10s", "300ms").
			Should(Equal(1))
		title, err := page.Locator(".task-card").First().InnerText()
		Expect(err).NotTo(HaveOccurred())
		Expect(title).To(ContainSubstring("Human Role Fixture Task"))

		pressed, err := page.Locator("#human-filter").GetAttribute("aria-pressed")
		Expect(err).NotTo(HaveOccurred())
		Expect(pressed).To(Equal("true"))

		// The filter is in the URL, so a reload lands on the same board.
		Expect(page.URL()).To(ContainSubstring("role=human"))

		// Toggling it off restores the full board — the chip is not a one-way door.
		Expect(page.Locator("#human-filter").Click()).To(Succeed())
		Eventually(func() int { return countOf(page, ".task-card") }, "10s", "300ms").
			Should(BeNumerically(">", 2))
	})

	It("keeps Upcoming and Sort inside More, and nowhere else", func() {
		page := newPage("/")
		defer func() { _ = page.Close() }()

		Eventually(func() int { return countOf(page, ".task-card") }, "15s", "500ms").
			Should(BeNumerically(">", 0))

		// Both quick chips are on the bar.
		Expect(countOf(page, "#live-session-filter")).To(Equal(1))
		Expect(countOf(page, "#human-filter")).To(Equal(1))

		// Positive control: opening More reveals both controls. Deleting them
		// outright must fail this assertion.
		Expect(page.Locator("#more-selector-toggle").Click()).To(Succeed())
		Eventually(func() int { return countOf(page, "#upcoming-window") }, "5s", "200ms").
			Should(Equal(1))
		Expect(countOf(page, "#sort-select")).To(Equal(1))

		// Absence half: they exist only inside the popover, never on the bar.
		Expect(countOf(page, "header > .header-controls > #upcoming-window")).To(Equal(0))
		Expect(countOf(page, "header > .header-controls > #sort-select")).To(Equal(0))
	})

	It("keeps goals and topics visible while role=human rides the URL, and hides the chip there", func() {
		// Goals and topics carry no role on the board, so the role filter is
		// scoped to the Tasks view. A URL that still carries role=human (the
		// operator's own board) must not blank either view.
		goals := newPage("/?view=goals&role=human")
		defer func() { _ = goals.Close() }()

		Eventually(func() int { return countOf(goals, ".goal-card") }, "15s", "500ms").
			Should(BeNumerically(">", 0), "a stale role=human must not blank the Goals view")
		Eventually(func() int { return countOf(goals, ".goal-card:has-text('Fixture Goal')") },
			"10s", "300ms").Should(Equal(1))
		Eventually(func() int { return countOf(goals, ".goal-card:has-text('Cross Folder Fixture')") },
			"10s", "300ms").Should(Equal(1))
		Expect(countOf(goals, "#human-filter")).To(Equal(0),
			"the role filter is a Tasks-view filter and must not be offered on Goals")

		topics := newPage("/?view=topics&role=human")
		defer func() { _ = topics.Close() }()

		Eventually(func() int { return countOf(topics, ".topic-card") }, "15s", "500ms").
			Should(BeNumerically(">", 0), "a stale role=human must not blank the Topics view")
		Expect(countOf(topics, "#human-filter")).To(Equal(0),
			"the role filter is a Tasks-view filter and must not be offered on Topics")
	})

	It("applies a live goal row_changed while role=human is active", func(ctx SpecContext) {
		// The SSE row_changed handler gates rows through matchesBoardFilters
		// too. With role=human in the URL a goal created mid-run must still
		// reach the open Goals board.
		page := newPage("/?view=goals&role=human")
		defer func() { _ = page.Close() }()

		Eventually(func() int { return countOf(page, ".goal-card") }, "15s", "500ms").
			Should(BeNumerically(">", 0))

		body := pageBody("goal", "Arrived Goal Fixture", "")
		Expect(os.WriteFile(filepath.Join(vaultPath, "24 Goals", "Arrived Goal Fixture.md"),
			[]byte(body), 0o600)).To(Succeed())

		Eventually(func() int { return countOf(page, ".goal-card:has-text('Arrived Goal Fixture')") },
			"30s", "1s").Should(Equal(1),
			"the live row_changed for a goal must not be dropped by an active role=human filter")
	})
})
