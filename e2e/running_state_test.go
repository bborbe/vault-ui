// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build e2e

package e2e

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// Scenario: each non-terminal card shows what its page wants to run and what
// its session is actually doing, with a pending marker when the two disagree.
var _ = Describe("Scenario: cards show wanted state, session state and pending marker", func() {
	It("renders each fixture card's wanted state, session state and pending marker", func() {
		page := newPage("/")
		defer func() { _ = page.Close() }()

		// Running wanted: the page wants a session running and none is live, so
		// the pending marker appears.
		Eventually(func() bool {
			return countOf(page, ".task-card:has-text('Running Wanted Fixture Task')") == 1 &&
				countOf(page, ".task-card:has-text('Running Wanted Fixture Task') .wanted-state[data-wanted=\"running\"]") == 1 &&
				countOf(page, ".task-card:has-text('Running Wanted Fixture Task') .session-state[data-session-state=\"none\"]") == 1 &&
				countOf(page, ".task-card:has-text('Running Wanted Fixture Task') .pending-marker") == 1
		}, "15s", "500ms").Should(BeTrue(), "the running-wanted card shows running, none and one pending marker")

		Eventually(func() string {
			label, err := page.Locator(
				".task-card:has-text('Running Wanted Fixture Task') .wanted-state",
			).InnerText()
			if err != nil {
				return ""
			}
			return label
		}, "15s", "500ms").Should(Equal("running"))

		// Stopped wanted: the page says stop and no session is live, so the two
		// agree and no marker appears.
		Eventually(func() bool {
			return countOf(page, ".task-card:has-text('Stopped Wanted Fixture Task')") == 1 &&
				countOf(page, ".task-card:has-text('Stopped Wanted Fixture Task') .wanted-state[data-wanted=\"stopped\"]") == 1 &&
				countOf(page, ".task-card:has-text('Stopped Wanted Fixture Task') .session-state[data-session-state=\"none\"]") == 1 &&
				countOf(page, ".task-card:has-text('Stopped Wanted Fixture Task') .pending-marker") == 0
		}, "15s", "500ms").Should(BeTrue(), "the stopped-wanted card shows stopped, none and no pending marker")

		// Sessionless: the page carries no running key, so the wanted state is
		// unset and no marker appears.
		Eventually(func() bool {
			return countOf(page, ".task-card:has-text('Sessionless Fixture Task')") == 1 &&
				countOf(page, ".task-card:has-text('Sessionless Fixture Task') .wanted-state[data-wanted=\"unset\"]") == 1 &&
				countOf(page, ".task-card:has-text('Sessionless Fixture Task') .pending-marker") == 0
		}, "15s", "500ms").Should(BeTrue(), "the sessionless card shows unset and no pending marker")

		Eventually(func() string {
			label, err := page.Locator(
				".task-card:has-text('Sessionless Fixture Task') .wanted-state",
			).InnerText()
			if err != nil {
				return ""
			}
			return label
		}, "15s", "500ms").Should(Equal("not set"))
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
})
