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
// The stub answers a plain 503 — not vault-api's boot gate, which the queue
// holds and retries until the write lands. A non-starting 503 is a refusal, so
// the queue does not retry it and the write fails on its first attempt.
// `armStubWriteRefusals` is stub-side state, not a per-process hook, so this
// scenario runs against the suite's shared binary — unlike the lapsed-overlay
// case, which needs `VAULT_UI_WRITE_FAULT_DELAY` and therefore its own process.
//
// The refusal renders in two places: the toast carries `failure.reason` — the
// vault-api refusal body — and the sync row carries `entry.title` plus the same
// reason. Both are asserted.
//
// This is a **regression guard, not the discriminator.** The board sets
// `failedTitle = named ? cardTitle(named) : failure.task_id`, but on this
// harness every fixture's item id IS its file-name stem and its title, so the
// row renders the same string whether or not the card was resolved — the
// title/id distinction is unobservable here, and asserting it would prove
// nothing. What this spec can establish is that the refusal reaches the
// operator once, in the right places, carrying the server's reason.
var _ = Describe("Scenario: a write the board cannot apply raises one refusal", func() {
	It("names the card in the sync row and the server's reason in the toast", func() {
		// Its own card: the read-path hold spec flags Sessionless Fixture Task and
		// leaves it flagged in the pending overlay for its TTL, so a refusal spec
		// on the same card would click it off and send a clear write — which is a
		// no-op against the unflagged file and never reaches the stub's refusal.
		const title = "Refusal Fixture Task"
		// The seeded row is `status: in_progress` / `phase: execution`, so a flag
		// write composes no status promotion and reaches the queue instead of
		// being refused synchronously on the request path.

		// The next write answers a plain 503 (not the boot gate, which is held):
		// that is a refusal, so the queue does not retry it and the write fails
		// on its first attempt, publishing the refusal once. The extra armed
		// refusals are harmless. Disarm afterwards: the knob is suite-wide state,
		// and a spec that leaves it armed fails every later spec's writes.
		armStubWriteRefusals(3)
		DeferCleanup(func() { armStubWriteRefusals(0) })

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
			"the refusal row names the card")

		rowText, err := row.InnerText()
		Expect(err).NotTo(HaveOccurred())
		Expect(rowText).To(ContainSubstring("503"),
			"the row carries the same refusal reason as the toast")

		rowTitle, err := row.Locator(".sync-title").InnerText()
		Expect(err).NotTo(HaveOccurred())
		Expect(rowTitle).To(Equal(title),
			"the row shows the card's name in its title element")
	})
})

// Scenario: a queued write that meets vault-api's boot gate is held and still
// lands, with no failure published.
//
// A mutation's first step is a read (`find task`) that answers
// `StatusError{Code:503, Starting:true}`, while the write's own PATCH answers
// `WriteError{Starting:true}`; both are the boot gate and both must be held.
//
// The harness `/readiness` is hardcoded `{"ready":true}`, so the hold resolves on
// its first poll — these specs cover read/write-path classification + hold +
// re-apply, not a duration.
var _ = Describe("Scenario: a write held at the boot gate still lands", func() {
	It("holds a write whose first read answers the boot answer, then lands it", func() {
		const title = "Sessionless Fixture Task"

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

		// Armed only once the card has rendered, so the source cache is warm and
		// the flag route's phase-guard Show read is served from cache rather than
		// consuming this one failure.
		armStubPageReadFailures(1)
		DeferCleanup(func() { armStubPageReadFailures(0) })

		Expect(card.Locator(".flag-btn").First().Click()).To(Succeed())

		Eventually(func() int {
			count, err := card.Locator(".flag-btn.flagged").Count()
			if err != nil {
				return 0
			}
			return count
		}, "20s", "250ms").Should(Equal(1),
			"the held write re-applies and the card shows the flagged state")

		Expect(stubPageReadFailuresConsumed()).To(Equal(1),
			"the queued write's first read met the 503 boot answer")
		Consistently(func() int {
			return countOf(page, ".toast.error") + countOf(page, ".sync-row-failed")
		}, "2s", "250ms").Should(Equal(0),
			"a held write publishes no failure")
	})

	It("holds a write whose PATCH answers the boot answer, then lands it", func() {
		// This spec uses its own card because the read-path spec's landed write
		// leaves Sessionless Fixture Task flagged in the pending overlay for its
		// TTL, so a second spec on the same card would toggle it off.
		const title = "Second Hold Fixture Task"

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

		armStubWriteFailures(1)
		DeferCleanup(func() { armStubWriteFailures(0) })

		Expect(card.Locator(".flag-btn").First().Click()).To(Succeed())

		Eventually(func() int {
			count, err := card.Locator(".flag-btn.flagged").Count()
			if err != nil {
				return 0
			}
			return count
		}, "20s", "250ms").Should(Equal(1),
			"the held write re-applies and the card shows the flagged state")

		Consistently(func() int {
			return countOf(page, ".toast.error") + countOf(page, ".sync-row-failed")
		}, "2s", "250ms").Should(Equal(0),
			"a held write publishes no failure")
	})
})
