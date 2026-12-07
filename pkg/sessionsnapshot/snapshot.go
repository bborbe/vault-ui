// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package sessionsnapshot holds the session-liveness inputs the board renders
// in memory: the live session ids from the attention store, the live
// `--resume`/`--session-id` ids, and a per-refresh cache of session transcript
// modification times.
//
// A read never spawns a process and never reads the registry directory. The
// `ps` scan runs at a 60 s cadence ceiling but only when the snapshot has been
// read since the previous refresh, and the transcript probe runs at most once
// per session per refresh window, so no request path pays for either and an
// idle board refreshes nothing at all.
//
// The classification contract itself (the four outcomes, the fixed signal
// order, the five-minute window) is unchanged and lives in pkg/session,
// documented in docs/liveness-classification.md. Only the source of the two
// inputs changes.
package sessionsnapshot

import (
	"context"
	"sync"
	"time"

	"github.com/bborbe/errors"
	libtime "github.com/bborbe/time"
	"github.com/golang/glog"

	"github.com/bborbe/vault-ui/pkg/activity"
	"github.com/bborbe/vault-ui/pkg/heartbeat"
	"github.com/bborbe/vault-ui/pkg/session"
)

// SessionRefreshInterval is how often the session snapshot re-reads the session
// inputs. It is deliberately at least 60 s: this is the only timer the spec
// adds, and the goal forbids a tight refresher.
const SessionRefreshInterval = 60 * time.Second

//counterfeiter:generate -o ./mocks/session-snapshot.go --fake-name Snapshot . Snapshot

// Snapshot is the process-wide, timer-refreshed view of the session-liveness
// inputs. A read never spawns a process and never reads the registry directory.
type Snapshot interface {
	// RegistrySessionIDs returns the live session ids from the last refresh.
	// They come from the attention store (pkg/heartbeat), never from the harness
	// session registry directory. Never nil.
	RegistrySessionIDs(ctx context.Context) []string
	// SeenSessionIDs returns every session id the last refresh's store read
	// carried, live or not — the store's answer about a session it has seen, not
	// the live set. Never nil. A refresh that could not reach the store keeps the
	// previous ids, so "cannot tell" does not erase what the store knew.
	SeenSessionIDs(ctx context.Context) []string
	// RegistryLocation returns the location the last refresh's live set carried
	// for sessionID, or "" when the session is not in that set or its location
	// is empty.
	RegistryLocation(ctx context.Context, sessionID string) string
	// LiveIDsKnown reports whether RegistrySessionIDs is authoritative. It is
	// false when the last refresh could not reach the store — "cannot tell",
	// which the board must not read as "nothing is live".
	LiveIDsKnown() bool
	// ResumeSessionIDs returns the live --resume/--session-id ids from the last
	// successful refresh. Never nil.
	ResumeSessionIDs(ctx context.Context) []string
	// TranscriptMtime returns the cached transcript mtime for the session,
	// probing at most once per session per refresh window. It returns nil for a
	// missing or blank session id and for a transcript that cannot be found,
	// exactly as activity.TranscriptMtime does.
	TranscriptMtime(ctx context.Context, sessionID, projectDir, projectsRoot string) *libtime.DateTime
	// Generation advances by one on every successful refresh and on every
	// SyncRegistry; it is how a consumer detects that a new session snapshot is
	// available.
	Generation() uint64
	// RefreshOnce performs one refresh and returns the first error. A failed
	// refresh keeps the previous values.
	RefreshOnce(ctx context.Context) error
	// SyncRegistry copies the current store listing — live ids, locations, seen
	// ids and the authoritative flag — into the snapshot and advances
	// Generation. It runs no `ps` scan and touches neither the resume ids nor the
	// transcript cache, so it is cheap and cannot fail. The session-state
	// watcher calls it before it pushes a refresh frame, so the read that frame
	// triggers is served from the store state that caused it rather than from a
	// snapshot up to one refresh interval older.
	SyncRegistry(ctx context.Context)
	// Run refreshes once, then once per Interval until ctx is done. The startup
	// refresh is unconditional; every later tick refreshes only when the snapshot
	// has been read since the previous refresh. It returns nil on cancellation.
	Run(ctx context.Context) error
}

// Params carries the snapshot's injectable dependencies.
type Params struct {
	// Registry returns one store read — the live sessions and the ids it has
	// seen — and whether the source answered. A false second result is "cannot
	// tell" (an unreachable attention store): the previous values are kept and
	// marked unknown rather than cleared.
	Registry func(ctx context.Context) (heartbeat.Listing, bool)
	// Scanner produces fresh `ps` output; one scan runs per refresh.
	Scanner session.ProcessScanner
	// Probe returns a session transcript's mtime. Nil selects the snapshot's own
	// per-epoch listing of the projects root, which is the production path; a
	// non-nil probe takes precedence over that listing and exists as the test
	// seam. Production must leave it nil — injecting activity.TranscriptMtime
	// here restores the per-session filepath.Glob the index exists to remove.
	Probe activity.TranscriptMtimeGetter
	// Clock is the injected clock; never read the wall clock.
	Clock libtime.CurrentDateTimeGetter
	// Waiter is the injected sleeper, so a test drives the interval. There is
	// no interval knob: SessionRefreshInterval is the only period.
	Waiter libtime.WaiterDuration
}

// NewSnapshot creates an empty snapshot. Call RefreshOnce or Run before serving.
func NewSnapshot(params Params) Snapshot {
	return &snapshot{
		params:            params,
		registryIDs:       []string{},
		registryLocations: map[string]string{},
		seenSessionIDs:    []string{},
		liveKnown:         true,
		resumeIDs:         []string{},
		transcripts:       map[transcriptKey]transcriptEntry{},
		indices:           newTranscriptIndexSet(),
	}
}

// transcriptKey identifies one cached transcript verdict: the same session id
// under a different project directory or projects root is a different path.
type transcriptKey struct {
	sessionID    string
	projectDir   string
	projectsRoot string
}

// transcriptEntry is one cached transcript verdict with the instant it was
// probed, so a verdict is discarded once a later refresh has been published.
type transcriptEntry struct {
	probedAt libtime.DateTime
	mtime    *libtime.DateTime
}

type snapshot struct {
	params Params

	mu sync.Mutex
	// reads counts the public read calls served since the process started.
	reads uint64
	// readsAtRefresh is the value of reads when the last successful refresh ran.
	readsAtRefresh    uint64
	registryIDs       []string
	registryLocations map[string]string
	seenSessionIDs    []string
	liveKnown         bool
	resumeIDs         []string
	refreshedAt       *libtime.DateTime
	generation        uint64
	transcripts       map[transcriptKey]transcriptEntry
	// indices holds one listing of each projects root, built on first use and
	// dropped with the epoch. Resolving a session through it costs a map hit and
	// one stat, where activity.TranscriptMtime's filepath.Glob fallback re-reads
	// the whole projects root — and every directory under it — per call.
	indices *transcriptIndexSet
}

// transcriptIndexSet is one epoch's projects-root listings. It is held by
// pointer so a lookup that was building a listing when a refresh swapped the
// set can tell the set changed — a map cannot be compared, a pointer can.
type transcriptIndexSet struct {
	byRoot map[string]*activity.TranscriptIndex
}

// newTranscriptIndexSet returns an empty set, which is what a new epoch starts
// from.
func newTranscriptIndexSet() *transcriptIndexSet {
	return &transcriptIndexSet{byRoot: map[string]*activity.TranscriptIndex{}}
}

// RegistrySessionIDs returns a copy of the last refresh's live session ids. The
// result is never nil and never aliases the internal slice.
func (s *snapshot) RegistrySessionIDs(_ context.Context) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads++
	return append([]string{}, s.registryIDs...)
}

// SeenSessionIDs returns a copy of every id the last refresh's store read
// carried, live or not. The result is never nil and never aliases the internal
// slice.
func (s *snapshot) SeenSessionIDs(_ context.Context) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads++
	return append([]string{}, s.seenSessionIDs...)
}

// RegistryLocation returns the location the last refresh's live set carried for
// sessionID, or "" when the session is not in that set or its location is empty.
func (s *snapshot) RegistryLocation(_ context.Context, sessionID string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads++
	return s.registryLocations[sessionID]
}

// LiveIDsKnown reports whether the last refresh's ids are authoritative.
func (s *snapshot) LiveIDsKnown() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads++
	return s.liveKnown
}

// ResumeSessionIDs returns a copy of the last successful refresh's resume ids.
// The result is never nil and never aliases the internal slice.
func (s *snapshot) ResumeSessionIDs(_ context.Context) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads++
	return append([]string{}, s.resumeIDs...)
}

// Generation returns the number of successful refreshes and registry syncs so far.
func (s *snapshot) Generation() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads++
	return s.generation
}

// TranscriptMtime returns the transcript mtime for the session, served from the
// cache while the cached verdict is still inside the current refresh window.
//
// A nil result is cached too, so an absent transcript is probed once per
// window, not once per call. The mutex is never held across the probe: two
// concurrent first lookups for the same session in one window may both probe,
// which is harmless and bounded.
func (s *snapshot) TranscriptMtime(
	ctx context.Context,
	sessionID, projectDir, projectsRoot string,
) *libtime.DateTime {
	if sessionID == "" {
		return nil
	}

	key := transcriptKey{
		sessionID:    sessionID,
		projectDir:   projectDir,
		projectsRoot: projectsRoot,
	}

	s.mu.Lock()
	s.reads++
	if entry, ok := s.transcripts[key]; ok &&
		s.refreshedAt != nil && !entry.probedAt.Before(*s.refreshedAt) {
		value := entry.mtime
		s.mu.Unlock()
		return value
	}
	s.mu.Unlock()

	var value *libtime.DateTime
	if probe := s.params.Probe; probe != nil {
		value = probe(ctx, sessionID, projectDir, projectsRoot)
	} else {
		value = s.indexedMtime(ctx, sessionID, projectDir, projectsRoot)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.transcripts[key] = transcriptEntry{probedAt: s.params.Clock.Now(), mtime: value}
	return value
}

// indexedMtime resolves a transcript through the epoch's listing of the projects
// root, building that listing on first use. It is the default probe, used when no
// probe is injected.
//
// The listing is built outside the mutex, so two concurrent first lookups for one
// root may both build it; both are equivalent and the second publish wins, which
// is the same bounded duplication TranscriptMtime's own comment accepts.
func (s *snapshot) indexedMtime(
	ctx context.Context,
	sessionID, projectDir, projectsRoot string,
) *libtime.DateTime {
	root := projectsRoot
	if root == "" {
		root = activity.DefaultProjectsRoot()
	}

	s.mu.Lock()
	set := s.indices
	index, ok := set.byRoot[root]
	s.mu.Unlock()
	if ok {
		return index.Mtime(ctx, sessionID, projectDir)
	}

	built, complete := activity.NewTranscriptIndex(ctx, root)

	s.mu.Lock()
	switch {
	case s.indices != set:
		// A refresh swapped the set while this listing was being built. That
		// listing predates the refresh, so publishing it would serve stale
		// verdicts for the whole new epoch — the very thing the reset exists to
		// prevent. Use whatever the new epoch has already built; when it has
		// nothing yet, this one call still answers from the pre-refresh listing
		// rather than rebuilding, which is bounded to a single lookup.
		if existing := s.indices.byRoot[root]; existing != nil {
			built = existing
		}
	case !complete:
		// The listing was abandoned part-way. Serve it for this call, but do
		// not publish it: a truncated listing reads every session it did not
		// reach as absent, and the snapshot is process-wide, so caching one
		// would misreport those sessions for every caller until the next
		// refresh. A single cancelled request is enough to cause it — /api/goals
		// passes a cancellable per-request context straight down to the probe,
		// unlike /api/tasks, whose build detaches cancellation.
	default:
		// Complete, and still the same epoch: publish it for the rest of the
		// epoch's lookups, which is what makes them a map hit.
		set.byRoot[root] = built
	}
	s.mu.Unlock()

	return built.Mtime(ctx, sessionID, projectDir)
}

// RefreshOnce runs one `ps` scan and one live-id read and swaps both in
// atomically, advancing Generation. A scan failure keeps the previous values
// and returns the wrapped error without swapping. A live-id read that cannot
// reach the store keeps the previous live and seen ids, marks them unknown and
// still swaps the resume ids: "cannot tell" must not be served as "nothing is
// live".
func (s *snapshot) RefreshOnce(ctx context.Context) error {
	output, err := s.params.Scanner(ctx)
	if err != nil {
		glog.Errorf(
			"[SessionSnapshot] refresh failed (interval %v): %v",
			SessionRefreshInterval,
			err,
		)
		return errors.Wrap(ctx, err, "refresh session snapshot")
	}
	resumeIDs := session.ParseLiveSessionIDs(output)
	registryListing, liveKnown := s.params.Registry(ctx)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.applyRegistryLocked(registryListing, liveKnown)
	s.resumeIDs = append([]string{}, resumeIDs...)
	s.refreshedAt = s.params.Clock.Now().Ptr()
	// The projects-root listings belong to the epoch that just ended: a
	// transcript that appeared or vanished must be seen, not served from a
	// listing taken before the refresh.
	s.indices = newTranscriptIndexSet()
	s.generation++
	s.readsAtRefresh = s.reads
	return nil
}

// SyncRegistry copies the current store listing into the snapshot and advances
// Generation, without a `ps` scan. It leaves readsAtRefresh alone, so the next
// timer tick still runs the full refresh a read demanded.
func (s *snapshot) SyncRegistry(ctx context.Context) {
	registryListing, liveKnown := s.params.Registry(ctx)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.applyRegistryLocked(registryListing, liveKnown)
	s.generation++
}

// applyRegistryLocked swaps in one store read. A read that could not reach the
// store keeps the previous live and seen ids and only marks them unknown. The
// caller must hold the mutex.
func (s *snapshot) applyRegistryLocked(registryListing heartbeat.Listing, liveKnown bool) {
	if liveKnown {
		registryIDs := make([]string, 0, len(registryListing.Live))
		registryLocations := make(map[string]string, len(registryListing.Live))
		for _, registrySession := range registryListing.Live {
			registryIDs = append(registryIDs, registrySession.ID)
			if registrySession.Location != "" {
				registryLocations[registrySession.ID] = registrySession.Location
			}
		}
		s.registryIDs = registryIDs
		s.registryLocations = registryLocations
		s.seenSessionIDs = append([]string{}, registryListing.SeenIDs...)
	}
	s.liveKnown = liveKnown
}

// demanded reports whether the snapshot has been read since the last successful
// refresh. A tick with no demand performs no work, so an idle board spawns no
// `ps` child; a read re-arms exactly one refresh and does not latch the
// refresher on.
func (s *snapshot) demanded() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reads != s.readsAtRefresh
}
