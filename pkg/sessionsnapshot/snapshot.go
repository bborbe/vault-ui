// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package sessionsnapshot holds the session-liveness inputs the board renders
// in memory: the live session ids from the attention store, the live ids from
// claude-wrapper, and a per-refresh cache of session transcript modification
// times.
//
// A read never spawns a process and never reads a registry directory. The
// refresh runs at a 60 s cadence ceiling but only when the snapshot has been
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
	"sort"
	"sync"
	"time"

	libtime "github.com/bborbe/time"

	"github.com/bborbe/vault-ui/pkg/activity"
	"github.com/bborbe/vault-ui/pkg/heartbeat"
	"github.com/bborbe/vault-ui/pkg/session"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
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
	// SeenLocalSessionIDs returns the ids the last refresh's store read carried
	// with location `local`. They are the store-seen sessions that ran on this
	// host, so one of them that the store does not list live is provably dead and
	// resumable here — unlike a `pod` row, which a local resume cannot reach.
	SeenLocalSessionIDs(ctx context.Context) map[string]struct{}
	// SeenLocations returns every store-seen id mapped to the location its row
	// carried ("local", "pod", or empty when absent). It refines the reason a
	// store-seen non-local row reports. Never nil.
	SeenLocations(ctx context.Context) map[string]string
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
	// SetRowSessionIDs records the deduplicated row session ids the board asks
	// about for source (the vault name). The next RefreshOnce prefetches them in
	// the same batch as the registry, live and store-seen ids, so a board row's
	// lookup is a cache hit instead of one request per session. An empty list
	// clears the source's set.
	SetRowSessionIDs(ctx context.Context, source string, sessionIDs []string)
	// TranscriptMtime returns the cached transcript mtime for the session,
	// probing at most once per session per refresh window. It returns nil for a
	// missing or blank session id, for a transcript that cannot be found, and
	// when no probe is configured (no transcript signal).
	TranscriptMtime(ctx context.Context, sessionID string) *libtime.DateTime
	// SessionEvidence returns the wrapper's typed resume evidence for the
	// session, served from the cache while the cached verdict is still inside
	// the current refresh window and probed lazily otherwise. The bool is false
	// when no evidence is available (an older wrapper, a failed read, or no
	// evidence batch configured): the classifier then keeps its probe-only
	// rules.
	SessionEvidence(ctx context.Context, sessionID string) (session.Evidence, bool)
	// Generation advances by one on every successful refresh and on every
	// SyncRegistry; it is how a consumer detects that a new session snapshot is
	// available.
	Generation() uint64
	// RefreshOnce performs one refresh. An unreadable source keeps the previous
	// values; the method carries an error for interface compatibility and
	// currently always returns nil.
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
	// LiveIDs reports the live session ids from claude-wrapper. One read runs
	// per refresh; an unknown answer keeps the previous ids.
	LiveIDs session.LiveIDs
	// Probe returns a session transcript's mtime. A nil probe means "no
	// transcript signal": TranscriptMtime then answers nil, and the classifier
	// reads the session as indeterminate rather than quiet. It stays the lazy
	// per-session fallback for an id the batch prefetch did not cover.
	Probe activity.TranscriptMtimeGetter
	// Batch answers many sessions' activity in one request, filling the window's
	// transcript cache on each refresh so a lookup is a cache hit instead of one
	// HTTP call per session. A nil Batch means "no prefetch": every lookup falls
	// back to Probe.
	Batch activity.BatchGetter
	// EvidenceBatch answers many sessions' resume evidence in one request,
	// filling the window's evidence cache on each refresh. A nil EvidenceBatch
	// means "no evidence": SessionEvidence answers false and the classifier
	// keeps its probe-only rules.
	EvidenceBatch activity.EvidenceBatchGetter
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
		seenLocalIDs:      map[string]struct{}{},
		seenLocations:     map[string]string{},
		liveKnown:         true,
		resumeIDs:         []string{},
		rowSessionIDs:     map[string][]string{},
		transcripts:       map[transcriptKey]transcriptEntry{},
		evidence:          map[string]evidenceEntry{},
	}
}

// evidenceEntry is one cached resume-evidence verdict with the instant it was
// probed, so a verdict is discarded once a later refresh has been published.
type evidenceEntry struct {
	probedAt libtime.DateTime
	value    *session.Evidence
}

// transcriptKey identifies one cached transcript verdict: the session id.
type transcriptKey struct {
	sessionID string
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
	seenLocalIDs      map[string]struct{}
	seenLocations     map[string]string
	// rowSessionIDs holds the board's deduplicated row session ids per source
	// (the vault name), so the refresh prefetches what the board asks about
	// instead of only what the registry, live set and store have seen.
	rowSessionIDs map[string][]string
	refreshedAt   *libtime.DateTime
	generation    uint64
	transcripts   map[transcriptKey]transcriptEntry
	evidence      map[string]evidenceEntry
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

// SeenLocalSessionIDs returns a copy of the store-seen ids that carried location
// `local` in the last refresh. The result is never nil and never aliases the
// internal slice.
func (s *snapshot) SeenLocalSessionIDs(_ context.Context) map[string]struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads++
	local := make(map[string]struct{}, len(s.seenLocalIDs))
	for id := range s.seenLocalIDs {
		local[id] = struct{}{}
	}
	return local
}

// SeenLocations returns a copy of every store-seen id mapped to the location
// its row carried ("local", "pod", or empty when absent). The result is never
// nil and never aliases the internal map.
func (s *snapshot) SeenLocations(_ context.Context) map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads++
	out := make(map[string]string, len(s.seenLocations))
	for id, location := range s.seenLocations {
		out[id] = location
	}
	return out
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

// SetRowSessionIDs replaces the board's row session ids for source. The ids
// are deduplicated and sorted here so the prefetch set is stable across calls.
// An empty list clears the source's set.
func (s *snapshot) SetRowSessionIDs(
	_ context.Context,
	source string,
	sessionIDs []string,
) {
	ids := dedupeSortedIDs(sessionIDs)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(ids) == 0 {
		delete(s.rowSessionIDs, source)
		return
	}
	s.rowSessionIDs[source] = ids
}

// dedupeSortedIDs drops empty and duplicate ids and returns them sorted.
func dedupeSortedIDs(ids []string) []string {
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	sort.Strings(out)
	return out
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
	sessionID string,
) *libtime.DateTime {
	if sessionID == "" {
		return nil
	}

	key := transcriptKey{sessionID: sessionID}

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
		value = probe(ctx, sessionID)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.transcripts[key] = transcriptEntry{probedAt: s.params.Clock.Now(), mtime: value}
	return value
}

// SessionEvidence returns the wrapper's typed resume evidence for the session,
// served from the cache while the cached verdict is still inside the current
// refresh window and probed lazily (one single-id batch request) otherwise.
//
// A negative result is cached too, so an id with no evidence is probed once
// per window, not once per call. A nil EvidenceBatch answers false without a
// request. The mutex is never held across the probe.
func (s *snapshot) SessionEvidence(
	ctx context.Context,
	sessionID string,
) (session.Evidence, bool) {
	if sessionID == "" {
		return session.Evidence{}, false
	}

	s.mu.Lock()
	s.reads++
	if entry, ok := s.evidence[sessionID]; ok &&
		s.refreshedAt != nil && !entry.probedAt.Before(*s.refreshedAt) {
		value := entry.value
		s.mu.Unlock()
		if value == nil {
			return session.Evidence{}, false
		}
		return *value, true
	}
	s.mu.Unlock()

	var value *session.Evidence
	if batch := s.params.EvidenceBatch; batch != nil {
		values := batch(ctx, []string{sessionID})
		if raw, ok := values[sessionID]; ok {
			converted := evidenceFromWrapper(raw)
			value = &converted
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.evidence[sessionID] = evidenceEntry{probedAt: s.params.Clock.Now(), value: value}
	if value == nil {
		return session.Evidence{}, false
	}
	return *value, true
}

// evidenceFromWrapper converts the wrapper's wire evidence into the
// classifier's form, parsing the transcript mtime when present.
func evidenceFromWrapper(raw wrapperapi.ResumeEvidence) session.Evidence {
	evidence := session.Evidence{
		TranscriptStatus: session.TranscriptStatus(raw.Transcript.Status),
		LocalProcess:     session.LocalProcessState(raw.LocalProcess),
		Origin:           session.Origin(raw.Origin),
	}
	if raw.Transcript.Mtime != nil {
		if parsed, err := time.Parse(time.RFC3339, *raw.Transcript.Mtime); err == nil {
			evidence.TranscriptMtime = libtime.DateTime(parsed.UTC()).Ptr()
		}
	}
	return evidence
}

// RefreshOnce reads the live ids from claude-wrapper and the attention store
// and swaps both in atomically, advancing Generation. A live-id read that could
// not reach the wrapper keeps the previous ids — "cannot tell" must not be
// served as "nothing is live". A store read that could not reach the store
// keeps the previous live and seen ids and marks them unknown.
func (s *snapshot) RefreshOnce(ctx context.Context) error {
	resumeIDs, liveIDsKnown := s.params.LiveIDs.LiveSessionIDs(ctx)
	registryListing, liveKnown := s.params.Registry(ctx)

	s.mu.Lock()
	s.applyRegistryLocked(registryListing, liveKnown)
	if liveIDsKnown {
		s.resumeIDs = append([]string{}, resumeIDs...)
	}
	prefetchIDs := s.prefetchIDsLocked()
	evidenceIDs := s.evidencePrefetchIDsLocked()
	// The window's start is stamped BEFORE the batch is fetched and published
	// only AFTER it lands. Publishing refreshedAt first invalidated every cache
	// entry while the batch was in flight, so each concurrent lookup fell
	// through to its own single-id request — one per session per refresh.
	windowStart := s.params.Clock.Now()
	s.mu.Unlock()

	// Outside the lock: the batch is I/O, and the snapshot's own rule is that
	// the mutex is never held across a probe.
	values := s.prefetchValues(ctx, prefetchIDs)
	evidenceValues := s.prefetchEvidence(ctx, evidenceIDs)

	s.mu.Lock()
	s.publishPrefetchLocked(windowStart, prefetchIDs, values)
	s.publishEvidenceLocked(windowStart, evidenceIDs, evidenceValues)
	s.refreshedAt = windowStart.Ptr()
	s.generation++
	s.readsAtRefresh = s.reads
	s.mu.Unlock()
	return nil
}

// prefetchIDsLocked returns the deduplicated union of the ids the snapshot
// already knows — registry, live and store-seen — and the board's own row
// session ids, sorted. These are the sessions a board row is most likely to ask
// about, so one batched read covers them instead of one request per session.
// The caller must hold the mutex.
func (s *snapshot) prefetchIDsLocked() []string {
	seen := make(map[string]struct{}, len(s.registryIDs)+len(s.resumeIDs)+len(s.seenSessionIDs))
	ids := make([]string, 0, len(seen))
	add := func(id string) {
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for _, id := range s.registryIDs {
		add(id)
	}
	for _, id := range s.resumeIDs {
		add(id)
	}
	for _, id := range s.seenSessionIDs {
		add(id)
	}
	for _, rowIDs := range s.rowSessionIDs {
		for _, id := range rowIDs {
			add(id)
		}
	}
	sort.Strings(ids)
	return ids
}

// evidencePrefetchIDsLocked returns the ids the evidence prefetch asks about:
// the registry and resume ids plus the board's own row ids, never the
// store-seen ids. The wrapper answers resume evidence per id with a ledger
// lookup and a transcript search, so a batch over every seen id takes seconds
// and exceeds the wrapper client's request timeout; a timeout would also cache
// a negative verdict for every id in the batch. The board's rows are what a
// card renders, and any other id keeps the lazy SessionEvidence path.
// The caller must hold the mutex.
func (s *snapshot) evidencePrefetchIDsLocked() []string {
	seen := make(map[string]struct{}, len(s.registryIDs)+len(s.resumeIDs))
	ids := make([]string, 0, len(s.registryIDs)+len(s.resumeIDs))
	add := func(id string) {
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for _, id := range s.registryIDs {
		add(id)
	}
	for _, id := range s.resumeIDs {
		add(id)
	}
	for _, rowIDs := range s.rowSessionIDs {
		for _, id := range rowIDs {
			add(id)
		}
	}
	sort.Strings(ids)
	return ids
}

// prefetchValues performs the one batched activity read for a refresh.
//
// An empty answer for a non-empty id list is cached as "no activity for this
// window": either the wrapper is down or it knows none of these sessions, and
// caching it is what stops N lazy requests following a failure. A nil Batch or
// an empty id list answers nil, leaving the cache untouched and the lazy Probe
// path in charge.
func (s *snapshot) prefetchValues(
	ctx context.Context,
	ids []string,
) map[string]*libtime.DateTime {
	if s.params.Batch == nil || len(ids) == 0 {
		return nil
	}
	values := s.params.Batch(ctx, ids)
	if len(values) == 0 {
		values = map[string]*libtime.DateTime{}
	}
	return values
}

// publishPrefetchLocked fills the window's transcript cache from one batched
// read, stamped with the window's start so every lookup in the window is a
// cache hit instead of one HTTP request per session. A nil values map (no Batch
// or no ids) leaves the cache untouched. The caller must hold the mutex.
func (s *snapshot) publishPrefetchLocked(
	at libtime.DateTime,
	ids []string,
	values map[string]*libtime.DateTime,
) {
	if values == nil {
		return
	}
	for _, id := range ids {
		s.transcripts[transcriptKey{sessionID: id}] = transcriptEntry{
			probedAt: at,
			mtime:    values[id],
		}
	}
}

// prefetchEvidence performs the one batched resume-evidence read for a refresh.
// A nil EvidenceBatch or an empty id list answers nil, leaving the cache
// untouched and the lazy SessionEvidence path in charge.
func (s *snapshot) prefetchEvidence(
	ctx context.Context,
	ids []string,
) map[string]wrapperapi.ResumeEvidence {
	if s.params.EvidenceBatch == nil || len(ids) == 0 {
		return nil
	}
	// A failed batch (wrapper timeout or outage) answers nil and leaves the
	// cache untouched: caching it would stamp a negative verdict on every id in
	// the window, so the per-id lazy path could not recover when the wrapper is
	// healthy again. Only a real answer — even an empty one — is cached.
	return s.params.EvidenceBatch(ctx, ids)
}

// publishEvidenceLocked fills the window's evidence cache from one batched
// read, stamped with the window's start so every lookup in the window is a
// cache hit. An id the wrapper answered without evidence is cached as a
// negative verdict for the window. A nil values map (no EvidenceBatch or no
// ids) leaves the cache untouched. The caller must hold the mutex.
func (s *snapshot) publishEvidenceLocked(
	at libtime.DateTime,
	ids []string,
	values map[string]wrapperapi.ResumeEvidence,
) {
	if values == nil {
		return
	}
	// Prune entries from earlier windows that are not part of this refresh, so
	// the cache tracks the board's current ids instead of growing forever.
	current := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		current[id] = struct{}{}
	}
	for id, entry := range s.evidence {
		if entry.probedAt.Before(at) {
			if _, ok := current[id]; !ok {
				delete(s.evidence, id)
			}
		}
	}
	for _, id := range ids {
		entry := evidenceEntry{probedAt: at}
		if raw, ok := values[id]; ok {
			converted := evidenceFromWrapper(raw)
			entry.value = &converted
		}
		s.evidence[id] = entry
	}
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

// localSeenIDs returns the store-seen ids whose row carried location `local`,
// sorted so two reads of the same store answer compare equal.
func localSeenIDs(locations map[string]string) map[string]struct{} {
	ids := make(map[string]struct{}, len(locations))
	for id, location := range locations {
		if id == "" || location != "local" {
			continue
		}
		ids[id] = struct{}{}
	}
	return ids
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
		s.seenLocalIDs = localSeenIDs(registryListing.SeenLocations)
		s.seenLocations = make(map[string]string, len(registryListing.SeenLocations))
		for id, location := range registryListing.SeenLocations {
			s.seenLocations[id] = location
		}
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
