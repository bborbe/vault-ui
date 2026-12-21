// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package session_test

import (
	"context"
	"time"

	libtime "github.com/bborbe/time"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/session"
)

var _ = Describe("ClassifySession with wrapper evidence and reasons", func() {
	var ctx context.Context

	BeforeEach(func() {
		ctx = context.Background()
	})

	classify := func(params session.ClassifyParams) (session.SessionState, session.Reason) {
		params.SessionID = sessionID
		params.Now = nowUTC()
		params.LiveWindow = session.DefaultLiveWindow
		return session.ClassifySession(ctx, params)
	}

	DescribeTable("classifies from the wrapper evidence for a store-unseen session",
		func(evidence session.Evidence, expectedState session.SessionState, expectedReason session.Reason) {
			state, reason := classify(session.ClassifyParams{Evidence: &evidence})
			Expect(state).To(Equal(expectedState))
			Expect(reason).To(Equal(expectedReason))
		},
		Entry("live process reads live",
			session.Evidence{LocalProcess: "live", Origin: "local", TranscriptStatus: "found"},
			session.SessionStateLive, session.ReasonNone),
		Entry("starting process reads live",
			session.Evidence{LocalProcess: "starting", Origin: "local", TranscriptStatus: "found"},
			session.SessionStateLive, session.ReasonNone),
		Entry("unknown process reads indeterminate with process_unknown",
			session.Evidence{LocalProcess: "unknown", Origin: "local", TranscriptStatus: "found"},
			session.SessionStateIndeterminate, session.ReasonProcessUnknown),
		Entry("pod origin reads indeterminate with pod",
			session.Evidence{LocalProcess: "absent", Origin: "pod", TranscriptStatus: "found"},
			session.SessionStateIndeterminate, session.ReasonPod),
		Entry("unknown origin reads indeterminate with location_unknown",
			session.Evidence{LocalProcess: "absent", Origin: "unknown", TranscriptStatus: "found"},
			session.SessionStateIndeterminate, session.ReasonLocationUnknown),
		Entry("ambiguous transcript reads indeterminate with transcript_ambiguous",
			session.Evidence{LocalProcess: "absent", Origin: "local", TranscriptStatus: "ambiguous"},
			session.SessionStateIndeterminate, session.ReasonTranscriptAmbiguous),
		Entry("unknown transcript reads indeterminate with transcript_search_failed",
			session.Evidence{LocalProcess: "absent", Origin: "local", TranscriptStatus: "unknown"},
			session.SessionStateIndeterminate, session.ReasonTranscriptSearchFailed),
		Entry("missing transcript for a local stopped session reads transcript_missing",
			session.Evidence{LocalProcess: "absent", Origin: "local", TranscriptStatus: "missing"},
			session.SessionStateTranscriptMissing, session.ReasonTranscriptMissing),
		Entry("unrecognised vocabulary fails closed",
			session.Evidence{LocalProcess: "weird", Origin: "local", TranscriptStatus: "found"},
			session.SessionStateIndeterminate, session.ReasonEvidenceUnrecognised),
	)

	It("reads a found stale transcript as quiet", func() {
		stale := libtime.DateTime(baseTime.Add(-3 * time.Hour)).UTC()
		state, reason := classify(session.ClassifyParams{
			Evidence: &session.Evidence{
				LocalProcess: "absent", Origin: "local",
				TranscriptStatus: "found", TranscriptMtime: &stale,
			},
		})
		Expect(state).To(Equal(session.SessionStateQuiet))
		Expect(reason).To(Equal(session.ReasonNone))
	})

	It("reads a found fresh transcript as live", func() {
		fresh := libtime.DateTime(baseTime.Add(-30 * time.Second)).UTC()
		state, reason := classify(session.ClassifyParams{
			Evidence: &session.Evidence{
				LocalProcess: "absent", Origin: "local",
				TranscriptStatus: "found", TranscriptMtime: &fresh,
			},
		})
		Expect(state).To(Equal(session.SessionStateLive))
		Expect(reason).To(Equal(session.ReasonNone))
	})

	It("names pod for a store-seen row whose location is pod", func() {
		state, reason := classify(session.ClassifyParams{
			SeenSessionIDs: []string{sessionID},
			SeenLocations:  map[string]string{sessionID: "pod"},
		})
		Expect(state).To(Equal(session.SessionStateIndeterminate))
		Expect(reason).To(Equal(session.ReasonPod))
	})

	It("names location_unknown for a store-seen row with no location", func() {
		state, reason := classify(session.ClassifyParams{
			SeenSessionIDs: []string{sessionID},
		})
		Expect(state).To(Equal(session.SessionStateIndeterminate))
		Expect(reason).To(Equal(session.ReasonLocationUnknown))
	})

	It("keeps a fresh found transcript live when the live-id source is unknown", func() {
		fresh := libtime.DateTime(baseTime.Add(-30 * time.Second)).UTC()
		state, reason := classify(session.ClassifyParams{
			LiveIDsUnknown: true,
			Evidence: &session.Evidence{
				LocalProcess: "absent", Origin: "local",
				TranscriptStatus: "found", TranscriptMtime: &fresh,
			},
		})
		Expect(state).To(Equal(session.SessionStateLive))
		Expect(reason).To(Equal(session.ReasonNone))
	})

	It("reads a stale found transcript indeterminate with store_unreachable when the live-id source is unknown", func() {
		stale := libtime.DateTime(baseTime.Add(-3 * time.Hour)).UTC()
		state, reason := classify(session.ClassifyParams{
			LiveIDsUnknown: true,
			Evidence: &session.Evidence{
				LocalProcess: "absent", Origin: "local",
				TranscriptStatus: "found", TranscriptMtime: &stale,
			},
		})
		Expect(state).To(Equal(session.SessionStateIndeterminate))
		Expect(reason).To(Equal(session.ReasonStoreUnreachable))
	})

	It("does not read transcript_missing while the live-id source is unknown", func() {
		state, reason := classify(session.ClassifyParams{
			LiveIDsUnknown: true,
			Evidence: &session.Evidence{
				LocalProcess: "absent", Origin: "local", TranscriptStatus: "missing",
			},
		})
		Expect(state).To(Equal(session.SessionStateIndeterminate))
		Expect(reason).To(Equal(session.ReasonStoreUnreachable))
	})

	It("names transcript_not_found when no evidence and no probe answer", func() {
		state, reason := classify(session.ClassifyParams{})
		Expect(state).To(Equal(session.SessionStateIndeterminate))
		Expect(reason).To(Equal(session.ReasonTranscriptNotFound))
	})

	It("names store_unreachable when the live-id source is unknown and the probe is stale", func() {
		stale := libtime.DateTime(baseTime.Add(-3 * time.Hour)).UTC()
		state, reason := classify(session.ClassifyParams{
			LiveIDsUnknown: true,
			TranscriptMtime: func(context.Context, string) *libtime.DateTime {
				return &stale
			},
		})
		Expect(state).To(Equal(session.SessionStateIndeterminate))
		Expect(reason).To(Equal(session.ReasonStoreUnreachable))
	})
})
