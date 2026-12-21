// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package mutations implements the write side of the vault-ui HTTP API: the
// task and goal session lifecycle, frontmatter writes, command execution, and
// the cache/config reload routes. It reproduces the Python
// vault_ui.api.tasks write handlers — the same status codes, bodies, guards,
// and vault-file side effects — so the frozen frontend behaves identically.
//
// The nine frontmatter-writing routes (task phase/status/flag/assign-to-me/
// session set/session clear, goal status/assign-to-me/session clear) answer 202
// instead of 200 (spec 025): they validate synchronously, enqueue one write on
// the vault's queue, and answer with today's typed body carrying the requested
// value. Every other status code, body and guard still mirrors the Python
// handlers.
//
// All vault access goes through vault-cli's exported Go API (a library call);
// no vault-cli subprocess is ever spawned.
package mutations

import (
	"context"
	"strings"

	"github.com/bborbe/errors"
	"github.com/bborbe/run"
	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/pkg/config"
	"github.com/bborbe/vault-cli/pkg/ops"
	"github.com/golang/glog"

	vaultui "github.com/bborbe/vault-ui/pkg"
	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/launchregistry"
	"github.com/bborbe/vault-ui/pkg/pageerr"
	"github.com/bborbe/vault-ui/pkg/queue"
	"github.com/bborbe/vault-ui/pkg/sessionlock"
	"github.com/bborbe/vault-ui/pkg/terminate"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/vaultconfig"
)

// HTTPError carries the exact status code and {"detail": ...} body the Python
// backend returns. Handlers write it verbatim; any other error becomes a 500
// with its own message, matching the Python generic `except Exception`.
type HTTPError struct {
	Status int
	Detail string
	cause  error
}

func (e *HTTPError) Error() string { return e.Detail }

// Unwrap exposes the underlying cause so errors.As can still find it after the
// error is flattened into an HTTP response.
func (e *HTTPError) Unwrap() error { return e.cause }

// newHTTPError builds an HTTPError.
func newHTTPError(status int, detail string) *HTTPError {
	return &HTTPError{Status: status, Detail: detail}
}

// newHTTPErrorFrom builds a 500 HTTPError that keeps err reachable as its
// cause.
func newHTTPErrorFrom(err error) *HTTPError {
	if err == nil {
		return nil
	}
	return &HTTPError{Status: 500, Detail: err.Error(), cause: err}
}

// EventPublisher announces a board mutation so the WebSocket layer can push a
// refresh to connected clients, and announces a failed queued write so the
// board can revert. websocket.MutationPublisher satisfies it structurally.
//
//counterfeiter:generate -o ./mocks/event_publisher.go --fake-name EventPublisher . EventPublisher
type EventPublisher interface {
	PublishTaskUpdated(ctx context.Context, vault, taskID string)
	PublishGoalUpdated(ctx context.Context, vault, goalID string)
	PublishTopicUpdated(ctx context.Context, vault, topicID string)
	PublishWriteFailed(ctx context.Context, vault, itemKind, itemID, reason string)
}

// Refresher re-reads the board's read source so it reflects a write that just
// landed. vaultapi.Source satisfies it; without it the UI's refetch after the
// update frame would hit the poll cache and return pre-write rows.
//
//counterfeiter:generate -o ./mocks/refresher.go --fake-name Refresher . Refresher
type Refresher interface {
	Refresh(ctx context.Context) error
}

// PendingRecorder remembers the fields a successful write set, so the board's
// list reads keep showing them until vault-api's cache catches up with disk.
// vaultapi.Source satisfies it.
//
//counterfeiter:generate -o ./mocks/pending_recorder.go --fake-name PendingRecorder . PendingRecorder
type PendingRecorder interface {
	RecordPending(vault, kind, id string, fields vaultapi.PendingFields)
}

// WriteQueue accepts one vault write for asynchronous, per-vault FIFO
// application. queue.Queue satisfies it.
//
//counterfeiter:generate -o ./mocks/write_queue.go --fake-name WriteQueue . WriteQueue
type WriteQueue interface {
	Enqueue(ctx context.Context, write queue.Write) error
}

// ConfigProvider resolves the merged vault-ui/vault-cli configuration. It never
// caches: a vault added to vault-cli is visible on the next request.
type ConfigProvider interface {
	Load(ctx context.Context) (*vaultconfig.Config, error)
}

// OpsFactory builds the vault-cli operation set for one vault.
type OpsFactory func(vault vaultconfig.Vault) vaultui.OpSet

// JumpClient activates the pane a session runs in. It is addressed by session
// id, not by pane id: the wrapper resolves the pane itself and holds any
// credential.
type JumpClient interface {
	Jump(ctx context.Context, sessionID string) error
}

// Deps are the mutation service's injected dependencies.
type Deps struct {
	Config       ConfigProvider
	Ops          OpsFactory
	Launch       launchregistry.Registry
	Locks        sessionlock.Registry
	Publisher    EventPublisher
	Refresher    Refresher
	Pending      PendingRecorder
	Queue        WriteQueue
	Clock        libtime.CurrentDateTimeGetter
	Terminator   terminate.Terminator
	Jump         JumpClient
	WatcherNames func(ctx context.Context) []string
	// LiveNames maps a live session's registered name to its id and reports
	// whether the read answered. The session-set route resolves a typed display
	// name through it; a name no live session carries, or an unanswered read, is
	// stored verbatim. A nil value disables the lookup.
	LiveNames func(ctx context.Context) (map[string]string, bool)
	// Readiness reports whether vault-api is ready. When set, a queued write
	// that meets vault-api's boot gate is held until it reports ready instead of
	// failing. A nil value leaves the hold disabled.
	Readiness vaultapi.ReadinessClient
}

// Service is the mutating board service.
type Service interface {
	RunTask(ctx context.Context, vault, taskID string) (api.SessionResponse, error)
	// StartNewTask replaces a task's recorded session binding with a fresh
	// session when the recorded id still equals expectedSessionID.
	StartNewTask(ctx context.Context, vault, taskID, expectedSessionID string) (api.SessionResponse, error)
	JumpTask(ctx context.Context, vault, taskID string, sameOrigin bool) error
	TakeOverTask(ctx context.Context, vault, taskID string) (api.SessionResponse, error)
	ResumeTaskCommand(ctx context.Context, vault, taskID string) (api.SessionResponse, error)
	RunGoal(ctx context.Context, vault, goalID string) (api.SessionResponse, error)
	// StartNewGoal replaces a goal's recorded session binding with a fresh
	// session when the recorded id still equals expectedSessionID.
	StartNewGoal(ctx context.Context, vault, goalID, expectedSessionID string) (api.SessionResponse, error)
	JumpGoal(ctx context.Context, vault, goalID string, sameOrigin bool) error
	TakeOverGoal(ctx context.Context, vault, goalID string) (api.SessionResponse, error)
	RunTopic(ctx context.Context, vault, topicID string) (api.SessionResponse, error)
	// StartNewTopic replaces a topic's recorded session binding with a fresh
	// session when the recorded id still equals expectedSessionID.
	StartNewTopic(ctx context.Context, vault, topicID, expectedSessionID string) (api.SessionResponse, error)
	JumpTopic(ctx context.Context, vault, topicID string, sameOrigin bool) error
	TakeOverTopic(ctx context.Context, vault, topicID string) (api.SessionResponse, error)
	ExecuteTaskCommand(
		ctx context.Context, vault, taskID string, req api.ExecuteCommandRequest,
	) (api.SessionResponse, error)
	AssignTaskToMe(ctx context.Context, vault, taskID string) (api.AssignResponse, error)
	UpdatePhase(
		ctx context.Context, kind, vault, itemID string, req api.UpdatePhaseRequest,
	) (api.PhaseUpdateResponse, error)
	UpdateFlag(
		ctx context.Context, vault, itemID string, req api.UpdateFlagRequest,
	) (api.FlagUpdateResponse, error)
	UpdateGoalStatus(
		ctx context.Context, vault, goalID string, req api.UpdateStatusRequest,
	) (api.StatusUpdateResponse, error)
	ExecuteGoalCommand(
		ctx context.Context, vault, goalID string, req api.ExecuteCommandRequest,
	) (api.GoalCommandResponse, error)
	UpdateTaskStatus(
		ctx context.Context, vault, taskID string, req api.UpdateStatusRequest,
	) (api.StatusUpdateResponse, error)
	AssignGoalToMe(ctx context.Context, vault, goalID string) (api.AssignResponse, error)
	ClearTaskSession(ctx context.Context, vault, taskID string) (api.SessionClearResponse, error)
	ClearGoalSession(ctx context.Context, vault, goalID string) (api.SessionClearResponse, error)
	UpdateTopicStatus(
		ctx context.Context, vault, topicID string, req api.UpdateStatusRequest,
	) (api.StatusUpdateResponse, error)
	ExecuteTopicCommand(
		ctx context.Context, vault, topicID string, req api.ExecuteCommandRequest,
	) (api.TopicCommandResponse, error)
	AssignTopicToMe(ctx context.Context, vault, topicID string) (api.AssignResponse, error)
	ClearTopicSession(ctx context.Context, vault, topicID string) (api.SessionClearResponse, error)
	SetTaskSession(
		ctx context.Context, vault, taskID string, req api.UpdateSessionRequest,
	) (api.SessionSetResponse, error)
	ReloadConfig(ctx context.Context) (api.ConfigReloadResponse, error)
}

type service struct {
	deps Deps
	// startNew serialises Start new per card inside this service, so two
	// concurrent Start new requests for one card cannot both pass the binding
	// check and launch duplicate sessions.
	startNew *startNewLocks
}

// New returns a Service backed by the given dependencies.
func New(deps Deps) Service {
	return &service{deps: deps, startNew: newStartNewLocks()}
}

// enqueueWrite queues one frontmatter write on the vault's FIFO. write runs
// the vault-cli calls; onSuccess runs the route's post-write side-effects.
// Both run on the vault's queue consumer with the consumer's context — never
// on the request goroutine and never with the request context. A failed (or
// panicking) write publishes a write_failed frame and runs none of onSuccess.
//
// A write that fails after a partial file change is picked up by the file
// watcher, which refreshes the page index on its own. The queue retries a
// transient failure, holds the boot answer until vault-api reports ready, and
// never retries a refusal.
func (s *service) enqueueWrite(
	ctx context.Context,
	vault vaultconfig.Vault,
	itemKind, itemID string,
	write run.Func,
	onSuccess func(ctx context.Context),
) error {
	var ready func(context.Context) (bool, error)
	if s.deps.Readiness != nil {
		readiness := s.deps.Readiness
		ready = func(ctx context.Context) (bool, error) {
			r, err := readiness.Readiness(ctx)
			if err != nil {
				if vaultapi.IsStarting(err) {
					return false, nil // booting is "not yet", not a failure
				}
				return false, err
			}
			return r.Ready, nil
		}
	}
	if err := s.deps.Queue.Enqueue(ctx, queue.Write{
		Vault:     vault.Name,
		ItemID:    itemID,
		Retryable: queue.IsTransient,
		Ready:     ready,
		Apply: func(ctx context.Context) error {
			if err := run.CatchPanic(write)(ctx); err != nil {
				return errors.Wrapf(
					ctx, err, "apply %s write %s in vault %s", itemKind, itemID, vault.Name,
				)
			}
			onSuccess(ctx)
			return nil
		},
		Failed: func(ctx context.Context, err error) {
			s.deps.Publisher.PublishWriteFailed(
				ctx, vault.Name, itemKind, itemID, failureReason(err),
			)
		},
	}); err != nil {
		return errors.Wrapf(ctx, err, "enqueue %s write %s in vault %s", itemKind, itemID, vault.Name)
	}
	return nil
}

// failureReason is the human-readable reason a write_failed frame carries: an
// HTTPError's Detail (the text today's synchronous route would have answered),
// otherwise the error text.
func failureReason(err error) string {
	if errors.Is(err, queue.ErrStartingTimeout) {
		return "starting-timeout"
	}
	var httpErr *HTTPError
	if errors.As(err, &httpErr) {
		return httpErr.Detail
	}
	return err.Error()
}

// taskWritten is the post-write side-effect of a publishing task route, in
// today's order: status cache, page-index dirty mark, then the frame. The mark
// is per-file: a queued write edits one item's frontmatter, so the index
// re-reads only that item's file — or the whole folder when the id does not
// name a file exactly.
func (s *service) taskWritten(vault vaultconfig.Vault, taskID string) func(context.Context) {
	return func(ctx context.Context) {
		s.refreshSource(ctx)
		s.deps.Publisher.PublishTaskUpdated(ctx, vault.Name, taskID)
	}
}

// refreshSource re-reads the board's read source before the update frame is
// published, so the client's refetch sees the write. A refresh failure is
// logged and the frame still goes out: the next pushed row or resync catches
// the row up.
func (s *service) refreshSource(ctx context.Context) {
	if s.deps.Refresher == nil {
		return
	}
	if err := s.deps.Refresher.Refresh(ctx); err != nil {
		glog.Warningf("refresh vault-api source after write: %v", err)
	}
}

// goalWritten is taskWritten for a publishing goal route.
func (s *service) goalWritten(vault vaultconfig.Vault, goalID string) func(context.Context) {
	return func(ctx context.Context) {
		s.refreshSource(ctx)
		s.deps.Publisher.PublishGoalUpdated(ctx, vault.Name, goalID)
	}
}

// itemWrittenSilently is the post-write side-effect of the task session
// routes, which publish no frame today: status cache, then per-file dirty mark.
func (s *service) itemWrittenSilently(
	vault vaultconfig.Vault, itemID string,
) func(context.Context) {
	return func(context.Context) {
	}
}

// recordPending records a successful write's field values on the board's read
// source before the update frame goes out, keyed by vault-api's vault name.
func (s *service) recordPending(
	vault vaultconfig.Vault, kind, itemID string, fields vaultapi.PendingFields,
) {
	if s.deps.Pending == nil {
		return
	}
	s.deps.Pending.RecordPending(vault.VaultName, kind, itemID, fields)
}

func strPtr(v string) *string { return &v }

func boolPtr(v bool) *bool { return &v }

// requireSafeID rejects an identifier beginning with '-' before any vault
// operation runs — the Python argument-injection guard.
func requireSafeID(id, label string) *HTTPError {
	if strings.HasPrefix(id, "-") {
		return newHTTPError(400, label+" must not start with '-'")
	}
	return nil
}

// closeoutArgs returns the (reason, gateSuccessor) pair a close-out write
// carries. Only an `aborted` target demands a non-empty reason; `completed`
// passes nothing, matching _closeout_extra_args.
func closeoutArgs(status string, reason, gateSuccessor *string) (string, string, *HTTPError) {
	if status != "aborted" {
		return "", "", nil
	}
	trimmed := ""
	if reason != nil {
		trimmed = strings.TrimSpace(*reason)
	}
	if trimmed == "" {
		return "", "", newHTTPError(
			400,
			"reason is required to close out a task or goal (aborted/completed)",
		)
	}
	gate := ""
	if gateSuccessor != nil {
		gate = strings.TrimSpace(*gateSuccessor)
	}
	if gate == "" {
		gate = "none"
	}
	return trimmed, gate, nil
}

// vaultByName resolves a vault by its display name, or nil when unknown.
func (s *service) vaultByName(ctx context.Context, name string) (vaultconfig.Vault, bool, error) {
	cfg, err := s.deps.Config.Load(ctx)
	if err != nil {
		return vaultconfig.Vault{}, false, err
	}
	for _, vault := range cfg.Vaults {
		if vault.Name == name {
			return vault, true, nil
		}
	}
	return vaultconfig.Vault{}, false, nil
}

// unknownVault is the Python ValueError text for an unknown vault name.
func unknownVault(name string) string { return "Unknown vault: " + name }

// opsForVault builds the vault-cli op set for a resolved vault.
func (s *service) opsForVault(vault vaultconfig.Vault) vaultui.OpSet {
	return s.deps.Ops(vault)
}

// cliVault reconstructs the vault-cli config entry the ops' Execute calls take.
func cliVault(vault vaultconfig.Vault) *config.Vault {
	return &config.Vault{
		Path:              vault.Path,
		Name:              vault.Name,
		TasksDir:          vault.TasksFolder,
		GoalsDir:          vault.GoalsFolder,
		TopicsDir:         vault.TopicsFolder,
		ClaudeScript:      vault.ClaudeScript,
		SessionProjectDir: vault.SessionProjectDir,
	}
}

// resumeCommand builds the claude --resume command, mirroring
// _build_resume_command including the `-n <title>` suffix and the optional cd
// prefix. script is the resolved launcher — the task's own `launcher:` value,
// an inherited goal value, or the vault's configured claude_script.
func resumeCommand(vault vaultconfig.Vault, script, sessionID, taskTitle string) string {
	nameSuffix := ""
	if strings.TrimSpace(taskTitle) != "" {
		nameSuffix = " -n " + shellQuote(taskTitle)
	}
	if vault.SessionProjectDir != "" {
		cwd := expandTilde(vault.SessionProjectDir)
		return `cd "` + cwd + `" && ` + script + " --resume " + sessionID + nameSuffix
	}
	return script + " --resume " + sessionID + nameSuffix
}

// sessionResponse builds the four-field base SessionResponse every session
// route returns before its route-specific fields are populated. script is the
// resolved launcher: the task routes pass what ops.ResolveTaskLauncher returned,
// the goal routes the vault default (goal work-on is launcher-less in
// vault-cli).
func sessionResponse(
	vault vaultconfig.Vault, script, sessionID, taskTitle string,
) api.SessionResponse {
	return api.SessionResponse{
		SessionID:  sessionID,
		Command:    resumeCommand(vault, script, sessionID, taskTitle),
		WorkingDir: vault.Path,
		TaskTitle:  taskTitle,
	}
}

// launchCount counts launches in flight across every configured vault — the
// Start-button admission gate.

// startingMarker reports the launch marker the board shows for an item, or ""
// when the board shows a session instead. A FINISHED registry record suppresses
// a resurrected marker.
func (s *service) startingMarker(vaultName, itemID, fileMarker string) string {
	if state, ok := s.deps.Launch.State(vaultName, itemID); ok &&
		state == launchregistry.Finished {
		return ""
	}
	return fileMarker
}

// findGoal returns the goal row with the given id, or false when absent.
//
// The row is read by name through the single-row show op, never by scanning
// the goal list: vault-cli's list omits a row stopped after its flag even with
// showAll, while the board still renders that card — so a list scan 404s the
// card's own Jump / Resume / Take-over buttons.
func (s *service) findGoal(
	ctx context.Context, vault vaultconfig.Vault, goalID string,
) (ops.TaskListItem, bool, error) {
	return showByName(ctx, s.opsForVault(vault).GoalShow, vault, goalID)
}

// findTopic returns the topic row with the given id, or false when absent.
//
// A vault with no topics folder has no topics: the guard is load-bearing, not
// cosmetic — resolving against an empty directory name would search the vault
// root and could match an unrelated task or goal that happens to share the name.
// Like findGoal, it reads the row by name rather than through the filtered list.
func (s *service) findTopic(
	ctx context.Context, vault vaultconfig.Vault, topicID string,
) (ops.TaskListItem, bool, error) {
	if vault.TopicsFolder == "" {
		return ops.TaskListItem{}, false, nil
	}
	return showByName(ctx, s.opsForVault(vault).TopicShow, vault, topicID)
}

// showByName reads one goal or topic row by its exact name.
//
// vault-cli's show falls back to a substring match when no file carries the
// exact name, so the resolved name is compared against id: only an exact match
// — or a title whose slug is the id the board sent — is the row. An id carrying
// a path separator never names a row in the folder.
func showByName(
	ctx context.Context, show ops.EntityShowOperation, vault vaultconfig.Vault, id string,
) (ops.TaskListItem, bool, error) {
	if id == "" || strings.ContainsAny(id, `/\`) {
		return ops.TaskListItem{}, false, nil
	}
	detail, err := show.Execute(ctx, vault.Path, vault.Name, id)
	if err != nil {
		if errors.Is(err, pageerr.ErrNotFound) {
			return ops.TaskListItem{}, false, nil
		}
		return ops.TaskListItem{}, false, errors.Wrapf(ctx, err, "show %s", id)
	}
	if detail.Name != id && vaultapi.Slugify(detail.Name) != id {
		return ops.TaskListItem{}, false, nil
	}
	return ops.TaskListItem{
		Name:            detail.Name,
		Vault:           detail.Vault,
		ClaudeSessionID: detail.Fields["claude_session_id"],
	}, true, nil
}

// requireGoal answers the 404 a goal mutation carries when its target does not
// resolve, exactly as RunGoal does. Without it a slug-addressed write is
// enqueued against a page vault-cli cannot find and dropped with a
// write_failed frame after the route already answered 202.
func (s *service) requireGoal(
	ctx context.Context, vault vaultconfig.Vault, goalID string,
) *HTTPError {
	_, found, err := s.findGoal(ctx, vault, goalID)
	if err != nil {
		return newHTTPErrorFrom(err)
	}
	if !found {
		return newHTTPError(404, goalNotFound(goalID))
	}
	return nil
}

// requireTopic is requireGoal for a topic, mirroring RunTopic.
func (s *service) requireTopic(
	ctx context.Context, vault vaultconfig.Vault, topicID string,
) *HTTPError {
	_, found, err := s.findTopic(ctx, vault, topicID)
	if err != nil {
		return newHTTPErrorFrom(err)
	}
	if !found {
		return newHTTPError(404, topicNotFound(topicID))
	}
	return nil
}
