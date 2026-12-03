// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board

import (
	"time"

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
		Entry("Go String with a named zone", "2026-08-27 00:00:00 +0000 UTC",
			time.Date(2026, time.August, 27, 0, 0, 0, 0, time.UTC)),
		Entry("Go String with a nameless zone", "2026-12-31 00:00:00 +0100 +0100",
			time.Date(2026, time.December, 30, 23, 0, 0, 0, time.UTC)),
	)

	It("reports an unparseable value instead of guessing", func() {
		_, ok := parseVaultDate("not-a-date")
		Expect(ok).To(BeFalse())
	})
})
