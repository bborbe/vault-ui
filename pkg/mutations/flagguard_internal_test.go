// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// phasePastTodo mirrors vault-api's unexported predicate of the same name. A
// phase added to vault-cli's enum without a decision here fails this table, so
// the two cannot drift silently.
var _ = DescribeTable("phasePastTodo mirrors vault-api's predicate",
	func(phase string, want bool) {
		Expect(phasePastTodo(phase)).To(Equal(want))
	},
	Entry("todo", "todo", false),
	Entry("unset", "", false),
	Entry("unknown", "weird", false),
	Entry("planning", "planning", true),
	Entry("execution", "execution", true),
	Entry("in_progress alias", "in_progress", true),
	Entry("ai_review", "ai_review", true),
	Entry("human_review", "human_review", true),
	Entry("done", "done", true),
)
