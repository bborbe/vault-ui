// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package board holds the read-only board logic behind the vault-ui HTTP API.
// It reproduces the Python vault_ui.api.tasks read handlers: the same filters,
// the same derived fields (blocked, upcoming, recently_completed, session
// state, activity date, Obsidian deep link), and the same response values, so
// the frozen frontend renders identically.
//
// All vault access goes through vault-cli's exported Go API (a library call);
// no vault-cli subprocess is spawned.
package board

import (
	"context"

	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/pkg/ops"
	"github.com/bborbe/vault-cli/pkg/storage"

	"github.com/bborbe/vault-ui/pkg/activity"
	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/flaggedstate"
	"github.com/bborbe/vault-ui/pkg/launchregistry"
	"github.com/bborbe/vault-ui/pkg/openable"
	"github.com/bborbe/vault-ui/pkg/session"
	"github.com/bborbe/vault-ui/pkg/standdown"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// DefaultUpcomingHours is the default "upcoming" window in hours.
const DefaultUpcomingHours = 8

// LookbackHours is the "recently completed" window in hours.
const LookbackHours = 8

// Vault is a resolved vault the board reads from. Name is the display name
// (vault-ui's `vault_name`), while VaultName is the underlying vault-cli name.
type Vault struct {
	Name         string
	VaultName    string
	Path         string
	TasksFolder  string
	GoalsFolder  string
	TopicsFolder string
	ClaudeScript string
}

// StorageConfig returns the vault-cli storage config for the vault's read
// folders.
func (v Vault) StorageConfig() *storage.Config {
	return &storage.Config{
		TasksDir:  v.TasksFolder,
		GoalsDir:  v.GoalsFolder,
		TopicsDir: v.TopicsFolder,
	}
}

// VaultsProvider returns the configured vaults.
type VaultsProvider interface {
	Vaults(ctx context.Context) ([]Vault, error)
}

// OpsProvider builds the vault-cli read operations for a vault.
type OpsProvider interface {
	List(vault Vault) ops.ListOperation
}

// SessionSignals supplies the per-request liveness signals that are not
// derivable from the vault: the live session ids from the attention store, the
// ids that store has seen (live or not), and the live `--resume`/`--session-id`
// process ids.
type SessionSignals interface {
	RegistrySessionIDs(ctx context.Context) []string
	// SeenSessionIDs returns every id the last store read carried, live or not —
	// the store's answer about a session it has seen, not the live set. An id
	// here that is absent from RegistrySessionIDs is one the store reports not
	// live.
	SeenSessionIDs(ctx context.Context) []string
	// SeenLocalSessionIDs returns the store-seen ids whose row carried location
	// `local` — sessions that ran on this host. One of them that is in neither
	// live set is provably dead and resumable here, so the classifier reads it
	// quiet; a `pod` row is deliberately absent and keeps indeterminate.
	SeenLocalSessionIDs(ctx context.Context) map[string]struct{}
	// SeenLocations returns every store-seen id mapped to the location its row
	// carried ("local", "pod", or empty when absent). It refines the reason a
	// store-seen non-local row reports. Never nil.
	SeenLocations(ctx context.Context) map[string]string
	// RegistryLocation returns the location the live set carries for sessionID,
	// or "" when the session is not in it or its location is empty.
	RegistryLocation(ctx context.Context, sessionID string) string
	// LiveIDsKnown reports whether RegistrySessionIDs is authoritative. It is
	// false when the attention store could not be reached, which the board
	// passes to the classifier as "cannot tell" rather than "nothing is live".
	LiveIDsKnown() bool
	ResumeSessionIDs(ctx context.Context) []string
}

// SessionProbe supplies the cached session-derived fields the board renders.
// pkg/sessionsnapshot.Snapshot satisfies it. Generation reports how many
// refreshes have been published, which the task-list snapshot reads to detect
// that a new session snapshot is available.
type SessionProbe interface {
	TranscriptMtime(ctx context.Context, sessionID string) *libtime.DateTime
	// SessionEvidence returns the wrapper's typed resume evidence for the
	// session when the wrapper answered for it. The bool is false when no
	// evidence is available; the classifier then keeps its probe-only rules.
	SessionEvidence(ctx context.Context, sessionID string) (session.Evidence, bool)
	Generation() uint64
}

// rowSessionIDRegistrar is the optional SessionProbe capability that lets the
// board hand its deduplicated row session ids to the snapshot, so the next
// refresh prefetches them in one batch instead of one request per session.
// pkg/sessionsnapshot.Snapshot satisfies it; a test probe that does not
// implement it leaves the prefetch set unchanged.
type rowSessionIDRegistrar interface {
	SetRowSessionIDs(ctx context.Context, source string, sessionIDs []string)
}

// PanesResolver resolves live session ids to WezTerm pane ids in one batch.
// pkg/pane.Resolver satisfies it.
type PanesResolver interface {
	// ResolveAll returns the pane id each session id resolves to, keyed by the
	// caller's own id. An id that resolves to nothing is absent from the map.
	ResolveAll(ctx context.Context, sessionIDs []string) map[string]string
}

// Deps are the board's injected dependencies.
type Deps struct {
	Vaults  VaultsProvider
	Ops     OpsProvider
	Launch  launchregistry.Registry
	Clock   libtime.CurrentDateTimeGetter
	Signals SessionSignals
	// Sessions supplies the session-derived fields the board renders. A nil
	// value means the board probes directly (tests only).
	Sessions SessionProbe
	// Index reports the page revision the task-list store rebuilds on, per
	// vault. It is the store's rebuild input. The vault-api Source satisfies it.
	Index IndexRevisions
	// Panes resolves the pane of each live session so a card can offer a jump
	// only when one exists. A nil value means no panes: every card carries a null
	// jump_pane, and the feature is inert. Production wires it in
	// pkg/factory/api.go; leaving it nil there ships the feature silently dead.
	Panes PanesResolver
	// SessionTypes tells whether a live session is headless or interactive. A nil
	// value means every card carries a null session_type (tests, or the feature
	// off). Production wires it in pkg/factory/api.go.
	SessionTypes session.Types
	// Source supplies the vault-api task items the board derives jira, mode and
	// Open Questions from — the fields its list rows do not carry. A nil value
	// means those fields are empty (tests only).
	Source *vaultapi.Source
	// Holds supplies claude-wrapper's hold reason for each flagged row. A nil
	// value means every card carries a null hold (tests, or the feature off).
	Holds openable.Lookup
	// FlaggedStates supplies claude-wrapper's coarse verdict for each flagged
	// row. A nil value means every card carries a null flagged_state (tests, or
	// the feature off).
	FlaggedStates flaggedstate.Lookup
	// StandDown decides whether a task's or goal's Stop mark is still in force,
	// so a stopped-but-live card shows as stopped after a reload. A nil value
	// means every card reads not stopped (tests, or the feature off).
	// Production wires it in pkg/factory/api.go.
	StandDown standdown.Order
	// OnPublish is called when a background task-list rebuild publishes rows
	// that differ from the ones the key last served. A warm read no longer blocks
	// on its rebuild, so this is the only thing that tells an open client the new
	// rows exist: without it the board stays on the pre-rebuild rows until an
	// unrelated event. Production wires it to the same broadcast the vault-api
	// source-change callback uses, so a publish emits a `board` SSE event; a nil
	// value means no notification (tests).
	OnPublish func()
}

// Board is the read-only board service.
type Board interface {
	ListVaults(ctx context.Context) ([]api.VaultResponse, error)
	ListAssignees(ctx context.Context, vaults []string) (api.AssigneesResponse, error)
	ListTasks(ctx context.Context, query TaskQuery) ([]api.TaskResponse, error)
	// ListTasksBody renders the GET /api/tasks response for the query, serving a
	// held body when one exists for the current snapshot generation.
	ListTasksBody(ctx context.Context, query TaskQuery) (TaskListBody, error)
	ListGoals(ctx context.Context, query GoalQuery) ([]api.GoalResponse, error)
	ListTopics(ctx context.Context, query TopicQuery) ([]api.TopicResponse, error)
	ShowTopic(ctx context.Context, vault, topicID string) (api.TopicDetailResponse, error)
	// SourceUnavailable reports whether the vault-api source's last poll failed;
	// the board keeps serving last-good rows and the frontend shows a banner.
	SourceUnavailable() bool
	// SourceStarting reports whether the source is unavailable only because
	// vault-api is still building its first index.
	SourceStarting() bool
	// SourceUnavailableVaults names the attached vaults vault-api reports as
	// having no built index. The board keeps serving; the frontend names them.
	SourceUnavailableVaults() []string
}

// SourceUnavailable reports the vault-api source's reachability.
func (b *board) SourceUnavailable() bool {
	if b.source == nil {
		return false
	}
	return b.source.Unavailable()
}

// SourceStarting reports whether vault-api is still booting.
func (b *board) SourceStarting() bool {
	if b.source == nil {
		return false
	}
	return b.source.Starting()
}

// SourceUnavailableVaults names the attached vaults vault-api cannot index.
func (b *board) SourceUnavailableVaults() []string {
	if b.source == nil {
		return nil
	}
	return b.source.UnavailableVaults()
}

type board struct {
	vaults        VaultsProvider
	ops           OpsProvider
	launch        launchregistry.Registry
	clock         libtime.CurrentDateTimeGetter
	signals       SessionSignals
	sessions      SessionProbe
	index         IndexRevisions
	panes         PanesResolver
	sessionTypes  session.Types
	source        *vaultapi.Source
	holds         openable.Lookup
	flaggedStates flaggedstate.Lookup
	stand         standdown.Order
	snapshot      *taskSnapshotStore
	bodies        *taskBodyCache
}

// New returns a Board backed by the given dependencies.
func New(deps Deps) Board {
	b := &board{
		vaults:        deps.Vaults,
		ops:           deps.Ops,
		launch:        deps.Launch,
		clock:         deps.Clock,
		signals:       deps.Signals,
		sessions:      deps.Sessions,
		index:         deps.Index,
		panes:         deps.Panes,
		sessionTypes:  deps.SessionTypes,
		source:        deps.Source,
		holds:         deps.Holds,
		flaggedStates: deps.FlaggedStates,
		stand:         deps.StandDown,
	}
	b.snapshot = newTaskSnapshotStore(taskSnapshotParams{
		Build:       b.buildTaskRows,
		Refresh:     b.refreshTaskRows,
		Revisions:   deps.Index,
		Generations: taskGenerations{sessions: deps.Sessions, source: deps.Source},
		OnPublish:   deps.OnPublish,
	})
	b.bodies = newTaskBodyCache(taskBodyParams{
		Project: b.ListTasks,
		Rows:    b.taskSnapshotRows,
		Encode:  encodeTaskList,
		Signals: b.taskSnapshotSignals,
		Clock:   b.clock,
	})
	return b
}

// transcriptProbe returns the transcript probe the board classifies with. A nil
// Sessions dependency answers nil — "no transcript signal" — so a board built
// without a snapshot still works and no request reaches for a deleted default.
func (b *board) transcriptProbe() activity.TranscriptMtimeGetter {
	if b.sessions == nil {
		return func(context.Context, string) *libtime.DateTime {
			return nil
		}
	}
	return b.sessions.TranscriptMtime
}

// evidenceProbe returns the resume-evidence probe the board classifies with. A
// nil Sessions dependency answers "no evidence", so a board built without a
// snapshot still works and the classifier keeps its probe-only rules.
func (b *board) evidenceProbe() func(context.Context, string) (session.Evidence, bool) {
	if b.sessions == nil {
		return func(context.Context, string) (session.Evidence, bool) {
			return session.Evidence{}, false
		}
	}
	return b.sessions.SessionEvidence
}

// registerRowSessionIDs hands the deduplicated, non-finished row session ids
// for source to the session snapshot, so its next refresh prefetches them in
// one batch instead of one request per session. A nil Sessions dependency or a
// probe that does not implement rowSessionIDRegistrar (test probes) is left
// alone.
func (b *board) registerRowSessionIDs(ctx context.Context, source string, ids []string) {
	registrar, ok := b.sessions.(rowSessionIDRegistrar)
	if !ok {
		return
	}
	registrar.SetRowSessionIDs(ctx, source, ids)
}

// TaskQuery is the parsed query for GET /api/tasks. Raw values keep the
// repeated/comma-split semantics of the Python `_flatten_filter` helpers.
type TaskQuery struct {
	Vaults        []string
	Statuses      []string
	Phases        []string
	Assignees     []string
	Goals         []string
	UpcomingHours int
	SessionLive   bool
}

// GoalQuery is the parsed query for GET /api/goals.
type GoalQuery struct {
	Vaults        []string
	Statuses      []string
	Assignees     []string
	UpcomingHours int
	// SessionLive keeps only goals whose session_state is live when true.
	SessionLive bool
}

// TopicQuery is the parsed query for GET /api/topics.
type TopicQuery struct {
	Vaults []string
	// SessionLive keeps only topics whose session_state is live when true.
	SessionLive bool
	// UpcomingHours is the width of the upcoming window, on the same terms as
	// GoalQuery.UpcomingHours: a topic deferred inside it is marked upcoming,
	// one deferred beyond it is marked deferred.
	UpcomingHours int
}

// UnknownVaultError reports a vault name the config does not know. Its message
// matches the Python `ValueError(f"Unknown vault: {name}")` text.
type UnknownVaultError struct {
	Vault string
}

func (e UnknownVaultError) Error() string {
	return "Unknown vault: " + e.Vault
}

// Entity kinds as claude-wrapper's openable endpoint names them.
const (
	holdKindTask  = "task"
	holdKindGoal  = "goal"
	holdKindTopic = "topic"
)

// stoppedFor reports whether the item's Stop mark is in force; with no
// StandDown wired every card reads not stopped.
func (b *board) stoppedFor(item ops.TaskListItem) bool {
	if b.stand == nil {
		return false
	}
	return b.stand.Stopped(item)
}

// holdFor joins the wrapper's held rows to a board row by (vault, kind, name).
// The wrapper names a vault by its vault-cli name, which the board carries as
// VaultName; the display name is tried as well so a vault whose two names
// differ still joins.
func (b *board) holdFor(vault Vault, kind, name string) *api.HoldResponse {
	if b.holds == nil {
		return nil
	}
	if hold := b.holds.Hold(vault.VaultName, kind, name); hold != nil {
		return hold
	}
	if vault.Name != vault.VaultName {
		return b.holds.Hold(vault.Name, kind, name)
	}
	return nil
}

// flaggedStateFor joins the wrapper's flagged-state verdicts to a board row by
// (session id, vault, kind, name). The wrapper names a vault by its vault-cli
// name, which the board carries as VaultName; the display name is tried as well
// so a vault whose two names differ still joins. It always returns a non-nil
// response for a flagged row: an unresolved row is {"state":"","known":false},
// which the card reads as unknown.
func (b *board) flaggedStateFor(
	vault Vault, kind, name, sessionID string,
) *api.FlaggedStateResponse {
	if b.flaggedStates == nil {
		return nil
	}
	state, known := b.flaggedStates.State(sessionID, vault.VaultName, kind, name)
	if !known && state == "" && vault.Name != vault.VaultName {
		state, known = b.flaggedStates.State(sessionID, vault.Name, kind, name)
	}
	return &api.FlaggedStateResponse{State: state, Known: known}
}

// holdsSignalName is the pseudo-vault name the held-set generation travels
// under in a task body's signal vector. The NUL byte keeps it from ever
// colliding with a configured vault name.
const holdsSignalName = "\x00openable"
