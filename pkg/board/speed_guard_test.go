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
	// guardReferenceSize is the element count of the calibration workload. Its
	// measured duration on the current machine — not a hard-coded duration — sets
	// the ceiling the list calls are compared against. Sized so one sample costs
	// ~180 ms under `-race`: large enough that scheduler noise cannot dominate
	// the median, small enough that five samples do not lengthen the suite.
	guardReferenceSize = 1 << 19
	// guardHeadroom is how many times the calibration workload's median one list
	// call may cost at this corpus size. Derived from the runner measurement
	// recorded on guardBound below.
	guardHeadroom = 12
	// guardSamples is the number of timed runs whose median is compared to the
	// bound.
	guardSamples = 5
)

// guardBound returns the ceiling for one list call at this corpus size, derived
// from a calibration workload measured on the machine the test runs on.
//
// This used to be a hard-coded one second, and that constant encoded one
// laptop's speed as a universal ceiling. Under `-race` — which is how CI runs
// the suite — the same commit measures ListTasks at ~390 ms on an Apple M5 Max
// and 1.04–1.21 s on the GitHub `ubuntu-latest` runner, so the constant sat
// below the runner's own noise floor: the required `test` check failed on
// commits that touch no guarded code, and on 2026-12-11 the same merge
// (`1922e4b4`) passed while the next one (`eb915012`) failed inside the same
// minute. Five of master's last twelve runs failed the guard.
//
// Scaling by a workload measured in the same run takes the machine out of the
// comparison: a runner three times slower raises the calibration and the
// ceiling together, while a regression in the board raises only the board's
// time.
//
// Measured with `-race`, which is how CI runs the suite. On an Apple M5 Max
// (go1.27.5, darwin/arm64) across three runs: calibration 142-182 ms, ListTasks
// 293-396 ms — a ratio of 2.0-2.2. On the GitHub `ubuntu-latest` runner (CI run
// 48869462558 at b786670, where the multiple was set to 1 so the failure would
// print the calibration): calibration 229.9 ms, ListTasks 1.1903 s — a ratio of
// 5.2, and 4.5-5.3 across the five failing runs of 2026-12-11. The two ratios
// differ because the calibration and the list path have different allocation
// profiles under the race detector, so the multiple is set from the runner's
// ratio, where the guard is a gate: 12 leaves 2.3x margin over the worst
// observed runner ratio and catches a slowdown of ~2.3x on CI. Locally the same
// multiple leaves ~5.7x.
//
// A fixed slowdown injected at the top of ListTasks (`time.Sleep(3*time.Second)`,
// reverted) fails it at 3.285 s against a 2.041 s bound while the calibration
// stays put — which a bound expressed only as a ratio of two board measurements
// could not catch, since a fixed delay raises both measurements and leaves the
// ratio flat.
func guardBound() time.Duration {
	return guardReferenceMedian() * guardHeadroom
}

// guardReferenceWork is a fixed CPU-, allocation- and GC-bound workload used as
// the machine-speed probe. It is deliberately independent of the board: a
// slowdown injected into the list path must raise the measured call without
// raising the calibration, or the guard could not catch it.
func guardReferenceWork() {
	data := make([]int, guardReferenceSize)
	for i := range data {
		data[i] = (i * 2654435761) % 65536
	}
	sort.Ints(data)
	seen := make(map[int]struct{}, len(data))
	for _, value := range data {
		seen[value] = struct{}{}
	}
	if len(seen) == 0 {
		panic("empty reference workload")
	}
}

// guardReferenceMedian times guardReferenceWork with the same warm-up, sample
// count and GC discipline the list calls get, so the two medians are
// comparable.
func guardReferenceMedian() time.Duration {
	return timeMedian(func() error {
		guardReferenceWork()
		return nil
	})
}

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

		bound := guardBound()

		GinkgoWriter.Printf(
			"medians: ListTasks=%s ListGoals=%s ListTopics=%s ListTasksBody=%s bound=%s\n",
			tasksMedian, goalsMedian, topicsMedian, bodyMedian, bound,
		)

		Expect(tasksMedian).To(BeNumerically("<", bound),
			"ListTasks median %s, bound %s", tasksMedian, bound)
		Expect(goalsMedian).To(BeNumerically("<", bound),
			"ListGoals median %s, bound %s", goalsMedian, bound)
		Expect(topicsMedian).To(BeNumerically("<", bound),
			"ListTopics median %s, bound %s", topicsMedian, bound)
		Expect(bodyMedian).To(BeNumerically("<", bound),
			"ListTasksBody median %s, bound %s", bodyMedian, bound)

		responses, err := h.board.ListTasks(ctx, taskQuery)
		Expect(err).ToNot(HaveOccurred())
		Expect(isExactInProgressSet(guardTaskNames(responses))).To(BeTrue(),
			"the status-filtered list must return exactly the in_progress set")
	})
})
