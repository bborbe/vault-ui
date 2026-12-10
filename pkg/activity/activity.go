// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package activity reproduces the Python vault_ui.activity activity-date helper
// as a behavior-preserving port. The transcript-mtime signal itself now comes
// from claude-wrapper's activity endpoint (see NewWrapperProbe), not from a
// scan of the harness transcript directory.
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
	sessionID, projectDir, projectsRoot string,
) *libtime.DateTime

// NewWrapperProbe returns a TranscriptMtimeGetter backed by claude-wrapper's
// activity endpoint instead of a scan of the harness transcript directory.
//
// The returned probe ignores projectDir and projectsRoot because the wrapper
// resolves the transcript itself. Every absence — an empty session id, an
// unknown session, a nil or empty transcript_mtime, an unparseable timestamp,
// and any other wrapper failure — yields nil rather than an error, because the
// seam's signature carries no error and a wrapper outage must degrade to "no
// activity" instead of breaking the board.
func NewWrapperProbe(client wrapperapi.Client) TranscriptMtimeGetter {
	return func(
		ctx context.Context,
		sessionID, _, _ string,
	) *libtime.DateTime {
		if sessionID == "" {
			return nil
		}

		answer, err := client.Activity(ctx, sessionID)
		if err != nil {
			if _, notFound := wrapperapi.IsNotFound(err); notFound {
				return nil
			}
			// A wrapper failure is an outage of the whole activity signal, not a
			// per-session miss — surface it rather than hiding it at V(4).
			glog.Warningf("[Activity] Cannot read activity for %s: %v", sessionID, err)
			return nil
		}
		if answer.TranscriptMtime == nil || *answer.TranscriptMtime == "" {
			return nil
		}

		parsed, parseErr := time.Parse(time.RFC3339, *answer.TranscriptMtime)
		if parseErr != nil {
			glog.V(4).Infof(
				"[Activity] Cannot parse transcript_mtime %q for %s: %v",
				*answer.TranscriptMtime,
				sessionID,
				parseErr,
			)
			return nil
		}
		return libtime.DateTime(parsed.UTC()).Ptr()
	}
}

// ComputeActivityDate returns the newer of the task-file mtime and the transcript
// mtime; nil only when both signals are absent. A nil modifiedDate is an absent
// task-file mtime.
func ComputeActivityDate(
	ctx context.Context,
	modifiedDate *libtime.DateTime,
	sessionID, projectDir, projectsRoot string,
) *libtime.DateTime {
	return ComputeActivityDateWith(
		ctx, nil, modifiedDate, sessionID, projectDir, projectsRoot,
	)
}

// ComputeActivityDateWith is ComputeActivityDate with an injected transcript
// probe. A nil probe means "no transcript signal": the result is the task-file
// mtime alone (or nil when that too is absent).
func ComputeActivityDateWith(
	ctx context.Context,
	probe TranscriptMtimeGetter,
	modifiedDate *libtime.DateTime,
	sessionID, projectDir, projectsRoot string,
) *libtime.DateTime {
	candidates := make([]libtime.DateTime, 0, 2)
	if modifiedDate != nil {
		candidates = append(candidates, modifiedDate.UTC())
	}
	if probe != nil {
		if transcript := probe(ctx, sessionID, projectDir, projectsRoot); transcript != nil {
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
