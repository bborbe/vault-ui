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
		items, err := op.Execute(context.Background(), "", "test", "24 Goals", nil, true, "", "")
		Expect(err).NotTo(HaveOccurred())
		Expect(items).To(HaveLen(2))
		Expect(items[0].Phase).To(Equal("planning"))
	})

	It("carries a goal's assignee and priority onto the list item", func() {
		items, err := op.Execute(context.Background(), "", "test", "24 Goals", nil, true, "", "")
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

		items, err := taskOp.Execute(context.Background(), "", "test", "25 Tasks", nil, true, "", "")
		Expect(err).NotTo(HaveOccurred())
		Expect(items).To(HaveLen(1))
		Expect(items[0].CompletedDate).To(Equal("2026-12-01"))

		raw, err := json.Marshal(Task{Title: "A Task", CompletedDate: &completed})
		Expect(err).NotTo(HaveOccurred())
		Expect(string(raw)).To(ContainSubstring(`"completed_date":"2026-12-01"`))
	})

	It("filters goals by assignee", func() {
		items, err := op.Execute(
			context.Background(), "", "test", "24 Goals", nil, true, "anna", "",
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(items).To(HaveLen(1))
		Expect(items[0].Name).To(Equal("Other Goal"))
	})

	It("carries a topic's phase onto the list item", func() {
		items, err := op.Execute(context.Background(), "", "test", "23 Topics", nil, true, "", "")
		Expect(err).NotTo(HaveOccurred())
		Expect(items).To(HaveLen(1))
		Expect(items[0].Phase).To(Equal("execution"))
		Expect(items[0].Priority).To(Equal(3))
	})
})
