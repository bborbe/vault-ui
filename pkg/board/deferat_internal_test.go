// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board

import (
	"context"
	"encoding/json"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

var _ = Describe("AddDeferAt", func() {
	now := time.Date(2026, 12, 27, 20, 0, 0, 0, time.UTC)
	cutoff := now.Add(8 * time.Hour)

	frame := func(item map[string]any) []byte {
		raw, err := json.Marshal(map[string]any{
			"seq": 7, "vault": "v", "kind": "task", "id": "t", "path": "p.md", "deleted": item == nil, "item": item,
		})
		Expect(err).NotTo(HaveOccurred())
		return raw
	}
	decode := func(raw []byte) (int, map[string]any) {
		var change struct {
			Seq  int            `json:"seq"`
			Item map[string]any `json:"item"`
		}
		Expect(json.Unmarshal(raw, &change)).To(Succeed())
		return change.Seq, change.Item
	}

	DescribeTable("gives a live row the instant whose mark the list computes",
		func(value, instant, mark string) {
			seq, item := decode(AddDeferAt(vaultapi.RowChangedEvent, frame(map[string]any{"title": "t", "defer_date": value})))
			Expect(seq).To(Equal(7))
			Expect(item["title"]).To(Equal("t"))
			Expect(item["defer_date"]).To(Equal(value))

			_, upcoming, deferred, err := deferVisibility(context.Background(), value, now, cutoff)
			Expect(err).NotTo(HaveOccurred())
			Expect(upcoming).To(Equal(mark == "upcoming"))
			Expect(deferred).To(Equal(mark == "deferred"))

			if instant == "" {
				Expect(item).To(HaveKeyWithValue("defer_at", BeNil()))
				return
			}
			got, err := time.Parse(time.RFC3339Nano, item["defer_at"].(string))
			Expect(err).NotTo(HaveOccurred())
			Expect(got.Format(time.RFC3339)).To(Equal(instant))
			Expect(got.After(now) && !got.After(cutoff)).To(Equal(mark == "upcoming"))
			Expect(got.After(cutoff)).To(Equal(mark == "deferred"))
		},
		Entry("date only, inside", "2026-12-28", "2026-12-28T00:00:00Z", "upcoming"),
		Entry("date only, beyond", "2027-01-20", "2027-01-20T00:00:00Z", "deferred"),
		Entry("RFC3339 with offset, inside", "2026-12-28T00:30:00+01:00", "2026-12-27T23:30:00Z", "upcoming"),
		Entry("RFC3339 with offset, beyond", "2027-01-20T09:30:00+01:00", "2027-01-20T08:30:00Z", "deferred"),
		Entry("Go UTC string, inside", "2026-12-28 00:00:00 +0000 UTC", "2026-12-28T00:00:00Z", "upcoming"),
		Entry("Go UTC string, beyond", "2027-01-20 00:00:00 +0000 UTC", "2027-01-20T00:00:00Z", "deferred"),
		Entry("Go offset string, inside", "2026-12-28 00:00:00 +0100 +0100", "2026-12-27T23:00:00Z", "upcoming"),
		Entry("Go offset string, beyond", "2027-01-20 00:00:00 +0100 +0100", "2027-01-19T23:00:00Z", "deferred"),
		Entry("zone-less local time, inside",
			now.Add(2*time.Hour).Local().Format("2006-01-02T15:04:05"), "2026-12-27T22:00:00Z", "upcoming"),
		Entry("zone-less local time, beyond",
			now.Add(48*time.Hour).Local().Format("2006-01-02T15:04:05"), "2026-12-29T20:00:00Z", "deferred"),
		Entry("past", "2026-12-01", "2026-12-01T00:00:00Z", "active"),
		Entry("unreadable", "next week", "", "active"),
		Entry("empty", "", "", "active"),
	)

	It("says null for an item without a defer date, so a cleared date clears the mark", func() {
		_, item := decode(AddDeferAt(vaultapi.RowChangedEvent, frame(map[string]any{"title": "t"})))
		Expect(item).To(HaveKeyWithValue("defer_at", BeNil()))
		_, item = decode(AddDeferAt(vaultapi.RowChangedEvent, frame(map[string]any{"title": "t", "defer_date": nil})))
		Expect(item).To(HaveKeyWithValue("defer_at", BeNil()))
	})

	It("leaves another event's data alone", func() {
		row := frame(map[string]any{"title": "t", "defer_date": "2027-01-20"})
		Expect(AddDeferAt("board", row)).To(Equal(row))
	})

	It("returns a deletion and a broken frame unchanged", func() {
		deletion := frame(nil)
		Expect(AddDeferAt(vaultapi.RowChangedEvent, deletion)).To(Equal(deletion))
		Expect(AddDeferAt(vaultapi.RowChangedEvent, []byte("{"))).To(Equal([]byte("{")))
	})
})
