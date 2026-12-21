// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/mxschmitt/playwright-go"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	gomegatypes "github.com/onsi/gomega/types"
)

// The board posts a flag toggle to /api/goals/{id}/flag?vault=second and
// /api/topics/{id}/flag?vault=second — query-bearing URLs. A Playwright glob
// like "**/api/goals/*/flag" does not match the query string, so the response
// is matched by regexp.
var (
	goalFlagVaultSecond  = regexp.MustCompile(`.*/api/goals/[^/]+/flag\?vault=second$`)
	topicFlagVaultSecond = regexp.MustCompile(`.*/api/topics/[^/]+/flag\?vault=second$`)
)

// Scenario: a goal and a topic flag/unflag in a non-primary vault go through
// the real vault-api (multi-vault, LOCAL_WRITE=true) and land in that vault's
// file while the same-id page in the primary vault stays byte-identical. This
// is the regression guard for the 2026-12-16 501 vault_write_unsupported: the
// stub-backed board has no goal/topic write route, so only a real vault-api
// binary can fail here.
var _ = Describe("Scenario: goal and topic writes in a non-primary vault", Ordered, func() {
	var (
		root         string
		realHome     string
		primaryPath  string
		secondPath   string
		realVaultAPI *exec.Cmd
		realBoard    *exec.Cmd
		realBoardURL string
		primaryGoal  []byte
		primaryTopic []byte
	)

	BeforeAll(func(ctx SpecContext) {
		var err error
		root, err = os.MkdirTemp("", "vault-ui-e2e-realapi-")
		Expect(err).NotTo(HaveOccurred())

		realHome = filepath.Join(root, "home")
		primaryPath = filepath.Join(root, "primary")
		secondPath = filepath.Join(root, "second")
		Expect(seedRealAPIFixture(ctx, primaryPath, secondPath)).To(Succeed())
		Expect(writeRealAPIConfig(ctx, realHome, primaryPath, secondPath)).To(Succeed())

		binary, err := installVaultAPI(ctx, vaultAPIVersion(), filepath.Join(root, "bin"))
		Expect(err).NotTo(HaveOccurred(), "build vault-api %s", vaultAPIVersion())

		port, err := freePort(ctx)
		Expect(err).NotTo(HaveOccurred())
		realVaultAPI, err = startRealVaultAPI(
			ctx, binary,
			filepath.Join(realHome, ".config", "vault-cli", "config.yaml"),
			primaryPath, port,
		)
		Expect(err).NotTo(HaveOccurred())

		realBoard, realBoardURL, err = startRealAPIBoard(
			ctx, realHome, fmt.Sprintf("http://127.0.0.1:%d", port), stubURL,
		)
		Expect(err).NotTo(HaveOccurred())

		primaryGoal, err = os.ReadFile(filepath.Join(primaryPath, "24 Goals", "Shared Goal.md"))
		Expect(err).NotTo(HaveOccurred())
		primaryTopic, err = os.ReadFile(filepath.Join(primaryPath, "23 Topics", "Shared Topic.md"))
		Expect(err).NotTo(HaveOccurred())
	})

	AfterAll(func() {
		stopProcess(realBoard)
		stopProcess(realVaultAPI)
		if root != "" {
			_ = os.RemoveAll(root)
		}
	})

	It("flags and unflags a goal and a topic in the second vault without touching the primary", func() {
		// Goal: flag, then unflag.
		goalPage := newRealAPIPage(realBoardURL, "/?view=goals&vault=second")
		defer func() { _ = goalPage.Close() }()
		goalStatuses := &recorder{}
		goalPage.OnResponse(func(resp playwright.Response) {
			if goalFlagVaultSecond.MatchString(resp.URL()) {
				goalStatuses.add(strconv.Itoa(resp.Status()))
			}
		})

		goalCard := goalPage.Locator(".goal-card").Filter(
			playwright.LocatorFilterOptions{HasText: "Shared Goal"})
		Eventually(func() int {
			count, err := goalCard.Count()
			if err != nil {
				return 0
			}
			return count
		}, "15s", "500ms").Should(Equal(1), "the second vault's goal renders on the board")

		toggleFlagAndAssert(
			goalPage, goalCard, goalStatuses,
			filepath.Join(secondPath, "24 Goals", "Shared Goal.md"),
			And(ContainSubstring("second copy"), ContainSubstring("flag: true")),
			filepath.Join(primaryPath, "24 Goals", "Shared Goal.md"), primaryGoal,
		)
		toggleFlagAndAssert(
			goalPage, goalCard, goalStatuses,
			filepath.Join(secondPath, "24 Goals", "Shared Goal.md"),
			And(ContainSubstring("second copy"), Not(ContainSubstring("flag: true"))),
			filepath.Join(primaryPath, "24 Goals", "Shared Goal.md"), primaryGoal,
		)
		Expect(goalStatuses.len()).To(BeNumerically(">=", 2),
			"the board posted both goal flag writes to the second vault")

		// Topic: flag, then unflag.
		topicPage := newRealAPIPage(realBoardURL, "/?view=topics&vault=second")
		defer func() { _ = topicPage.Close() }()
		topicStatuses := &recorder{}
		topicPage.OnResponse(func(resp playwright.Response) {
			if topicFlagVaultSecond.MatchString(resp.URL()) {
				topicStatuses.add(strconv.Itoa(resp.Status()))
			}
		})

		topicCard := topicPage.Locator(".topic-card").Filter(
			playwright.LocatorFilterOptions{HasText: "Shared Topic"})
		Eventually(func() int {
			count, err := topicCard.Count()
			if err != nil {
				return 0
			}
			return count
		}, "15s", "500ms").Should(Equal(1), "the second vault's topic renders on the board")

		toggleFlagAndAssert(
			topicPage, topicCard, topicStatuses,
			filepath.Join(secondPath, "23 Topics", "Shared Topic.md"),
			And(ContainSubstring("second copy"), ContainSubstring("flag: true")),
			filepath.Join(primaryPath, "23 Topics", "Shared Topic.md"), primaryTopic,
		)
		toggleFlagAndAssert(
			topicPage, topicCard, topicStatuses,
			filepath.Join(secondPath, "23 Topics", "Shared Topic.md"),
			And(ContainSubstring("second copy"), Not(ContainSubstring("flag: true"))),
			filepath.Join(primaryPath, "23 Topics", "Shared Topic.md"), primaryTopic,
		)
		Expect(topicStatuses.len()).To(BeNumerically(">=", 2),
			"the board posted both topic flag writes to the second vault")
	})
})

// newRealAPIPage opens path on the real-API board with a loaded DOM.
func newRealAPIPage(boardURL, path string) playwright.Page {
	page, err := browser.NewPage()
	Expect(err).NotTo(HaveOccurred())
	_, err = page.Goto(boardURL+path, playwright.PageGotoOptions{
		WaitUntil: playwright.WaitUntilStateLoad,
	})
	Expect(err).NotTo(HaveOccurred())
	return page
}

// toggleFlagAndAssert clicks the card's flag button and asserts the write:
// the field lands in the second vault's file, the board accepted the request
// with 202 and no refusal status, the primary same-id page stays byte-identical
// and no error toast appears.
func toggleFlagAndAssert(
	page playwright.Page,
	card playwright.Locator,
	statuses *recorder,
	secondFile string,
	want gomegatypes.GomegaMatcher,
	primaryFile string,
	primaryBefore []byte,
) {
	Expect(card.Locator(".flag-btn").First().Click()).To(Succeed())

	Eventually(func() string {
		body, err := os.ReadFile(secondFile)
		if err != nil {
			return "<read error: " + err.Error() + ">"
		}
		return string(body)
	}, "15s", "250ms").Should(want,
		"the write lands in the second vault's file")

	// The file can land before the browser reports the response event, so the
	// status is awaited rather than read once.
	Eventually(statuses.joined, "5s", "100ms").Should(ContainSubstring("202"),
		"the board accepted the write with 202")
	Expect(statuses.joined()).NotTo(MatchRegexp(`\b(4|5)\d\d\b`),
		"no flag write answered 4xx/5xx")

	primaryAfter, err := os.ReadFile(primaryFile)
	Expect(err).NotTo(HaveOccurred())
	Expect(primaryAfter).To(Equal(primaryBefore),
		"the same-id page in the primary vault is byte-identical")

	Consistently(func() int {
		return countOf(page, ".toast.error")
	}, "2s", "200ms").Should(Equal(0), "the write raised no refusal toast")
}
