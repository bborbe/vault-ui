// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations_test

import (
	"context"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/api"
)

// slugGoalTitle is the page the board addresses by slugGoalID. The file is named
// by title while the board sends the slug, so a write that reaches this page
// proves the storage wrapper resolved the slug before vault-cli looked it up.
const (
	slugGoalTitle = "A Flag Starts the Work It Names"
	slugGoalID    = "a-flag-starts-the-work-it-names"
)

var _ = Describe("slug-addressed goal mutations", func() {
	var h *harness
	var ctx context.Context

	BeforeEach(func() {
		h = newHarness()
		ctx = context.Background()
		writeFile(
			filepath.Join(h.dir, "23 Goals", slugGoalTitle+".md"),
			"---\nstatus: in_progress\n---\n\n# "+slugGoalTitle+"\n",
		)
	})

	It("lands a flag write on the page whose title the slug denotes", func() {
		result, err := h.service.UpdateFlag(
			ctx, "personal", slugGoalID, api.UpdateFlagRequest{Kind: "goal"},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Flag).To(BeTrue())
		h.drain()
		Expect(h.readGoal(slugGoalTitle)).To(ContainSubstring("flag: true"))
	})

	It("lands a phase write on the page whose title the slug denotes", func() {
		result, err := h.service.UpdatePhase(
			ctx, "goal", "personal", slugGoalID, api.UpdatePhaseRequest{Phase: "execution"},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Phase).To(Equal("execution"))
		h.drain()
		Expect(h.readGoal(slugGoalTitle)).To(ContainSubstring("phase: execution"))
	})

	It("lands a status write on the page whose title the slug denotes", func() {
		result, err := h.service.UpdateGoalStatus(
			ctx, "personal", slugGoalID, api.UpdateStatusRequest{Status: "hold"},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.GoalID).To(Equal(slugGoalID))
		h.drain()
		Expect(h.readGoal(slugGoalTitle)).To(ContainSubstring("status: hold"))
	})

	It("lands a command write on the page whose title the slug denotes", func() {
		result, err := h.service.ExecuteGoalCommand(
			ctx, "personal", slugGoalID, api.ExecuteCommandRequest{Command: "defer-goal"},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Command).To(Equal("defer-goal"))
		Expect(h.readGoal(slugGoalTitle)).To(ContainSubstring("defer_date"))
	})
})

var _ = Describe("goal and topic mutations with an unresolvable target", func() {
	var h *harness
	var ctx context.Context

	BeforeEach(func() {
		h = newHarness()
		ctx = context.Background()
	})

	// One row per gated entry point: a site missing the pre-check enqueues a
	// write that is dropped after the route answered 202, so this asserts both
	// the 404 and that nothing reached the writer or the publisher.
	DescribeTable("404s and enqueues nothing",
		func(run func() error) {
			Expect(httpStatus(run())).To(Equal(404))
			h.drain()
			Expect(h.writer.Calls()).To(BeEmpty())
			Expect(h.publisher.PublishTaskUpdatedCallCount()).To(Equal(0))
			Expect(h.publisher.PublishGoalUpdatedCallCount()).To(Equal(0))
			Expect(h.publisher.PublishTopicUpdatedCallCount()).To(Equal(0))
			Expect(h.publisher.PublishWriteFailedCallCount()).To(Equal(0))
		},
		Entry("UpdateFlag goal", func() error {
			_, e := h.service.UpdateFlag(
				ctx, "personal", "NoSuchGoal", api.UpdateFlagRequest{Kind: "goal"},
			)
			return e
		}),
		Entry("UpdateFlag topic", func() error {
			_, e := h.service.UpdateFlag(
				ctx, "personal", "NoSuchTopic", api.UpdateFlagRequest{Kind: "topic"},
			)
			return e
		}),
		Entry("UpdatePhase goal", func() error {
			_, e := h.service.UpdatePhase(
				ctx, "goal", "personal", "NoSuchGoal", api.UpdatePhaseRequest{Phase: "execution"},
			)
			return e
		}),
		Entry("UpdatePhase topic", func() error {
			_, e := h.service.UpdatePhase(
				ctx, "topic", "personal", "NoSuchTopic", api.UpdatePhaseRequest{Phase: "execution"},
			)
			return e
		}),
		Entry("UpdateGoalStatus", func() error {
			_, e := h.service.UpdateGoalStatus(
				ctx, "personal", "NoSuchGoal", api.UpdateStatusRequest{Status: "hold"},
			)
			return e
		}),
		Entry("UpdateTopicStatus", func() error {
			_, e := h.service.UpdateTopicStatus(
				ctx, "personal", "NoSuchTopic", api.UpdateStatusRequest{Status: "hold"},
			)
			return e
		}),
		Entry("ExecuteGoalCommand", func() error {
			_, e := h.service.ExecuteGoalCommand(
				ctx, "personal", "NoSuchGoal", api.ExecuteCommandRequest{Command: "complete-goal"},
			)
			return e
		}),
		Entry("ExecuteTopicCommand", func() error {
			_, e := h.service.ExecuteTopicCommand(
				ctx, "personal", "NoSuchTopic", api.ExecuteCommandRequest{Command: "complete-topic"},
			)
			return e
		}),
		Entry("AssignGoalToMe", func() error {
			_, e := h.service.AssignGoalToMe(ctx, "personal", "NoSuchGoal")
			return e
		}),
		Entry("AssignTopicToMe", func() error {
			_, e := h.service.AssignTopicToMe(ctx, "personal", "NoSuchTopic")
			return e
		}),
		Entry("ClearGoalSession", func() error {
			_, e := h.service.ClearGoalSession(ctx, "personal", "NoSuchGoal")
			return e
		}),
		Entry("ClearTopicSession", func() error {
			_, e := h.service.ClearTopicSession(ctx, "personal", "NoSuchTopic")
			return e
		}),
	)
})
