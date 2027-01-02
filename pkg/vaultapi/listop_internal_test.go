// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("listOperation", func() {
	source := NewSourceFromData(
		[]Task{},
		[]Goal{
			{
				Title: "A Goal", Status: "next", Phase: "planning", Vault: "test",
				Assignee: "ben", Priority: 2,
			},
			{Title: "Other Goal", Status: "next", Assignee: "anna", Vault: "test"},
		},
		[]Topic{
			{
				Title: "A Topic", Status: "in_progress", Phase: "execution", Vault: "test",
				Priority: 3,
			},
		},
		nil,
	)
	op := NewListOperation(source, "test", "25 Tasks", "24 Goals", "23 Topics")

	It("carries a goal's phase onto the list item", func() {
		items, err := op.Execute(context.Background(), "", "test", "24 Goals", nil, true, "", "", false)
		Expect(err).NotTo(HaveOccurred())
		Expect(items).To(HaveLen(2))
		Expect(items[0].Phase).To(Equal("planning"))
	})

	It("carries a goal's assignee and priority onto the list item", func() {
		items, err := op.Execute(context.Background(), "", "test", "24 Goals", nil, true, "", "", false)
		Expect(err).NotTo(HaveOccurred())
		Expect(items[0].Assignee).To(Equal("ben"))
		Expect(items[0].Priority).To(Equal(2))
	})

	It("carries a task's completed_date onto the list item and the wire", func() {
		// Two halves of one bug: the mapper could drop the field, and the json tag
		// could be mistyped so it decodes to nil. Either reproduces "no completion
		// date" silently, with no error anywhere — so both ends are pinned here
		// rather than relying on the board tests, which inject a list item directly
		// and would never notice.
		completed := "2026-12-01"
		taskSource := NewSourceFromData(
			[]Task{{Title: "A Task", Status: "completed", Vault: "test", CompletedDate: &completed}},
			[]Goal{},
			[]Topic{},
			nil,
		)
		taskOp := NewListOperation(taskSource, "test", "25 Tasks", "24 Goals", "23 Topics")

		items, err := taskOp.Execute(context.Background(), "", "test", "25 Tasks", nil, true, "", "", false)
		Expect(err).NotTo(HaveOccurred())
		Expect(items).To(HaveLen(1))
		Expect(items[0].CompletedDate).To(Equal("2026-12-01"))

		raw, err := json.Marshal(Task{Title: "A Task", CompletedDate: &completed})
		Expect(err).NotTo(HaveOccurred())
		Expect(string(raw)).To(ContainSubstring(`"completed_date":"2026-12-01"`))
	})

	It("carries a task's and a goal's effective stop mark and flag provenance from the vault-api wire", func() {
		// Decoded from vault-api's own JSON keys, so a mistyped tag fails here
		// rather than silently reading every row as not stopped. The item carries
		// the effective stopped value: the stand-down ordering is applied here,
		// where the raw stop_date and flag provenance exist.
		var task Task
		Expect(json.Unmarshal([]byte(`{"title":"A Task","status":"in_progress","vault":"test","flag":true,`+
			`"stopped":true,"stop_date":"2026-12-07T22:51:49+01:00","flag_set_by":"operator",`+
			`"flag_set_at":"2026-12-07T23:08:28.744277+01:00"}`), &task)).To(Succeed())
		var goal Goal
		Expect(json.Unmarshal([]byte(`{"title":"A Goal","status":"in_progress","vault":"test",`+
			`"stopped":true,"stop_date":"2026-11-29T12:00:00+01:00","flag_set_by":"agent",`+
			`"flag_set_at":"2026-11-30T09:00:00+01:00"}`), &goal)).To(Succeed())
		stopSource := NewSourceFromData([]Task{task}, []Goal{goal}, []Topic{}, nil)
		stopOp := NewListOperation(stopSource, "test", "25 Tasks", "24 Goals", "23 Topics")

		tasks, err := stopOp.Execute(context.Background(), "", "test", "25 Tasks", nil, true, "", "", false)
		Expect(err).NotTo(HaveOccurred())
		Expect(tasks).To(HaveLen(1))
		// The operator re-flagged after the stop, so the stop is lifted.
		Expect(tasks[0].Stopped).To(BeFalse())
		Expect(tasks[0].FlagSetBy).To(Equal("operator"))
		Expect(tasks[0].FlagSetAt).To(Equal("2026-12-07T23:08:28.744277+01:00"))

		goals, err := stopOp.Execute(context.Background(), "", "test", "24 Goals", nil, true, "", "", false)
		Expect(err).NotTo(HaveOccurred())
		Expect(goals).To(HaveLen(1))
		// An agent flag does not lift the stop.
		Expect(goals[0].Stopped).To(BeTrue())
		Expect(goals[0].FlagSetBy).To(Equal("agent"))
		Expect(goals[0].FlagSetAt).To(Equal("2026-11-30T09:00:00+01:00"))
	})

	Describe("claude_session_host", func() {
		const row = `{"title":"Page","status":"in_progress","vault":"test","claude_session_id":"session-1","claude_session_host":"burn"}`
		var hostSource *Source

		BeforeEach(func() {
			var task Task
			var goal Goal
			var topic Topic
			Expect(json.Unmarshal([]byte(row), &task)).To(Succeed())
			Expect(json.Unmarshal([]byte(row), &goal)).To(Succeed())
			Expect(json.Unmarshal([]byte(row), &topic)).To(Succeed())
			hostSource = NewSourceFromData([]Task{task}, []Goal{goal}, []Topic{topic}, nil)
		})

		DescribeTable("is carried from the wire and never outlives its session id",
			func(folder, kind string) {
				hostOp := NewListOperation(hostSource, "test", "25 Tasks", "24 Goals", "23 Topics")
				list := func() (string, string) {
					items, err := hostOp.Execute(
						context.Background(), "", "test", folder, nil, true, "", "", false,
					)
					Expect(err).NotTo(HaveOccurred())
					Expect(items).To(HaveLen(1))
					return items[0].ClaudeSessionID, items[0].ClaudeSessionHost
				}
				id, host := list()
				Expect(id).To(Equal("session-1"))
				Expect(host).To(Equal("burn"))

				for _, written := range []string{"session-2", ""} {
					hostSource.RecordPending("test", kind, "Page", PendingFields{
						ClaudeSessionID: strptr(written),
					})
					id, host = list()
					Expect(id).To(Equal(written))
					Expect(host).To(BeEmpty())
				}
			},
			Entry("task", "25 Tasks", KindTask),
			Entry("goal", "24 Goals", KindGoal),
			Entry("topic", "23 Topics", KindTopic),
		)

		It("drops the host from a held task row whose id a pending write replaced", func() {
			item := TaskListItem(hostSource, "test", hostSource.Tasks("test")[0])
			Expect(OverlayTaskItem(hostSource, "test", item).ClaudeSessionHost).To(Equal("burn"))

			hostSource.RecordPending("test", KindTask, "Page", PendingFields{
				ClaudeSessionID: strptr("session-2"),
			})
			Expect(OverlayTaskItem(hostSource, "test", item).ClaudeSessionHost).To(BeEmpty())
		})
	})

	It("filters goals by assignee", func() {
		items, err := op.Execute(
			context.Background(), "", "test", "24 Goals", nil, true, "anna", "", false,
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(items).To(HaveLen(1))
		Expect(items[0].Name).To(Equal("Other Goal"))
	})

	It("carries a topic's phase onto the list item", func() {
		items, err := op.Execute(context.Background(), "", "test", "23 Topics", nil, true, "", "", false)
		Expect(err).NotTo(HaveOccurred())
		Expect(items).To(HaveLen(1))
		Expect(items[0].Phase).To(Equal("execution"))
		Expect(items[0].Priority).To(Equal(3))
	})
})
