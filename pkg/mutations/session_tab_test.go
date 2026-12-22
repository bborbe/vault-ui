// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations_test

import (
	"context"
	"errors"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

var _ = Describe("SessionTab", func() {
	var h *harness
	ctx := context.Background()
	const page = "---\nstatus: in_progress\nclaude_session_id: s-page\n---\n\n# Page\n"

	BeforeEach(func() {
		h = newHarness()
		writeFile(filepath.Join(h.dir, "23 Goals", "Tab Goal.md"), page)
		writeFile(filepath.Join(h.dir, "23 Topics", "Tab Topic.md"), page)
	})

	call := func(kind, id string, action wrapperapi.SessionTabAction) error {
		return h.service.SessionTab(ctx, "personal", kind, id, action, true)
	}

	It("addresses the session each kind's page records", func() {
		Expect(call("task", taskTwoID, wrapperapi.SessionTabAttach)).To(Succeed())
		Expect(h.tabs.sessionID).NotTo(BeEmpty())
		Expect(h.tabs.action).To(Equal(wrapperapi.SessionTabAttach))

		Expect(call("goal", "Tab Goal", wrapperapi.SessionTabDetach)).To(Succeed())
		Expect(h.tabs.sessionID).To(Equal("s-page"))
		Expect(h.tabs.action).To(Equal(wrapperapi.SessionTabDetach))

		h.tabs.sessionID = ""
		Expect(call("topic", "Tab Topic", wrapperapi.SessionTabAttach)).To(Succeed())
		Expect(h.tabs.sessionID).To(Equal("s-page"))
	})

	It("refuses a cross-origin request, a card without a session and unknown pages", func() {
		Expect(httpStatus(h.service.SessionTab(
			ctx, "personal", "task", taskTwoID, wrapperapi.SessionTabDetach, false,
		))).To(Equal(403))
		Expect(httpStatus(call("task", taskOneID, wrapperapi.SessionTabAttach))).To(Equal(409))
		for _, kind := range []string{"task", "goal", "topic"} {
			Expect(httpStatus(call(kind, "Missing", wrapperapi.SessionTabAttach))).To(Equal(404), kind)
		}
		Expect(httpStatus(h.service.SessionTab(
			ctx, "nope", "task", taskTwoID, wrapperapi.SessionTabAttach, true,
		))).To(Equal(500))
		Expect(h.tabs.sessionID).To(BeEmpty())
	})

	It("never follows a substring match to another task", func() {
		Expect(httpStatus(call("task", taskTwoID[:len(taskTwoID)-1], wrapperapi.SessionTabDetach))).To(Equal(404))
		Expect(h.tabs.sessionID).To(BeEmpty())
	})

	It("shows the wrapper's reason for a refusal and answers 502 for a failure", func() {
		h.tabs.err = &wrapperapi.RefusedError{Reason: "the session is not running any more"}
		err := call("task", taskTwoID, wrapperapi.SessionTabAttach)
		Expect(httpStatus(err)).To(Equal(409))
		Expect(err.Error()).To(ContainSubstring("not running any more"))

		h.tabs.err = &wrapperapi.FailedError{Reason: "the tab is closed, but it ended"}
		err = call("task", taskTwoID, wrapperapi.SessionTabDetach)
		Expect(httpStatus(err)).To(Equal(502))
		Expect(err.Error()).To(ContainSubstring("the tab is closed, but it ended"))

		h.tabs.err = errors.New("boom")
		Expect(httpStatus(call("task", taskTwoID, wrapperapi.SessionTabAttach))).To(Equal(502))
	})
})
