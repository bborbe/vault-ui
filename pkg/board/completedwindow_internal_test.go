// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board

import (
	"time"

	libtime "github.com/bborbe/time"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// The Done window is one rule for tasks, goals and topics: a bare date stays
// for its whole local calendar day, a timestamp stays LookbackHours, and a row
// with no parseable date is hidden. The clock is pinned to 23:00 local so a
// date-only value completed "this morning" is already far outside 8h — the
// case the whole-day rule exists for.
var _ = Describe("completedInWindow", func() {
	var now time.Time

	BeforeEach(func() {
		now = time.Date(2026, time.December, 7, 23, 0, 0, 0, time.Local)
	})

	DescribeTable("decides Done visibility from the finish value alone",
		func(value func(now time.Time) string, expected bool) {
			Expect(completedInWindow(value(now), now)).To(Equal(expected))
		},
		Entry("a bare date of today stays all day", func(time.Time) string {
			return "2026-12-07"
		}, true),
		Entry("a bare date of yesterday is gone", func(time.Time) string {
			return "2026-12-06"
		}, false),
		// An unquoted YAML date reaches the board in Go's time.Time form; it is
		// still a date, not a midnight timestamp, and must get the whole day.
		Entry("an unquoted-YAML date of today stays all day", func(time.Time) string {
			return "2026-12-07 00:00:00 +0000 UTC"
		}, true),
		Entry("a timestamp 1h ago is shown", func(now time.Time) string {
			return now.Add(-1 * time.Hour).Format(time.RFC3339)
		}, true),
		Entry("a timestamp 9h ago is gone", func(now time.Time) string {
			return now.Add(-9 * time.Hour).Format(time.RFC3339)
		}, false),
		Entry("a Z timestamp 2h ago is shown", func(now time.Time) string {
			return now.Add(-2 * time.Hour).UTC().Format(time.RFC3339)
		}, true),
		Entry("no value is hidden", func(time.Time) string {
			return ""
		}, false),
		Entry("an unparseable value is hidden", func(time.Time) string {
			return "someday"
		}, false),
	)

	It("ends a bare date at the next local midnight", func() {
		until := completedUntil("2026-12-07")
		Expect(until).NotTo(BeNil())
		Expect(*until).To(Equal(time.Date(2026, time.December, 8, 0, 0, 0, 0, time.Local)))
	})

	DescribeTable("isDateOnly agrees with libtime.DateOrDateTime's rendering",
		func(t time.Time) {
			rendersAsDate := len(libtime.DateOrDateTime(t).String()) == len(time.DateOnly)
			Expect(isDateOnly(t)).To(Equal(rendersAsDate))
		},
		Entry("midnight UTC", time.Date(2026, time.December, 7, 0, 0, 0, 0, time.UTC)),
		Entry("midnight local", time.Date(2026, time.December, 7, 0, 0, 0, 0, time.FixedZone("CET", 3600))),
		Entry("afternoon UTC", time.Date(2026, time.December, 7, 15, 4, 5, 0, time.UTC)),
		Entry("one nanosecond past midnight UTC", time.Date(2026, time.December, 7, 0, 0, 0, 1, time.UTC)),
	)

	It("ends a timestamp LookbackHours after it", func() {
		completed := time.Date(2026, time.December, 7, 10, 30, 0, 0, time.UTC)
		until := completedUntil(completed.Format(time.RFC3339))
		Expect(until).NotTo(BeNil())
		Expect(until.Equal(completed.Add(LookbackHours * time.Hour))).To(BeTrue())
	})
})
