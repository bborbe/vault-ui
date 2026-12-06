// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build e2e

package e2e

import (
	"net/http"

	"github.com/mxschmitt/playwright-go"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// flaggedFixtureTasks are the five seeded cards that carry `flag: true`. The
// wrapper classifies each one differently, so each must render its own marker.
var flaggedFixtureTasks = []string{
	"Broken Fixture Task",
	"Waiting Fixture Task",
	"Waiting On Operator Fixture Task",
	"Running Fixture Task",
	"Excluded Fixture Task",
}

// markerCount counts elements matching markerClass inside the card titled title.
func markerCount(page playwright.Page, title, markerClass string) int {
	return countOf(page, ".task-card:has-text('"+title+"') ."+markerClass)
}

// Scenario: the board joins claude-wrapper's flagged-state verdict to each
// flagged row and renders a marker for the verdict. The wrapper read stays
// server-side — the browser never calls it directly — so this drives the full
// Go-to-JSON-to-React path with the stub answering for the wrapper.
var _ = Describe("Scenario 003: flagged rows show their wrapper state", func() {
	It("renders the marker for each non-running state on its flagged card", func() {
		page := newPage("/")
		defer func() { _ = page.Close() }()

		// Broken: the marker class and its label.
		Eventually(func() int {
			return markerCount(page, "Broken Fixture Task", "flagged-state-broken")
		}, "15s", "500ms").Should(Equal(1), "the broken card shows its broken marker")
		Eventually(func() string {
			label, err := page.Locator(
				".task-card:has-text('Broken Fixture Task') .flagged-state-label",
			).InnerText()
			if err != nil {
				return ""
			}
			return label
		}, "15s", "500ms").Should(Equal("broken"))

		Eventually(func() int {
			return markerCount(page, "Waiting Fixture Task", "flagged-state-waiting")
		}, "15s", "500ms").Should(Equal(1), "the waiting card shows its waiting marker")

		Eventually(func() int {
			return markerCount(
				page, "Waiting On Operator Fixture Task", "flagged-state-waiting-on-operator",
			)
		}, "15s", "500ms").Should(Equal(1),
			"the waiting-on-operator card shows its own marker")

		// No marker for a running, an excluded or an unflagged card. Each wait
		// requires the card to exist AND carry no marker, so a zero read on an
		// unrendered board is not mistaken for a passing absence.
		for _, title := range []string{
			"Running Fixture Task",
			"Excluded Fixture Task",
			"Unflagged Fixture Task",
		} {
			Eventually(func() bool {
				return countOf(page, ".task-card:has-text('"+title+"')") == 1 &&
					countOf(page, ".task-card:has-text('"+title+"') [class*=\"flagged-state-\"]") == 0
			}, "15s", "500ms").Should(BeTrue(), "%s must render no marker", title)
		}
	})

	It("renders state unknown on every flagged card when the wrapper is down", func() {
		setFlaggedStatesStub(http.StatusServiceUnavailable, `503 no-tick-yet`)
		DeferCleanup(resetFlaggedStatesStub)

		page := newPage("/")
		defer func() { _ = page.Close() }()

		// The 35s window covers the store's 20s refresh: the verdict set empties
		// on the next read and the marker falls back to unknown.
		for _, title := range flaggedFixtureTasks {
			Eventually(func() int {
				return markerCount(page, title, "flagged-state-unknown")
			}, "35s", "1s").Should(Equal(1), "the %s card shows state unknown", title)
			for _, class := range []string{
				"flagged-state-broken",
				"flagged-state-waiting",
				"flagged-state-waiting-on-operator",
			} {
				Expect(markerCount(page, title, class)).To(Equal(0),
					"the %s card must show no classified marker while the wrapper is down", title)
			}
		}

		// The unflagged card still shows no marker: it was never eligible.
		Eventually(func() int {
			return countOf(page, ".task-card:has-text('Unflagged Fixture Task')")
		}, "15s", "500ms").Should(Equal(1))
		Expect(countOf(page,
			".task-card:has-text('Unflagged Fixture Task') [class*=\"flagged-state-\"]")).
			To(Equal(0), "an unflagged card renders no marker even while the wrapper is down")
	})

	It("renders state unknown for a family that has not ticked", func() {
		setFlaggedStatesStub(http.StatusOK, `{"families":[{"family":"fixture","ticked":false,`+
			`"ticked_at":"","counts":{},"total":0,"rows":[`+
			`{"key":"fixture/task/Broken Fixture Task","state":"broken","reason":"progress-stalled"},`+
			`{"key":"fixture/task/Waiting Fixture Task","state":"waiting","reason":"parked-until"},`+
			`{"key":"fixture/task/Waiting On Operator Fixture Task","state":"waiting-on-operator","reason":"parked-on-pr"},`+
			`{"key":"fixture/task/Running Fixture Task","state":"running","reason":""},`+
			`{"key":"fixture/task/Excluded Fixture Task","state":"excluded","reason":""}]}]}`)
		DeferCleanup(resetFlaggedStatesStub)

		page := newPage("/")
		defer func() { _ = page.Close() }()

		// An unticked family's rows are never indexed, so every flagged card
		// reads unknown — the same fallback as a wrapper that cannot be reached.
		for _, title := range flaggedFixtureTasks {
			Eventually(func() int {
				return markerCount(page, title, "flagged-state-unknown")
			}, "35s", "1s").Should(Equal(1), "the %s card shows state unknown", title)
			for _, class := range []string{
				"flagged-state-broken",
				"flagged-state-waiting",
				"flagged-state-waiting-on-operator",
			} {
				Expect(markerCount(page, title, class)).To(Equal(0),
					"the %s card must show no classified marker for an unticked family", title)
			}
		}

		Eventually(func() int {
			return countOf(page, ".task-card:has-text('Unflagged Fixture Task')")
		}, "15s", "500ms").Should(Equal(1))
		Expect(countOf(page,
			".task-card:has-text('Unflagged Fixture Task') [class*=\"flagged-state-\"]")).
			To(Equal(0), "an unflagged card renders no marker for an unticked family")
	})
})
