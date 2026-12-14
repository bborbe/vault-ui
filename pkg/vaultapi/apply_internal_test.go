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

var _ = Describe("Source.ApplyRowChange", func() {
	var source *Source
	var ctx context.Context

	BeforeEach(func() {
		source = NewSource(nil, testClock())
		ctx = context.Background()
	})

	apply := func(change RowChange) error {
		return source.ApplyRowChange(ctx, change)
	}

	taskChange := func(seq int64, status, title string) RowChange {
		item, err := json.Marshal(Task{
			ID: "T1", Title: title, Vault: "personal", Status: status,
		})
		Expect(err).NotTo(HaveOccurred())
		return RowChange{
			Seq: seq, Vault: "personal", Kind: KindTask, ID: "T1",
			Item: item,
		}
	}

	It("upserts an in-set task and advances the revision once", func() {
		before := source.Revision("Personal")
		Expect(apply(taskChange(1, "todo", "T1"))).To(Succeed())
		tasks := source.Tasks("Personal")
		Expect(tasks).To(HaveLen(1))
		Expect(tasks[0].Title).To(Equal("T1"))
		Expect(source.Revision("Personal")).To(Equal(before + 1))
	})

	It("bumps only the session revision when a task change is session-only", func() {
		session := "s1"
		item, err := json.Marshal(Task{
			ID: "T1", Title: "T1", Vault: "personal", Status: "todo", ClaudeSessionID: &session,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(apply(RowChange{
			Seq: 1, Vault: "personal", Kind: KindTask, ID: "T1", Item: item,
		})).To(Succeed())
		pageBefore := source.Revision("Personal")
		sessionBefore := source.SessionRevision("Personal")

		session2 := "s2"
		item2, err := json.Marshal(Task{
			ID: "T1", Title: "T1", Vault: "personal", Status: "todo", ClaudeSessionID: &session2,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(apply(RowChange{
			Seq: 2, Vault: "personal", Kind: KindTask, ID: "T1", Item: item2,
		})).To(Succeed())

		Expect(source.Revision("Personal")).To(Equal(pageBefore))
		Expect(source.SessionRevision("Personal")).To(Equal(sessionBefore + 1))
	})

	It("normalizes an event row to the poll projection so excluded fields do not bump the page revision", func() {
		session1 := "s1"
		seed, err := json.Marshal(Task{
			ID: "T1", Title: "T1", Vault: "personal", Status: "todo",
			ClaudeSessionID: &session1,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(apply(RowChange{
			Seq: 1, Vault: "personal", Kind: KindTask, ID: "T1", Item: seed,
		})).To(Succeed())
		pageBefore := source.Revision("Personal")
		sessionBefore := source.SessionRevision("Personal")

		cluster := "c1"
		session2 := "s2"
		event, err := json.Marshal(Task{
			ID: "T1", Title: "T1", Vault: "personal", Status: "todo",
			ClaudeSessionID: &session2,
			TaskType:        "task",
			Stage:           "execute",
			Cluster:         &cluster,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(apply(RowChange{
			Seq: 2, Vault: "personal", Kind: KindTask, ID: "T1", Item: event,
		})).To(Succeed())

		Expect(source.Revision("Personal")).To(Equal(pageBefore))
		Expect(source.SessionRevision("Personal")).To(Equal(sessionBefore + 1))
		tasks := source.Tasks("Personal")
		Expect(tasks).To(HaveLen(1))
		Expect(tasks[0].TaskType).To(BeEmpty())
		Expect(tasks[0].Stage).To(BeEmpty())
		Expect(tasks[0].Cluster).To(BeNil())
	})

	It("replaces an existing row instead of duplicating it", func() {
		Expect(apply(taskChange(1, "todo", "Old"))).To(Succeed())
		Expect(apply(taskChange(2, "in_progress", "New"))).To(Succeed())
		tasks := source.Tasks("Personal")
		Expect(tasks).To(HaveLen(1))
		Expect(tasks[0].Title).To(Equal("New"))
		Expect(tasks[0].Status).To(Equal("in_progress"))
	})

	It("drops a row that moves out of the polled set", func() {
		Expect(apply(taskChange(1, "todo", "T1"))).To(Succeed())
		Expect(apply(taskChange(2, "aborted", "T1"))).To(Succeed())
		Expect(source.Tasks("Personal")).To(BeEmpty())
	})

	It("keeps a completion inside the lookback window and drops an old one", func() {
		recent := RowChange{
			Seq: 1, Vault: "personal", Kind: KindTask, ID: "T1",
			Item: json.RawMessage(
				`{"id":"T1","title":"T1","vault":"personal","status":"completed",` +
					`"updated_at":"2026-12-02T10:00:00Z"}`,
			),
		}
		Expect(apply(recent)).To(Succeed())
		Expect(source.Tasks("Personal")).To(HaveLen(1))

		old := RowChange{
			Seq: 2, Vault: "personal", Kind: KindTask, ID: "T2",
			Item: json.RawMessage(
				`{"id":"T2","title":"T2","vault":"personal","status":"completed",` +
					`"updated_at":"2026-12-01T00:00:00Z"}`,
			),
		}
		Expect(apply(old)).To(Succeed())
		Expect(source.Tasks("Personal")).To(HaveLen(1))
	})

	It("drops a row on a deleted frame without an item", func() {
		Expect(apply(taskChange(1, "todo", "T1"))).To(Succeed())
		deleted := RowChange{
			Seq: 2, Vault: "personal", Kind: KindTask, ID: "T1", Deleted: true,
		}
		Expect(apply(deleted)).To(Succeed())
		Expect(source.Tasks("Personal")).To(BeEmpty())
	})

	It("upserts and drops goals and topics by title", func() {
		goalItem, err := json.Marshal(Goal{Title: "G1", Vault: "personal", Status: "active"})
		Expect(err).NotTo(HaveOccurred())
		Expect(apply(RowChange{
			Seq: 1, Vault: "personal", Kind: KindGoal, ID: "G1", Item: goalItem,
		})).To(Succeed())
		Expect(source.Goals("Personal")).To(HaveLen(1))

		topicItem, err := json.Marshal(Topic{Title: "TP1", Vault: "personal"})
		Expect(err).NotTo(HaveOccurred())
		Expect(apply(RowChange{
			Seq: 2, Vault: "personal", Kind: KindTopic, ID: "TP1", Item: topicItem,
		})).To(Succeed())
		Expect(source.Topics("Personal")).To(HaveLen(1))

		Expect(apply(RowChange{
			Seq: 3, Vault: "personal", Kind: KindGoal, ID: "G1", Deleted: true,
		})).To(Succeed())
		Expect(source.Goals("Personal")).To(BeEmpty())
	})

	It("rejects an unknown kind and mutates nothing", func() {
		before := source.Revision("Personal")
		err := apply(RowChange{Seq: 1, Vault: "personal", Kind: "bogus", ID: "X"})
		Expect(err).To(HaveOccurred())
		Expect(source.Revision("Personal")).To(Equal(before))
	})

	It("rejects a malformed item and mutates nothing", func() {
		before := source.Revision("Personal")
		err := apply(RowChange{
			Seq: 1, Vault: "personal", Kind: KindTask, ID: "T1",
			Item: json.RawMessage(`{bad`),
		})
		Expect(err).To(HaveOccurred())
		Expect(source.Tasks("Personal")).To(BeEmpty())
		Expect(source.Revision("Personal")).To(Equal(before))
	})

	// vault-api reports the page name in the envelope's id at create and the
	// task_identifier UUID in the item, so the same file arrives under different
	// ids. The cache must resolve every shape to the one cached row.
	const uuidID = "7c4e1b02-9a6d-4f3e-8b21-5d0f6a2c9e47"

	taskRow := func(status string, flag bool) json.RawMessage {
		item, err := json.Marshal(Task{
			ID: uuidID, Title: "The Task", Path: "25 Tasks/The Task.md",
			Vault: "personal", Status: status, Flag: flag,
		})
		Expect(err).NotTo(HaveOccurred())
		return item
	}

	It("keeps one row when the envelope id is the slug and the item carries the UUID", func() {
		Expect(apply(RowChange{
			Seq: 1, Vault: "personal", Kind: KindTask, ID: "the-task",
			Path: "25 Tasks/The Task.md", Item: taskRow("todo", false),
		})).To(Succeed())
		Expect(apply(RowChange{
			Seq: 2, Vault: "personal", Kind: KindTask, ID: uuidID,
			Path: "25 Tasks/The Task.md", Item: taskRow("todo", true),
		})).To(Succeed())

		tasks := source.Tasks("Personal")
		Expect(tasks).To(HaveLen(1))
		Expect(tasks[0].Flag).To(BeTrue())
	})

	It("keeps one row when the envelope id is the title and the item carries the UUID", func() {
		Expect(apply(RowChange{
			Seq: 1, Vault: "personal", Kind: KindTask, ID: "The Task",
			Path: "25 Tasks/The Task.md", Item: taskRow("todo", false),
		})).To(Succeed())
		Expect(apply(RowChange{
			Seq: 2, Vault: "personal", Kind: KindTask, ID: "The Task",
			Path: "25 Tasks/The Task.md", Item: taskRow("in_progress", false),
		})).To(Succeed())

		tasks := source.Tasks("Personal")
		Expect(tasks).To(HaveLen(1))
		Expect(tasks[0].Status).To(Equal("in_progress"))
	})

	It("keeps one row when the UUID arrives first and a title-keyed event follows", func() {
		Expect(apply(RowChange{
			Seq: 1, Vault: "personal", Kind: KindTask, ID: uuidID,
			Path: "25 Tasks/The Task.md", Item: taskRow("todo", false),
		})).To(Succeed())
		Expect(apply(RowChange{
			Seq: 2, Vault: "personal", Kind: KindTask, ID: "The Task",
			Path: "25 Tasks/The Task.md", Item: taskRow("todo", true),
		})).To(Succeed())

		tasks := source.Tasks("Personal")
		Expect(tasks).To(HaveLen(1))
		Expect(tasks[0].Flag).To(BeTrue())
	})

	It("drops a row by the envelope path when the delete frame carries no item", func() {
		Expect(apply(RowChange{
			Seq: 1, Vault: "personal", Kind: KindTask, ID: "the-task",
			Path: "25 Tasks/The Task.md", Item: taskRow("todo", false),
		})).To(Succeed())
		Expect(apply(RowChange{
			Seq: 2, Vault: "personal", Kind: KindTask, ID: "the-task",
			Path: "25 Tasks/The Task.md", Deleted: true,
		})).To(Succeed())
		Expect(source.Tasks("Personal")).To(BeEmpty())
	})
})
