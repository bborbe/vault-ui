// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build e2e

package e2e

import (
	"encoding/json"
	"net/http"
	"net/url"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// Scenario: with the fixture vault-api up the board shows rows; when the event
// stream closes the board keeps its last-good rows and renders the "vault-api
// unavailable" banner. The down-state is a closed stream, not a failed poll:
// blockStreams() refuses the stream and closes the live connection while the
// list routes keep serving, so the outage is stream-only.
var _ = Describe("Scenario: vault-api outage", func() {
	It("shows the unavailable banner and keeps the row count when the stream closes", func() {
		// Up: the board serves the fixture rows from the stub vault-api.
		page := newPage("/")
		Eventually(func() int { return countOf(page, ".task-card") }, "20s", "500ms").
			Should(BeNumerically(">", 0), "the board fetches from the stub vault-api")
		// Anchor the baseline on the row set the server serves for the board's
		// own query, then wait until the DOM equals it. Reading the DOM's
		// transient count instead let a spec that ran earlier freeze the
		// baseline below the rows the server already served by the time the
		// recovery assertion ran.
		rows := servedTaskCount()
		Expect(rows).To(BeNumerically(">", 0))
		Eventually(func() int { return countOf(page, ".task-card") }, "20s", "500ms").
			Should(Equal(rows), "the board settles on the server's row set")
		// The banner is absent while the source is healthy — the half that makes
		// the down-state assertion discriminating (a permanently-rendered banner
		// would otherwise pass).
		healthyBanner := page.Locator("[data-testid='vault-api-unavailable']")
		healthyVisible, err := healthyBanner.IsVisible()
		Expect(err).NotTo(HaveOccurred())
		Expect(healthyVisible).To(BeFalse(), "the banner is absent while vault-api is up")
		defer func() { _ = page.Close() }()

		// Down: close the event stream. The board reports the outage in two
		// levels: no banner for the first 10 s, amber between 10 s and 35 s, red
		// after 35 s. No deferred unblock here: the suite's AfterEach unblocks
		// the stream if this spec fails mid-outage. The page opened before the
		// outage is never reloaded: only the wake-ups the server publishes when
		// each level changes can show its banners.
		blockStreams()
		amberBanner := page.Locator("[data-testid='vault-api-degraded']")
		redVisible := func() bool {
			visible, err := healthyBanner.IsVisible()
			return err == nil && visible
		}
		amberVisible := func() bool {
			visible, err := amberBanner.IsVisible()
			return err == nil && visible
		}
		Consistently(func() bool { return amberVisible() || redVisible() }, "5s", "250ms").
			Should(BeFalse(), "neither banner shows during the first 10 s")
		Eventually(func() bool { return amberVisible() && !redVisible() }, "15s", "250ms").
			Should(BeTrue(), "the amber banner shows from 10 s")
		Consistently(func() bool { return amberVisible() && !redVisible() }, "5s", "250ms").
			Should(BeTrue(), "the amber banner stays and the red one is not shown before 35 s")
		Eventually(func() bool { return redVisible() && !amberVisible() }, "30s", "250ms").
			Should(BeTrue(), "the red banner replaces amber after 35 s")
		Eventually(func() bool { return sourceUnavailable() }, "10s", "500ms").
			Should(BeTrue(), "the lasting outage marks the source unavailable")

		// Reload: the banner is visible and the last-good rows are unchanged.
		downPage := newPage("/")
		banner := downPage.Locator("[data-testid='vault-api-unavailable']")
		Eventually(func() bool {
			visible, err := banner.IsVisible()
			return err == nil && visible
		}, "10s", "200ms").Should(BeTrue(), "the banner renders on a load during the outage")
		Eventually(func() int { return countOf(downPage, ".task-card") }, "10s", "300ms").
			Should(Equal(rows), "the board keeps its last-good rows")
		_ = downPage.Close()

		// Recovery: unblock the stream. The EventStream reconnects within its
		// 30 s maximum backoff and clears the flag, the open page drops both
		// banners, and a fresh load renders the board with no banner.
		unblockStreams()
		Eventually(func() bool { return sourceUnavailable() }, "40s", "500ms").
			Should(BeFalse(), "the source recovers once the stream reconnects")
		Eventually(func() bool { return !amberVisible() && !redVisible() }, "10s", "200ms").
			Should(BeTrue(), "the open board drops both banners on recovery")
		recoveredPage := newPage("/")
		defer func() { _ = recoveredPage.Close() }()
		recoveredBanner := recoveredPage.Locator("[data-testid='vault-api-unavailable']")
		recoveredAmber := recoveredPage.Locator("[data-testid='vault-api-degraded']")
		Eventually(func() bool {
			visible, err := recoveredBanner.IsVisible()
			if err != nil || visible {
				return false
			}
			amber, err := recoveredAmber.IsVisible()
			return err == nil && !amber
		}, "10s", "200ms").Should(BeTrue(), "both banners are absent after the source recovers")
		Eventually(func() int { return countOf(recoveredPage, ".task-card") }, "20s", "500ms").
			Should(Equal(rows), "the rows are back after recovery")
	})
})

// boardTaskQuery mirrors buildQuery in frontend/src/App.tsx for the Tasks view:
// the view's default status set, every phase the board renders, and the 8 h
// upcoming window. The phase set is load-bearing — a query that omits `phase`
// returns rows the board's query excludes (the board sends all seven phases),
// so the count would never equal the DOM.
func boardTaskQuery() string {
	params := url.Values{}
	for _, status := range []string{"in_progress", "hold", "completed"} {
		params.Add("status", status)
	}
	for _, phase := range []string{
		"todo", "planning", "in_progress", "execution", "ai_review", "human_review", "done",
	} {
		params.Add("phase", phase)
	}
	params.Set("upcoming_hours", "8")
	return params.Encode()
}

// servedTaskCount returns the number of rows the server serves for the board's
// own Tasks query. The Tasks view renders one .task-card per returned row — its
// only client-side filter is the role chip, which is empty by default — so this
// is the count the DOM must settle on. The fixture carries no completed row, so
// the board's completed-without-completed_date hide rule never removes one.
func servedTaskCount() int {
	resp, err := http.Get(baseURL + "/api/tasks?" + boardTaskQuery())
	ExpectWithOffset(1, err).NotTo(HaveOccurred())
	defer func() { _ = resp.Body.Close() }()
	ExpectWithOffset(1, resp.StatusCode).To(Equal(http.StatusOK),
		"the board's own Tasks query must answer 200")
	var rows []json.RawMessage
	ExpectWithOffset(1, json.NewDecoder(resp.Body).Decode(&rows)).To(Succeed())
	return len(rows)
}

// sourceUnavailable reads GET /api/source-status.
func sourceUnavailable() bool {
	resp, err := http.Get(baseURL + "/api/source-status")
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	var body struct {
		Unavailable bool `json:"unavailable"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return false
	}
	return body.Unavailable
}
