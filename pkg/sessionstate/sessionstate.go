// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package sessionstate keeps the live sessions in memory so the board can
// answer a read without calling the attention store.
//
// The sessions come from the attention-controller's session-heartbeat endpoint
// (pkg/heartbeat), not from the harness session registry the board used to read
// directly: the store is the single source every liveness reader
// shares, and it carries the heartbeats a cluster session posts, which that
// directory never sees.
//
// The state is read once at startup and re-read every DefaultRescanInterval
// afterwards. A read that cannot reach the store does not clear the sessions —
// it keeps the last known set and marks it no longer authoritative, so a caller
// can tell "no live sessions" (an answered store) from "cannot tell" (an
// unreachable one). Only the freshness mechanism lives here: the liveness
// classification contract (the four outcomes, the signal order, the five-minute
// window) is unchanged and lives in pkg/session, documented in
// docs/liveness-classification.md.
//
// See docs/pane-resolution.md for the staleness bounds and the refresh frames a
// change pushes to connected browsers.
package sessionstate

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bborbe/vault-ui/pkg/heartbeat"
)

// DefaultRescanInterval is the period between two reads of the live-session
// source.
const DefaultRescanInterval = 15 * time.Second

// State is the in-memory set of live sessions. It is safe for concurrent
// readers.
type State interface {
	// Sessions returns a copy of the current live sessions — ids and locations.
	// The result is never nil and never aliases the internal state.
	Sessions(ctx context.Context) []heartbeat.Session
	// SeenIDs returns a copy of every session id the last store read carried,
	// live or not. It is the store's answer about a session it has seen: an id
	// here that is absent from Sessions is one the store reports not live. The
	// result is never nil and never aliases the internal state. MarkUnknown keeps
	// the last known ids, so "cannot tell" does not erase what the store knew.
	SeenIDs(ctx context.Context) []string
	// SeenLocations returns every seen id's store location ("" when the row
	// carried none), copied. It is what tells a dead session that ran on this
	// host from one that ran in a pod, where a local resume cannot reach it.
	SeenLocations(ctx context.Context) map[string]string
	// LiveIDsKnown reports whether those sessions are authoritative. It is false
	// after a read that could not reach the store — "cannot tell", which a
	// caller must not read as "nothing is live". It starts true (an empty set is
	// the honest answer before the first read).
	LiveIDsKnown() bool
	// Replace atomically swaps both halves of a store read, marks it
	// authoritative and reports whether the stored state changed — an id, a
	// location, a seen id or the authoritative flag.
	Replace(listing heartbeat.Listing) bool
	// MarkUnknown records that the live-session source could not be read. The
	// last known sessions are kept and stop being authoritative. It reports
	// whether the known flag changed.
	MarkUnknown() bool
}

// NewState creates an empty, authoritative State.
func NewState() State {
	return &state{
		sessions:      []heartbeat.Session{},
		seenIDs:       []string{},
		seenLocations: map[string]string{},
		known:         true,
	}
}

type state struct {
	mu            sync.RWMutex
	sessions      []heartbeat.Session
	seenIDs       []string
	seenLocations map[string]string
	known         bool
}

// Sessions returns a copy of the current live sessions. The result is never nil
// and never aliases the internal state.
func (s *state) Sessions(_ context.Context) []heartbeat.Session {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]heartbeat.Session{}, s.sessions...)
}

// SeenIDs returns a copy of every id the last store read carried, live or not.
// The result is never nil and never aliases the internal state.
func (s *state) SeenIDs(_ context.Context) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]string{}, s.seenIDs...)
}

// SeenLocations returns a copy of every seen id's store location.
func (s *state) SeenLocations(_ context.Context) map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	locations := make(map[string]string, len(s.seenLocations))
	for id, location := range s.seenLocations {
		locations[id] = location
	}
	return locations
}

// LiveIDsKnown reports whether the current set is authoritative.
func (s *state) LiveIDsKnown() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.known
}

// Replace swaps both halves of a store read and reports whether the stored
// state changed — a live id, a location, a seen id or the authoritative flag.
// Both comparisons are order-insensitive, duplicates are dropped and empty ids
// are ignored, so a reordered payload is not a change. A set move in either half
// is a real change: it is what pushes a board refresh frame — a session moving
// from seen-but-not-live to live (or the reverse) must reach the board even when
// the live set itself is unchanged. A swap always marks the state authoritative
// again: a successful read is what clears a previous MarkUnknown, and that
// transition alone is worth a refresh frame.
func (s *state) Replace(listing heartbeat.Listing) bool {
	normalized := normalize(listing.Live)
	seen := normalizeSeenIDs(listing.SeenIDs)
	seenLocations := normalizeSeenLocations(listing.SeenLocations)

	s.mu.Lock()
	defer s.mu.Unlock()
	changed := !s.known ||
		!slices.Equal(s.sessions, normalized) ||
		!slices.Equal(s.seenIDs, seen) ||
		!maps.Equal(s.seenLocations, seenLocations)
	s.sessions = normalized
	s.seenIDs = seen
	s.seenLocations = seenLocations
	s.known = true
	return changed
}

// MarkUnknown keeps the last known listing — live sessions and seen ids alike —
// and clears the authoritative flag. It reports whether the flag changed, so a
// caller pushes a refresh only on the transition into the unknown state.
func (s *state) MarkUnknown() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.known {
		return false
	}
	s.known = false
	return true
}

// normalize dedupes by id (the last row for an id wins), drops empty ids and
// sorts by id, so two spellings of the same set compare equal.
func normalize(sessions []heartbeat.Session) []heartbeat.Session {
	unique := make(map[string]string, len(sessions))
	for _, session := range sessions {
		if session.ID == "" {
			continue
		}
		unique[session.ID] = session.Location
	}
	normalized := make([]heartbeat.Session, 0, len(unique))
	for id, location := range unique {
		normalized = append(normalized, heartbeat.Session{ID: id, Location: location})
	}
	slices.SortFunc(normalized, func(a, b heartbeat.Session) int {
		return strings.Compare(a.ID, b.ID)
	})
	return normalized
}

// normalizeSeenLocations drops empty ids, so a payload that omits a location for
// a row it also omits entirely compares equal to one that never carried it.
func normalizeSeenLocations(locations map[string]string) map[string]string {
	normalized := make(map[string]string, len(locations))
	for id, location := range locations {
		if id == "" {
			continue
		}
		normalized[id] = location
	}
	return normalized
}

// normalizeSeenIDs dedupes, drops empty ids and sorts a copy, so two spellings
// of the same seen set compare equal and a reordered payload is not a change.
func normalizeSeenIDs(ids []string) []string {
	unique := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if id == "" {
			continue
		}
		unique[id] = struct{}{}
	}
	normalized := make([]string, 0, len(unique))
	for id := range unique {
		normalized = append(normalized, id)
	}
	slices.Sort(normalized)
	return normalized
}

// WatchParams carries the watcher's injectable dependencies.
type WatchParams struct {
	State State
	// Read returns one store read — the live sessions and the ids it has seen —
	// and whether the source answered. A false second result is "cannot tell" (an
	// unreachable store), never "nothing is live".
	Read func(ctx context.Context) (heartbeat.Listing, bool)
	// Changed is called when the stored set — or its authoritative flag — moves.
	Changed func()
	// Interval is the period between two reads. A non-positive value falls back
	// to DefaultRescanInterval.
	Interval time.Duration
}

// Watcher keeps State current from the live-id source.
type Watcher interface {
	Run(ctx context.Context) error
}

// NewWatcher creates a Watcher. A non-positive Interval falls back to
// DefaultRescanInterval.
func NewWatcher(params WatchParams) Watcher {
	interval := params.Interval
	if interval <= 0 {
		interval = DefaultRescanInterval
	}
	return &watcher{params: params, interval: interval}
}

type watcher struct {
	params   WatchParams
	interval time.Duration
}

// Run performs the initial read, then re-reads once per interval until ctx is
// cancelled.
//
// The initial read seeds the state without pushing a refresh: only a later
// change is worth a frame.
//
// A read that cannot reach the store is not fatal and never clears the ids: the
// state keeps the last known set and is marked unknown, and the loop retries on
// the next tick. The board reads that flag so an unreachable store renders
// "cannot tell" rather than a Resume.
func (w *watcher) Run(ctx context.Context) error {
	w.seed(ctx)

	timer := time.NewTimer(w.interval)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
			w.apply(ctx)
			timer.Reset(w.interval)
		}
	}
}

// seed performs the initial read without pushing a refresh frame.
func (w *watcher) seed(ctx context.Context) {
	listing, known := w.params.Read(ctx)
	if !known {
		w.params.State.MarkUnknown()
		return
	}
	w.params.State.Replace(listing)
}

// apply re-reads the source and swaps the state, pushing a refresh only when the
// stored set or its authoritative flag actually moved, so a no-op poll does not
// broadcast.
func (w *watcher) apply(ctx context.Context) {
	listing, known := w.params.Read(ctx)
	if !known {
		if w.params.State.MarkUnknown() {
			w.params.Changed()
		}
		return
	}
	if w.params.State.Replace(listing) {
		w.params.Changed()
	}
}
