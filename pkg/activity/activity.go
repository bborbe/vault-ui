// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package activity reproduces the Python vault_ui.activity activity-date helper
// as a behavior-preserving port. The transcript-mtime signal is read from
// claude-wrapper's activity endpoint first (see NewWrapperProbe) and falls back
// to a scan of the harness transcript directory (see TranscriptMtime) for a
// session the wrapper cannot resolve.
package activity

import (
	"context"
	"os"
	"path/filepath"
	"strings"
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

// NewFallbackProbe returns a probe that asks primary first and falls back to
// fallback when primary answers nil.
//
// The production pair is claude-wrapper's activity endpoint followed by the
// local transcript scan. The wrapper resolves a transcript from the session's
// own cwd, so it answers nil for a session whose transcript lives in another
// project directory — a session resumed in a different vault, or one launched
// from a worktree. Without the fallback every such session reads
// `indeterminate` on the board, which disables its Resume even when the session
// is dead and safe to resume. A nil fallback is ignored, so a caller can pass
// only a primary probe.
func NewFallbackProbe(
	primary, fallback TranscriptMtimeGetter,
) TranscriptMtimeGetter {
	return func(
		ctx context.Context,
		sessionID, projectDir, projectsRoot string,
	) *libtime.DateTime {
		if primary != nil {
			if mtime := primary(ctx, sessionID, projectDir, projectsRoot); mtime != nil {
				return mtime
			}
		}
		if fallback == nil {
			return nil
		}
		return fallback(ctx, sessionID, projectDir, projectsRoot)
	}
}

// TranscriptMtime returns the mtime of the session transcript on this host,
// checking projectDir first and then every project directory under
// projectsRoot. It returns nil for a missing/blank session id and for a
// transcript that cannot be found or read (an expected absence, never an error).
//
// A session id carrying a path separator or a `..` segment is refused: the id
// comes from a page's frontmatter and is interpolated into both the stat and the
// glob, so a path-shaped value would walk out of the projects root instead of
// naming a transcript inside it.
//
// It is the fallback half of NewFallbackProbe, for a session claude-wrapper's
// activity endpoint cannot resolve. Deliberately uncached: the caller reads it
// once per refresh and a cache would keep a dead session looking fresh.
func TranscriptMtime(
	ctx context.Context,
	sessionID, projectDir, projectsRoot string,
) *libtime.DateTime {
	if !isPlainSessionID(sessionID) {
		return nil
	}

	filename := sessionID + ".jsonl"

	if direct := mtimeOrNone(filepath.Join(projectDir, filename)); direct != nil {
		return direct
	}

	root := projectsRoot
	if root == "" {
		root = DefaultProjectsRoot()
	}

	matches, err := filepath.Glob(filepath.Join(root, "*", filename))
	if err != nil {
		glog.V(4).Infof("[Activity] Cannot scan %s: %v", root, err)
		return nil
	}
	for _, path := range matches {
		select {
		case <-ctx.Done():
			return nil
		default:
		}
		if found := mtimeOrNone(path); found != nil {
			return found
		}
	}

	return nil
}

// DefaultProjectsRoot returns the harness transcript projects root.
func DefaultProjectsRoot() string {
	return filepath.Join(homeDir(), ".claude", "projects")
}

func homeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

// isPlainSessionID reports whether sessionID names a transcript file inside a
// project directory rather than a path that walks out of it. An empty id is not
// plain.
func isPlainSessionID(sessionID string) bool {
	if sessionID == "" {
		return false
	}
	if strings.ContainsAny(sessionID, `/\`) {
		return false
	}
	return !strings.Contains(sessionID, "..")
}

func mtimeOrNone(path string) *libtime.DateTime {
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	return libtime.DateTime(info.ModTime()).UTC().Ptr()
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
