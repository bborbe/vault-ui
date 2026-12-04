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

var _ = Describe("parseVaultDate", func() {
	DescribeTable("accepts every shape a vault file can carry",
		func(value string, expected time.Time) {
			parsed, ok := parseVaultDate(value)
			Expect(ok).To(BeTrue())
			Expect(parsed.UTC()).To(Equal(expected.UTC()))
		},
		// The shape Obsidian's Properties editor writes for a date-time
		// property: no offset, no zone name. One such scalar used to blank the
		// whole Topics view with a 500. Local time, so the expectation is built
		// with time.Local and the test is timezone-independent.
		Entry("Obsidian zone-less datetime 2026-12-03T18:00:00", "2026-12-03T18:00:00",
			time.Date(2026, time.December, 3, 18, 0, 0, 0, time.Local)),
		Entry("date only", "2026-02-14",
			time.Date(2026, time.February, 14, 0, 0, 0, 0, time.UTC)),
		Entry("RFC3339", "2026-11-22T09:30:00+01:00",
			time.Date(2026, time.November, 22, 8, 30, 0, 0, time.UTC)),
		// The exact shape a hand-authored completed_date carries in the vault —
		// fractional seconds AND an offset. It reaches the board only because
		// vault-api renders the field; an unparseable render would hide the row
		// silently rather than error, so the shape is pinned here.
		Entry("RFC3339 with fractional seconds and offset",
			"2026-09-30T21:06:39.142556+02:00",
			time.Date(2026, time.September, 30, 19, 6, 39, 142556000, time.UTC)),
		Entry("Go String with a named zone", "2026-08-27 00:00:00 +0000 UTC",
			time.Date(2026, time.August, 27, 0, 0, 0, 0, time.UTC)),
		Entry("Go String with a nameless zone", "2026-12-31 00:00:00 +0100 +0100",
			time.Date(2026, time.December, 30, 23, 0, 0, 0, time.UTC)),
	)

	It("reports an unparseable value instead of guessing", func() {
		_, ok := parseVaultDate("not-a-date")
		Expect(ok).To(BeFalse())
	})

	It("round-trips the form vault-api renders completed_date in", func() {
		// vault-api projects completed_date through libtime.DateOrDateTime.String().
		// The board only ever sees that rendered form, never the frontmatter bytes,
		// so a render the parser rejects would hide every completed row without an
		// error anywhere. Assert the two ends agree on the real value.
		original, ok := parseVaultDate("2026-09-30T21:06:39.142556+02:00")
		Expect(ok).To(BeTrue())

		rendered := libtime.DateOrDateTime(original).String()
		Expect(rendered).NotTo(BeEmpty())

		reparsed, ok := parseVaultDate(rendered)
		Expect(ok).To(BeTrue(), "vault-api rendered %q, which the board cannot parse", rendered)
		Expect(reparsed.UTC()).To(Equal(original.UTC()))
	})
})
