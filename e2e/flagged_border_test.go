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

// A flag is a yellow border around the whole card. A deferred card keeps it,
// dimmed; a held or finished card and an unflagged one keep their own edge.
var _ = Describe("the flag border on parked cards", func() {
	It("dims on a flagged deferred card and leaves the other parked cards alone", func() {
		soon := time.Now().UTC().Add(2 * time.Hour).Format(time.RFC3339)
		justNow := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)
		later := time.Now().UTC().Add(30 * 24 * time.Hour).Format(time.RFC3339)
		pages := []struct{ title, front, class string }{
			{"Border Active Flagged", "status: in_progress\nflag: true", "flagged"},
			{"Border Upcoming Flagged", "status: in_progress\nflag: true\ndefer_date: " + soon, "upcoming"},
			{"Border Deferred Flagged", "status: in_progress\nflag: true\ndefer_date: " + later, "deferred"},
			{"Border Deferred Plain", "status: in_progress\ndefer_date: " + later, "deferred"},
			{"Border Held Flagged", "status: hold\nflag: true", "on-hold"},
			{"Border Held Deferred Flagged", "status: hold\nflag: true\ndefer_date: " + later, "on-hold"},
			{"Border Completed Flagged", "status: completed\nflag: true\ncompleted_date: " + justNow, "recently-completed"},
		}
		for _, p := range pages {
			path := filepath.Join(vaultPath, "25 Tasks", p.title+".md")
			body := fmt.Sprintf("---\npage_type: task\nphase: execution\npriority: 2\n%s\n---\nTags: [[Task]]\n\n---\n\nBorder fixture.\n", p.front)
			Expect(os.WriteFile(path, []byte(body), 0o600)).To(Succeed())
			DeferCleanup(func() { _ = os.Remove(path) })
		}

		// A card that reaches an open page over the event stream carries no upcoming
		// or deferred mark until the next list load, so the board has to serve every
		// page before the browser opens it.
		const query = "status=in_progress&status=hold&status=completed"
		served := func() ([]string, error) {
			resp, err := http.Get(baseURL + "/api/tasks?" + query)
			if err != nil {
				return nil, err
			}
			defer func() { _ = resp.Body.Close() }()
			var rows []struct {
				Title string `json:"title"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&rows); err != nil {
				return nil, err
			}
			titles := make([]string, 0, len(rows))
			for _, row := range rows {
				titles = append(titles, row.Title)
			}
			return titles, nil
		}
		wanted := make([]any, 0, len(pages))
		for _, p := range pages {
			wanted = append(wanted, p.title)
		}
		Eventually(served, "15s", "250ms").Should(ContainElements(wanted...))

		page := newPage("/?view=tasks&" + query)
		defer func() { _ = page.Close() }()

		for _, p := range pages {
			selector := fmt.Sprintf(".task-card.%s:has(.task-title-link:text-is('%s'))", p.class, p.title)
			Eventually(func() int { return countOf(page, selector) }, "15s", "250ms").
				Should(Equal(1), "%s renders as %s", p.title, p.class)
		}

		// border returns "top|right|bottom|left", each side as width style colour.
		border := func(title string) string {
			value, err := page.Locator(fmt.Sprintf(".task-card:has(.task-title-link:text-is('%s'))", title)).
				Evaluate(`el => { const s = getComputedStyle(el); return ["Top", "Right", "Bottom", "Left"].map(
					side => [s["border" + side + "Width"], s["border" + side + "Style"], s["border" + side + "Color"]].join(" ")).join("|") }`, nil)
			Expect(err).NotTo(HaveOccurred())
			return value.(string)
		}
		// expected resolves the same four sides for a border given in the board's
		// own tokens, so the spec never hardcodes a colour value.
		expected := func(all, left string) string {
			value, err := page.Evaluate(`([all, left]) => { const el = document.createElement("div");
				el.style.border = all; if (left) el.style.borderLeft = left; document.body.append(el);
				const s = getComputedStyle(el); const out = ["Top", "Right", "Bottom", "Left"].map(
					side => [s["border" + side + "Width"], s["border" + side + "Style"], s["border" + side + "Color"]].join(" ")).join("|");
				el.remove(); return out }`, []any{all, left})
			Expect(err).NotTo(HaveOccurred())
			return value.(string)
		}

		dimmed := expected("2px solid color-mix(in srgb, var(--ui-amber) 45%, var(--ui-surface))", "")
		grey := expected("1px solid var(--ui-border)", "4px solid var(--ui-border-strong)")
		green := expected("1px solid var(--ui-border)", "4px solid var(--ui-green)")
		violet := expected("1px solid var(--ui-border)", "4px solid var(--ui-violet)")

		Expect(border("Border Active Flagged")).To(Equal(expected("2px solid var(--ui-amber)", "")))
		Expect(border("Border Upcoming Flagged")).To(Equal(dimmed))
		Expect(border("Border Deferred Flagged")).To(Equal(dimmed))
		Expect(border("Border Deferred Plain")).To(Equal(grey))
		Expect(border("Border Held Flagged")).To(Equal(violet))
		Expect(border("Border Held Deferred Flagged")).To(Equal(violet))
		Expect(border("Border Completed Flagged")).To(Equal(green))
	})
})
