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

// Scenario: a write the board cannot apply is reported once, and the report
// names the card rather than the item id.
//
// The queue retries a transient failure three times, so the stub has to fail
// all three attempts: a knob that fails once and then succeeds retries into a
// success and never raises the refusal. `armStubWriteFailures` is stub-side
// state, not a per-process hook, so this scenario runs against the suite's
// shared binary — unlike the lapsed-overlay case, which needs
// `VAULT_UI_WRITE_FAULT_DELAY` and therefore its own process.
//
// The two halves of the refusal render in two different places, and asserting
// the wrong one is how this scenario would pass against a broken board:
//
//   - the toast carries `failure.reason` — the vault-api refusal body — never
//     the title;
//   - the sync row carries `entry.title`, which is the card title only when the
//     board resolved the card, and falls back to the raw item id when it did
//     not (`App.tsx` sets `failedTitle = named ? cardTitle(named) : failure.task_id`).
//
// So the title is asserted on the row and the reason on the toast, and the item
// id is asserted absent from both.
var _ = Describe("Scenario: a write the board cannot apply raises one refusal", func() {
	It("names the card in the sync row and the server's reason in the toast", func() {
		const title = "Sessionless Fixture Task"
		// The seeded row is `status: in_progress` / `phase: execution`, so a flag
		// write composes no status promotion and reaches the queue instead of
		// being refused synchronously on the request path.

		// Every attempt of the next write answers 503, so the retry budget is
		// exhausted and the refusal is published once.
		armStubWriteFailures(3)

		page := newPage("/")
		defer func() { _ = page.Close() }()

		card := page.Locator(".task-card").Filter(
			playwright.LocatorFilterOptions{HasText: title})
		Eventually(func() int {
			count, err := card.Count()
			if err != nil {
				return 0
			}
			return count
		}, "15s", "500ms").Should(Equal(1))

		Expect(card.Locator(".flag-btn").First().Click()).To(Succeed())

		toast := page.Locator(".toast.error").First()
		Eventually(func() string {
			text, _ := toast.InnerText()
			return text
		}, "25s", "250ms").Should(ContainSubstring("Write failed:"),
			"the refusal reaches the operator as a toast")

		toastText, err := toast.InnerText()
		Expect(err).NotTo(HaveOccurred())
		Expect(toastText).To(ContainSubstring("503"),
			"the toast carries the vault-api refusal body, not just the status word")
		Expect(toastText).NotTo(ContainSubstring(title),
			"the toast carries failure.reason only; the title belongs to the sync row")

		Expect(page.Locator(".sync-badge").First().Click()).To(Succeed())
		row := page.Locator(".sync-row-failed").First()
		Eventually(func() string {
			text, _ := row.InnerText()
			return text
		}, "10s", "250ms").Should(ContainSubstring(title),
			"the row names the card, which only happens when the board resolved it")

		rowText, err := row.InnerText()
		Expect(err).NotTo(HaveOccurred())
		Expect(rowText).To(ContainSubstring("503"),
			"the row carries the same refusal reason as the toast")

		// The row's title element carries the resolved card title exactly. An
		// exact match is what distinguishes a resolved card from the fallback
		// (`entry.title = failure.task_id`), without this spec having to know the
		// item id's format — a guessed id string would make an absence assertion
		// pass for the wrong reason.
		rowTitle, err := row.Locator(".sync-title").InnerText()
		Expect(err).NotTo(HaveOccurred())
		Expect(rowTitle).To(Equal(title),
			"the row shows the card's title, not the item id the board falls back to")
	})
})
