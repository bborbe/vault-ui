// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board_test

import (
	"context"
	"encoding/json"

	"github.com/bborbe/vault-cli/pkg/ops"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/board"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// The card carries the page's own `running:` value and whether the key is
// present at all, read from the vault-api source rows on the same path
// mode/role/jira take.
var _ = Describe("running state payload", func() {
	type runningCase struct {
		name       string
		running    bool
		runningSet bool
	}
	cases := []runningCase{
		{"explicit running true", true, true},
		{"explicit running false", false, true},
		{"running key absent", false, false},
	}

	// buildHarness seeds one task, one goal and one topic with the case's
	// running values on the vault-api source.
	buildHarness := func(tc runningCase) *harness {
		h := newHarness(item("Row"))
		h.list.items["23 Goals"] = []ops.TaskListItem{
			{Name: "Row", Status: "in_progress"},
		}
		h.list.items["23 Topics"] = []ops.TaskListItem{
			{Name: "Row", Status: "in_progress"},
		}
		h.source = vaultapi.NewSourceFromData(
			[]vaultapi.Task{{
				Title:      "Row",
				Vault:      vault.VaultName,
				Status:     "in_progress",
				Running:    tc.running,
				RunningSet: tc.runningSet,
			}},
			[]vaultapi.Goal{{
				Title:      "Row",
				Vault:      vault.VaultName,
				Status:     "in_progress",
				Running:    tc.running,
				RunningSet: tc.runningSet,
			}},
			[]vaultapi.Topic{{
				Title:      "Row",
				Vault:      vault.VaultName,
				Status:     "in_progress",
				Running:    tc.running,
				RunningSet: tc.runningSet,
			}},
			nil,
		)
		h.build()
		return h
	}

	It("serves running and running_set for a task, a goal and a topic", func() {
		for _, tc := range cases {
			h := buildHarness(tc)

			tasks, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
			Expect(err).NotTo(HaveOccurred())
			Expect(tasks).To(HaveLen(1), "task %s", tc.name)
			Expect(tasks[0].Running).To(Equal(tc.running), "task %s running", tc.name)
			Expect(tasks[0].RunningSet).To(Equal(tc.runningSet), "task %s running_set", tc.name)

			goals, err := h.board.ListGoals(context.Background(), board.GoalQuery{UpcomingHours: 8})
			Expect(err).NotTo(HaveOccurred())
			Expect(goals).To(HaveLen(1), "goal %s", tc.name)
			Expect(goals[0].Running).To(Equal(tc.running), "goal %s running", tc.name)
			Expect(goals[0].RunningSet).To(Equal(tc.runningSet), "goal %s running_set", tc.name)

			topics, err := h.board.ListTopics(context.Background(), board.TopicQuery{UpcomingHours: 8})
			Expect(err).NotTo(HaveOccurred())
			Expect(topics).To(HaveLen(1), "topic %s", tc.name)
			Expect(topics[0].Running).To(Equal(tc.running), "topic %s running", tc.name)
			Expect(topics[0].RunningSet).To(Equal(tc.runningSet), "topic %s running_set", tc.name)
		}
	})

	It("always emits running and running_set keys, including when both are false", func() {
		h := buildHarness(runningCase{"absent", false, false})

		tasks, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		goals, err := h.board.ListGoals(context.Background(), board.GoalQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		topics, err := h.board.ListTopics(context.Background(), board.TopicQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())

		checkKeys := func(label string, value any) {
			encoded, marshalErr := json.Marshal(value)
			Expect(marshalErr).NotTo(HaveOccurred())
			var rows []map[string]json.RawMessage
			Expect(json.Unmarshal(encoded, &rows)).To(Succeed())
			Expect(rows).To(HaveLen(1), label)
			Expect(rows[0]).To(HaveKey("running"), label)
			Expect(rows[0]).To(HaveKey("running_set"), label)
			Expect(string(rows[0]["running"])).To(Equal("false"), label)
			Expect(string(rows[0]["running_set"])).To(Equal("false"), label)
		}
		checkKeys("task", tasks)
		checkKeys("goal", goals)
		checkKeys("topic", topics)
	})
})

// The card tells the operator's flag from an agent's by the page's own
// flag_set_by, for all three kinds and through the real list mapping.
var _ = Describe("flag provenance payload", func() {
	It("serves flag_set_by for a task, a goal and a topic", func() {
		for _, setBy := range []string{"operator", "legacy", "agent", ""} {
			h := newHarness()
			h.source = vaultapi.NewSourceFromData(
				[]vaultapi.Task{{
					Title: "Row", Vault: vault.VaultName, Status: "in_progress", Flag: true, FlagSetBy: setBy,
				}},
				[]vaultapi.Goal{{
					Title: "Row", Vault: vault.VaultName, Status: "in_progress", Flag: true, FlagSetBy: setBy,
				}},
				[]vaultapi.Topic{{
					Title: "Row", Vault: vault.VaultName, Status: "in_progress", Flag: true, FlagSetBy: setBy,
				}},
				nil,
			)
			h.realOps = true
			h.build()

			tasks, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
			Expect(err).NotTo(HaveOccurred())
			Expect(tasks).To(HaveLen(1))
			Expect(tasks[0].FlagSetBy).To(Equal(setBy))
			goals, err := h.board.ListGoals(context.Background(), board.GoalQuery{UpcomingHours: 8})
			Expect(err).NotTo(HaveOccurred())
			Expect(goals).To(HaveLen(1))
			Expect(goals[0].FlagSetBy).To(Equal(setBy))
			topics, err := h.board.ListTopics(context.Background(), board.TopicQuery{UpcomingHours: 8})
			Expect(err).NotTo(HaveOccurred())
			Expect(topics).To(HaveLen(1))
			Expect(topics[0].FlagSetBy).To(Equal(setBy))
		}
	})
})
