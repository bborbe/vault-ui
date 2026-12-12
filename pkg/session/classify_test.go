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

	"github.com/bborbe/vault-ui/pkg/activity"
	"github.com/bborbe/vault-ui/pkg/session"
)

const sessionID = "e0930886-0843-4ca9-adfa-58819443c032"

const freshID = "0bc9bb57-7034-49b5-b73c-70fe0682e953"

// baseTime is the fixed clock the classification tests run against; every
// transcript mtime and every injected Now is derived from it, so the suite has
// no wall-clock dependency.
var baseTime = time.Date(2026, time.October, 4, 12, 0, 0, 0, time.UTC)

func nowUTC() libtime.DateTime {
	return libtime.DateTime(baseTime).UTC()
}

// at returns the instant age before baseTime.
func at(age time.Duration) libtime.DateTime {
	return libtime.DateTime(baseTime.Add(-age)).UTC()
}

// transcriptProbe answers from an in-memory mtime map. The classification
// contract is exercised through the injected probe — production wires
// activity.NewWrapperProbe — so the suite reads no filesystem and no network.
func transcriptProbe(mtimes map[string]libtime.DateTime) activity.TranscriptMtimeGetter {
	return func(_ context.Context, id string) *libtime.DateTime {
		if id == "" {
			return nil
		}
		mtime, ok := mtimes[id]
		if !ok {
			return nil
		}
		return mtime.Ptr()
	}
}

var _ = Describe("ClassifySessionState", func() {
	var ctx context.Context

	BeforeEach(func() {
		ctx = context.Background()
	})

	DescribeTable("classifies the session state",
		func(setup func() session.ClassifyParams, expected session.SessionState) {
			Expect(session.ClassifySessionState(ctx, setup())).To(Equal(expected))
		},
		Entry("empty-id-is-None-despite-registry",
			func() session.ClassifyParams {
				return session.ClassifyParams{
					TranscriptMtime:    transcriptProbe(nil),
					SessionID:          "",
					Now:                nowUTC(),
					LiveWindow:         session.DefaultLiveWindow,
					RegistrySessionIDs: []string{sessionID},
				}
			},
			session.SessionStateNone,
		),
		Entry("stale-transcript-without-process-is-quiet",
			func() session.ClassifyParams {
				return session.ClassifyParams{
					TranscriptMtime:  transcriptProbe(map[string]libtime.DateTime{sessionID: at(3 * time.Hour)}),
					SessionID:        sessionID,
					Now:              nowUTC(),
					LiveWindow:       session.DefaultLiveWindow,
					ResumeSessionIDs: []string{"some-other-session"},
				}
			},
			session.SessionStateQuiet,
		),
		Entry("store-seen-with-fresh-transcript-is-quiet",
			func() session.ClassifyParams {
				// The killed session: the store has answered about it and no
				// longer reports it live, so the transcript written at the kill
				// instant must not hold the card live.
				return session.ClassifyParams{
					TranscriptMtime: transcriptProbe(map[string]libtime.DateTime{sessionID: at(0)}),
					SessionID:       sessionID,
					Now:             nowUTC(),
					LiveWindow:      session.DefaultLiveWindow,
					SeenSessionIDs:  []string{sessionID},
				}
			},
			session.SessionStateQuiet,
		),
		Entry("never-seen-with-fresh-transcript-is-live",
			func() session.ClassifyParams {
				// Recency remains the only signal for a session the store has
				// never answered about.
				return session.ClassifyParams{
					TranscriptMtime: transcriptProbe(map[string]libtime.DateTime{sessionID: at(0)}),
					SessionID:       sessionID,
					Now:             nowUTC(),
					LiveWindow:      session.DefaultLiveWindow,
					SeenSessionIDs:  []string{"some-other-session"},
				}
			},
			session.SessionStateLive,
		),
		Entry("unknown-store-with-fresh-transcript-is-live",
			func() session.ClassifyParams {
				// An unreachable store is "cannot tell", not "dead".
				return session.ClassifyParams{
					TranscriptMtime: transcriptProbe(map[string]libtime.DateTime{sessionID: at(0)}),
					SessionID:       sessionID,
					Now:             nowUTC(),
					LiveWindow:      session.DefaultLiveWindow,
					LiveIDsUnknown:  true,
				}
			},
			session.SessionStateLive,
		),
		Entry("unknown-store-with-retained-seen-id-and-stale-transcript-is-indeterminate",
			func() session.ClassifyParams {
				// A store outage must not turn a retained seen id into quiet: the
				// LiveIDsUnknown branch still answers "cannot tell".
				return session.ClassifyParams{
					TranscriptMtime: transcriptProbe(map[string]libtime.DateTime{sessionID: at(3 * time.Hour)}),
					SessionID:       sessionID,
					Now:             nowUTC(),
					LiveWindow:      session.DefaultLiveWindow,
					SeenSessionIDs:  []string{sessionID},
					LiveIDsUnknown:  true,
				}
			},
			session.SessionStateIndeterminate,
		),
		Entry("store-seen-with-stale-transcript-and-resume-process-is-live",
			func() session.ClassifyParams {
				// The ps cross-check stays unconditional: the guard must not break
				// an open-but-idle session.
				return session.ClassifyParams{
					TranscriptMtime:  transcriptProbe(map[string]libtime.DateTime{sessionID: at(3 * time.Hour)}),
					SessionID:        sessionID,
					Now:              nowUTC(),
					LiveWindow:       session.DefaultLiveWindow,
					SeenSessionIDs:   []string{sessionID},
					ResumeSessionIDs: []string{sessionID},
				}
			},
			session.SessionStateLive,
		),
		Entry("store-seen-with-no-transcript-is-indeterminate",
			func() session.ClassifyParams {
				// A pod or cloud session that posted a heartbeat has no transcript
				// on this host: it must still read indeterminate, not quiet.
				return session.ClassifyParams{
					TranscriptMtime: transcriptProbe(nil),
					SessionID:       sessionID,
					Now:             nowUTC(),
					LiveWindow:      session.DefaultLiveWindow,
					SeenSessionIDs:  []string{sessionID},
				}
			},
			session.SessionStateIndeterminate,
		),
		Entry("store-seen-local-with-no-transcript-is-quiet",
			func() session.ClassifyParams {
				// The regression: the store says the session ran on this host and
				// no longer lists it live, but the transcript probe answers nothing
				// because claude-wrapper only resolves sessions it ran. That is a
				// dead session a local resume can reach, so it must read quiet —
				// reading indeterminate disabled Resume on every such card.
				return session.ClassifyParams{
					TranscriptMtime:     transcriptProbe(nil),
					SessionID:           sessionID,
					Now:                 nowUTC(),
					LiveWindow:          session.DefaultLiveWindow,
					SeenSessionIDs:      []string{sessionID},
					SeenLocalSessionIDs: map[string]struct{}{sessionID: {}},
				}
			},
			session.SessionStateQuiet,
		),
		Entry("store-seen-local-with-a-nil-probe-is-quiet",
			func() session.ClassifyParams {
				// No probe configured at all — the board built without a wrapper
				// client — must not turn a store-seen local dead session into
				// indeterminate either.
				return session.ClassifyParams{
					SessionID:           sessionID,
					Now:                 nowUTC(),
					LiveWindow:          session.DefaultLiveWindow,
					SeenSessionIDs:      []string{sessionID},
					SeenLocalSessionIDs: map[string]struct{}{sessionID: {}},
				}
			},
			session.SessionStateQuiet,
		),
		Entry("store-seen-pod-with-no-transcript-is-indeterminate",
			func() session.ClassifyParams {
				// A pod session is store-seen but not local: a local resume cannot
				// reach it, so the card must not offer one.
				return session.ClassifyParams{
					TranscriptMtime:     transcriptProbe(nil),
					SessionID:           sessionID,
					Now:                 nowUTC(),
					LiveWindow:          session.DefaultLiveWindow,
					SeenSessionIDs:      []string{sessionID},
					SeenLocalSessionIDs: map[string]struct{}{"some-other-session": {}},
				}
			},
			session.SessionStateIndeterminate,
		),
		Entry("live-set-with-no-transcript-is-live",
			func() session.ClassifyParams {
				// A session claude-wrapper reports running whose transcript it cannot
				// resolve: the wrapper's activity endpoint answers null for a session
				// whose transcript sits in another project directory. The live set is
				// proof of life, so the card must read live, never indeterminate — an
				// indeterminate card offers a Resume on a running session.
				return session.ClassifyParams{
					TranscriptMtime:  transcriptProbe(nil),
					SessionID:        sessionID,
					Now:              nowUTC(),
					LiveWindow:       session.DefaultLiveWindow,
					SeenSessionIDs:   []string{sessionID},
					ResumeSessionIDs: []string{sessionID},
				}
			},
			session.SessionStateLive,
		),
		Entry("live-set-beats-a-nil-probe",
			func() session.ClassifyParams {
				// No transcript signal at all — the board's probe is absent — still
				// cannot outrank a session the wrapper reports running.
				return session.ClassifyParams{
					SessionID:        sessionID,
					Now:              nowUTC(),
					LiveWindow:       session.DefaultLiveWindow,
					ResumeSessionIDs: []string{sessionID},
				}
			},
			session.SessionStateLive,
		),
	)

	It("classifies a transcript written within the window as live", func() {
		Expect(session.ClassifySessionState(ctx, session.ClassifyParams{
			TranscriptMtime: transcriptProbe(map[string]libtime.DateTime{sessionID: at(30 * time.Second)}),
			SessionID:       sessionID,
			Now:             nowUTC(),
			LiveWindow:      session.DefaultLiveWindow,
		})).To(Equal(session.SessionStateLive))
	})

	It("classifies a transcript older than the window as quiet", func() {
		Expect(session.ClassifySessionState(ctx, session.ClassifyParams{
			TranscriptMtime:  transcriptProbe(map[string]libtime.DateTime{sessionID: at(3 * time.Hour)}),
			SessionID:        sessionID,
			Now:              nowUTC(),
			LiveWindow:       session.DefaultLiveWindow,
			ResumeSessionIDs: []string{},
		})).To(Equal(session.SessionStateQuiet))
	})

	It("treats a transcript exactly the window old as live, one second past as quiet", func() {
		mtime := at(time.Hour)

		Expect(session.ClassifySessionState(ctx, session.ClassifyParams{
			TranscriptMtime: transcriptProbe(map[string]libtime.DateTime{sessionID: mtime}),
			SessionID:       sessionID,
			Now:             mtime.Add(libtime.Duration(session.DefaultLiveWindow)),
			LiveWindow:      session.DefaultLiveWindow,
		})).To(Equal(session.SessionStateLive))

		Expect(session.ClassifySessionState(ctx, session.ClassifyParams{
			TranscriptMtime:  transcriptProbe(map[string]libtime.DateTime{sessionID: mtime}),
			SessionID:        sessionID,
			Now:              mtime.Add(libtime.Duration(session.DefaultLiveWindow + time.Second)),
			LiveWindow:       session.DefaultLiveWindow,
			ResumeSessionIDs: []string{},
		})).To(Equal(session.SessionStateQuiet))
	})

	Describe("the injected transcript probe", func() {
		probeReturning := func(value *libtime.DateTime) activity.TranscriptMtimeGetter {
			return func(_ context.Context, _ string) *libtime.DateTime { return value }
		}

		It("drives the live outcome without a real transcript file", func() {
			fresh := libtime.DateTime(baseTime.Add(-30 * time.Second)).UTC()

			Expect(session.ClassifySessionState(ctx, session.ClassifyParams{
				SessionID:       sessionID,
				Now:             nowUTC(),
				LiveWindow:      session.DefaultLiveWindow,
				TranscriptMtime: probeReturning(fresh.Ptr()),
			})).To(Equal(session.SessionStateLive))
		})

		It("drives the quiet outcome without a real transcript file", func() {
			stale := libtime.DateTime(baseTime.Add(-3 * time.Hour)).UTC()

			Expect(session.ClassifySessionState(ctx, session.ClassifyParams{
				SessionID:       sessionID,
				Now:             nowUTC(),
				LiveWindow:      session.DefaultLiveWindow,
				TranscriptMtime: probeReturning(stale.Ptr()),
			})).To(Equal(session.SessionStateQuiet))
		})

		It("is authoritative when it reports no transcript", func() {
			Expect(session.ClassifySessionState(ctx, session.ClassifyParams{
				SessionID:       sessionID,
				Now:             nowUTC(),
				LiveWindow:      session.DefaultLiveWindow,
				TranscriptMtime: probeReturning(nil),
			})).To(Equal(session.SessionStateIndeterminate))
		})

		It("reads a nil probe as no transcript signal, not as quiet", func() {
			Expect(session.ClassifySessionState(ctx, session.ClassifyParams{
				SessionID:  sessionID,
				Now:        nowUTC(),
				LiveWindow: session.DefaultLiveWindow,
			})).To(Equal(session.SessionStateIndeterminate))
		})
	})

	It("classifies a session with no transcript as indeterminate", func() {
		Expect(session.ClassifySessionState(ctx, session.ClassifyParams{
			TranscriptMtime: transcriptProbe(nil),
			SessionID:       sessionID,
			Now:             nowUTC(),
			LiveWindow:      session.DefaultLiveWindow,
		})).To(Equal(session.SessionStateIndeterminate))
	})

	It("lets the registry beat a stale transcript", func() {
		Expect(session.ClassifySessionState(ctx, session.ClassifyParams{
			TranscriptMtime:    transcriptProbe(map[string]libtime.DateTime{sessionID: at(3 * time.Hour)}),
			SessionID:          sessionID,
			Now:                nowUTC(),
			LiveWindow:         session.DefaultLiveWindow,
			ResumeSessionIDs:   []string{},
			RegistrySessionIDs: []string{sessionID},
		})).To(Equal(session.SessionStateLive))
	})

	It("reads registry-live without a transcript as live, not indeterminate", func() {
		Expect(session.ClassifySessionState(ctx, session.ClassifyParams{
			TranscriptMtime:    transcriptProbe(nil),
			SessionID:          sessionID,
			Now:                nowUTC(),
			LiveWindow:         session.DefaultLiveWindow,
			RegistrySessionIDs: []string{sessionID},
		})).To(Equal(session.SessionStateLive))
	})

	It("keeps an unregistered stale transcript quiet", func() {
		Expect(session.ClassifySessionState(ctx, session.ClassifyParams{
			TranscriptMtime:    transcriptProbe(map[string]libtime.DateTime{sessionID: at(3 * time.Hour)}),
			SessionID:          sessionID,
			Now:                nowUTC(),
			LiveWindow:         session.DefaultLiveWindow,
			ResumeSessionIDs:   []string{},
			RegistrySessionIDs: []string{"some-other-session"},
		})).To(Equal(session.SessionStateQuiet))
	})

	It("reads an unknown live-id source with a stale transcript as indeterminate", func() {
		Expect(session.ClassifySessionState(ctx, session.ClassifyParams{
			TranscriptMtime:    transcriptProbe(map[string]libtime.DateTime{sessionID: at(3 * time.Hour)}),
			SessionID:          sessionID,
			Now:                nowUTC(),
			LiveWindow:         session.DefaultLiveWindow,
			ResumeSessionIDs:   []string{},
			RegistrySessionIDs: []string{},
			LiveIDsUnknown:     true,
		})).To(Equal(session.SessionStateIndeterminate))
	})

	It("keeps a fresh transcript live even when the live-id source is unknown", func() {
		Expect(session.ClassifySessionState(ctx, session.ClassifyParams{
			TranscriptMtime:    transcriptProbe(map[string]libtime.DateTime{sessionID: at(30 * time.Second)}),
			SessionID:          sessionID,
			Now:                nowUTC(),
			LiveWindow:         session.DefaultLiveWindow,
			ResumeSessionIDs:   []string{},
			RegistrySessionIDs: []string{},
			LiveIDsUnknown:     true,
		})).To(Equal(session.SessionStateLive))
	})

	It("still reads a listed session live when the source is unknown", func() {
		Expect(session.ClassifySessionState(ctx, session.ClassifyParams{
			TranscriptMtime:    transcriptProbe(map[string]libtime.DateTime{sessionID: at(3 * time.Hour)}),
			SessionID:          sessionID,
			Now:                nowUTC(),
			LiveWindow:         session.DefaultLiveWindow,
			ResumeSessionIDs:   []string{},
			RegistrySessionIDs: []string{sessionID},
			LiveIDsUnknown:     true,
		})).To(Equal(session.SessionStateLive))
	})

	It("matches the transcript model when the registry is absent", func() {
		probe := transcriptProbe(map[string]libtime.DateTime{
			sessionID: at(3 * time.Hour),
			freshID:   at(30 * time.Second),
		})

		base := session.ClassifyParams{
			TranscriptMtime:    probe,
			Now:                nowUTC(),
			LiveWindow:         session.DefaultLiveWindow,
			ResumeSessionIDs:   []string{},
			RegistrySessionIDs: []string{},
		}
		stale := base
		stale.SessionID = sessionID
		fresh := base
		fresh.SessionID = freshID

		Expect(session.ClassifySessionState(ctx, stale)).To(Equal(session.SessionStateQuiet))
		Expect(session.ClassifySessionState(ctx, fresh)).To(Equal(session.SessionStateLive))
	})

	It("keeps an open-but-idle session with a live resume process live", func() {
		Expect(session.ClassifySessionState(ctx, session.ClassifyParams{
			TranscriptMtime:  transcriptProbe(map[string]libtime.DateTime{sessionID: at(3 * time.Hour)}),
			SessionID:        sessionID,
			Now:              nowUTC(),
			LiveWindow:       session.DefaultLiveWindow,
			ResumeSessionIDs: []string{sessionID},
		})).To(Equal(session.SessionStateLive))
	})

	It("keeps a headless --session-id process live", func() {
		Expect(session.ClassifySessionState(ctx, session.ClassifyParams{
			TranscriptMtime:  transcriptProbe(map[string]libtime.DateTime{freshID: at(3 * time.Hour)}),
			SessionID:        freshID,
			Now:              nowUTC(),
			LiveWindow:       session.DefaultLiveWindow,
			ResumeSessionIDs: []string{freshID},
		})).To(Equal(session.SessionStateLive))
	})

	It("does not treat a fresh task-file mtime as liveness", func() {
		Expect(session.ClassifySessionState(ctx, session.ClassifyParams{
			TranscriptMtime: transcriptProbe(nil),
			SessionID:       sessionID,
			Now:             nowUTC(),
			LiveWindow:      session.DefaultLiveWindow,
		})).To(Equal(session.SessionStateIndeterminate))
	})
})
