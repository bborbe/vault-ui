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
	ProjectDir         string
	ProjectsRoot       string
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

	// TranscriptMtime probes the session transcript. A nil probe means "no
	// transcript signal": the classification is indeterminate rather than quiet,
	// because a missing probe cannot prove the session ended. The board passes
	// its cached probe so a request never touches the filesystem.
	TranscriptMtime activity.TranscriptMtimeGetter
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
// session it has seen: an id in SeenSessionIDs that is not in
// RegistrySessionIDs is one the store reports not live, so transcript recency
// must not override that answer — only the recency half of the transcript signal
// is skipped for such a session, and it falls through to the live session set.
// Recency remains the only signal for a session the store has never seen, and an
// unreachable store (LiveIDsUnknown) is "cannot tell", never "dead".
func ClassifySessionState(ctx context.Context, params ClassifyParams) SessionState {
	if params.SessionID == "" {
		return SessionStateNone
	}
	if slices.Contains(params.RegistrySessionIDs, params.SessionID) {
		return SessionStateLive
	}
	if slices.Contains(params.ResumeSessionIDs, params.SessionID) {
		return SessionStateLive
	}

	storeSaysNotLive := !params.LiveIDsUnknown &&
		slices.Contains(params.SeenSessionIDs, params.SessionID)

	probe := params.TranscriptMtime
	if probe == nil {
		// No transcript signal: neither "live" nor "quiet" can be concluded.
		return SessionStateIndeterminate
	}
	mtime := probe(ctx, params.SessionID, params.ProjectDir, params.ProjectsRoot)
	if mtime == nil {
		return SessionStateIndeterminate
	}

	now := params.Now.UTC()
	if !storeSaysNotLive && now.Sub(*mtime).Duration() <= params.LiveWindow {
		return SessionStateLive
	}

	if params.LiveIDsUnknown {
		// The live-id source could not be read, so "not live" cannot be
		// concluded: an idle session the store would have listed live must not
		// read quiet, which would offer a Resume.
		return SessionStateIndeterminate
	}
	return SessionStateQuiet
}
