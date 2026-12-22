// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/api"
)

var _ = Describe("UpdateMode", func() {
	var (
		h   *harness
		ctx context.Context
	)

	BeforeEach(func() {
		h = newHarness()
		ctx = context.Background()
	})

	It("writes mode interactive on a task and publishes", func() {
		result, err := h.service.UpdateMode(
			ctx, "personal", taskOneID, api.UpdateModeRequest{Mode: "interactive"},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Mode).To(Equal("interactive"))
		h.drain()
		Expect(h.readTask(taskOneID)).To(ContainSubstring("mode: interactive"))
		Expect(h.publisher.PublishTaskUpdatedCallCount()).To(Equal(1))
	})

	It("writes mode headless on a task", func() {
		result, err := h.service.UpdateMode(
			ctx, "personal", taskTwoID, api.UpdateModeRequest{Mode: "headless"},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Mode).To(Equal("headless"))
		h.drain()
		Expect(h.readTask(taskTwoID)).To(ContainSubstring("mode: headless"))
	})

	It("400s a mode that is neither headless nor interactive", func() {
		_, err := h.service.UpdateMode(
			ctx, "personal", taskOneID, api.UpdateModeRequest{Mode: "bogus"},
		)
		Expect(httpStatus(err)).To(Equal(400))
	})

	It("404s an unknown vault", func() {
		_, err := h.service.UpdateMode(
			ctx, "nope", taskOneID, api.UpdateModeRequest{Mode: "interactive"},
		)
		Expect(httpStatus(err)).To(Equal(404))
	})

	It("400s an id beginning with '-' before any vault operation", func() {
		_, err := h.service.UpdateMode(
			ctx, "personal", "-GoalOne", api.UpdateModeRequest{Kind: "goal", Mode: "interactive"},
		)
		Expect(httpStatus(err)).To(Equal(400))
	})

	It("400s an unknown kind", func() {
		_, err := h.service.UpdateMode(
			ctx, "personal", taskOneID, api.UpdateModeRequest{Kind: "bogus", Mode: "interactive"},
		)
		Expect(httpStatus(err)).To(Equal(400))
		Expect(err.Error()).To(ContainSubstring("unknown kind: bogus"))
	})

	It("writes mode on a goal through the goal operations", func() {
		result, err := h.service.UpdateMode(
			ctx, "personal", goalOneID, api.UpdateModeRequest{Kind: "goal", Mode: "interactive"},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Mode).To(Equal("interactive"))
		h.drain()
		Expect(h.readGoal(goalOneID)).To(ContainSubstring("mode: interactive"))
		Expect(h.publisher.PublishGoalUpdatedCallCount()).To(Equal(1))
		Expect(h.publisher.PublishTaskUpdatedCallCount()).To(Equal(0))
	})

	It("writes mode on a topic through the topic operations", func() {
		result, err := h.service.UpdateMode(
			ctx, "personal", topicOneID, api.UpdateModeRequest{Kind: "topic", Mode: "headless"},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Mode).To(Equal("headless"))
		h.drain()
		Expect(h.readTopic(topicOneID)).To(ContainSubstring("mode: headless"))
		Expect(h.publisher.PublishTopicUpdatedCallCount()).To(Equal(1))
	})
})
