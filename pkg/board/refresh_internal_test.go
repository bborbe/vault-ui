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

// stubSignals is a SessionSignals with no live sessions: the refresh path only
// needs the reads to succeed.
type stubSignals struct{}

func (stubSignals) RegistrySessionIDs(_ context.Context) []string             { return nil }
func (stubSignals) SeenSessionIDs(_ context.Context) []string                 { return nil }
func (stubSignals) SeenLocalSessionIDs(_ context.Context) map[string]struct{} { return nil }
func (stubSignals) SeenLocations(_ context.Context) map[string]string         { return nil }
func (stubSignals) RegistryLocation(_ context.Context, _ string) string {
	return ""
}
func (stubSignals) LiveIDsKnown() bool                          { return true }
func (stubSignals) ResumeSessionIDs(_ context.Context) []string { return nil }

// stubProbe is a SessionProbe whose transcript read always misses, so the
// activity date derives from the row's own updated_at.
type stubProbe struct{}

func (stubProbe) TranscriptMtime(_ context.Context, _ string) *libtime.DateTime {
	return nil
}
func (stubProbe) Generation() uint64 { return 0 }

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

func (p *countingProbe) Generation() uint64 { return 0 }

func (p *countingProbe) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

// refreshRowStates is the refresh-path RowStateSource double: it records each
// call and answers from responses or defaultState.
type refreshRowStates struct {
	mu           sync.Mutex
	calls        [][3]string
	responses    map[string]wrapperapi.RowState
	err          error
	defaultState string
}

func (f *refreshRowStates) RowState(
	ctx context.Context, vault, kind, name string,
) (wrapperapi.RowState, error) {
	f.mu.Lock()
	f.calls = append(f.calls, [3]string{vault, kind, name})
	err := f.err
	answer, ok := f.responses[kind+"/"+name]
	defaultState := f.defaultState
	f.mu.Unlock()
	if err != nil {
		return wrapperapi.RowState{}, err
	}
	if ok {
		return answer, nil
	}
	if defaultState == "" {
		defaultState = "no session"
	}
	return wrapperapi.RowState{Vault: vault, Kind: kind, Name: name, State: defaultState}, nil
}

func (f *refreshRowStates) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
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
			clock:    libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime { return libtime.DateTime(time.Time{}) }),
			signals:  stubSignals{},
			sessions: stubProbe{},
			source:   source,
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
			clock:    libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime { return libtime.DateTime(time.Time{}) }),
			signals:  stubSignals{},
			sessions: stubProbe{},
			source:   source,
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
			clock:    libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime { return libtime.DateTime(time.Time{}) }),
			signals:  stubSignals{},
			sessions: stubProbe{},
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
			clock:    libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime { return libtime.DateTime(time.Time{}) }),
			signals:  stubSignals{},
			sessions: probe,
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
			clock:    libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime { return libtime.DateTime(time.Time{}) }),
			signals:  stubSignals{},
			sessions: probe,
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

	DescribeTable("skips the wrapper call for finished and unbound rows",
		func(row ops.TaskListItem) {
			rowStates := &refreshRowStates{}
			probe := &countingProbe{}
			b := &board{
				clock:     libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime { return libtime.DateTime(time.Time{}) }),
				signals:   stubSignals{},
				sessions:  probe,
				rowStates: rowStates,
			}
			held := []taskSnapshotRow{{item: row}}

			rows, err := b.refreshTaskRows(context.Background(), refreshVault, held)
			Expect(err).NotTo(HaveOccurred())
			Expect(rows).To(HaveLen(1))
			// Neither the finished nor the unbound row consults the wrapper.
			Expect(probe.count()).To(Equal(0))
			Expect(rowStates.callCount()).To(Equal(0))
			Expect(rows[0].sessionState).To(HaveValue(Equal("no session")))
		},
		Entry("completed", ops.TaskListItem{
			Name: "Done", Status: "completed",
			ModifiedDate:    "2026-01-01T00:00:00Z",
			ClaudeSessionID: "cccccccc-cccc-cccc-cccc-cccccccccccc",
		}),
		Entry("unbound", ops.TaskListItem{
			Name: "Unbound", Status: "in_progress",
			ModifiedDate: "2026-01-01T00:00:00Z",
		}),
		Entry("non-UUID session id", ops.TaskListItem{
			Name: "Malformed", Status: "in_progress",
			ModifiedDate:    "2026-01-01T00:00:00Z",
			ClaudeSessionID: "not-a-uuid",
		}),
	)

	It("calls the row-state source and maps its answer", func() {
		const sessionID = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee"
		rowStates := &refreshRowStates{responses: map[string]wrapperapi.RowState{
			"task/Task": {
				State:       "live",
				SessionType: "interactive",
				Pane:        "8",
			},
		}}
		b := &board{
			clock:     libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime { return libtime.DateTime(time.Time{}) }),
			signals:   stubSignals{},
			sessions:  stubProbe{},
			rowStates: rowStates,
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
		Expect(rowStates.callCount()).To(Equal(1))
		Expect(rowStates.calls[0]).To(Equal([3]string{
			refreshVault.VaultName, "task", "Task",
		}))
	})

	It("sets unknown when the row-state source fails", func() {
		const sessionID = "ffffffff-ffff-ffff-ffff-ffffffffffff"
		rowStates := &refreshRowStates{err: context.DeadlineExceeded}
		b := &board{
			clock:     libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime { return libtime.DateTime(time.Time{}) }),
			signals:   stubSignals{},
			sessions:  stubProbe{},
			rowStates: rowStates,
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
		Expect(rows[0].sessionState).To(HaveValue(Equal("unknown")))
	})
})

// strptr returns a pointer to s, for the nullable task fields.
func strptr(s string) *string { return &s }
