// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package session

import libtime "github.com/bborbe/time"

// Evidence is claude-wrapper's typed resume evidence for one session, passed to
// the classifier when the wrapper answered for the session. A nil Evidence
// means "no evidence" (an older wrapper, or a failed read): the classifier then
// keeps its probe-only rules.
type Evidence struct {
	// TranscriptStatus is the wrapper's complete transcript search result.
	TranscriptStatus TranscriptStatus
	// TranscriptMtime is the transcript's modification time when found.
	TranscriptMtime *libtime.DateTime
	// LocalProcess is whether a live process or an in-flight resume holds the
	// session.
	LocalProcess LocalProcessState
	// Origin is where the session ran.
	Origin Origin
}

// TranscriptStatus is the wrapper's complete transcript search verdict.
type TranscriptStatus string

// Transcript status values, matching claude-wrapper's activity route.
const (
	TranscriptStatusFound     TranscriptStatus = "found"
	TranscriptStatusMissing   TranscriptStatus = "missing"
	TranscriptStatusAmbiguous TranscriptStatus = "ambiguous"
	TranscriptStatusUnknown   TranscriptStatus = "unknown"
)

// LocalProcessState is whether a live process or an in-flight resume holds the
// session on the wrapper's host.
type LocalProcessState string

// Local process values, matching claude-wrapper's activity route.
const (
	LocalProcessLive     LocalProcessState = "live"
	LocalProcessStarting LocalProcessState = "starting"
	LocalProcessAbsent   LocalProcessState = "absent"
	LocalProcessUnknown  LocalProcessState = "unknown"
)

// Origin is where the session ran.
type Origin string

// Origin values, matching claude-wrapper's activity route.
const (
	OriginLocal   Origin = "local"
	OriginPod     Origin = "pod"
	OriginUnknown Origin = "unknown"
)

// Reason is the specific reason behind a non-live classification, carried to
// the card so a disabled Resume names why instead of a generic unknown.
type Reason string

const (
	// ReasonNone means no reason applies: the card is live, quiet or unbound.
	ReasonNone Reason = ""
	// ReasonStoreUnreachable means the attention store could not be read.
	ReasonStoreUnreachable Reason = "store_unreachable"
	// ReasonPod means the session ran in a pod a local resume cannot reach.
	ReasonPod Reason = "pod"
	// ReasonLocationUnknown means the session's location is not proven local.
	ReasonLocationUnknown Reason = "location_unknown"
	// ReasonProcessUnknown means a source that could prove the session dead
	// could not be read.
	ReasonProcessUnknown Reason = "process_unknown"
	// ReasonTranscriptAmbiguous means more than one transcript matched, or a
	// match sat beside an unreadable directory.
	ReasonTranscriptAmbiguous Reason = "transcript_ambiguous"
	// ReasonTranscriptSearchFailed means the transcript search could not run.
	ReasonTranscriptSearchFailed Reason = "transcript_search_failed"
	// ReasonTranscriptNotFound means no evidence of a transcript exists (no
	// wrapper evidence and a nil probe).
	ReasonTranscriptNotFound Reason = "transcript_not_found"
	// ReasonTranscriptMissing means the wrapper proved no transcript exists for
	// a local, stopped session.
	ReasonTranscriptMissing Reason = "transcript_missing"
	// ReasonMalformedID means the recorded session id is not a UUID.
	ReasonMalformedID Reason = "malformed_id"
	// ReasonEvidenceUnrecognised means the wrapper answered a value outside the
	// evidence vocabulary; the classifier fails closed.
	ReasonEvidenceUnrecognised Reason = "evidence_unrecognised"
)
