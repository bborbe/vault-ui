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
	location      *string
	jumpPane      *string
	jira          *string
	mode          *string
	role          *string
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
// publication, and the input the held bodies are gated on.
type taskSnapshotEntry struct {
	rows              []taskSnapshotRow
	hasSnapshot       bool
	pageRevision      uint64
	sessionGeneration uint64
	signal            uint64
	inflight          *taskSnapshotBuild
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
				b := s.newBuildLocked(false, pageMoved, sessionMoved, revision, generation)
				e.inflight = b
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
		b := s.newBuildLocked(true, pageMoved, sessionMoved, revision, generation)
		e.inflight = b
		s.mu.Unlock()
		return s.runBuild(ctx, key, vault, b)
	}
}

// newBuildLocked creates the build for a key that has just been found dirty. The
// caller must hold the mutex.
func (s *taskSnapshotStore) newBuildLocked(
	cold, pageMoved, sessionMoved bool,
	revision, generation uint64,
) *taskSnapshotBuild {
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

	var rows []taskSnapshotRow
	var buildErr error
	switch {
	case b.refreshOnly:
		recordRebuild(rebuildKindRefresh)
		// The held rows are read under the mutex and never mutated: Refresh
		// returns a new slice and copies each row before touching a field, so
		// the slice a concurrent reader is holding stays intact.
		s.mu.Lock()
		held := s.entryLocked(key).rows
		s.mu.Unlock()
		rows, buildErr = s.refresh(buildCtx, vault, held)
	default:
		recordRebuild(rebuildKindFull)
		if b.fullReason != "" {
			recordFullRebuild(b.fullReason)
		}
		rows, buildErr = s.build(buildCtx, vault)
	}

	s.mu.Lock()
	e := s.entryLocked(key)
	e.inflight = nil
	if buildErr != nil {
		b.err = buildErr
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
	close(b.done)
	s.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, errors.Wrap(ctx, err, "task snapshot build")
	}
	return rows, nil
}

// WaitForBuilds blocks until no key has a build in flight. A build is
// registered on its entry before List returns, so a caller that has just
// triggered a background rebuild can await it here. It is a test seam: the read
// path never waits on a warm key's rebuild, so a spec that asserts on the rows a
// rebuild publishes has to await it explicitly.
func (s *taskSnapshotStore) WaitForBuilds() {
	for {
		s.mu.Lock()
		pending := make([]<-chan struct{}, 0, len(s.entries))
		for _, e := range s.entries {
			if e.inflight != nil {
				pending = append(pending, e.inflight.done)
			}
		}
		s.mu.Unlock()
		if len(pending) == 0 {
			return
		}
		for _, done := range pending {
			<-done
		}
	}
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
