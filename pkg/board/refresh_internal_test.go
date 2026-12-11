// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board

import (
	"context"
	"time"

	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/pkg/ops"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// stubSignals is a SessionSignals with no live sessions: the refresh path only
// needs the reads to succeed.
type stubSignals struct{}

func (stubSignals) RegistrySessionIDs(_ context.Context) []string             { return nil }
func (stubSignals) SeenSessionIDs(_ context.Context) []string                 { return nil }
func (stubSignals) SeenLocalSessionIDs(_ context.Context) map[string]struct{} { return nil }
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
})

// strptr returns a pointer to s, for the nullable task fields.
func strptr(s string) *string { return &s }
