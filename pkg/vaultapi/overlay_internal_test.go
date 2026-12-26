// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	"sync"
	"time"

	libtime "github.com/bborbe/time"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Overlay", func() {
	var (
		clock   libtime.CurrentDateTime
		start   time.Time
		overlay *Overlay
	)
	BeforeEach(func() {
		start = time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
		clock = libtime.NewCurrentDateTime()
		clock.SetNow(libtime.DateTime(start))
		overlay = NewOverlay(clock, DefaultPendingTTL)
	})

	It("overlays pending values while vault-api is stale", func() {
		overlay.Record("v", KindTask, "T", PendingFields{
			Flag: boolPtr(true), Assignee: strPtr("ben"),
		})
		got := overlay.Apply("v", KindTask, "T", OverlayValues{Status: "next"})
		Expect(got).To(Equal(OverlayValues{Flag: true, Assignee: "ben", Status: "next"}))
		Expect(overlay.Len()).To(Equal(1))
	})

	It("leaves other items and kinds untouched", func() {
		overlay.Record("v", KindTask, "T", PendingFields{Flag: boolPtr(true)})
		Expect(overlay.Apply("v", KindGoal, "T", OverlayValues{}).Flag).To(BeFalse())
		Expect(overlay.Apply("w", KindTask, "T", OverlayValues{}).Flag).To(BeFalse())
	})

	It("drops the entry once vault-api reports the written values", func() {
		overlay.Record("v", KindTask, "T", PendingFields{Phase: strPtr("execution")})
		got := overlay.Apply("v", KindTask, "T", OverlayValues{Phase: "execution"})
		Expect(got.Phase).To(Equal("execution"))
		Expect(overlay.Len()).To(Equal(0))
		// a later revert on vault-api's side is no longer masked
		Expect(overlay.Apply("v", KindTask, "T", OverlayValues{Phase: "todo"}).Phase).
			To(Equal("todo"))
	})

	It("keeps fields vault-api has not caught up on", func() {
		overlay.Record("v", KindTask, "T", PendingFields{
			Phase: strPtr("done"), Status: strPtr("completed"),
		})
		got := overlay.Apply("v", KindTask, "T", OverlayValues{Phase: "done", Status: "in_progress"})
		Expect(got.Status).To(Equal("completed"))
		Expect(overlay.Len()).To(Equal(1))
	})

	It("expires an entry after the TTL", func() {
		overlay.Record("v", KindTask, "T", PendingFields{Assignee: strPtr("ben")})
		clock.SetNow(libtime.DateTime(start.Add(DefaultPendingTTL)))
		Expect(overlay.Apply("v", KindTask, "T", OverlayValues{}).Assignee).To(BeEmpty())
		Expect(overlay.Len()).To(Equal(0))
	})

	It("overlays a cleared field as empty or false", func() {
		overlay.Record("v", KindGoal, "G", PendingFields{
			Flag: boolPtr(false), Assignee: strPtr(""), ClaudeSessionID: strPtr(""),
		})
		got := overlay.Apply("v", KindGoal, "G", OverlayValues{
			Flag: true, Assignee: "ben", ClaudeSessionID: "abc",
		})
		Expect(got).To(Equal(OverlayValues{}))
	})

	It("lets a later write win over an earlier pending one", func() {
		overlay.Record("v", KindTask, "T", PendingFields{Flag: boolPtr(true)})
		overlay.Record("v", KindTask, "T", PendingFields{Flag: boolPtr(false)})
		Expect(overlay.Apply("v", KindTask, "T", OverlayValues{Flag: true}).Flag).To(BeFalse())
	})

	It("advances its version on record, catch-up and expiry", func() {
		v0 := overlay.Version("v")
		overlay.Record("v", KindTask, "T", PendingFields{Flag: boolPtr(true)})
		v1 := overlay.Version("v")
		Expect(v1).To(BeNumerically(">", v0))
		overlay.Record("v", KindTask, "U", PendingFields{Flag: boolPtr(true)})
		_ = overlay.Apply("v", KindTask, "T", OverlayValues{Flag: true})
		v2 := overlay.Version("v")
		Expect(v2).To(BeNumerically(">", v1+1))
		clock.SetNow(libtime.DateTime(start.Add(DefaultPendingTTL)))
		Expect(overlay.Version("v")).To(BeNumerically(">", v2))
		Expect(overlay.Len()).To(Equal(0))
	})

	It("keeps each vault's version independent", func() {
		overlay.Record("v", KindTask, "T", PendingFields{Flag: boolPtr(true)})
		other := overlay.Version("w")
		Expect(overlay.Version("v")).To(BeNumerically(">", other))
		Expect(overlay.Version("w")).To(Equal(other))

		// An expiry purges v's entry and advances v's counter only.
		clock.SetNow(libtime.DateTime(start.Add(DefaultPendingTTL)))
		Expect(overlay.Version("v")).To(BeNumerically(">", other))
		Expect(overlay.Version("w")).To(Equal(other))
	})

	It("is safe for concurrent use", func() {
		var wg sync.WaitGroup
		for i := 0; i < 50; i++ {
			wg.Add(2)
			go func() {
				defer wg.Done()
				overlay.Record("v", KindTask, "T", PendingFields{Flag: boolPtr(true)})
			}()
			go func() {
				defer wg.Done()
				_ = overlay.Apply("v", KindTask, "T", OverlayValues{})
			}()
		}
		wg.Wait()
	})
})

var _ = Describe("Overlay.PendingValues", func() {
	var (
		clock   libtime.CurrentDateTime
		start   time.Time
		overlay *Overlay
	)
	BeforeEach(func() {
		start = time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
		clock = libtime.NewCurrentDateTime()
		clock.SetNow(libtime.DateTime(start))
		overlay = NewOverlay(clock, DefaultPendingTTL)
	})

	It("lays the pending fields over matching values without consuming the entry", func() {
		overlay.Record("v", KindTask, "T", PendingFields{
			Flag: boolPtr(true), Assignee: strPtr("ben"),
		})
		// The build path has already overlaid the row, so the passed values match
		// the pending ones. A consuming read would drop the entry here.
		got := overlay.PendingValues("v", KindTask, "T", OverlayValues{
			Flag: true, Assignee: "ben", Status: "next",
		})
		Expect(got).To(Equal(OverlayValues{Flag: true, Assignee: "ben", Status: "next"}))
		before := overlay.Version("v")
		_ = overlay.PendingValues("v", KindTask, "T", OverlayValues{Flag: true, Assignee: "ben"})
		Expect(overlay.Len()).To(Equal(1))
		Expect(overlay.Version("v")).To(Equal(before))
	})

	It("overlays a value vault-api has not caught up on", func() {
		overlay.Record("v", KindTask, "T", PendingFields{Flag: boolPtr(true)})
		Expect(overlay.PendingValues("v", KindTask, "T", OverlayValues{Flag: false}).Flag).To(BeTrue())
	})

	It("purges an expired entry and bumps the version", func() {
		overlay.Record("v", KindTask, "T", PendingFields{Flag: boolPtr(true)})
		before := overlay.Version("v")
		clock.SetNow(libtime.DateTime(start.Add(DefaultPendingTTL)))
		Expect(overlay.PendingValues("v", KindTask, "T", OverlayValues{Flag: false}).Flag).To(BeFalse())
		Expect(overlay.Len()).To(Equal(0))
		Expect(overlay.Version("v")).To(BeNumerically(">", before))
	})
})

var _ = Describe("listOperation with pending writes", func() {
	It("serves the pending value until vault-api catches up", func() {
		source := NewSourceFromData(
			[]Task{{Title: "T", Status: "next", Vault: "test"}},
			[]Goal{{Title: "G", Vault: "test", Flag: true}},
			[]Topic{{Title: "P", Vault: "test"}},
			nil,
		)
		source.RecordPending("test", KindTask, "T", PendingFields{Assignee: strPtr("ben")})
		source.RecordPending("test", KindGoal, "G", PendingFields{Flag: boolPtr(false)})
		source.RecordPending("test", KindTopic, "P", PendingFields{Phase: strPtr("execution")})
		op := NewListOperation(source, "test", "25 Tasks", "24 Goals", "23 Topics")
		ctx := context.Background()

		tasks, err := op.Execute(ctx, "", "test", "25 Tasks", nil, true, "", "", false)
		Expect(err).NotTo(HaveOccurred())
		Expect(tasks[0].Assignee).To(Equal("ben"))
		goals, err := op.Execute(ctx, "", "test", "24 Goals", nil, true, "", "", false)
		Expect(err).NotTo(HaveOccurred())
		Expect(goals[0].Flag).To(BeFalse())
		topics, err := op.Execute(ctx, "", "test", "23 Topics", nil, true, "", "", false)
		Expect(err).NotTo(HaveOccurred())
		Expect(topics[0].Phase).To(Equal("execution"))
	})
})

var _ = Describe("Overlay during an outage", func() {
	var (
		clock   libtime.CurrentDateTime
		start   time.Time
		overlay *Overlay
	)
	BeforeEach(func() {
		start = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
		clock = libtime.NewCurrentDateTime()
		clock.SetNow(libtime.DateTime(start))
		overlay = NewOverlay(clock, DefaultPendingTTL)
	})
	advance := func(d time.Duration) {
		clock.SetNow(libtime.DateTime(clock.Now().Time().Add(d)))
	}

	It("does not expire an entry at any expiry site while in an outage", func() {
		overlay.Record("v", KindTask, "T", PendingFields{
			Flag: boolPtr(true), Assignee: strPtr("ben"),
		})
		overlay.SetOutage(true)
		advance(10 * DefaultPendingTTL)

		Expect(overlay.Apply("v", KindTask, "T", OverlayValues{}).Flag).To(BeTrue())
		Expect(overlay.PendingValues("v", KindTask, "T", OverlayValues{}).Assignee).
			To(Equal("ben"))
		_ = overlay.Version("v")
		named, _ := overlay.PendingAssignees(nil)
		Expect(named).To(ContainElement("ben"))
		Expect(overlay.Len()).To(Equal(1))
	})

	It("merges a later write over an entry that did not expire during the outage", func() {
		overlay.Record("v", KindTask, "T", PendingFields{Flag: boolPtr(true)})
		overlay.SetOutage(true)
		advance(10 * DefaultPendingTTL)
		overlay.Record("v", KindTask, "T", PendingFields{Assignee: strPtr("ben")})
		got := overlay.PendingValues("v", KindTask, "T", OverlayValues{})
		Expect(got.Flag).To(BeTrue())
		Expect(got.Assignee).To(Equal("ben"))
	})

	It("gives each entry a full TTL from the recovery", func() {
		overlay.Record("v", KindTask, "T", PendingFields{Flag: boolPtr(true)})
		overlay.SetOutage(true)
		advance(10 * DefaultPendingTTL)
		overlay.SetOutage(false)

		advance(DefaultPendingTTL - time.Second)
		Expect(overlay.Apply("v", KindTask, "T", OverlayValues{}).Flag).To(BeTrue())
		Expect(overlay.Len()).To(Equal(1))

		advance(2 * time.Second)
		Expect(overlay.Apply("v", KindTask, "T", OverlayValues{}).Flag).To(BeFalse())
		Expect(overlay.Len()).To(Equal(0))
	})

	It("expires entries recorded during the outage a full TTL after recovery", func() {
		overlay.SetOutage(true)
		overlay.Record("v", KindTask, "T", PendingFields{Flag: boolPtr(true)})
		advance(5 * DefaultPendingTTL)
		overlay.SetOutage(false)
		advance(DefaultPendingTTL - time.Second)
		Expect(overlay.PendingValues("v", KindTask, "T", OverlayValues{}).Flag).To(BeTrue())
		advance(time.Second)
		Expect(overlay.PendingValues("v", KindTask, "T", OverlayValues{}).Flag).To(BeFalse())
	})
})

var _ = Describe("Source overlay outage", func() {
	var (
		clock  libtime.CurrentDateTime
		source *Source
	)
	BeforeEach(func() {
		clock = libtime.NewCurrentDateTime()
		clock.SetNow(libtime.DateTime(time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)))
		source = NewSource(&fakeClient{}, clock)
	})
	advance := func(d time.Duration) {
		clock.SetNow(libtime.DateTime(clock.Now().Time().Add(d)))
	}

	It("keeps a pending write through a stream outage and restarts its TTL on recovery", func() {
		source.RecordPending("v", KindTask, "T", PendingFields{Flag: boolPtr(true)})
		source.setStreamDown(true)
		advance(10 * DefaultPendingTTL)
		Expect(source.pending.Apply("v", KindTask, "T", OverlayValues{}).Flag).To(BeTrue())

		source.setStreamDown(false)
		advance(DefaultPendingTTL - time.Second)
		Expect(source.pending.PendingValues("v", KindTask, "T", OverlayValues{}).Flag).To(BeTrue())
		advance(2 * time.Second)
		Expect(source.pending.PendingValues("v", KindTask, "T", OverlayValues{}).Flag).To(BeFalse())
	})

	It("keeps a pending write through a failed-load outage and restarts its TTL on recovery", func() {
		source.RecordPending("v", KindTask, "T", PendingFields{Flag: boolPtr(true)})
		source.setLoadFailed(nil)
		advance(10 * DefaultPendingTTL)
		Expect(source.pending.Apply("v", KindTask, "T", OverlayValues{}).Flag).To(BeTrue())

		source.setOutageLocked(false, false)
		advance(DefaultPendingTTL - time.Second)
		Expect(source.pending.PendingValues("v", KindTask, "T", OverlayValues{}).Flag).To(BeTrue())
		advance(2 * time.Second)
		Expect(source.pending.PendingValues("v", KindTask, "T", OverlayValues{}).Flag).To(BeFalse())
	})
})

func strPtr(v string) *string { return &v }

func boolPtr(v bool) *bool { return &v }
