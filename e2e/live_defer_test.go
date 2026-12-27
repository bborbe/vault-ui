// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// Scenario: a page's defer date changes while the board is open. The card must
// show the mark and take the place a fresh list load would give it, without one.
var _ = Describe("Scenario: a defer date changes while the board is open", func() {
	DescribeTable("the card takes the mark and place the list gives it",
		func(view, folder, pageType string) {
			title := "Live Defer " + pageType
			added := title + " Added"
			neighbour := title + " Neighbour"
			write := func(name string, flag bool, deferDate string) {
				GinkgoHelper()
				line := ""
				if deferDate != "" {
					line = "defer_date: \"" + deferDate + "\"\n"
				}
				path := filepath.Join(vaultPath, folder, name+".md")
				body := fmt.Sprintf(
					"---\npage_type: %s\nstatus: in_progress\nphase: execution\npriority: 2\nflag: %t\n%s---\nTags: [[Task]]\n\n---\n\nLive defer fixture.\n",
					pageType, flag, line)
				Expect(os.WriteFile(path, []byte(body), 0o600)).To(Succeed())
				DeferCleanup(func() { _ = os.Remove(path) })
			}
			// listed is the mark the server computes for the page in a list load.
			listed := func(name string) string {
				resp, err := http.Get(baseURL + "/api/" + view + "?status=in_progress&upcoming_hours=8")
				if err != nil {
					return err.Error()
				}
				defer func() { _ = resp.Body.Close() }()
				var rows []struct {
					Title    string `json:"title"`
					Upcoming bool   `json:"upcoming"`
					Deferred bool   `json:"deferred"`
				}
				if err := json.NewDecoder(resp.Body).Decode(&rows); err != nil {
					return err.Error()
				}
				for _, row := range rows {
					switch {
					case row.Title != name:
					case row.Upcoming:
						return "upcoming"
					case row.Deferred:
						return "deferred"
					default:
						return "active"
					}
				}
				return "missing"
			}
			// The flag puts the card first in its group, so its place shows the group.
			write(title, true, "")
			write(neighbour, false, "")
			Eventually(listed, "15s", "250ms").WithArguments(neighbour).Should(Equal("active"))
			Eventually(listed, "15s", "250ms").WithArguments(title).Should(Equal("active"))

			page := newPage("/?view=" + view + "&status=in_progress")
			defer func() { _ = page.Close() }()
			_, err := page.Evaluate(`() => { window.neverReloaded = true }`, nil)
			Expect(err).NotTo(HaveOccurred())
			mark := func(name string) string {
				value, err := page.Evaluate(`name => {
					const card = [...document.querySelectorAll(".task-card")].find(
						c => c.querySelector(".task-title-link")?.textContent.trim() === name);
					if (!card) return "missing";
					return ["upcoming", "deferred"].find(m => card.classList.contains(m)) || "active"; }`, name)
				if err != nil {
					return err.Error()
				}
				return fmt.Sprint(value)
			}
			// above reports whether the card stands above its unflagged neighbour, or
			// "missing" while one of them is not on the page.
			above := func() any {
				value, err := page.Evaluate(`([a, b]) => {
					const titles = [...document.querySelectorAll(".task-card .task-title-link")].map(e => e.textContent.trim());
					if (!titles.includes(a) || !titles.includes(b)) return "missing";
					return titles.indexOf(a) < titles.indexOf(b); }`, []any{title, neighbour})
				if err != nil {
					return err.Error()
				}
				return value
			}
			Eventually(mark, "15s", "250ms").WithArguments(title).Should(Equal("active"))
			Eventually(above, "15s", "250ms").Should(Equal(true))

			at := func(d time.Duration) string { return time.Now().UTC().Add(d).Format(time.RFC3339) }
			for _, step := range []struct {
				deferDate, want string
				above           bool
			}{
				{at(30 * 24 * time.Hour), "deferred", false},
				{at(2 * time.Hour), "upcoming", false},
				{"", "active", true},
			} {
				write(title, true, step.deferDate)
				Eventually(listed, "15s", "250ms").WithArguments(title).Should(Equal(step.want))
				Eventually(mark, "10s", "250ms").WithArguments(title).
					Should(Equal(step.want), "existing card, defer_date %q", step.deferDate)
				Eventually(above, "5s", "250ms").Should(Equal(step.above))
			}

			write(added, false, at(30*24*time.Hour))
			Eventually(mark, "10s", "250ms").WithArguments(added).Should(Equal("deferred"), "new card")

			kept, err := page.Evaluate(`() => window.neverReloaded === true`, nil)
			Expect(err).NotTo(HaveOccurred())
			Expect(kept).To(Equal(true))
		},
		Entry("task", "tasks", "25 Tasks", "task"),
		Entry("goal", "goals", "24 Goals", "goal"),
		Entry("topic", "topics", "23 Topics", "topic"),
	)
})
