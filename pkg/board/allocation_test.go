// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board_test

import (
	"context"
	"runtime"
	"strconv"

	"github.com/bborbe/vault-cli/pkg/ops"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/board"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// allocationTaskCount is the fixed cached-task set both runs read. It is large
// enough that the one hoisted task-status build dominates the per-row response
// bytes, so the ratio between a 10-row and a 200-row request stays near one when
// the status map is built once. filterTasks allocates make([]Task, 0, len(all)),
// roughly 1.2 MB at 5,000.
const allocationTaskCount = 5000

// allocationSource returns the fixed vault-api source both runs share. The same
// task set and the same goal set are used in both: goalPageFieldsByGoal walks
// every source goal on each request, so varying the source goal count would move
// the measurement for a reason unrelated to the row loop.
func allocationSource() *vaultapi.Source {
	tasks := make([]vaultapi.Task, allocationTaskCount)
	for i := range tasks {
		tasks[i] = vaultapi.Task{
			Title:  "Task" + strconv.Itoa(i),
			Vault:  vault.VaultName,
			Status: "todo",
		}
	}
	goals := make([]vaultapi.Goal, 10)
	for i := range goals {
		goals[i] = vaultapi.Goal{Title: "SourceGoal" + strconv.Itoa(i), Vault: vault.VaultName}
	}
	return vaultapi.NewSourceFromData(tasks, goals, nil, nil)
}

// goalItems returns n goal list items, all visible and unfiltered.
func goalItems(n int) []ops.TaskListItem {
	items := make([]ops.TaskListItem, n)
	for i := range items {
		items[i] = ops.TaskListItem{Name: "Goal" + strconv.Itoa(i), Status: "in_progress"}
	}
	return items
}

// topicItems returns n topic list items, all visible and unfiltered.
func topicItems(n int) []ops.TaskListItem {
	items := make([]ops.TaskListItem, n)
	for i := range items {
		items[i] = ops.TaskListItem{Name: "Topic" + strconv.Itoa(i), Status: "in_progress"}
	}
	return items
}

// measureAlloc runs list once to warm up, then returns the smallest TotalAlloc
// delta over three calls. TotalAlloc is monotonic and unaffected by a GC, so the
// minimum is a stable estimate of the per-call allocation.
func measureAlloc(list func() error) uint64 {
	Expect(list()).To(Succeed())
	const runs = 3
	best := ^uint64(0)
	for i := 0; i < runs; i++ {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		Expect(list()).To(Succeed())
		runtime.ReadMemStats(&after)
		if delta := after.TotalAlloc - before.TotalAlloc; delta < best {
			best = delta
		}
	}
	return best
}

var _ = Describe("ListGoals allocation", func() {
	It("does not scale the task-status scan with the goal-row count", func() {
		measure := func(n int) uint64 {
			h := newHarness()
			h.source = allocationSource()
			h.list.items["23 Goals"] = goalItems(n)
			h.build()
			return measureAlloc(func() error {
				_, err := h.board.ListGoals(context.Background(), board.GoalQuery{UpcomingHours: 8})
				return err
			})
		}

		small := measure(10)
		large := measure(200)
		// Pre-change, each row rebuilt the whole task-status map (a filterTasks
		// copy of the 5,000-task set), so the 200-row run allocated ~20x the
		// 10-row run. With the map hoisted the fixed cost dominates and the ratio
		// stays below 2.
		Expect(large).To(BeNumerically("<", small*2),
			"10 rows=%d, 200 rows=%d", small, large)
	})
})

var _ = Describe("ListTopics allocation", func() {
	It("does not scale the task-status scan with the topic-row count", func() {
		measure := func(n int) uint64 {
			h := newHarness()
			h.source = allocationSource()
			h.list.items["23 Topics"] = topicItems(n)
			h.build()
			return measureAlloc(func() error {
				_, err := h.board.ListTopics(context.Background(), board.TopicQuery{UpcomingHours: 8})
				return err
			})
		}

		small := measure(10)
		large := measure(200)
		Expect(large).To(BeNumerically("<", small*2),
			"10 rows=%d, 200 rows=%d", small, large)
	})
})
