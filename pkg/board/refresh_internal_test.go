// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board

import (
	"context"
	"sync"
	"time"

	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/pkg/ops"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// stubProbe is a SessionProbe whose transcript read always misses, so the
// activity date derives from the row's own updated_at.
type stubProbe struct{}

func (stubProbe) TranscriptMtime(_ context.Context, _ string) *libtime.DateTime {
	return nil
}

// countingProbe is a SessionProbe that counts TranscriptMtime calls and answers
// with a configurable mtime, so a spec can prove how many wrapper lookups a
// refresh made.
type countingProbe struct {
	mu    sync.Mutex
	calls int
	mtime *libtime.DateTime
}

func (p *countingProbe) TranscriptMtime(_ context.Context, _ string) *libtime.DateTime {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	return p.mtime
}

func (p *countingProbe) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

var refreshVault = Vault{
	Name:         "personal",
	VaultName:    "Personal",
	Path:         "/vault",
	TasksFolder:  "24 Tasks",
	GoalsFolder:  "23 Goals",
	TopicsFolder: "23 Topics",
}

var _ = Describe("refreshTaskRows", func() {
	It("re-derives the session fields from the source's current updated_at and claude_session_id", func() {
		source := vaultapi.NewSourceFromData(
			[]vaultapi.Task{{
				Title:           "Task",
				Vault:           refreshVault.VaultName,
				Status:          "in_progress",
				UpdatedAt:       "2026-11-30T10:00:00Z",
				ClaudeSessionID: strptr("session-new"),
			}},
			nil, nil, nil,
		)
		b := &board{
			clock:      libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime { return libtime.DateTime(time.Time{}) }),
			transcript: stubProbe{}.TranscriptMtime,
			source:     source,
		}
		held := []taskSnapshotRow{{
			item: ops.TaskListItem{
				Name:            "Task",
				Status:          "in_progress",
				ModifiedDate:    "2026-01-01T00:00:00Z",
				ClaudeSessionID: "session-old",
			},
			vault: refreshVault,
		}}

		rows, err := b.refreshTaskRows(context.Background(), refreshVault, held)
		Expect(err).NotTo(HaveOccurred())
		Expect(rows).To(HaveLen(1))
		Expect(rows[0].item.ModifiedDate).To(Equal("2026-11-30T10:00:00Z"))
		Expect(rows[0].item.ClaudeSessionID).To(Equal("session-new"))
		Expect(rows[0].activityDate).NotTo(BeNil())
		Expect(rows[0].activityDate.Time().UTC().Format(time.RFC3339)).
			To(Equal("2026-11-30T10:00:00Z"))
	})

	It("keeps a claude_session_id that only the pending write carries", func() {
		// The write recorded its session id on the overlay and the post-write
		// hook did not refresh the source, so the raw cached row is still the
		// pre-write value. A refresh that read the raw rows would revert the card
		// the full build had just published with the written id.
		source := vaultapi.NewSourceFromData(
			[]vaultapi.Task{{
				Title:     "Task",
				Vault:     refreshVault.VaultName,
				Status:    "in_progress",
				UpdatedAt: "2026-11-30T10:00:00Z",
			}},
			nil, nil, nil,
		)
		source.RecordPending(refreshVault.VaultName, vaultapi.KindTask, "Task", vaultapi.PendingFields{
			ClaudeSessionID: strptr("session-written"),
		})
		b := &board{
			clock:      libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime { return libtime.DateTime(time.Time{}) }),
			transcript: stubProbe{}.TranscriptMtime,
			source:     source,
		}
		held := []taskSnapshotRow{{
			item: ops.TaskListItem{
				Name:            "Task",
				Status:          "in_progress",
				ModifiedDate:    "2026-11-30T10:00:00Z",
				ClaudeSessionID: "session-old",
			},
			vault: refreshVault,
		}}

		rows, err := b.refreshTaskRows(context.Background(), refreshVault, held)
		Expect(err).NotTo(HaveOccurred())
		Expect(rows[0].item.ClaudeSessionID).To(Equal("session-written"))
	})

	It("leaves the held items untouched when the board has no source", func() {
		b := &board{
			clock:      libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime { return libtime.DateTime(time.Time{}) }),
			transcript: stubProbe{}.TranscriptMtime,
		}
		held := []taskSnapshotRow{{
			item: ops.TaskListItem{
				Name:            "Task",
				Status:          "in_progress",
				ModifiedDate:    "2026-01-01T00:00:00Z",
				ClaudeSessionID: "session-old",
			},
			vault: refreshVault,
		}}

		rows, err := b.refreshTaskRows(context.Background(), refreshVault, held)
		Expect(err).NotTo(HaveOccurred())
		Expect(rows[0].item.ModifiedDate).To(Equal("2026-01-01T00:00:00Z"))
		Expect(rows[0].item.ClaudeSessionID).To(Equal("session-old"))
	})

	It("probes a shared session once, not twice per row", func() {
		const sessionID = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
		mtime := libtime.DateTime(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
		probe := &countingProbe{mtime: &mtime}
		b := &board{
			clock:      libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime { return libtime.DateTime(time.Time{}) }),
			transcript: probe.TranscriptMtime,
		}
		held := []taskSnapshotRow{
			{item: ops.TaskListItem{
				Name: "One", Status: "in_progress",
				ModifiedDate: "2026-01-01T00:00:00Z", ClaudeSessionID: sessionID,
			}},
			{item: ops.TaskListItem{
				Name: "Two", Status: "in_progress",
				ModifiedDate: "2026-01-01T00:00:00Z", ClaudeSessionID: sessionID,
			}},
		}

		rows, err := b.refreshTaskRows(context.Background(), refreshVault, held)
		Expect(err).NotTo(HaveOccurred())
		Expect(rows).To(HaveLen(2))
		// The session badge and the activity date ask the same question twice per
		// row; the memo collapses both rows and both fields to one lookup.
		Expect(probe.count()).To(Equal(1))
	})

	It("memoises a nil transcript answer so a second row does not re-ask", func() {
		const sessionID = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
		probe := &countingProbe{}
		b := &board{
			clock:      libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime { return libtime.DateTime(time.Time{}) }),
			transcript: probe.TranscriptMtime,
		}
		held := []taskSnapshotRow{
			{item: ops.TaskListItem{
				Name: "One", Status: "in_progress",
				ModifiedDate: "2026-01-01T00:00:00Z", ClaudeSessionID: sessionID,
			}},
			{item: ops.TaskListItem{
				Name: "Two", Status: "in_progress",
				ModifiedDate: "2026-01-01T00:00:00Z", ClaudeSessionID: sessionID,
			}},
		}

		rows, err := b.refreshTaskRows(context.Background(), refreshVault, held)
		Expect(err).NotTo(HaveOccurred())
		Expect(rows).To(HaveLen(2))
		Expect(probe.count()).To(Equal(1))
	})

	DescribeTable("maps the cached session fields and leaves uncached rows null",
		func(row ops.TaskListItem, expectState bool) {
			source := &fakeBatchSource{}
			cache := NewRowStateCache(source, nil)
			if row.ClaudeSessionID != "" {
				cache.Observe(context.Background(), refreshVault.VaultName, "task", keys(
					refreshVault.VaultName, "task", row.Name,
				))
				Expect(cache.Update(context.Background())).To(Succeed())
			}
			probe := &countingProbe{}
			b := &board{
				clock:      libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime { return libtime.DateTime(time.Time{}) }),
				transcript: probe.TranscriptMtime,
				rowStates:  cache,
			}
			held := []taskSnapshotRow{{item: row}}

			rows, err := b.refreshTaskRows(context.Background(), refreshVault, held)
			Expect(err).NotTo(HaveOccurred())
			Expect(rows).To(HaveLen(1))
			Expect(probe.count()).To(Equal(0))
			if expectState {
				Expect(rows[0].sessionState).To(HaveValue(Equal("live")))
			} else {
				Expect(rows[0].sessionState).To(BeNil())
			}
		},
		Entry("completed row with a session id uses the cached answer", ops.TaskListItem{
			Name: "Done", Status: "completed",
			ModifiedDate:    "2026-01-01T00:00:00Z",
			ClaudeSessionID: "cccccccc-cccc-cccc-cccc-cccccccccccc",
		}, true),
		Entry("unbound row has null session fields", ops.TaskListItem{
			Name: "Unbound", Status: "in_progress",
			ModifiedDate: "2026-01-01T00:00:00Z",
		}, false),
		Entry("non-UUID session id uses the cached answer", ops.TaskListItem{
			Name: "Malformed", Status: "in_progress",
			ModifiedDate:    "2026-01-01T00:00:00Z",
			ClaudeSessionID: "not-a-uuid",
		}, true),
	)

	It("maps the cached answer without calling the wrapper", func() {
		const sessionID = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee"
		source := &fakeBatchSource{}
		source.setAnswer(refreshVault.VaultName, "task", "Task", wrapperapi.RowState{
			State:       "live",
			SessionType: "interactive",
			Pane:        "8",
		})
		cache := NewRowStateCache(source, nil)
		cache.Observe(context.Background(), refreshVault.VaultName, "task", keys(
			refreshVault.VaultName, "task", "Task",
		))
		Expect(cache.Update(context.Background())).To(Succeed())
		b := &board{
			clock:      libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime { return libtime.DateTime(time.Time{}) }),
			transcript: stubProbe{}.TranscriptMtime,
			rowStates:  cache,
		}
		held := []taskSnapshotRow{{
			item: ops.TaskListItem{
				Name: "Task", Status: "in_progress",
				ModifiedDate: "2026-01-01T00:00:00Z", ClaudeSessionID: sessionID,
			},
		}}

		rows, err := b.refreshTaskRows(context.Background(), refreshVault, held)
		Expect(err).NotTo(HaveOccurred())
		Expect(rows).To(HaveLen(1))
		Expect(rows[0].sessionState).To(HaveValue(Equal("live")))
		Expect(rows[0].sessionType).To(HaveValue(Equal("interactive")))
		Expect(rows[0].jumpPane).To(HaveValue(Equal("8")))
		Expect(source.callCount()).To(Equal(1))
	})

	It("does not prune an aborted observation", func() {
		source := &fakeBatchSource{}
		cache := NewRowStateCache(source, nil)
		cache.Observe(context.Background(), refreshVault.VaultName, "task", keys(
			refreshVault.VaultName, "task", "Open", "Aborted",
		))
		Expect(cache.Update(context.Background())).To(Succeed())
		b := &board{
			clock:      libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime { return libtime.DateTime(time.Time{}) }),
			transcript: stubProbe{}.TranscriptMtime,
			rowStates:  cache,
		}
		held := []taskSnapshotRow{{
			item: ops.TaskListItem{
				Name: "Open", Status: "in_progress",
				ModifiedDate:    "2026-01-01T00:00:00Z",
				ClaudeSessionID: "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee",
			},
		}}

		_, err := b.refreshTaskRows(context.Background(), refreshVault, held)
		Expect(err).NotTo(HaveOccurred())
		Expect(cache.snapshotObserved()).To(ContainElement(RowStateKey{
			Vault: refreshVault.VaultName, Kind: "task", Name: "Aborted",
		}))
	})

	It("keeps the last cached answer when a refresh failed", func() {
		const sessionID = "ffffffff-ffff-ffff-ffff-ffffffffffff"
		source := &fakeBatchSource{}
		cache := NewRowStateCache(source, nil)
		cache.Observe(context.Background(), refreshVault.VaultName, "task", keys(
			refreshVault.VaultName, "task", "Task",
		))
		Expect(cache.Update(context.Background())).To(Succeed())
		source.setErr(context.DeadlineExceeded)
		Expect(cache.Update(context.Background())).To(HaveOccurred())
		b := &board{
			clock:      libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime { return libtime.DateTime(time.Time{}) }),
			transcript: stubProbe{}.TranscriptMtime,
			rowStates:  cache,
		}
		held := []taskSnapshotRow{{
			item: ops.TaskListItem{
				Name: "Task", Status: "in_progress",
				ModifiedDate: "2026-01-01T00:00:00Z", ClaudeSessionID: sessionID,
			},
		}}

		rows, err := b.refreshTaskRows(context.Background(), refreshVault, held)
		Expect(err).NotTo(HaveOccurred())
		Expect(rows).To(HaveLen(1))
		Expect(rows[0].sessionState).To(HaveValue(Equal("live")))
	})
})

// strptr returns a pointer to s, for the nullable task fields.
func strptr(s string) *string { return &s }
