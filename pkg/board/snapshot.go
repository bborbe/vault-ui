// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board

import (
	"context"
	"reflect"
	"sync"
	"time"

	"github.com/bborbe/errors"
	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/pkg/domain"
	"github.com/bborbe/vault-cli/pkg/ops"
	"github.com/golang/glog"

	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// snapshotBuildTimeout bounds one build so a hung vault read cannot hold the
// key's readers past it. It mirrors the page-index rebuild timeout.
const snapshotBuildTimeout = 2 * time.Minute

// maxSnapshotFollowUps bounds the consecutive rebuilds one key may chain without
// a reader asking for one. A build that finishes behind the current revision
// schedules its own follow-up, so a write that lands while it runs is never
// stranded; the bound keeps a key that is invalidated on every rebuild from
// rebuilding forever. At the bound the key is left dirty, and the next read (or
// the wake-up of an earlier publish) starts a fresh chain.
const maxSnapshotFollowUps = 4

// taskSnapshotRow is one precomputed task row: the vault-cli list item plus
// every derived field that needs I/O. Fields that depend on the request's
// `now` (upcoming, recently_completed, the recently-completed phase override)
// are NOT precomputed; the read path applies them.
type taskSnapshotRow struct {
	item          ops.TaskListItem
	vault         Vault
	blockers      []string
	blocked       bool
	started       *string
	sessionState  *string
	sessionReason *string
	location      *string
	jumpPane      *string
	sessionType   *string
	jira          *string
	mode          *string
	role          *string
	running       bool
	runningSet    bool
	activityDate  *libtime.DateTime
	openQuestions []domain.OpenQuestion
}

// IndexRevisions is the board's freshness seam for the task-list store: the
// per-vault page revision. The vault-api Source satisfies it — its page
// revision for a vault advances when any page-derived field of that vault's
// tasks, goals or topics changes. It is keyed by the vault-api vault name, the
// same name Source.Tasks takes, so the store asks for the vault it is about to
// build rather than a path-derived key.
type IndexRevisions interface {
	Revision(vaultName string) uint64
}

// sessionGenerationSource reports a value that advances when a new session
// snapshot is available. sessionsnapshot.Snapshot satisfies it.
type sessionGenerationSource interface {
	Generation() uint64
}

// generationSource reports the session generation for one vault. The store
// compares it per key.
//
// Only part of that value is genuinely per vault. The vault-api source's session
// revision is per vault, so a session-only source change in one vault refreshes
// that vault's rows and leaves the others' alone. The session snapshot's own
// generation is global — one snapshot serves every vault — so its refresh moves
// every vault's value and refreshes every selected vault. That is the snapshot's
// real granularity; the interface's vault argument does not make it per vault.
type generationSource interface {
	Generation(vaultName string) uint64
}

// taskGenerations is the store's session generation: the session snapshot's
// refresh count combined with the vault-api source's per-vault session
// revision. Both counters only ever advance, so their sum advances whenever
// either does, which is all the store's equality check needs. A nil source
// leaves the session snapshot's generation alone (tests); a nil sessions
// leaves the source's revision alone.
//
// The sum is per vault only through the source's half. The session snapshot's
// refresh count is one number for every vault, so a snapshot refresh moves every
// vault's generation and refreshes every selected vault; only a session-only
// source change is confined to the vault it happened in.
type taskGenerations struct {
	sessions sessionGenerationSource
	source   *vaultapi.Source
}

// Generation implements generationSource.
func (g taskGenerations) Generation(vaultName string) uint64 {
	var total uint64
	if g.sessions != nil {
		total += g.sessions.Generation()
	}
	if g.source != nil {
		total += g.source.SessionRevision(vaultName)
	}
	return total
}

// taskSnapshotBuildFunc builds one key's rows from scratch. It runs off the
// store mutex and under its own bounded context.
type taskSnapshotBuildFunc func(ctx context.Context, vault Vault) ([]taskSnapshotRow, error)

// taskSnapshotRefreshFunc re-derives the fields that depend on the session
// snapshot, against rows that were already built. It runs off the store mutex
// and under its own bounded context, like Build.
//
// A session-snapshot move changes only the session-derived fields, so
// re-deriving those is enough: the vault list, the blockers and the Open
// Questions sections are page-derived and are unchanged by a session refresh.
// Rebuilding them anyway is what made a session move as expensive as a page
// move — the classified session state and the activity date are the whole of
// what actually moved.
type taskSnapshotRefreshFunc func(
	ctx context.Context,
	vault Vault,
	rows []taskSnapshotRow,
) ([]taskSnapshotRow, error)

// taskSnapshotParams carries the store's injectable dependencies.
type taskSnapshotParams struct {
	Build taskSnapshotBuildFunc
	// Refresh re-derives only the session-derived fields of rows already built.
	// A nil value means every invalidation takes the full build path, which is
	// correct but pays the page-derived work again on a session move.
	Refresh     taskSnapshotRefreshFunc
	Revisions   IndexRevisions
	Generations generationSource
	// OnPublish is called after a build publishes rows that advance the store's
	// content signal — the rows differ from the ones the key last published. A
	// warm read starts its rebuild behind the reader, so without this callback
	// nothing would tell an open client that the rebuild published: the next
	// vault-api poll finds the same hash and broadcasts nothing, and the board
	// stays on the pre-rebuild rows until an unrelated event. A nil value means
	// no notification (tests, or a caller with no stream).
	OnPublish func()
	// Timeout bounds one build; a non-positive value falls back to
	// snapshotBuildTimeout. It is an internal test seam, not a config knob.
	Timeout time.Duration
}

// taskSnapshotStore holds one published, precomputed row list per page-index
// key. A published list is never mutated: a rebuild assigns a brand-new slice,
// so a reader sees either the whole previous list or the whole new one.
type taskSnapshotStore struct {
	mu          sync.Mutex
	entries     map[vaultapi.SnapshotKey]*taskSnapshotEntry
	build       taskSnapshotBuildFunc
	refresh     taskSnapshotRefreshFunc
	revisions   IndexRevisions
	generations generationSource
	onPublish   func()
	timeout     time.Duration
	// signalSeq counts content-changing publications across every key. It is
	// advanced under the mutex on the success path only, and only when the
	// publication's rows differ from the rows the key last published, so it
	// counts content changes rather than rebuilds.
	signalSeq uint64
}

// taskSnapshotEntry is the per-key state. pageRevision and sessionGeneration
// are the inputs the published rows were built from; the entry is dirty while
// either has moved since. signal is the key's published-rows signal: the value
// of the store's content-gated counter at the key's last content-changing
// publication, and the input the held bodies are gated on. followUps counts the
// consecutive rebuilds the key started for itself, without a reader asking, so a
// build that keeps finding itself invalidated stays bounded.
type taskSnapshotEntry struct {
	rows              []taskSnapshotRow
	hasSnapshot       bool
	pageRevision      uint64
	sessionGeneration uint64
	signal            uint64
	inflight          *taskSnapshotBuild
	followUps         int
}

// taskSnapshotBuild is one in-flight build. Its result fields are written under
// the store mutex before done is closed, so a waiter that returns from done
// observes them.
type taskSnapshotBuild struct {
	startRevision   uint64
	startGeneration uint64
	// refreshOnly records that only the session generation moved, so the held
	// rows can be re-derived instead of rebuilt from the vault.
	refreshOnly bool
	// fullReason is the cause to attribute when this build ends up a full build.
	// It is empty for a build whose cause has no enum value, which is the
	// session-only move with the refresh seam unwired (a test-only
	// configuration: board.New always wires Refresh).
	fullReason string
	done       chan struct{}
	rows       []taskSnapshotRow
	err        error
}

// newTaskSnapshotStore creates an empty store. It starts empty and builds on
// demand; nothing is persisted across a restart.
func newTaskSnapshotStore(params taskSnapshotParams) *taskSnapshotStore {
	timeout := params.Timeout
	if timeout <= 0 {
		timeout = snapshotBuildTimeout
	}
	return &taskSnapshotStore{
		entries:     map[vaultapi.SnapshotKey]*taskSnapshotEntry{},
		build:       params.Build,
		refresh:     params.Refresh,
		revisions:   params.Revisions,
		generations: params.Generations,
		onPublish:   params.OnPublish,
		timeout:     timeout,
	}
}

// List returns the key's published rows.
//
// A page revision move rebuilds them from the vault. A session-generation move
// re-derives only the session-dependent fields against the rows already held,
// because those are the whole of what a session snapshot can change: the vault
// list, the blockers and the Open Questions sections are page-derived and do not
// move with it. A session-only change in the vault-api source is per vault, so
// it refreshes that vault's rows and leaves every other vault's alone; the
// session snapshot's own refresh is global, so it refreshes every selected
// vault. A move of both at once rebuilds in full, so neither the page-derived
// nor the session-derived fields are published from before their move.
//
// A warm key never waits on its rebuild. Once the key has published rows, a read
// that finds it dirty serves those rows and starts the rebuild behind the
// caller, so a request never pays the seconds a rebuild costs; the rows a warm
// read serves are at most one rebuild stale. A caller that arrives while a
// rebuild is already in flight is served the same held rows and starts nothing,
// so a key never runs two builds at once. Only a cold key blocks: it has no rows
// to serve, so its first reader builds synchronously and a concurrent reader
// waits on that same build.
//
// A failed rebuild keeps the rows the key last published and leaves the key
// dirty, so a warm key never reports an error for a rebuild that failed behind
// it; only a cold key reports the build error, because it has nothing to serve.
// The returned slice is shared with every other reader and must be treated as
// read-only.
func (s *taskSnapshotStore) List(ctx context.Context, vault Vault) ([]taskSnapshotRow, error) {
	key := vaultapi.NewSnapshotKey(vault.VaultName, vault.Path, vault.TasksFolder)
	for {
		s.mu.Lock()
		e := s.entryLocked(key)
		revision := s.revisions.Revision(vault.VaultName)
		generation := s.generations.Generation(vault.VaultName)
		pageMoved := !e.hasSnapshot || revision != e.pageRevision
		sessionMoved := !e.hasSnapshot || generation != e.sessionGeneration
		if !pageMoved && !sessionMoved {
			rows := e.rows
			s.mu.Unlock()
			return rows, nil
		}

		// A warm key serves what it holds and rebuilds behind the reader. The
		// published slice is never mutated, so it stays whole for the length of
		// the rebuild, and the reader never pays for one.
		if e.hasSnapshot {
			rows := e.rows
			if e.inflight == nil {
				b := s.startBuildLocked(e, pageMoved, sessionMoved, revision, generation)
				s.mu.Unlock()
				// The caller's context ends with its request, so the build runs on
				// one that carries the caller's values but not its cancellation.
				// runBuild bounds it by the store timeout.
				go s.runBuild(context.WithoutCancel(ctx), key, vault, b)
				return rows, nil
			}
			s.mu.Unlock()
			return rows, nil
		}

		if e.inflight != nil {
			b := e.inflight
			s.mu.Unlock()
			if err := awaitSnapshotBuild(ctx, b); err != nil {
				return nil, err
			}
			if b.err != nil {
				// The failed build kept whatever was published before it; a
				// cold key has nothing to serve and reports the build error.
				s.mu.Lock()
				rows, hasSnapshot := e.rows, e.hasSnapshot
				s.mu.Unlock()
				if hasSnapshot {
					return rows, nil
				}
				return nil, b.err
			}
			// The build may have been invalidated while it ran: re-evaluate.
			continue
		}
		b := s.startBuildLocked(e, pageMoved, sessionMoved, revision, generation)
		s.mu.Unlock()
		return s.runBuild(ctx, key, vault, b)
	}
}

// newBuildLocked creates the build for a key that has just been found dirty. The
// caller must hold the mutex. The cold/warm split is derived from the entry's own
// snapshot state rather than passed in, so it can never disagree with the
// pageMoved/sessionMoved flags computed from the same entry: a key is cold
// exactly while it has published no rows.
func (s *taskSnapshotStore) newBuildLocked(
	e *taskSnapshotEntry,
	pageMoved, sessionMoved bool,
	revision, generation uint64,
) *taskSnapshotBuild {
	cold := !e.hasSnapshot
	// The cheaper kind is chosen top-down and carries the qualifier that keeps it
	// honest. A session-only move is a refresh: it re-derives the session-derived
	// fields and leaves the page-derived ones, which did not move, alone. A page
	// move — alone or together with a session move — rebuilds from the vault in
	// full, so no page-derived field is published from before its move.
	//
	// A cold key has pageMoved and sessionMoved both set, so it never reaches
	// either cheaper kind: e.pageRevision is meaningless until a snapshot has
	// been built.
	refreshOnly := !pageMoved && sessionMoved && s.refresh != nil
	fullReason := ""
	switch {
	case cold:
		fullReason = fullReasonColdKey
	case pageMoved && sessionMoved:
		fullReason = fullReasonBothMoved
	case pageMoved:
		fullReason = fullReasonPatchNotWired
	case sessionMoved:
		// Only the session generation moved and the refresh seam is unwired, so
		// the key rebuilds in full. The spec's cause enum has no label for this
		// (test-only) configuration, so the kind is counted with no cause.
	}
	return &taskSnapshotBuild{
		startRevision:   revision,
		startGeneration: generation,
		refreshOnly:     refreshOnly,
		fullReason:      fullReason,
		done:            make(chan struct{}),
	}
}

// startBuildLocked creates a reader-initiated build and registers it on the key.
// The caller must hold the mutex and launch the returned build. A reader is
// fresh demand for rows, so it restarts the key's follow-up chain.
func (s *taskSnapshotStore) startBuildLocked(
	e *taskSnapshotEntry,
	pageMoved, sessionMoved bool,
	revision, generation uint64,
) *taskSnapshotBuild {
	b := s.newBuildLocked(e, pageMoved, sessionMoved, revision, generation)
	e.inflight = b
	e.followUps = 0
	return b
}

// scheduleFollowUpLocked registers the rebuild for a key whose finished build
// left it behind the current revision or generation. The caller must hold the
// mutex and launch the returned build when it is non-nil.
//
// A build records the revision and generation it started from, so a write that
// lands while it runs is not in the rows it publishes. If those rows are
// identical to the ones the key already published, the content gate fires no
// wake-up, and a client that only refetches on a wake-up never sends the read
// that would trigger the rebuild: the key stays dirty and the board stays stale
// indefinitely. Starting the follow-up here closes that gap without waiting for
// a reader to arrive.
//
// It is bounded three ways: a key never has two builds in flight, the follow-up
// runs on its own goroutine rather than recursing inside the build that started
// it, and a key chains at most maxSnapshotFollowUps rebuilds without a reader
// asking for one. At that bound the key is left dirty for the next read (or the
// wake-up of an earlier publish) to restart the chain.
func (s *taskSnapshotStore) scheduleFollowUpLocked(
	e *taskSnapshotEntry,
	key vaultapi.SnapshotKey,
) *taskSnapshotBuild {
	revision := s.revisions.Revision(key.VaultName)
	generation := s.generations.Generation(key.VaultName)
	pageMoved := revision != e.pageRevision
	sessionMoved := generation != e.sessionGeneration
	if !pageMoved && !sessionMoved {
		return nil
	}
	if e.inflight != nil {
		return nil
	}
	if e.followUps >= maxSnapshotFollowUps {
		glog.Warningf(
			"task-list snapshot for vault %q pages dir %q still stale after %d follow-up rebuilds, leaving it dirty for the next read",
			key.VaultPath,
			key.PagesDir,
			e.followUps,
		)
		return nil
	}
	e.followUps++
	b := s.newBuildLocked(e, pageMoved, sessionMoved, revision, generation)
	e.inflight = b
	return b
}

// awaitSnapshotBuild waits for the build or for the caller to give up.
func awaitSnapshotBuild(ctx context.Context, b *taskSnapshotBuild) error {
	select {
	case <-b.done:
		return nil
	case <-ctx.Done():
		return errors.Wrap(ctx, ctx.Err(), "wait for task snapshot build")
	}
}

// runBuild runs one build and publishes its result. It runs off the store
// mutex — on the caller's goroutine for a cold key, on its own for the rebuild a
// warm read leaves behind — and finishes even when the context it was handed is
// cancelled, so no waiter is left with a build nobody completes.
func (s *taskSnapshotStore) runBuild(
	ctx context.Context,
	key vaultapi.SnapshotKey,
	vault Vault,
	b *taskSnapshotBuild,
) ([]taskSnapshotRow, error) {
	buildCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.timeout)
	defer cancel()

	kind := rebuildKindFull
	if b.refreshOnly {
		kind = rebuildKindRefresh
		recordRebuild(rebuildKindRefresh)
	} else {
		recordRebuild(rebuildKindFull)
		if b.fullReason != "" {
			recordFullRebuild(b.fullReason)
		}
	}
	rows, buildErr := s.runBuildWork(buildCtx, key, vault, b)

	s.mu.Lock()
	e := s.entryLocked(key)
	e.inflight = nil
	if buildErr != nil {
		b.err = buildErr
		recordRebuildFailure(kind)
		glog.Errorf(
			"task-list snapshot rebuild failed for vault %q pages dir %q: %v",
			key.VaultPath,
			key.PagesDir,
			buildErr,
		)
		// The entry stays dirty: the revision and generation recorded at build
		// start are older than the current ones, so the next read retries.
		previous, hasSnapshot := e.rows, e.hasSnapshot
		close(b.done)
		s.mu.Unlock()
		if hasSnapshot {
			return previous, nil
		}
		return nil, errors.Wrapf(ctx, buildErr, "build task snapshot for vault %s", vault.Name)
	}

	changed := !e.hasSnapshot || !rowsEqual(e.rows, rows)
	if changed {
		s.signalSeq++
		e.signal = s.signalSeq
	}
	e.rows = rows
	e.hasSnapshot = true
	e.pageRevision = b.startRevision
	e.sessionGeneration = b.startGeneration
	b.rows = rows
	// A build that finished behind the current revision or generation has been
	// invalidated while it ran: its rows cannot include that write, and if they
	// are identical to the held ones nothing wakes a client to read again.
	// Starting the follow-up here keeps a dirty key from being stranded.
	followUp := s.scheduleFollowUpLocked(e, key)
	s.mu.Unlock()

	// The publication runs before done closes, so a caller that returns from
	// WaitForBuilds has also observed the publish rather than reading the
	// counter from before it.
	s.publish(changed)
	close(b.done)

	if followUp != nil {
		go s.runBuild(context.WithoutCancel(ctx), key, vault, followUp)
	}

	if err := ctx.Err(); err != nil {
		return nil, errors.Wrap(ctx, err, "task snapshot build")
	}
	return rows, nil
}

// publish wakes the clients for a content-changing publication. It runs outside
// the mutex because it fans out to the stream, and only for rows that advanced
// the signal: a rebuild that reproduced the held rows changes nothing a client
// would render, so it must not cause a refetch.
//
// A panic in the callback is recovered. A warm key's build runs on a bare
// goroutine, so an unrecovered panic here would exit the process — the same
// hazard runBuildWork covers for the build itself.
func (s *taskSnapshotStore) publish(changed bool) {
	if !changed || s.onPublish == nil {
		return
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			glog.Errorf("task-list snapshot publish callback panicked: %v", recovered)
		}
	}()
	s.onPublish()
}

// runBuildWork runs the build or refresh function, converting a panic into an
// error. A rebuild on a warm key runs on a background goroutine, where nothing
// else recovers — an unrecovered panic would unwind a bare goroutine and kill
// the process. Recovering here and returning the panic as the build's error
// takes the ordinary failure path: the entry keeps its previous rows, stays
// dirty for the next read to retry, and every waiter sees the error.
func (s *taskSnapshotStore) runBuildWork(
	ctx context.Context,
	key vaultapi.SnapshotKey,
	vault Vault,
	b *taskSnapshotBuild,
) (rows []taskSnapshotRow, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			rows = nil
			err = errors.Errorf(ctx, "panic in task snapshot build: %v", recovered)
		}
	}()
	if b.refreshOnly {
		// The held rows are read under the mutex and never mutated: Refresh
		// returns a new slice and copies each row before touching a field, so
		// the slice a concurrent reader is holding stays intact.
		s.mu.Lock()
		held := s.entryLocked(key).rows
		s.mu.Unlock()
		return s.refresh(ctx, vault, held)
	}
	return s.build(ctx, vault)
}

// WaitForBuilds blocks until no key has a build in flight, or until timeout
// elapses. A non-positive timeout waits with no bound. When the bound elapses it
// returns an error naming the keys still building, so a hung build fails the
// spec that awaited it instead of hanging CI.
//
// It is a test seam: the read path never waits on a warm key's rebuild, so a
// spec that asserts on the rows a rebuild publishes has to await it explicitly.
// A build is registered on its entry before List returns, so a caller that has
// just triggered a background rebuild can await it here.
func (s *taskSnapshotStore) WaitForBuilds(timeout time.Duration) error {
	var deadline time.Time
	if timeout > 0 {
		deadline = time.Now().Add(timeout)
	}
	for {
		s.mu.Lock()
		pending := make([]<-chan struct{}, 0, len(s.entries))
		keys := make([]vaultapi.SnapshotKey, 0, len(s.entries))
		for key, e := range s.entries {
			if e.inflight != nil {
				pending = append(pending, e.inflight.done)
				keys = append(keys, key)
			}
		}
		s.mu.Unlock()
		if len(pending) == 0 {
			return nil
		}
		for i, done := range pending {
			if deadline.IsZero() {
				<-done
				continue
			}
			remaining := time.Until(deadline)
			if remaining <= 0 {
				return snapshotWaitTimeoutError(timeout, keys[i])
			}
			timer := time.NewTimer(remaining)
			select {
			case <-done:
				timer.Stop()
			case <-timer.C:
				return snapshotWaitTimeoutError(timeout, keys[i])
			}
		}
	}
}

// snapshotWaitTimeoutError reports a build that outlived the wait's bound. The
// context is a background one because the wait has none of its own: it is a
// test seam, and the error exists only to fail the spec rather than hang it.
func snapshotWaitTimeoutError(timeout time.Duration, key vaultapi.SnapshotKey) error {
	return errors.Errorf(
		context.Background(),
		"task snapshot build still in flight for vault %q pages dir %q after %s",
		key.VaultPath,
		key.PagesDir,
		timeout,
	)
}

// Signal returns the key's published-rows signal: the value of the store's
// content-gated counter at the key's last content-changing publication, or 0
// when the key has never published rows. It is the input a held body is gated
// on for the vaults a query selects.
func (s *taskSnapshotStore) Signal(key vaultapi.SnapshotKey) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.entryLocked(key).signal
}

// rowsEqual reports whether two published row sets are identical in every
// rendered field. The clock-derived fields (upcoming, recently_completed, the
// phase override) are not stored on a row, so they cannot differ here; the
// request path applies them.
func rowsEqual(a, b []taskSnapshotRow) bool {
	return reflect.DeepEqual(a, b)
}

// entryLocked returns the key's entry, creating it when missing. The caller
// must hold the mutex.
func (s *taskSnapshotStore) entryLocked(key vaultapi.SnapshotKey) *taskSnapshotEntry {
	e, ok := s.entries[key]
	if !ok {
		e = &taskSnapshotEntry{}
		s.entries[key] = e
	}
	return e
}
