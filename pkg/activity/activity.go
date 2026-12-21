// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package activity reproduces the Python vault_ui.activity activity-date helper
// as a behavior-preserving port. The transcript-mtime signal is read from
// claude-wrapper's activity endpoint (see NewWrapperProbe); the board no longer
// scans the harness transcript directory, so a session the wrapper cannot
// resolve contributes no transcript signal.
package activity

import (
	"context"
	"time"

	libtime "github.com/bborbe/time"
	"github.com/golang/glog"

	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// TranscriptMtimeGetter returns a session transcript's mtime, or nil when the
// transcript is absent. NewWrapperProbe is the production implementation; a nil
// getter means "no transcript signal".
type TranscriptMtimeGetter func(
	ctx context.Context,
	sessionID string,
) *libtime.DateTime

// BatchGetter answers many sessions' activity in one call.
//
// The map is keyed by session id and carries only the ids that answered; an
// absent id is "no activity". The seam carries no error because a wrapper
// outage must degrade to "no activity" rather than break the board.
type BatchGetter func(
	ctx context.Context,
	sessionIDs []string,
) map[string]*libtime.DateTime

// NewWrapperBatchProbe returns a BatchGetter backed by claude-wrapper's
// batched activity endpoint instead of one call per session.
//
// Every absence — an empty id list, an unknown session, a null or empty
// last_activity, an unparseable timestamp, and any other wrapper failure —
// yields no entry for that id, because the seam's signature carries no error
// and a wrapper outage must degrade to "no activity" instead of breaking the
// board.
func NewWrapperBatchProbe(client wrapperapi.Client) BatchGetter {
	return func(ctx context.Context, sessionIDs []string) map[string]*libtime.DateTime {
		if len(sessionIDs) == 0 {
			return nil
		}
		answer, err := client.ActivityBatch(ctx, sessionIDs)
		if err != nil {
			// A wrapper failure is an outage of the whole activity signal, not a
			// per-session miss — surface it once per batch rather than hiding it
			// at V(4).
			glog.Warningf(
				"[Activity] Cannot read activity for %d sessions: %v",
				len(sessionIDs),
				err,
			)
			return nil
		}
		values := make(map[string]*libtime.DateTime, len(answer))
		for id, raw := range answer {
			parsed, parseErr := time.Parse(time.RFC3339, raw)
			if parseErr != nil {
				glog.V(4).Infof(
					"[Activity] Cannot parse last_activity %q for %s: %v",
					raw,
					id,
					parseErr,
				)
				continue
			}
			values[id] = libtime.DateTime(parsed.UTC()).Ptr()
		}
		return values
	}
}

// EvidenceBatchGetter answers many sessions' resume evidence in one call.
//
// The map is keyed by session id and carries only the ids the wrapper answered
// with a resume object; an absent id is "no evidence". The seam carries no
// error because a wrapper outage must degrade to "no evidence" rather than
// break the board.
type EvidenceBatchGetter func(
	ctx context.Context,
	sessionIDs []string,
) map[string]wrapperapi.ResumeEvidence

// NewWrapperEvidenceProbe returns an EvidenceBatchGetter backed by the
// wrapper's batched activity route with the resume-evidence opt-in. Any
// wrapper failure yields no evidence for that batch: the classifier then keeps
// its probe-only rules instead of reading an outage as a verdict.
func NewWrapperEvidenceProbe(client wrapperapi.Client) EvidenceBatchGetter {
	return func(
		ctx context.Context,
		sessionIDs []string,
	) map[string]wrapperapi.ResumeEvidence {
		if len(sessionIDs) == 0 {
			return nil
		}
		answer, err := client.ActivityEvidence(ctx, sessionIDs)
		if err != nil {
			glog.Warningf(
				"[Activity] Cannot read resume evidence for %d sessions: %v",
				len(sessionIDs),
				err,
			)
			return nil
		}
		return answer
	}
}

// MapGetter serves a prefetched batch as a TranscriptMtimeGetter, so a caller
// that fetched many sessions in one request answers each lookup from memory
// instead of issuing one request per session.
func MapGetter(values map[string]*libtime.DateTime) TranscriptMtimeGetter {
	return func(_ context.Context, sessionID string) *libtime.DateTime {
		if sessionID == "" {
			return nil
		}
		return values[sessionID]
	}
}

// LazyGetter adapts a BatchGetter to the per-session seam by asking for one id.
//
// It is the fallback for a session the prefetch did not cover. It still uses
// the batched route, so no caller reaches the per-session endpoint — the point
// of the seam is that the per-session route has no consumer left.
func LazyGetter(batch BatchGetter) TranscriptMtimeGetter {
	return func(ctx context.Context, sessionID string) *libtime.DateTime {
		if sessionID == "" || batch == nil {
			return nil
		}
		return batch(ctx, []string{sessionID})[sessionID]
	}
}

// ComputeActivityDate returns the newer of the task-file mtime and the transcript
// mtime; nil only when both signals are absent. A nil modifiedDate is an absent
// task-file mtime.
func ComputeActivityDate(
	ctx context.Context,
	modifiedDate *libtime.DateTime,
	sessionID string,
) *libtime.DateTime {
	return ComputeActivityDateWith(ctx, nil, modifiedDate, sessionID)
}

// ComputeActivityDateWith is ComputeActivityDate with an injected transcript
// probe. A nil probe means "no transcript signal": the result is the task-file
// mtime alone (or nil when that too is absent).
func ComputeActivityDateWith(
	ctx context.Context,
	probe TranscriptMtimeGetter,
	modifiedDate *libtime.DateTime,
	sessionID string,
) *libtime.DateTime {
	candidates := make([]libtime.DateTime, 0, 2)
	if modifiedDate != nil {
		candidates = append(candidates, modifiedDate.UTC())
	}
	if probe != nil {
		if transcript := probe(ctx, sessionID); transcript != nil {
			candidates = append(candidates, *transcript)
		}
	}
	if len(candidates) == 0 {
		return nil
	}

	newest := candidates[0]
	for _, candidate := range candidates[1:] {
		if candidate.After(newest) {
			newest = candidate
		}
	}
	return newest.Ptr()
}
