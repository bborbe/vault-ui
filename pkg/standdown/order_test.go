// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package standdown_test

import (
	"github.com/bborbe/vault-cli/pkg/ops"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/standdown"
)

var _ = Describe("Order", func() {
	const (
		stopAt     = "2026-12-07T22:51:49+01:00"
		flagBefore = "2026-12-07T20:38:55.234878+01:00"
		flagAfter  = "2026-12-07T23:08:28.744277+01:00"
	)

	DescribeTable("applies the stand-down ordering",
		func(stopped bool, stopDate string, flag bool, flagSetBy string, flagSetAt string, expected bool) {
			item := ops.TaskListItem{
				Stopped:   stopped,
				StopDate:  stopDate,
				Flag:      flag,
				FlagSetBy: flagSetBy,
				FlagSetAt: flagSetAt,
			}
			Expect(standdown.NewOrder().Stopped(item)).To(Equal(expected))
		},
		Entry("not stopped", false, "", true, "operator", flagAfter, false),
		Entry("stopped after the last flag", true, stopAt, true, "operator", flagBefore, true),
		Entry("operator re-flag after the stop lifts it", true, stopAt, true, "operator", flagAfter, false),
		Entry("legacy re-flag after the stop lifts it", true, stopAt, true, "legacy", flagAfter, false),
		Entry("agent re-flag after the stop does not lift it", true, stopAt, true, "agent", flagAfter, true),
		Entry("unattributed re-flag does not lift it", true, stopAt, true, "", flagAfter, true),
		Entry("cleared flag does not lift it", true, stopAt, false, "operator", flagAfter, true),
		Entry("missing stop_date keeps it stopped", true, "", true, "operator", flagAfter, true),
		Entry("missing flag_set_at keeps it stopped", true, stopAt, true, "operator", "", true),
		Entry("a tie lifts it", true, stopAt, true, "operator", stopAt, false),
	)
})
