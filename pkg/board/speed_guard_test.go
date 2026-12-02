// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board_test

import (
	"runtime"
	"sort"
	"strconv"
	"time"

	"github.com/bborbe/vault-cli/pkg/ops"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/board"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

const (
	// guardTaskCount is the number of in_progress tasks the guard corpus holds.
	guardTaskCount = 100000
	// guardDoneCount is the number of recently completed tasks. They sit inside
	// the 8-hour LookbackHours window, so visibleRow keeps them; the in_progress
	// status filter must still drop them from the response.
	guardDoneCount = 5000
	// guardGoalCount and guardTopicCount are the goals/topics the guard times.
	guardGoalCount  = 200
	guardTopicCount = 200
	// guardBound is the wall-clock ceiling for one list call at this corpus size.
	guardBound = time.Second
	// guardSamples is the number of timed runs whose median is compared to the
	// bound.
	guardSamples = 5
)

// guardItems returns the task-list snapshot the board renders: 100,000
// in_progress rows plus 5,000 completed rows completed one hour ago.
func guardItems() []ops.TaskListItem {
	items := make([]ops.TaskListItem, 0, guardTaskCount+guardDoneCount)
	for i := 0; i < guardTaskCount; i++ {
		items = append(items, ops.TaskListItem{
			Name:   "GuardTask" + strconv.Itoa(i),
			Status: "in_progress",
		})
	}
	completedAt := baseTime.Add(-time.Hour).Format(time.RFC3339)
	for i := 0; i < guardDoneCount; i++ {
		items = append(items, ops.TaskListItem{
			Name:          "GuardDone" + strconv.Itoa(i),
			Status:        "completed",
			CompletedDate: completedAt,
		})
	}
	return items
}

// guardSource returns the vault-api source the board scans for task statuses.
// It carries every task of the snapshot so taskStatuses walks all 105,000
// titles, plus the goals and topics the goal/topic paths walk. Every entry
// names the vault: without it Tasks("Personal") returns nothing and the scan is
// silently skipped.
func guardSource() *vaultapi.Source {
	tasks := make([]vaultapi.Task, 0, guardTaskCount+guardDoneCount)
	for i := 0; i < guardTaskCount; i++ {
		tasks = append(tasks, vaultapi.Task{
			Title:  "GuardTask" + strconv.Itoa(i),
			Vault:  vault.VaultName,
			Status: "in_progress",
		})
	}
	for i := 0; i < guardDoneCount; i++ {
		tasks = append(tasks, vaultapi.Task{
			Title:  "GuardDone" + strconv.Itoa(i),
			Vault:  vault.VaultName,
			Status: "completed",
		})
	}
	goals := make([]vaultapi.Goal, guardGoalCount)
	for i := range goals {
		goals[i] = vaultapi.Goal{
			Title:  "GuardGoal" + strconv.Itoa(i),
			Vault:  vault.VaultName,
			Status: "in_progress",
		}
	}
	topics := make([]vaultapi.Topic, guardTopicCount)
	for i := range topics {
		topics[i] = vaultapi.Topic{
			Title:  "GuardTopic" + strconv.Itoa(i),
			Vault:  vault.VaultName,
			Status: "in_progress",
		}
	}
	return vaultapi.NewSourceFromData(tasks, goals, topics, nil)
}

// medianDuration returns the middle sample of the sorted durations.
func medianDuration(samples []time.Duration) time.Duration {
	sorted := make([]time.Duration, len(samples))
	copy(sorted, samples)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	return sorted[len(sorted)/2]
}

// timeMedian warms run once, then times guardSamples calls, forcing a GC before
// each sample so the previous response set does not inflate the next one. It
// returns the median duration.
func timeMedian(run func() error) time.Duration {
	Expect(run()).To(Succeed())
	samples := make([]time.Duration, guardSamples)
	for i := range samples {
		runtime.GC()
		start := time.Now()
		Expect(run()).To(Succeed())
		samples[i] = time.Since(start)
	}
	return medianDuration(samples)
}

// guardTaskNames is the exact set a status-filtered list must return.
func guardTaskNames(responses []api.TaskResponse) map[string]struct{} {
	names := make(map[string]struct{}, len(responses))
	for _, response := range responses {
		names[response.ID] = struct{}{}
	}
	return names
}

// isExactInProgressSet reports whether names holds exactly the 100,000
// in_progress names, with no completed row and no missing row.
func isExactInProgressSet(names map[string]struct{}) bool {
	if len(names) != guardTaskCount {
		return false
	}
	for i := 0; i < guardTaskCount; i++ {
		if _, ok := names["GuardTask"+strconv.Itoa(i)]; !ok {
			return false
		}
	}
	return true
}

var _ = Describe("Board list speed guard at 100,000 tasks", func() {
	It("serves tasks, goals, topics and the task body under one second", SpecTimeout(4*time.Minute), func(ctx SpecContext) {
		h := newHarness()
		h.list.items["24 Tasks"] = guardItems()
		h.list.items["23 Goals"] = goalItems(guardGoalCount)
		h.list.items["23 Topics"] = topicItems(guardTopicCount)
		h.source = guardSource()
		h.build()

		taskQuery := board.TaskQuery{Statuses: []string{"in_progress"}}

		tasksMedian := timeMedian(func() error {
			_, err := h.board.ListTasks(ctx, taskQuery)
			return err
		})
		goalsMedian := timeMedian(func() error {
			_, err := h.board.ListGoals(ctx, board.GoalQuery{UpcomingHours: 8})
			return err
		})
		topicsMedian := timeMedian(func() error {
			_, err := h.board.ListTopics(ctx, board.TopicQuery{UpcomingHours: 8})
			return err
		})
		bodyMedian := timeMedian(func() error {
			_, err := h.board.ListTasksBody(ctx, taskQuery)
			return err
		})

		GinkgoWriter.Printf(
			"medians: ListTasks=%s ListGoals=%s ListTopics=%s ListTasksBody=%s\n",
			tasksMedian, goalsMedian, topicsMedian, bodyMedian,
		)

		Expect(tasksMedian).To(BeNumerically("<", guardBound),
			"ListTasks median %s", tasksMedian)
		Expect(goalsMedian).To(BeNumerically("<", guardBound),
			"ListGoals median %s", goalsMedian)
		Expect(topicsMedian).To(BeNumerically("<", guardBound),
			"ListTopics median %s", topicsMedian)
		Expect(bodyMedian).To(BeNumerically("<", guardBound),
			"ListTasksBody median %s", bodyMedian)

		responses, err := h.board.ListTasks(ctx, taskQuery)
		Expect(err).ToNot(HaveOccurred())
		Expect(isExactInProgressSet(guardTaskNames(responses))).To(BeTrue(),
			"the status-filtered list must return exactly the in_progress set")
	})
})
