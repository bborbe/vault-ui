// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package cleanup reproduces the Python vault_ui.cleanup five-minute sweep that
// keeps stale Claude session ids from stranding a card.
//
// Retention invariant for claude_session_id: a valid UUID is never overwritten
// with a different value and never cleared except by the explicit session reset
// or when THIS instance launched it (the launch registry records the launch) and
// claude-wrapper does not know the session at all — a dead local session. A UUID
// is never cleared for an assignee mismatch or an unknown session alone: either
// may describe a session running on a peer machine and must be retained. A
// non-UUID display name may be repaired to its resolved UUID; on the task path
// an unresolvable display name is left on disk untouched (the goal path clears
// it, the one deliberate divergence). An EMPTY claude_session_id may be re-bound
// from the task title when exactly one session runs right now under that title
// AND the wrapper reports that session's working directory as this vault's.
//
// Vault operations are injected through VaultOps, one instance per vault; the
// sweep never reads or writes a vault file itself and never spawns vault-cli.
// Every awaited vault operation is bounded so one stuck helper cannot freeze the
// pass.
package cleanup

import (
	"context"
	"strings"
	"time"

	"github.com/bborbe/errors"
	libtime "github.com/bborbe/time"
	"github.com/golang/glog"

	"github.com/bborbe/vault-ui/pkg/launchregistry"
	"github.com/bborbe/vault-ui/pkg/sessionlock"
	"github.com/bborbe/vault-ui/pkg/sessionresolver"
)

// Frozen values carried from the Python constants. The Go identifiers are
// idiomatic; the values (and only the values) are the contract.
const (
	// DefaultMarkerTTL is the Python _STARTING_MARKER_TTL_SECONDS (45 minutes):
	// how long a claude_session_started marker may sit without a
	// claude_session_id before the sweep treats it as orphaned.
	DefaultMarkerTTL = 45 * time.Minute
	// DefaultOrphanGrace is the Python _ORPHAN_GRACE_SECONDS (120 seconds): a
	// marker younger than this is never reconciled at startup.
	DefaultOrphanGrace = 120 * time.Second
	// DefaultSetFieldTimeout bounds each awaited vault operation
	// (_SET_FIELD_TIMEOUT_SECONDS).
	DefaultSetFieldTimeout = 10 * time.Second
	// DefaultLockAcquireTimeout bounds the wait to ACQUIRE the per-task lock
	// (_LOCK_ACQUIRE_TIMEOUT_SECONDS).
	DefaultLockAcquireTimeout = 10 * time.Second
	// DefaultCleanupInterval is the Python _CLEANUP_INTERVAL_SECONDS (five
	// minutes).
	DefaultCleanupInterval = 5 * time.Minute
)

// Item is the task/goal view the sweep operates on.
type Item struct {
	ID                   string
	Title                string
	Status               string
	Assignee             string
	ClaudeSessionID      string
	ClaudeSessionStarted string
}

// VaultOps is the vault-cli operation surface the sweep needs, one per vault.
// Implementations wrap vault-cli's ops constructors; the sweep never reads or
// writes a vault file itself.
type VaultOps interface {
	ListTasks(ctx context.Context) ([]Item, error)
	ListGoals(ctx context.Context) ([]Item, error)
	ListTopics(ctx context.Context) ([]Item, error)
	ShowTask(ctx context.Context, itemID string) (Item, error)
	ShowTopic(ctx context.Context, itemID string) (Item, error)
	SetTaskField(ctx context.Context, itemID, key, value string) error
	ClearTaskField(ctx context.Context, itemID, key string) error
	SetGoalField(ctx context.Context, itemID, key, value string) error
	ClearGoalField(ctx context.Context, itemID, key string) error
	ClearTopicField(ctx context.Context, itemID, key string) error
	SetTopicField(ctx context.Context, itemID, key, value string) error
}

// VaultOpsFactory builds the ops for one vault.
type VaultOpsFactory func(vault Vault) VaultOps

// PassConfig is one pass's resolved vault set together with the ops factory
// built from that same config.
type PassConfig struct {
	Vaults []Vault
	OpsFor VaultOpsFactory
}

// Vault is the per-vault config the sweep iterates.
type Vault struct {
	Name              string
	Path              string
	TasksFolder       string
	SessionProjectDir string
}

// Session is the wrapper's view of one session the sweep consults: the id and
// the working directory it runs in. A session the wrapper lists at all — live or
// exited — is retained; only an id the wrapper has never seen can be cleared.
type Session struct {
	ID  string
	Cwd string
}

// sessionIndex is one pass's wrapper view, read once and shared by every pass.
// names maps a live session's registered name to its id; byID carries every
// session the wrapper knows, live or exited.
type sessionIndex struct {
	byID       map[string]Session
	known      bool
	names      map[string]string
	namesKnown bool
}

// SweepParams carries every injectable dependency and every frozen value. None
// of the durations is read from a wall clock inside the logic.
type SweepParams struct {
	Vaults []Vault
	OpsFor VaultOpsFactory
	// VaultsFor resolves the vault set and ops factory for one pass. RunLoop
	// reuses one SweepParams for the process lifetime, so a frozen Vaults/OpsFor
	// pair would keep a config edit out of the sweep until a restart. Nil keeps
	// the static pair and exists only for the existing tests in this package;
	// production always sets it.
	VaultsFor      func(ctx context.Context) (PassConfig, error)
	HomeDir        string
	CurrentUser    string
	LaunchRegistry launchregistry.Registry
	SessionLock    sessionlock.Registry
	// LiveNames maps a live session's registered name to its id, and reports
	// whether the read answered. A false second result is "cannot tell": every
	// display name is retained rather than read as unresolvable.
	LiveNames func(ctx context.Context) (map[string]string, bool)
	// Sessions returns the wrapper's session index for one pass, keyed by
	// session id, and whether the wrapper answered. It carries every session the
	// wrapper knows, live or exited. An unanswered read must read as "cannot
	// tell": the sweep then retains every binding it would otherwise clear.
	Sessions func(ctx context.Context) (map[string]Session, bool)
	// Now is a clock, read at each consumer (never a snapshot taken at
	// construction): RunLoop reuses one SweepParams for the process lifetime, so
	// a frozen instant would give every marker written after startup a negative
	// age and the TTL pass would never clear it.
	Now                libtime.CurrentDateTimeGetter
	MarkerTTL          time.Duration
	OrphanGrace        time.Duration
	SetFieldTimeout    time.Duration
	LockAcquireTimeout time.Duration
	CleanupInterval    time.Duration
	// FilesRead reports the running count of page files the list store has read.
	// Run logs the delta between two passes when set; nil disables the line.
	FilesRead func() int64
}

// Sweep is the five-minute cleanup pass.
type Sweep interface {
	// Run executes one cleanup pass and returns the number of session ids/markers
	// cleared. A re-bind is not a clear and does not count.
	Run(ctx context.Context) (int, error)
	// RunLoop runs Run every CleanupInterval until ctx is cancelled (the port of
	// run_cleanup_loop).
	RunLoop(ctx context.Context) error
}

// NewSweep creates a Sweep from the given params.
func NewSweep(params SweepParams) Sweep {
	return &sweep{params: params}
}

type sweep struct {
	params SweepParams
	// lastFilesRead is the FilesRead total at the end of the previous pass, so
	// each pass logs only the reads it caused.
	lastFilesRead int64
	// lastPassConfig is the last config that resolved successfully (or the
	// static seed), reused when a reload fails.
	lastPassConfig PassConfig
	// passConfigSeeded records whether lastPassConfig was seeded from the static
	// Vaults/OpsFor pair. The seed happens on first use so a first-pass reload
	// failure still has a usable config.
	passConfigSeeded bool
	// retainedThisPass counts the items this pass deliberately left alone. The
	// per-item reason is logged at V(2) and the total once per pass: a populated
	// vault retains tens of thousands of items every pass, and one line each
	// dominated the log (~38 000 lines, ~10 MB per pass; 469 MB in 10 h).
	retainedThisPass int
}

// retain counts one item the pass left alone and logs the reason at V(2). Call
// it instead of glog.Infof so a populated vault cannot bury the log.
func (s *sweep) retain(format string, args ...interface{}) {
	s.retainedThisPass++
	glog.V(2).Infof("[Cleanup] Retaining "+format, args...)
}

// resolvePassConfig returns this pass's config. A nil VaultsFor keeps the static
// pair (the package's own tests build SweepParams without it). A failed reload
// logs a warning and reuses the last good pair, seeded from the static pair on
// first use; a successful reload becomes the new last good pair.
func (s *sweep) resolvePassConfig(ctx context.Context) PassConfig {
	if s.params.VaultsFor == nil {
		return PassConfig{Vaults: s.params.Vaults, OpsFor: s.params.OpsFor}
	}
	if !s.passConfigSeeded {
		s.lastPassConfig = PassConfig{Vaults: s.params.Vaults, OpsFor: s.params.OpsFor}
		s.passConfigSeeded = true
	}
	passCfg, err := s.params.VaultsFor(ctx)
	if err != nil {
		glog.Warningf(
			"[Cleanup] vault config reload failed, keeping previous config: %v",
			err,
		)
		return s.lastPassConfig
	}
	s.lastPassConfig = passCfg
	return passCfg
}

// Run executes one cleanup pass across every vault. A vault-level failure is
// caught and logged so it cannot abort the remaining vaults; the returned error
// is non-nil only when ctx is cancelled.
func (s *sweep) Run(ctx context.Context) (int, error) {
	// Resolve the vault set BEFORE the live-name scan and the vault loop: the
	// reload must reach both this pass's vaults and this pass's ops.
	passCfg := s.resolvePassConfig(ctx)

	// The wrapper view, computed ONCE per sweep: the re-bind pass asks it about
	// every unbound task and the clear gate about every bound one.
	index := sessionIndex{byID: map[string]Session{}, names: map[string]string{}}
	if s.params.Sessions != nil {
		index.byID, index.known = s.params.Sessions(ctx)
	}
	if s.params.LiveNames != nil {
		index.names, index.namesKnown = s.params.LiveNames(ctx)
	}

	cleared := 0
	s.retainedThisPass = 0
	for _, vault := range passCfg.Vaults {
		if err := ctx.Err(); err != nil {
			return cleared, errors.Wrap(ctx, err, "cleanup cancelled")
		}
		cleared += s.runVault(ctx, vault, passCfg.OpsFor(vault), index)
	}

	glog.Infof("[Cleanup] registry size=%d", s.params.LaunchRegistry.Size())
	glog.Infof(
		"[Cleanup] Retained %d item(s) this pass (reasons at -v=2)",
		s.retainedThisPass,
	)
	glog.Infof("[Cleanup] Pass complete: cleared %d stale session(s)", cleared)
	if s.params.FilesRead != nil {
		total := s.params.FilesRead()
		glog.Infof("[Cleanup] files read=%d", total-s.lastFilesRead)
		s.lastFilesRead = total
	}
	return cleared, nil
}

// RunLoop runs Run once immediately and then every CleanupInterval until ctx is
// cancelled. The port of run_cleanup_loop.
func (s *sweep) RunLoop(ctx context.Context) error {
	glog.Infof("[Cleanup] Starting cleanup loop")
	for {
		if _, err := s.Run(ctx); err != nil {
			if ctx.Err() != nil {
				glog.Infof("[Cleanup] Cleanup loop cancelled")
				return nil
			}
			glog.Errorf("[Cleanup] Unexpected error in cleanup pass: %v", err)
		}
		timer := time.NewTimer(s.params.CleanupInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			glog.Infof("[Cleanup] Cleanup loop cancelled during sleep")
			return nil
		case <-timer.C:
		}
	}
}

// runVault runs the task pass, the re-bind pass, the task marker passes and the
// goal pass for one vault. A vault-level list failure is caught and logged; the
// goal pass carries its own catch so a goal-list failure never aborts the task
// pass that already completed.
func (s *sweep) runVault(
	ctx context.Context,
	vault Vault,
	ops VaultOps,
	index sessionIndex,
) int {
	tasks, err := s.listTasks(ctx, ops)
	if err != nil {
		glog.Errorf("[Cleanup] Exception processing vault %s: %v", vault.Name, err)
		return 0
	}

	cleared := 0
	cleared += s.clearStaleTaskSessions(ctx, vault, ops, tasks, index)
	// Every branch above operates on tasks that carry a session id, so a task
	// with an EMPTY claude_session_id is invisible to the rest of the sweep.
	s.rebindEmptySessionIDs(ctx, vault, ops, tasks, index)
	cleared += s.runGoalPass(ctx, vault, ops, index)
	cleared += s.runTopicPass(ctx, vault, ops)
	return cleared
}

// clearStaleTaskSessions reproduces the main task pass: for each task with a
// non-empty claude_session_id, repair or retain a display name, or clear a dead
// local session (a launch this instance recorded and a session the wrapper does
// not know).
func (s *sweep) clearStaleTaskSessions(
	ctx context.Context,
	vault Vault,
	ops VaultOps,
	tasks []Item,
	index sessionIndex,
) int {
	cleared := 0
	for _, task := range tasks {
		if ctxDone(ctx) {
			return cleared
		}
		if task.ClaudeSessionID == "" {
			continue
		}
		sessionID := task.ClaudeSessionID

		if strings.ContainsAny(sessionID, `/\`) {
			glog.Warningf(
				"[Cleanup] Skipping task %s in vault %s: session_id contains invalid chars",
				task.ID,
				vault.Name,
			)
			continue
		}

		if !sessionresolver.IsUUID(sessionID) {
			// The task path never falls through to the clear block: a repaired
			// display name is written and an unresolvable one is retained.
			_ = s.repairDisplayName(ctx, vault, ops, task, sessionID, index, false)
			continue
		}

		if !s.shouldClearUUID(vault, task, sessionID, index, false) {
			continue
		}
		if s.clearItemSession(ctx, vault, ops, task, sessionID, false) {
			cleared++
		}
	}
	return cleared
}

// runGoalPass reproduces the goal pass. It carries its own catch so a goal-list
// failure never aborts the task pass.
func (s *sweep) runGoalPass(
	ctx context.Context,
	vault Vault,
	ops VaultOps,
	index sessionIndex,
) int {
	goals, err := s.listGoals(ctx, ops)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "no such file or directory") {
			glog.V(4).Infof(
				"[Cleanup] Skipping goals for vault %s: Goals directory not configured",
				vault.Name,
			)
		} else {
			glog.Errorf("[Cleanup] Exception processing goals for vault %s: %v", vault.Name, err)
		}
		return 0
	}

	cleared := 0
	cleared += s.clearStaleGoalSessions(ctx, vault, ops, goals, index)
	return cleared
}

// runTopicPass clears orphaned and resurrected claude_session_started markers on
// topic pages. It carries its own catch, like the goal pass, so a topic-list
// failure never aborts the passes that already completed.
//
// The topic pass covers the MARKER only. RunTopic clears the marker on every
// exit path, so the way one survives is a crash between the marker write and
// the clear — and a surviving marker is the whole failure mode: the card sits on
// "Starting…" and never offers Start. A topic's stale claude_session_id is not
// swept; the next launch rewrites it and it never strands a card.
//
// The marker is read from the page, never from the status cache: the cache
// indexes Themes/Objectives/Goals/Tasks only, so a topic's marker is never in it.
func (s *sweep) runTopicPass(ctx context.Context, vault Vault, ops VaultOps) int {
	topics, err := s.listTopics(ctx, ops)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "no such file or directory") {
			glog.V(4).Infof(
				"[Cleanup] Skipping topics for vault %s: Topics directory not configured",
				vault.Name,
			)
		} else {
			glog.Errorf("[Cleanup] Exception processing topics for vault %s: %v", vault.Name, err)
		}
		return 0
	}

	cleared := 0
	cleared += s.clearOrphanedTopicMarkers(ctx, vault, ops, topics)
	cleared += s.reclearResurrectedTopicMarkers(ctx, vault, ops)
	return cleared
}

// clearStaleGoalSessions is the goal mirror of clearStaleTaskSessions, with the// one deliberate divergence: a goal's unresolvable display name IS cleared
// (falls through to the clear block).
func (s *sweep) clearStaleGoalSessions(
	ctx context.Context,
	vault Vault,
	ops VaultOps,
	goals []Item,
	index sessionIndex,
) int {
	cleared := 0
	for _, goal := range goals {
		if ctxDone(ctx) {
			return cleared
		}
		if goal.ClaudeSessionID == "" {
			continue
		}
		sessionID := goal.ClaudeSessionID

		if strings.ContainsAny(sessionID, `/\`) {
			glog.Warningf(
				"[Cleanup] Skipping goal %s in vault %s: session_id contains invalid chars",
				goal.ID,
				vault.Name,
			)
			continue
		}

		if !sessionresolver.IsUUID(sessionID) {
			if !s.repairDisplayName(ctx, vault, ops, goal, sessionID, index, true) {
				continue // repaired
			}
			// Unresolvable goal display name: fall through to the clear block.
		} else {
			if !s.shouldClearUUID(vault, goal, sessionID, index, true) {
				continue
			}
		}

		if s.clearItemSession(ctx, vault, ops, goal, sessionID, true) {
			cleared++
		}
	}
	return cleared
}

// repairDisplayName resolves a non-UUID display name and writes the resolved
// UUID with the kind's Set*Field. It returns true when the caller must fall
// through to the clear block: an unresolvable GOAL display name is cleared,
// while an unresolvable TASK display name is retained and never falls through.
func (s *sweep) repairDisplayName(
	ctx context.Context,
	vault Vault,
	ops VaultOps,
	item Item,
	sessionID string,
	index sessionIndex,
	isGoal bool,
) bool {
	if !index.namesKnown {
		// The live-name read did not answer. An outage is not evidence the
		// display name is wrong, so it is retained — the same rule the UUID path
		// applies to an unanswered session read. Clearing here would wipe every
		// goal's display name on a wrapper liveness failure.
		s.retain(
			"unresolved display-name session '%s' from %s %s in vault %s:"+
				" the wrapper did not answer",
			sessionID,
			kindName(isGoal),
			item.ID,
			vault.Name,
		)
		return false
	}
	resolved, ok := sessionresolver.ResolveSessionID(ctx, sessionID, index.names)
	if !ok {
		if isGoal {
			glog.Infof(
				"[Cleanup] Clearing unresolved display-name session '%s' from goal %s in vault %s",
				sessionID,
				item.ID,
				vault.Name,
			)
			return true
		}
		s.retain(
			"unresolved display-name session '%s' from task %s in vault %s",
			sessionID,
			item.ID,
			vault.Name,
		)
		return false
	}

	var err error
	if isGoal {
		err = s.bounded(ctx, func(callCtx context.Context) error {
			return ops.SetGoalField(callCtx, item.ID, "claude_session_id", resolved)
		})
	} else {
		err = s.bounded(ctx, func(callCtx context.Context) error {
			return ops.SetTaskField(callCtx, item.ID, "claude_session_id", resolved)
		})
	}
	if err != nil {
		glog.Warningf(
			"[Cleanup] Failed to set resolved session for %s %s in vault %s: %v",
			kindName(isGoal),
			item.ID,
			vault.Name,
			err,
		)
	} else {
		glog.Infof(
			"[Cleanup] Resolved session '%s' -> '%s' for %s %s in vault %s",
			sessionID,
			resolved,
			kindName(isGoal),
			item.ID,
			vault.Name,
		)
	}
	return false
}

// shouldClearUUID reproduces the shared UUID gate: a foreign assignee is
// retained FIRST, then a session claude-wrapper knows (live or exited) is
// retained, then a launch-registry record (this instance launched it and the
// wrapper has never heard of it) falls through to the clear block, and otherwise
// the session is retained as non-local. An unanswered wrapper read is "cannot
// tell" and retains.
func (s *sweep) shouldClearUUID(vault Vault, item Item, sessionID string, index sessionIndex, isGoal bool) bool {
	if item.Assignee != "" && item.Assignee != s.params.CurrentUser {
		s.retain(
			"foreign-assignee session %s on %s %s: assignee %s, current user %s",
			sessionID,
			kindName(isGoal),
			item.ID,
			item.Assignee,
			s.params.CurrentUser,
		)
		return false
	}
	if _, known := index.byID[sessionID]; known {
		// The wrapper lists the session: a running or resumable session is
		// retained whatever the launch registry says.
		return false
	}
	if !index.known {
		s.retain(
			"non-local session %s on %s %s in vault %s: the wrapper did not answer",
			sessionID,
			kindName(isGoal),
			item.ID,
			vault.Name,
		)
		return false
	}
	if _, known := s.params.LaunchRegistry.State(vault.Name, item.ID); known {
		// This instance launched it and the wrapper has never heard of it: a dead
		// local session — fall through to the clear block.
		return true
	}
	s.retain(
		"non-local session %s on %s %s in vault %s",
		sessionID,
		kindName(isGoal),
		item.ID,
		vault.Name,
	)
	return false
}

// clearItemSession clears claude_session_id and, in lockstep, the started
// marker. It returns whether the session-id clear succeeded (the count that Run
// reports). The marker clear is best-effort: its failure is swallowed exactly as
// the Python path swallows it.
func (s *sweep) clearItemSession(
	ctx context.Context,
	vault Vault,
	ops VaultOps,
	item Item,
	sessionID string,
	isGoal bool,
) bool {
	var clearErr error
	if isGoal {
		clearErr = s.bounded(ctx, func(callCtx context.Context) error {
			return ops.ClearGoalField(callCtx, item.ID, "claude_session_id")
		})
	} else {
		clearErr = s.bounded(ctx, func(callCtx context.Context) error {
			return ops.ClearTaskField(callCtx, item.ID, "claude_session_id")
		})
	}
	if clearErr != nil {
		glog.Errorf(
			"[Cleanup] Failed to clear session for %s %s in vault %s: %v",
			kindName(isGoal),
			item.ID,
			vault.Name,
			clearErr,
		)
		return false
	}

	glog.Infof(
		"[Cleanup] Cleared stale session %s from %s %s in vault %s",
		sessionID,
		kindName(isGoal),
		item.ID,
		vault.Name,
	)

	// The started flag is tied to the session id lifecycle. The task path gates
	// on the item's marker; the goal model has no such field, so the goal path
	// always clears it (clearing an absent frontmatter field is idempotent).
	if isGoal || item.ClaudeSessionStarted != "" {
		if isGoal {
			_ = s.bounded(ctx, func(callCtx context.Context) error {
				return ops.ClearGoalField(callCtx, item.ID, "claude_session_started")
			})
		} else {
			_ = s.bounded(ctx, func(callCtx context.Context) error {
				return ops.ClearTaskField(callCtx, item.ID, "claude_session_started")
			})
		}
	}
	// One restore after the whole block covers both branches: a relaunch that
	// landed while the session-id clear was awaited has already written its own
	// marker, which the block above just removed.
	s.restoreMarkerIfInFlight(ctx, ops, vault.Name, item.ID, kindName(isGoal))
	return true
}

// clearOrphanedTaskMarkers reproduces the task marker TTL pass. The marker comes
// from the StatusCache, NOT from the listed item (the CLI does not emit it).

// clearOrphanedGoalMarkers is the goal mirror of clearOrphanedTaskMarkers. The
// Goal model has no started field, so the cache is the only source.

// clearOrphanedTopicMarkers is the topic marker TTL pass. Unlike the task and
// goal passes it reads the marker from the page, not the StatusCache: the cache
// indexes Themes/Objectives/Goals/Tasks only, so it can never answer for a topic.
//
// It has no transcript gate. The task pass skips an id-bearing item whose
// transcript is gone because the main sweep already cleared that pair; topics
// have no session-id sweep, so a marker past its TTL is always an orphan.
func (s *sweep) clearOrphanedTopicMarkers(
	ctx context.Context,
	vault Vault,
	ops VaultOps,
	topics []Item,
) int {
	cleared := 0
	for _, topic := range topics {
		if ctxDone(ctx) {
			return cleared
		}
		// A launch the registry knows about is never cleared by this TTL loop: an
		// IN_FLIGHT record means the turn is still running (never clear, regardless
		// of age), and a FINISHED record is handled by the re-clear pass below.
		if _, known := s.params.LaunchRegistry.State(vault.Name, topic.ID); known {
			continue
		}
		marker, err := s.topicMarker(ctx, ops, topic.ID)
		if err != nil {
			glog.Warningf(
				"[Cleanup] Failed to read Starting marker on topic %s in vault %s: %v",
				topic.ID,
				vault.Name,
				err,
			)
			continue
		}
		if marker == "" || s.markerIsYoung(marker, s.params.MarkerTTL) {
			continue
		}
		if err := s.bounded(ctx, func(callCtx context.Context) error {
			return ops.ClearTopicField(callCtx, topic.ID, "claude_session_started")
		}); err != nil {
			glog.Errorf(
				"[Cleanup] Failed to clear orphaned Starting marker on topic %s in vault %s: %v",
				topic.ID,
				vault.Name,
				err,
			)
			continue
		}
		glog.Infof(
			"[Cleanup] Cleared orphaned Starting marker from topic %s in vault %s",
			topic.ID,
			vault.Name,
		)
		s.restoreMarkerIfInFlight(ctx, ops, vault.Name, topic.ID, "topic")
		cleared++
	}
	return cleared
}

// reclearResurrectedTaskMarkers clears a finished launch's resurrected marker
// from disk. Fires at most once per finished record: the record is evicted once
// the clear succeeds or the marker is already gone, and a failed clear is logged
// (not swallowed) so the next pass retries.

// reclearResurrectedGoalMarkers is the goal mirror of
// reclearResurrectedTaskMarkers.

// reclearResurrectedTopicMarkers is the topic mirror of
// reclearResurrectedTaskMarkers. Presence is read from the page for the same
// reason clearOrphanedTopicMarkers does: the status cache never indexes topics.
func (s *sweep) reclearResurrectedTopicMarkers(
	ctx context.Context, vault Vault, ops VaultOps,
) int {
	cleared := 0
	for _, record := range s.params.LaunchRegistry.Finished(vault.Name) {
		if ctxDone(ctx) {
			return cleared
		}
		if record.Kind != "topic" {
			continue
		}
		marker, err := s.topicMarker(ctx, ops, record.ItemID)
		if err != nil {
			glog.Warningf(
				"[Cleanup] Failed to read Starting marker on topic %s in vault %s: %v",
				record.ItemID,
				vault.Name,
				err,
			)
			continue
		}
		if marker == "" {
			s.params.LaunchRegistry.Evict(vault.Name, record.ItemID)
			continue
		}
		if err := s.bounded(ctx, func(callCtx context.Context) error {
			return ops.ClearTopicField(callCtx, record.ItemID, "claude_session_started")
		}); err != nil {
			glog.Warningf(
				"[Cleanup] Failed to clear resurrected Starting marker on topic %s in vault %s: %v",
				record.ItemID,
				vault.Name,
				err,
			)
			continue // record retained -> retried on the next pass
		}
		glog.Infof(
			"[Cleanup] Cleared resurrected Starting marker from topic %s in vault %s",
			record.ItemID,
			vault.Name,
		)
		cleared++
		s.restoreMarkerIfInFlight(ctx, ops, vault.Name, record.ItemID, "topic")
		s.params.LaunchRegistry.EvictIfFinished(vault.Name, record.ItemID)
	}
	return cleared
}

// topicMarker reads a topic's claude_session_started from its page.
func (s *sweep) topicMarker(
	ctx context.Context, ops VaultOps, itemID string,
) (string, error) {
	var item Item
	err := s.bounded(ctx, func(callCtx context.Context) error {
		var showErr error
		item, showErr = ops.ShowTopic(callCtx, itemID)
		return showErr
	})
	if err != nil {
		return "", err
	}
	return item.ClaudeSessionStarted, nil
}

// markerPresent reports whether the status cache holds a non-empty marker.

// markerIsYoung reports whether a marker's age is below ttl. An unparseable
// marker (legacy "true") has an unknown age and is treated as expired, so it is
// never young.
func (s *sweep) markerIsYoung(marker string, ttl time.Duration) bool {
	age, ok := markerAgeSeconds(marker, s.params.Now.Now())
	if !ok {
		return false
	}
	return age < ttl.Seconds()
}

// restoreMarkerIfInFlight writes the claude_session_started marker back when a
// launch began while a clear was awaited, and reports whether it did.
//
// The sweep decides what to clear from a snapshot taken BEFORE it awaits a vault
// operation that edits the same file. During that await a relaunch for the same
// (vault, item) records itself in the launch registry and writes a fresh marker;
// the already-running clear then removes it, so the registry says the turn is
// running while the file says nothing is. Restoring closes that window: the file
// agrees with the registry again and the card never offers Start for a launch in
// flight.
//
// Restore fires ONLY for an InFlight record — the relaunch case. Every other
// case, including a known Finished record, returns false without writing: at the
// two re-clear passes a Finished record is the normal pre-clear state, and
// restoring there would undo the clear the pass just performed. Note that
// clearItemSession gates on "any known record", so the helper also restores
// there when the launch was already in flight before the await — a launch really
// is running, so its marker belongs on disk.
//
// A failed restore is logged and returns false: it must not abort the pass.
func (s *sweep) restoreMarkerIfInFlight(
	ctx context.Context,
	ops VaultOps,
	vaultName, itemID, kind string,
) bool {
	state, known := s.params.LaunchRegistry.State(vaultName, itemID)
	if !known || state != launchregistry.InFlight {
		return false
	}

	// The instant the launch path writes (pkg/mutations sessionStartedMarker),
	// from the injected clock rather than the wall clock.
	value := s.params.Now.Now().UTC().Format(time.RFC3339Nano)

	var err error
	switch kind {
	case "goal":
		err = s.bounded(ctx, func(callCtx context.Context) error {
			return ops.SetGoalField(callCtx, itemID, "claude_session_started", value)
		})
	case "topic":
		err = s.bounded(ctx, func(callCtx context.Context) error {
			return ops.SetTopicField(callCtx, itemID, "claude_session_started", value)
		})
	default:
		err = s.bounded(ctx, func(callCtx context.Context) error {
			return ops.SetTaskField(callCtx, itemID, "claude_session_started", value)
		})
	}
	if err != nil {
		glog.Warningf(
			"[Cleanup] Failed to restore Starting marker on %s %s in vault %s: %v",
			kind,
			itemID,
			vaultName,
			err,
		)
		return false
	}
	glog.Infof(
		"[Cleanup] Restored Starting marker on %s %s in vault %s: a launch began during the clear",
		kind,
		itemID,
		vaultName,
	)
	return true
}

// bounded runs fn under a SetFieldTimeout bound so one stuck helper cannot
// freeze the pass.
func (s *sweep) bounded(ctx context.Context, fn func(ctx context.Context) error) error {
	callCtx, cancel := context.WithTimeout(ctx, s.params.SetFieldTimeout)
	defer cancel()
	return fn(callCtx)
}

// listTasks lists a vault's tasks under the field timeout.
func (s *sweep) listTasks(ctx context.Context, ops VaultOps) ([]Item, error) {
	var tasks []Item
	err := s.bounded(ctx, func(callCtx context.Context) error {
		var listErr error
		tasks, listErr = ops.ListTasks(callCtx)
		return listErr
	})
	return tasks, err
}

// listGoals lists a vault's goals under the field timeout.
func (s *sweep) listGoals(ctx context.Context, ops VaultOps) ([]Item, error) {
	var goals []Item
	err := s.bounded(ctx, func(callCtx context.Context) error {
		var listErr error
		goals, listErr = ops.ListGoals(callCtx)
		return listErr
	})
	return goals, err
}

// listTopics lists a vault's topics under the field timeout.
func (s *sweep) listTopics(ctx context.Context, ops VaultOps) ([]Item, error) {
	var topics []Item
	err := s.bounded(ctx, func(callCtx context.Context) error {
		var listErr error
		topics, listErr = ops.ListTopics(callCtx)
		return listErr
	})
	return topics, err
}

// kindName renders the item kind for a log line.
func kindName(isGoal bool) string {
	if isGoal {
		return "goal"
	}
	return "task"
}

// ctxDone reports whether ctx has been cancelled, so a long per-item loop can
// stop promptly rather than grinding through the rest of a cancelled sweep.
func ctxDone(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return true
	default:
		return false
	}
}
