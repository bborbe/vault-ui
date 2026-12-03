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
})
