// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package sessionsnapshot_test

import (
	"context"
	"sync"

	libtime "github.com/bborbe/time"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/heartbeat"
	"github.com/bborbe/vault-ui/pkg/session"
	"github.com/bborbe/vault-ui/pkg/sessionsnapshot"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

type evidenceLiveIDs struct{}

func (evidenceLiveIDs) LiveSessionIDs(context.Context) ([]string, bool) {
	return []string{}, true
}

type evidenceRegistry struct {
	seen []string
}

func (r evidenceRegistry) Get(context.Context) (heartbeat.Listing, bool) {
	return heartbeat.Listing{SeenIDs: r.seen}, true
}

type evidenceBatch struct {
	mu    sync.Mutex
	calls [][]string
	rows  map[string]wrapperapi.ResumeEvidence
	// failFirst answers nil on the first call, modelling a wrapper timeout.
	failFirst bool
}

func (b *evidenceBatch) Get(_ context.Context, ids []string) map[string]wrapperapi.ResumeEvidence {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, append([]string{}, ids...))
	if b.failFirst && len(b.calls) == 1 {
		return nil
	}
	out := map[string]wrapperapi.ResumeEvidence{}
	for _, id := range ids {
		if row, ok := b.rows[id]; ok {
			out[id] = row
		}
	}
	return out
}

func (b *evidenceBatch) lastCall() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.calls) == 0 {
		return nil
	}
	return b.calls[len(b.calls)-1]
}

func (b *evidenceBatch) callCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.calls)
}

var _ = Describe("SessionEvidence", func() {
	ctx := context.Background()

	newEvidenceSnapshot := func(batch *evidenceBatch, seen []string) sessionsnapshot.Snapshot {
		return sessionsnapshot.NewSnapshot(sessionsnapshot.Params{
			Registry:      evidenceRegistry{seen: seen}.Get,
			LiveIDs:       evidenceLiveIDs{},
			EvidenceBatch: batch.Get,
			Clock:         fixedClock(),
			Waiter:        libtime.NewWaiterDuration(),
		})
	}

	It("serves prefetched evidence for the refresh window without a lazy call", func() {
		batch := &evidenceBatch{rows: map[string]wrapperapi.ResumeEvidence{
			"dead-local": {
				Transcript:   wrapperapi.TranscriptEvidence{Status: "found"},
				LocalProcess: "absent",
				Origin:       "local",
			},
		}}
		snapshot := newEvidenceSnapshot(batch, []string{"seen-only-id"})
		snapshot.SetRowSessionIDs(ctx, "goals:v", []string{"dead-local"})
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
		Expect(batch.callCount()).To(Equal(1))

		evidence, ok := snapshot.SessionEvidence(ctx, "dead-local")
		Expect(ok).To(BeTrue())
		Expect(evidence.TranscriptStatus).To(Equal(session.TranscriptStatusFound))
		Expect(evidence.LocalProcess).To(Equal(session.LocalProcessAbsent))
		Expect(evidence.Origin).To(Equal(session.OriginLocal))
		Expect(batch.callCount()).To(Equal(1))

		// The store-seen id is not part of the evidence prefetch: the batch
		// would carry every seen id and time out on the wrapper.
		Expect(batch.lastCall()).NotTo(ContainElement("seen-only-id"))

		_, ok = snapshot.SessionEvidence(ctx, "unknown-id")
		Expect(ok).To(BeFalse())
	})

	It("does not cache a failed prefetch batch as negative evidence", func() {
		batch := &evidenceBatch{
			rows: map[string]wrapperapi.ResumeEvidence{
				"dead-local": {
					Transcript:   wrapperapi.TranscriptEvidence{Status: "missing"},
					LocalProcess: "absent",
					Origin:       "local",
				},
			},
			failFirst: true,
		}
		snapshot := newEvidenceSnapshot(batch, nil)
		snapshot.SetRowSessionIDs(ctx, "goals:v", []string{"dead-local"})
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
		Expect(batch.callCount()).To(Equal(1))

		evidence, ok := snapshot.SessionEvidence(ctx, "dead-local")
		Expect(ok).To(BeTrue())
		Expect(evidence.TranscriptStatus).To(Equal(session.TranscriptStatusMissing))
		Expect(batch.callCount()).To(Equal(2))
	})

	It("probes lazily for an id the prefetch did not cover and caches the negative verdict", func() {
		batch := &evidenceBatch{rows: map[string]wrapperapi.ResumeEvidence{
			"lazy-id": {
				Transcript:   wrapperapi.TranscriptEvidence{Status: "missing"},
				LocalProcess: "absent",
				Origin:       "local",
			},
		}}
		snapshot := newEvidenceSnapshot(batch, nil)
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())

		evidence, ok := snapshot.SessionEvidence(ctx, "lazy-id")
		Expect(ok).To(BeTrue())
		Expect(evidence.TranscriptStatus).To(Equal(session.TranscriptStatusMissing))
		callsAfterFirst := batch.callCount()

		evidence, ok = snapshot.SessionEvidence(ctx, "lazy-id")
		Expect(ok).To(BeTrue())
		Expect(evidence.TranscriptStatus).To(Equal(session.TranscriptStatusMissing))
		Expect(batch.callCount()).To(Equal(callsAfterFirst))

		_, ok = snapshot.SessionEvidence(ctx, "no-evidence-id")
		Expect(ok).To(BeFalse())
	})

	It("answers no evidence when no evidence batch is configured", func() {
		snapshot := sessionsnapshot.NewSnapshot(sessionsnapshot.Params{
			Registry: evidenceRegistry{}.Get,
			LiveIDs:  evidenceLiveIDs{},
			Clock:    fixedClock(),
			Waiter:   libtime.NewWaiterDuration(),
		})
		_, ok := snapshot.SessionEvidence(ctx, "any-id")
		Expect(ok).To(BeFalse())
	})

	It("parses the transcript mtime into the classifier evidence", func() {
		batch := &evidenceBatch{rows: map[string]wrapperapi.ResumeEvidence{
			"mtime-id": {
				Transcript: wrapperapi.TranscriptEvidence{
					Status: "found",
					Mtime:  strPtr("2026-12-10T12:00:00Z"),
				},
				LocalProcess: "absent",
				Origin:       "local",
			},
		}}
		snapshot := newEvidenceSnapshot(batch, nil)
		evidence, ok := snapshot.SessionEvidence(ctx, "mtime-id")
		Expect(ok).To(BeTrue())
		Expect(evidence.TranscriptMtime).NotTo(BeNil())
		Expect(evidence.TranscriptStatus).To(Equal(session.TranscriptStatusFound))
	})
})

func strPtr(value string) *string { return &value }
