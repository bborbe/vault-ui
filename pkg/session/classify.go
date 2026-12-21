// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package session

import (
	"context"
	"slices"
	"time"

	libtime "github.com/bborbe/time"

	"github.com/bborbe/vault-ui/pkg/activity"
)

// ClassifyParams carries one classification request. ResumeSessionIDs and
// RegistrySessionIDs are computed by the caller (from claude-wrapper's liveness
// endpoint and the attention store's session-heartbeat endpoint);
// ClassifySessionState performs no ps scan and no store call itself.
type ClassifyParams struct {
	SessionID          string
	Now                libtime.DateTime
	LiveWindow         time.Duration
	ResumeSessionIDs   []string
	RegistrySessionIDs []string

	// LiveIDsUnknown is true when the live-id source could not be read (an
	// unreachable attention store). The registry signal is then "cannot tell",
	// never "nothing is live": a session that is neither transcript-fresh nor
	// resume-pinned reads indeterminate rather than quiet, so the wall never
	// offers a Resume it cannot honor. It is deliberately a negative flag so the
	// zero value keeps the pre-existing, source-known behaviour.
	LiveIDsUnknown bool

	// SeenSessionIDs is every id the last store read carried, live or not — not
	// the live set. An id here that is absent from RegistrySessionIDs is one the
	// store has answered about and reports not live, so transcript recency must
	// not override that answer. It is empty when the store has never answered
	// about the session, and recency then remains the only signal.
	SeenSessionIDs []string

	// SeenLocalSessionIDs is the subset of SeenSessionIDs whose store row carried
	// location `local` — sessions that ran on this host. One of them that is in
	// neither live set is provably dead and resumable here, so it reads quiet
	// even when the transcript probe has nothing to say. A store-seen `pod` row
	// is deliberately not in this list: a local `claude --resume` cannot reach it,
	// so its card must stay indeterminate rather than offer an unusable Resume.
	SeenLocalSessionIDs map[string]struct{}

	// TranscriptMtime probes the session transcript. A nil probe means "no
	// transcript signal", which is indeterminate only for a session the store has
	// never answered about: for a store-seen session the store's own "not live"
	// answer is the proof, and the probe is never consulted. The board passes its
	// cached probe so a request never touches the filesystem.
	TranscriptMtime activity.TranscriptMtimeGetter

	// SeenLocations maps every store-seen id to the location its row carried
	// ("local", "pod", or empty when absent). It refines the reason a
	// store-seen non-local row reports (pod vs location_unknown); nil means
	// locations are unknown and such a row reports location_unknown.
	SeenLocations map[string]string

	// Evidence is claude-wrapper's typed resume evidence for the session, when
	// the wrapper answered for it. Nil means "no evidence" (an older wrapper,
	// or a failed read): the probe-only rules apply. With evidence, the
	// wrapper's transcript search, process check and origin decide the outcome.
	Evidence *Evidence
}

// ClassifySessionState classifies one session's liveness state.
//
// The three signals are checked in a fixed order: the attention store's live
// session ids first (authoritative), then the live session set, then transcript
// recency within LiveWindow. The task-file mtime is never a liveness signal. A
// session id with a transcript that cannot be found reads indeterminate, never
// quiet.
//
// The live session set is consulted before the transcript probe on purpose. A
// running session is proof of life whatever its transcript says, and since the
// probe became claude-wrapper's activity endpoint a live session can carry no
// resolvable transcript at all: the wrapper answers `transcript_mtime: null` for
// a session whose transcript sits in a project directory other than the
// session's own cwd. Reading indeterminate there offered a Resume on a session
// that was running — the corruption this signal order exists to prevent.
//
// The store is authoritative in both directions once it has answered about a
// session it has seen: an id in SeenSessionIDs that is not in the live sets is
// one the store reports not live, and that answer is final — the session reads
// quiet and the transcript probe is not consulted. Recency cannot override it,
// and neither can a missing probe: the probe only distinguishes quiet from
// indeterminate for a session the store has never seen, so a probe that answers
// nothing must not resurrect a store-seen session as indeterminate. That is not
// hypothetical — vault-ui reads the probe from claude-wrapper's activity
// endpoint, which answers 404 for every session the wrapper never ran, so
// requiring a probe value for a store-seen session made quiet unreachable and
// disabled Resume on every idle card (measured 2026-12-11: 43 of 52
// session-bearing goals indeterminate, 0 quiet).
//
// A store-seen session the store reports not live reads quiet only when its row
// carried location `local`; a `pod` or absent location reads indeterminate
// whatever the transcript says, because a local resume cannot reach it.
//
// With Evidence the wrapper's typed answer decides a session the store has
// never seen: a live or starting local process reads live; unknown process,
// pod or unknown origin, an ambiguous or failed transcript search read
// indeterminate with that reason; a proven-missing transcript for a local,
// stopped session reads transcript_missing; a found transcript reads live
// within the recency window and quiet otherwise.
//
// Recency remains the only signal for a session the store has never seen, and an
// unreachable store (LiveIDsUnknown) is "cannot tell", never "dead".
func ClassifySessionState(ctx context.Context, params ClassifyParams) SessionState {
	state, _ := ClassifySession(ctx, params)
	return state
}

// ClassifySession is ClassifySessionState plus the specific Reason behind a
// non-live outcome, so a card can name why Resume is disabled.
func ClassifySession(ctx context.Context, params ClassifyParams) (SessionState, Reason) {
	if params.SessionID == "" {
		return SessionStateNone, ReasonNone
	}
	if slices.Contains(params.RegistrySessionIDs, params.SessionID) {
		return SessionStateLive, ReasonNone
	}
	if slices.Contains(params.ResumeSessionIDs, params.SessionID) {
		return SessionStateLive, ReasonNone
	}

	storeSaysNotLive := !params.LiveIDsUnknown &&
		slices.Contains(params.SeenSessionIDs, params.SessionID)

	if _, seenLocal := params.SeenLocalSessionIDs[params.SessionID]; storeSaysNotLive && seenLocal {
		// The store has answered about this session, reports it not live, and
		// says it ran on this host: it is provably dead and a local
		// `claude --resume` can reach its transcript, so it reads quiet without
		// consulting the probe. The probe cannot help here — recency is already
		// overridden by the store's answer — and requiring it made every dead
		// session claude-wrapper never ran indeterminate, because that endpoint
		// answers 404 for a session outside its registry.
		return SessionStateQuiet, ReasonNone
	}

	if storeSaysNotLive {
		// The store has answered about this session and reports it not live, but
		// its row did not say the session ran on this host (`pod`, or no location
		// at all): a local `claude --resume` cannot reach it, so no transcript on
		// this host — fresh or stale — may turn the card into an enabled Resume.
		// Refused before the probe on purpose: the recency branch is already
		// disabled for a store-seen row, so without this guard a pod row carrying
		// any mtime fell through to quiet.
		if params.SeenLocations[params.SessionID] == string(OriginPod) {
			return SessionStateIndeterminate, ReasonPod
		}
		return SessionStateIndeterminate, ReasonLocationUnknown
	}

	if evidence := params.Evidence; evidence != nil {
		return classifyFromEvidence(ctx, params, *evidence)
	}

	probe := params.TranscriptMtime
	var mtime *libtime.DateTime
	if probe != nil {
		mtime = probe(ctx, params.SessionID)
	}
	if mtime == nil {
		if params.LiveIDsUnknown {
			return SessionStateIndeterminate, ReasonStoreUnreachable
		}
		return SessionStateIndeterminate, ReasonTranscriptNotFound
	}

	now := params.Now.UTC()
	if now.Sub(*mtime).Duration() <= params.LiveWindow {
		return SessionStateLive, ReasonNone
	}

	if params.LiveIDsUnknown {
		// The live-id source could not be read, so "not live" cannot be
		// concluded: an idle session the store would have listed live must not
		// read quiet, which would offer a Resume.
		return SessionStateIndeterminate, ReasonStoreUnreachable
	}
	return SessionStateQuiet, ReasonNone
}

// classifyFromEvidence applies the wrapper's typed evidence to a session the
// store has never answered about. Every value outside the vocabulary fails
// closed to indeterminate.
func classifyFromEvidence(
	ctx context.Context,
	params ClassifyParams,
	evidence Evidence,
) (SessionState, Reason) {
	switch evidence.LocalProcess {
	case LocalProcessLive, LocalProcessStarting:
		// A live process or an in-flight resume holds the session: never offer
		// Resume, whatever the transcript says.
		return SessionStateLive, ReasonNone
	case LocalProcessUnknown:
		return SessionStateIndeterminate, ReasonProcessUnknown
	case LocalProcessAbsent:
	default:
		return SessionStateIndeterminate, ReasonEvidenceUnrecognised
	}

	switch evidence.Origin {
	case OriginLocal:
	case OriginPod:
		return SessionStateIndeterminate, ReasonPod
	case OriginUnknown:
		return SessionStateIndeterminate, ReasonLocationUnknown
	default:
		return SessionStateIndeterminate, ReasonEvidenceUnrecognised
	}

	switch evidence.TranscriptStatus {
	case TranscriptStatusAmbiguous:
		return SessionStateIndeterminate, ReasonTranscriptAmbiguous
	case TranscriptStatusUnknown:
		return SessionStateIndeterminate, ReasonTranscriptSearchFailed
	case TranscriptStatusMissing:
		if params.LiveIDsUnknown {
			// The store could not be read: "not live" cannot be concluded from a
			// partial view, so missing evidence must not read transcript_missing.
			return SessionStateIndeterminate, ReasonStoreUnreachable
		}
		return SessionStateTranscriptMissing, ReasonTranscriptMissing
	case TranscriptStatusFound:
		mtime := evidence.TranscriptMtime
		if mtime == nil && params.TranscriptMtime != nil {
			mtime = params.TranscriptMtime(ctx, params.SessionID)
		}
		if mtime == nil {
			return SessionStateIndeterminate, ReasonTranscriptSearchFailed
		}
		now := params.Now.UTC()
		if now.Sub(*mtime).Duration() <= params.LiveWindow {
			// A fresh transcript is proof of life whatever the store said.
			return SessionStateLive, ReasonNone
		}
		if params.LiveIDsUnknown {
			return SessionStateIndeterminate, ReasonStoreUnreachable
		}
		return SessionStateQuiet, ReasonNone
	default:
		return SessionStateIndeterminate, ReasonEvidenceUnrecognised
	}
}
