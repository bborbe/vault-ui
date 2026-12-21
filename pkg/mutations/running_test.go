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

var _ = Describe("UpdateRunning", func() {
	var (
		h   *harness
		ctx context.Context
	)

	BeforeEach(func() {
		h = newHarness()
		ctx = context.Background()
	})

	It("writes running true on a task and publishes", func() {
		running := true
		result, err := h.service.UpdateRunning(
			ctx, "personal", taskOneID, api.UpdateRunningRequest{Running: &running},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Running).To(BeTrue())
		Expect(result.RunningSet).To(BeTrue())
		h.drain()
		Expect(h.readTask(taskOneID)).To(ContainSubstring("running: true"))
		Expect(h.publisher.PublishTaskUpdatedCallCount()).To(Equal(1))
	})

	It("writes running false on a task", func() {
		running := false
		result, err := h.service.UpdateRunning(
			ctx, "personal", taskTwoID, api.UpdateRunningRequest{Running: &running},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Running).To(BeFalse())
		h.drain()
		Expect(h.readTask(taskTwoID)).To(ContainSubstring("running: false"))
	})

	It("404s an unknown vault", func() {
		_, err := h.service.UpdateRunning(
			ctx, "nope", taskOneID, api.UpdateRunningRequest{},
		)
		Expect(httpStatus(err)).To(Equal(404))
	})

	It("400s an id beginning with '-' before any vault operation", func() {
		_, err := h.service.UpdateRunning(
			ctx, "personal", "-GoalOne", api.UpdateRunningRequest{Kind: "goal"},
		)
		Expect(httpStatus(err)).To(Equal(400))
	})

	It("400s an unknown kind", func() {
		_, err := h.service.UpdateRunning(
			ctx, "personal", taskOneID, api.UpdateRunningRequest{Kind: "bogus"},
		)
		Expect(httpStatus(err)).To(Equal(400))
		Expect(err.Error()).To(ContainSubstring("unknown kind: bogus"))
	})

	It("writes running on a goal through the goal operations", func() {
		running := true
		result, err := h.service.UpdateRunning(
			ctx, "personal", goalOneID, api.UpdateRunningRequest{Kind: "goal", Running: &running},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Running).To(BeTrue())
		h.drain()
		Expect(h.readGoal(goalOneID)).To(ContainSubstring("running: true"))
		Expect(h.publisher.PublishGoalUpdatedCallCount()).To(Equal(1))
		Expect(h.publisher.PublishTaskUpdatedCallCount()).To(Equal(0))
	})

	It("writes running on a topic through the topic operations", func() {
		running := false
		result, err := h.service.UpdateRunning(
			ctx, "personal", topicOneID, api.UpdateRunningRequest{Kind: "topic", Running: &running},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Running).To(BeFalse())
		h.drain()
		Expect(h.readTopic(topicOneID)).To(ContainSubstring("running: false"))
		Expect(h.publisher.PublishTopicUpdatedCallCount()).To(Equal(1))
	})
})
