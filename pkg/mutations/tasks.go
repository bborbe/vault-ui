// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations

import (
	"context"
	stderrors "errors"
	"strings"
	"time"

	"github.com/bborbe/errors"
	"github.com/bborbe/vault-cli/pkg/domain"
	"github.com/golang/glog"

	vaultui "github.com/bborbe/vault-ui/pkg"
	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/launcher"
	"github.com/bborbe/vault-ui/pkg/pageerr"
	"github.com/bborbe/vault-ui/pkg/pane"
	"github.com/bborbe/vault-ui/pkg/sessionresolver"
	"github.com/bborbe/vault-ui/pkg/terminate"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/vaultconfig"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// clearFailure maps a clear error to the response the caller sees: 404 only when
// the task genuinely does not exist, otherwise 500 carrying the real cause. The
// distinction is what makes a failed clear diagnosable — a blanket 404 hid every
// cause behind "Task not found".
func clearFailure(err error, taskID string) error {
	if errors.Is(err, pageerr.ErrNotFound) {
		return newHTTPError(404, taskNotFound(taskID))
	}
	return newHTTPErrorFrom(err)
}

// taskNotFound is the Python FileNotFoundError text for a missing task.
func taskNotFound(taskID string) string { return "Task not found: " + taskID }

// taskLauncherScript resolves the launcher script a task route must use. It
// loads the task as a vault-cli *domain.Task and resolves it through the
// launcher package — the single home of the task > goal > vault precedence and
// of the launcher value check. A resolution failure (an invalid value,
// conflicting goal launchers, an unreadable task) is returned as the HTTP error
// the route answers; it is never a silent fallback to the vault default. Stale
// goal links are logged as warnings.
func (s *service) taskLauncherScript(
	ctx context.Context, resolved vaultconfig.Vault, set vaultui.OpSet, taskID string,
) (string, *HTTPError) {
	task, err := set.TaskStorage.FindTaskByName(ctx, resolved.Path, taskID)
	if err != nil {
		return "", newHTTPError(400, taskNotFound(taskID))
	}
	script, warnings, resolveErr := launcher.ResolveTaskLauncher(
		ctx, set.GoalStorage, resolved.Path, resolved.ClaudeScript, task,
	)
	for _, warning := range warnings {
		glog.V(2).Infof(
			"launcher resolution for task %s in vault %s: %s", taskID, resolved.Name, warning,
		)
	}
	if resolveErr != nil {
		return "", newHTTPError(400, resolveErr.Error())
	}
	return script, nil
}

// RunTask starts a Claude session for a task, mirroring run_task.
// RunTask launches or resumes the task's Claude session, serialized with every
// other session-binding mutation on the task's per-card lock.
func (s *service) RunTask(ctx context.Context, vault, taskID string) (api.SessionResponse, error) {
	release := s.startNew.lock("task|" + vault + "|" + taskID)
	defer release()
	return s.runTask(ctx, vault, taskID)
}

func (s *service) runTask(ctx context.Context, vault, taskID string) (api.SessionResponse, error) {
	cfg, err := s.deps.Config.Load(ctx)
	if err != nil {
		return api.SessionResponse{}, err
	}
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return api.SessionResponse{}, err
	}
	if !ok {
		return api.SessionResponse{}, newHTTPError(500, unknownVault(vault))
	}
	set := s.opsForVault(resolved)
	task, err := set.Show.Execute(ctx, resolved.Path, resolved.Name, taskID)
	if err != nil {
		return api.SessionResponse{}, newHTTPError(404, taskNotFound(taskID))
	}
	script, launcherErr := s.taskLauncherScript(ctx, resolved, set, taskID)
	if launcherErr != nil {
		return api.SessionResponse{}, launcherErr
	}
	if isInboxPhase(task.Phase, task.Status) {
		if approveErr := approveAndQueue(ctx, resolved, set, taskID, cfg.CurrentUser); approveErr != nil {
			return api.SessionResponse{}, approveErr
		}
	}
	s.deps.Launch.Begin(vault, taskID, "task")
	// Start marks the row `running` before the headless turn blocks. The tick
	// reads this field to reopen a session that died mid-turn, so it must land
	// before the request can be lost with the turn: writing it afterwards meant a
	// client whose connection died mid-turn left no `running` behind and the tick
	// never reopened the row. Every error path below clears it again, so a failed
	// launch leaves no `running` behind.
	if err := set.SetField.Execute(
		ctx, resolved.Path, taskID, "running", "true", "", "", "", false,
	); err != nil {
		s.deps.Launch.Finish(vault, taskID)
		return api.SessionResponse{}, newHTTPErrorFrom(err)
	}
	if err := set.SetField.Execute(
		ctx, resolved.Path, taskID, "claude_session_started", sessionStartedMarker(), "", "", "", false,
	); err != nil {
		_ = set.ClearField.Execute(ctx, resolved.Path, taskID, "running")
		s.deps.Launch.Finish(vault, taskID)
		return api.SessionResponse{}, newHTTPErrorFrom(err)
	}
	result, workErr := set.WorkOn.Execute(
		ctx, resolved.Path, taskID, "", resolved.Name, false, resolved.SessionProjectDir,
		cliVault(resolved),
	)
	if workErr != nil {
		_ = set.ClearField.Execute(ctx, resolved.Path, taskID, "claude_session_started")
		_ = set.ClearField.Execute(ctx, resolved.Path, taskID, "running")
		s.deps.Launch.Finish(vault, taskID)
		if s.deps.Launch.WasTakenOver(vault, taskID) {
			return api.SessionResponse{}, newHTTPError(
				409,
				"Launch ended by take-over from the wall — "+
					"resume the session from the take-over modal",
			)
		}
		if errors.Is(workErr, wrapperapi.ErrSessionLive) {
			return api.SessionResponse{}, newHTTPError(
				409,
				"Claude session is still running — resume from the session modal",
			)
		}
		return api.SessionResponse{}, newHTTPErrorFrom(workErr)
	}
	s.deps.Launch.Finish(vault, taskID)
	_ = set.ClearField.Execute(ctx, resolved.Path, taskID, "claude_session_started")
	sessionID := result.SessionID
	if sessionID == "" {
		_ = set.ClearField.Execute(ctx, resolved.Path, taskID, "running")
		return api.SessionResponse{}, newHTTPError(
			500, "vault-cli work-on did not start a claude session: no warnings reported",
		)
	}
	return sessionResponse(resolved, script, sessionID, task.Name), nil
}

// JumpTask activates the WezTerm pane a live task's session runs in, mirroring
// jump_to_task. sameOrigin carries the handler's same-origin verdict.
func (s *service) JumpTask(ctx context.Context, vault, taskID string, sameOrigin bool) error {
	if !sameOrigin {
		return newHTTPError(403, "cross-origin jump request rejected")
	}
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return err
	}
	if !ok {
		return newHTTPError(500, unknownVault(vault))
	}
	task, showErr := s.opsForVault(resolved).Show.Execute(ctx, resolved.Path, resolved.Name, taskID)
	if showErr != nil {
		return newHTTPError(404, taskNotFound(taskID))
	}
	return s.jumpToSession(ctx, task.ClaudeSessionID)
}

// jumpToSession asks claude-wrapper to activate the pane the given live session
// runs in, on the terms the task, goal and topic jump routes share. The jump is
// addressed by session id: the wrapper resolves the pane and holds any
// credential, so neither reaches the browser.
func (s *service) jumpToSession(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return newHTTPError(409, "no session to jump to")
	}
	if err := s.deps.Jump.Jump(ctx, sessionID); err != nil {
		if stderrors.Is(err, pane.ErrNoPane) {
			return newHTTPError(409, "no pane resolves for this session")
		}
		return newHTTPError(502, "jump server unreachable")
	}
	return nil
}

// TakeOverTask terminates a live or starting task session and returns the
// resume command, mirroring take_over_task.
func (s *service) TakeOverTask(
	ctx context.Context, vault, taskID string,
) (api.SessionResponse, error) {
	if guard := requireSafeID(taskID, "task_id"); guard != nil {
		return api.SessionResponse{}, guard
	}
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return api.SessionResponse{}, err
	}
	if !ok {
		return api.SessionResponse{}, newHTTPError(500, unknownVault(vault))
	}
	set := s.opsForVault(resolved)
	task, showErr := set.Show.Execute(ctx, resolved.Path, resolved.Name, taskID)
	if showErr != nil {
		return api.SessionResponse{}, newHTTPError(404, taskNotFound(taskID))
	}
	// Resolve before any SIGTERM: an invalid launcher must not terminate a
	// session the caller then cannot resume.
	script, launcherErr := s.taskLauncherScript(ctx, resolved, set, taskID)
	if launcherErr != nil {
		return api.SessionResponse{}, launcherErr
	}
	sessionID := task.ClaudeSessionID
	terminated := false
	// The status cache does not index claude_session_started, so startingMarker
	// falls through to an empty file fallback when handed "" — which routes an
	// in-flight launch down the resume branch and leaves the marker on disk.
	// Read the task's own marker instead, as the topic take-over does.
	fileMarker := ""
	if stored, findErr := set.TaskStorage.FindTaskByName(
		ctx, resolved.Path, task.Name,
	); findErr == nil {
		fileMarker = stored.GetString("claude_session_started")
	}
	if s.startingMarker(vault, taskID, fileMarker) != "" {
		var resolvedID string
		resolvedID, terminated = s.terminateLaunch(ctx, sessionID, task.Name)
		if resolvedID != "" {
			sessionID = resolvedID
		}
		if err := s.clearStartingMarker(ctx, resolved, set, vault, taskID, kindTask); err != nil {
			return api.SessionResponse{}, err
		}
		if sessionID != "" {
			s.bindSessionID(ctx, resolved, set, vault, taskID, kindTask, sessionID)
		}
		if sessionID == "" {
			return api.SessionResponse{}, newHTTPError(
				400,
				"Task has no Claude session to resume: "+taskID+
					" (launch marker cleared — the card is back to Start)",
			)
		}
	} else {
		if sessionID == "" {
			return api.SessionResponse{}, newHTTPError(
				400, "Task has no Claude session to take over: "+taskID,
			)
		}
		terminated = s.terminateResumed(ctx, sessionID)
	}
	response := sessionResponse(resolved, script, sessionID, task.Name)
	response.Terminated = &terminated
	return response, nil
}

// ResumeTaskCommand returns the resume command for a task's existing session
// without mutating anything — the Open button's server-side command. A task
// with no session, or a launcher that does not resolve, is refused.
func (s *service) ResumeTaskCommand(
	ctx context.Context, vault, taskID string,
) (api.SessionResponse, error) {
	if guard := requireSafeID(taskID, "task_id"); guard != nil {
		return api.SessionResponse{}, guard
	}
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return api.SessionResponse{}, err
	}
	if !ok {
		return api.SessionResponse{}, newHTTPError(500, unknownVault(vault))
	}
	set := s.opsForVault(resolved)
	task, showErr := set.Show.Execute(ctx, resolved.Path, resolved.Name, taskID)
	if showErr != nil {
		return api.SessionResponse{}, newHTTPError(404, taskNotFound(taskID))
	}
	sessionID := task.ClaudeSessionID
	if sessionID == "" {
		return api.SessionResponse{}, newHTTPError(
			400, "Task has no Claude session to resume: "+taskID,
		)
	}
	script, launcherErr := s.taskLauncherScript(ctx, resolved, set, taskID)
	if launcherErr != nil {
		return api.SessionResponse{}, launcherErr
	}
	return sessionResponse(resolved, script, sessionID, task.Name), nil
}

// terminateLaunch SIGTERMs the in-flight launch process of a Starting card.
func (s *service) terminateLaunch(
	ctx context.Context, sessionID, itemName string,
) (string, bool) {
	return terminate.TerminateLaunchProcess(ctx, s.deps.Terminator, sessionID, itemName)
}

// terminateResumed SIGTERMs the live claude process pinning sessionID.
func (s *service) terminateResumed(ctx context.Context, sessionID string) bool {
	return terminate.TerminateResumedSession(ctx, s.deps.Terminator, sessionID)
}

// Item kinds a session route can address. The take-over helpers take one of
// these rather than a goal-vs-task boolean, so a third kind needs a branch
// instead of a second flag.
const (
	kindTask  = "task"
	kindGoal  = "goal"
	kindTopic = "topic"
)

// clearStartingMarker finishes the launch record, flags the take-over, and
// clears the durable claude_session_started marker.
func (s *service) clearStartingMarker(
	ctx context.Context,
	vaultCfg vaultconfig.Vault,
	set vaultui.OpSet,
	vault, itemID string,
	kind string,
) error {
	s.deps.Launch.Finish(vault, itemID)
	s.deps.Launch.MarkTakenOver(vault, itemID)
	// A failed clear never fails the take-over: the cleanup sweep converges the
	// file within one pass. The switch is exhaustive over the three kinds on
	// purpose — an unrecognised kind must clear nothing rather than fall through
	// to a task write.
	switch kind {
	case kindGoal:
		_ = set.GoalClear.Execute(ctx, vaultCfg.Path, itemID, "claude_session_started")
	case kindTopic:
		_ = set.TopicClear.Execute(ctx, vaultCfg.Path, itemID, "claude_session_started")
	case kindTask:
		_ = set.ClearField.Execute(ctx, vaultCfg.Path, itemID, "claude_session_started")
	}
	return nil
}

// bindSessionID watches the session-id field for the SIGTERMed launcher's
// compensating clear, re-writing the id whenever it goes missing. It is bounded
// and never fails the take-over.
func (s *service) bindSessionID(
	ctx context.Context,
	vaultCfg vaultconfig.Vault,
	set vaultui.OpSet,
	vault, itemID string,
	kind string,
	sessionID string,
) {
	const polls = 10
	const stableReads = 2
	sawClear := false
	stable := 0
	for i := 0; i < polls; i++ {
		current, err := s.readBoundSessionID(ctx, set, vaultCfg, itemID, kind)
		if err != nil {
			return
		}
		if current == sessionID {
			stable++
			if sawClear && stable >= stableReads {
				return
			}
		} else {
			sawClear = true
			stable = 0
			switch kind {
			case kindGoal:
				_ = set.GoalSet.Execute(
					ctx, vaultCfg.Path, itemID, "claude_session_id", sessionID, "", "", "",
				)
			case kindTopic:
				_ = set.TopicSet.Execute(
					ctx, vaultCfg.Path, itemID, "claude_session_id", sessionID, "", "", "",
				)
			case kindTask:
				_ = set.SetField.Execute(
					ctx, vaultCfg.Path, itemID, "claude_session_id", sessionID, "", "", "", false,
				)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// readBoundSessionID re-reads an item's claude_session_id.
func (s *service) readBoundSessionID(
	ctx context.Context, set vaultui.OpSet, vaultCfg vaultconfig.Vault, itemID, kind string,
) (string, error) {
	switch kind {
	case kindGoal:
		goal, found, err := s.findGoal(ctx, vaultCfg, itemID)
		if err != nil {
			return "", err
		}
		if !found {
			return "", nil
		}
		return goal.ClaudeSessionID, nil
	case kindTopic:
		topic, found, err := s.findTopic(ctx, vaultCfg, itemID)
		if err != nil {
			return "", err
		}
		if !found {
			return "", nil
		}
		return topic.ClaudeSessionID, nil
	case kindTask:
		task, err := set.Show.Execute(ctx, vaultCfg.Path, vaultCfg.Name, itemID)
		if err != nil {
			return "", err
		}
		return task.ClaudeSessionID, nil
	}
	return "", nil
}

// ExecuteTaskCommand runs a task lifecycle command, mirroring
// execute_slash_command.
func (s *service) ExecuteTaskCommand(
	ctx context.Context, vault, taskID string, req api.ExecuteCommandRequest,
) (api.SessionResponse, error) {
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return api.SessionResponse{}, err
	}
	if !ok {
		return api.SessionResponse{}, newHTTPError(500, unknownVault(vault))
	}
	set := s.opsForVault(resolved)
	task, showErr := set.Show.Execute(ctx, resolved.Path, resolved.Name, taskID)
	if showErr != nil {
		return api.SessionResponse{}, newHTTPError(404, taskNotFound(taskID))
	}
	script, launcherErr := s.taskLauncherScript(ctx, resolved, set, taskID)
	if launcherErr != nil {
		return api.SessionResponse{}, launcherErr
	}
	if req.Command == "defer-task" || req.Command == "complete-task" {
		return s.taskFastPath(ctx, resolved, set, vault, taskID, task.Name, req)
	}
	if req.Command != "work-on-task" && req.Command != "create-task" {
		return api.SessionResponse{}, newHTTPError(400, "Unknown command: "+req.Command)
	}
	result, workErr := set.WorkOn.Execute(
		ctx, resolved.Path, taskID, "", resolved.Name, false, resolved.SessionProjectDir,
		cliVault(resolved),
	)
	if workErr != nil {
		if errors.Is(workErr, wrapperapi.ErrSessionLive) {
			return api.SessionResponse{}, newHTTPError(
				409,
				"Claude session is still running — resume from the session modal",
			)
		}
		return api.SessionResponse{}, newHTTPErrorFrom(workErr)
	}
	if result.SessionID == "" {
		return api.SessionResponse{}, newHTTPError(
			500, "vault-cli work-on did not start a claude session: no warnings reported",
		)
	}
	return sessionResponse(resolved, script, result.SessionID, task.Name), nil
}

// taskFastPath runs the vault-cli defer/complete fast path in-process, then
// returns the same SessionResponse the Python subprocess path returns.
func (s *service) taskFastPath(
	ctx context.Context,
	resolved vaultconfig.Vault,
	set vaultui.OpSet,
	vault, taskID, taskTitle string,
	req api.ExecuteCommandRequest,
) (api.SessionResponse, error) {
	var (
		commandStr string
		runErr     error
	)
	if req.Command == "defer-task" {
		tomorrow := time.Now().AddDate(0, 0, 1).Format("2006-01-02")
		commandStr = strings.Join([]string{
			resolved.VaultCLIPath, "task", "defer", taskID, tomorrow,
			"--vault", strings.ToLower(resolved.Name),
		}, " ")
		_, runErr = set.Defer.Execute(ctx, resolved.Path, taskID, tomorrow, resolved.Name)
	} else {
		reason, gate, closeErr := closeoutArgs("completed", req.Reason, req.GateSuccessor)
		if closeErr != nil {
			return api.SessionResponse{}, closeErr
		}
		args := []string{
			resolved.VaultCLIPath, "task", "complete", taskID,
			"--vault", strings.ToLower(resolved.Name),
		}
		if reason != "" {
			args = append(args, "--reason", reason, "--gate-successor", gate)
		}
		commandStr = strings.Join(args, " ")
		_, runErr = set.Complete.Execute(
			ctx, resolved.Path, taskID, resolved.Name, false, reason, gate,
		)
	}
	if runErr != nil {
		return api.SessionResponse{}, newHTTPErrorFrom(runErr)
	}
	// Mark before publishing so a client reacting to the frame never re-fetches
	// stale data; the deferred mark still covers error returns after a partial
	// write, and the extra mark costs at most one extra rebuild.
	s.deps.Publisher.PublishTaskUpdated(ctx, vault, taskID)
	stdout := ""
	success := true
	return api.SessionResponse{
		SessionID:  "",
		Command:    commandStr,
		WorkingDir: resolved.Path,
		TaskTitle:  taskTitle,
		Response:   &stdout,
		Success:    &success,
	}, nil
}

// sessionConflict is the frozen 409 body for overwriting a different valid
// session UUID.
func sessionConflict(taskID, current, storedValue string) *HTTPError {
	if current != "" && sessionresolver.IsUUID(current) && current != storedValue {
		return newHTTPError(
			409,
			"Task "+taskID+" already holds session "+current+"; refusing to overwrite with "+
				storedValue+". Call DELETE /api/tasks/"+taskID+"/session to release it first.",
		)
	}
	return nil
}

// AssignTaskToMe queues a task's assignee write to the configured current user.
// The route answers 202 before the vault is written.
func (s *service) AssignTaskToMe(
	ctx context.Context, vault, taskID string,
) (api.AssignResponse, error) {
	cfg, err := s.deps.Config.Load(ctx)
	if err != nil {
		return api.AssignResponse{}, err
	}
	if cfg.CurrentUser == "" {
		return api.AssignResponse{}, newHTTPError(
			400, "current_user is not configured; cannot assign task",
		)
	}
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return api.AssignResponse{}, err
	}
	if !ok {
		return api.AssignResponse{}, newHTTPError(404, unknownVault(vault))
	}
	// The task-existence read stays on the request path so the frozen 404 body
	// (parity case unknown-task) answers synchronously. No vault-cli write, no
	// Cache.Invalidate, no MarkDirty and no frame happens here.
	if _, showErr := s.opsForVault(resolved).Show.Execute(
		ctx, resolved.Path, resolved.Name, taskID,
	); showErr != nil {
		return api.AssignResponse{}, newHTTPError(404, taskNotFound(taskID))
	}
	assignee := cfg.CurrentUser
	write := func(ctx context.Context) error {
		if setErr := s.opsForVault(resolved).SetField.Execute(
			ctx, resolved.Path, taskID, "assignee", assignee, "", "", "", false,
		); setErr != nil {
			return newHTTPErrorFrom(setErr)
		}
		s.recordPending(resolved, vaultapi.KindTask, taskID, vaultapi.PendingFields{
			Assignee: strPtr(assignee),
		})
		return nil
	}
	if err := s.enqueueWrite(
		ctx, resolved, "task", taskID, write, s.taskWritten(resolved, taskID),
	); err != nil {
		return api.AssignResponse{}, err
	}
	return api.AssignResponse{Status: "success", TaskID: taskID, Assignee: assignee}, nil
}

// UpdatePhase lives in phases.go: the board's drag gesture writes a phase for
// all three kinds through one shared body, and the task-only method this file
// used to carry was the fork that kept goals and topics off the board.

// approveAndQueue approves a task waiting in the inbox. vault-cli's task approve
// writes phase, approved_by and approved_at; this function adds one status
// promotion on top of it — a row still carrying the legacy todo value or the
// queued backlog value becomes next, so the manager sweep's ready-to-start
// bucket keeps offering it (spec 035).
//
// The promotion is one-directional. Every other status is left byte-identical,
// in particular an active in_progress row is never demoted to next: the
// canonical lifecycle runs backlog → next → in_progress → phases → completed,
// and a phase write must not walk it backwards.
func approveAndQueue(
	ctx context.Context,
	resolved vaultconfig.Vault,
	set vaultui.OpSet,
	taskID string,
	currentUser string,
) *HTTPError {
	// Read before approving: the promotion decision keys on the status the row
	// carried on entry. A failed read leaves status empty and writes nothing,
	// which is the safe default — never demote on missing information.
	//
	// The read normalizes the legacy todo value to next, so the condition names
	// next rather than todo: a row on disk as `status: todo` arrives here as
	// next, and writing next is what upgrades it to the canonical value.
	status := ""
	if task, showErr := set.Show.Execute(ctx, resolved.Path, resolved.Name, taskID); showErr == nil {
		status = task.Status
	}
	if _, approveErr := set.Approve.Execute(
		ctx, resolved.Path, taskID, resolved.Name, "operator", "", currentUser,
	); approveErr != nil {
		return newHTTPErrorFrom(approveErr)
	}
	if status == "next" || status == "backlog" {
		if setErr := set.SetField.Execute(
			ctx, resolved.Path, taskID, "status", "next", "", "", "", false,
		); setErr != nil {
			return newHTTPErrorFrom(setErr)
		}
	}
	return nil
}

// approveTask runs the operator's approval for a task waiting in the inbox,
// with the same seven arguments RunTask passes. Approve writes phase: planning,
// approved_by and approved_at; approveAndQueue adds the todo/backlog → next
// promotion it owns. This branch writes no phase or status itself: setting the
// phase alongside the approval would race the approval's own write.
//
// A todo task that already carries an approval record is refused by the
// operation; that case is not worth a request-path read, so it surfaces as an
// asynchronous write_failed frame.
//
// Answers, when present, are recorded before the approval. That order is
// deliberate: if the approval then fails, the task stays at todo with its
// answers recorded — recoverable by dragging the card again, because the answer
// operation replaces an existing answer rather than duplicating it — whereas
// approving first and failing to write the answers would leave a task approved
// with its questions unanswered and nothing prompting a retry.
func (s *service) approveTask(
	ctx context.Context,
	resolved vaultconfig.Vault,
	set vaultui.OpSet,
	taskID string,
	answers []domain.OpenAnswer,
) error {
	cfg, err := s.deps.Config.Load(ctx)
	if err != nil {
		return newHTTPErrorFrom(err)
	}
	if len(answers) > 0 {
		if _, answerErr := set.Answer.Execute(
			ctx, resolved.Path, taskID, resolved.Name, answers,
		); answerErr != nil {
			return newHTTPErrorFrom(answerErr)
		}
	}
	if approveErr := approveAndQueue(ctx, resolved, set, taskID, cfg.CurrentUser); approveErr != nil {
		return approveErr
	}
	return nil
}

// approveOwnerGuard answers 400 when a todo → planning request names no owner,
// so the operator is told before the request is accepted instead of through an
// asynchronous write_failed frame: Approve refuses an ownerless task, and this
// closure runs on the write queue.
//
// It reads the task on the request path to decide, and applies only to the
// todo → planning move — every other transition, and every vault with no
// current_user configured, keeps today's behaviour. A read that fails (an
// unknown task) is not a guard either: that request keeps today's 202 plus the
// queued write's write_failed frame.
//
// It is also where a request carrying answers is refused when the move cannot
// record them: only the todo → planning approval writes answers, so answering
// 202 for any other request would tell the operator their answers were accepted
// while they were discarded.
//
// An answer naming an index the task has no item for is deliberately NOT
// checked here — the operation's own bound stays the single source of truth for
// it, so it surfaces as an asynchronous write_failed frame.
func (s *service) approveOwnerGuard(
	ctx context.Context,
	resolved vaultconfig.Vault,
	taskID, phase string,
	answers []domain.OpenAnswer,
) *HTTPError {
	if len(answers) > 0 && phase != "planning" {
		return newHTTPError(
			400,
			"answers can only be recorded by the todo → planning approval; phase "+
				phase+" discards them",
		)
	}
	if phase != "planning" {
		return nil
	}
	task, showErr := s.opsForVault(resolved).Show.Execute(
		ctx, resolved.Path, resolved.Name, taskID,
	)
	if showErr != nil {
		return nil
	}
	if len(answers) > 0 && !isInboxPhase(task.Phase, task.Status) {
		return newHTTPError(
			400,
			"answers can only be recorded by the todo → planning approval; task "+
				taskID+" is at phase "+task.Phase,
		)
	}
	cfg, err := s.deps.Config.Load(ctx)
	if err != nil {
		return nil
	}
	if task.Assignee != "" || cfg.CurrentUser != "" {
		return nil
	}
	return newHTTPError(
		400,
		"current_user is not configured and the task has no assignee; cannot approve task",
	)
}

// UpdateFlag queues a set or clear of an item's flag (picked-for-today
// marker). Kind selects the frontmatter operation family — "task", "goal" or
// "topic" — and every kind shares one write body: the per-kind fork lives only
// in which operations the kind resolves to, never in the set/clear calls
// themselves. The route answers 202 before the vault is written.
func (s *service) UpdateFlag(
	ctx context.Context, vault, itemID string, req api.UpdateFlagRequest,
) (api.FlagUpdateResponse, error) {
	kind := req.Kind
	if kind == "" {
		kind = "task"
	}
	if guard := requireSafeID(itemID, kind+"_id"); guard != nil {
		return api.FlagUpdateResponse{}, guard
	}
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return api.FlagUpdateResponse{}, err
	}
	if !ok {
		return api.FlagUpdateResponse{}, newHTTPError(404, unknownVault(vault))
	}
	switch kind {
	case "goal":
		if guard := s.requireGoal(ctx, resolved, itemID); guard != nil {
			return api.FlagUpdateResponse{}, guard
		}
	case "topic":
		if guard := s.requireTopic(ctx, resolved, itemID); guard != nil {
			return api.FlagUpdateResponse{}, guard
		}
	}
	target, ok := s.flagTarget(resolved, kind, itemID)
	if !ok {
		return api.FlagUpdateResponse{}, newHTTPError(400, "unknown kind: "+kind)
	}
	flag := true
	if req.Flag != nil {
		flag = *req.Flag
	}
	if kind == "task" && flag && !selftestSkipFlagWrite() {
		if guard := s.flagPhaseGuard(ctx, resolved, itemID); guard != nil {
			return api.FlagUpdateResponse{}, guard
		}
	}
	write := func(ctx context.Context) error {
		if flag && !selftestSkipFlagWrite() {
			if setErr := target.ops.SetField.Execute(
				ctx, resolved.Path, itemID, "flag", "true", "", "",
			); setErr != nil {
				return newHTTPErrorFrom(setErr)
			}
			s.recordPending(resolved, kind, itemID, vaultapi.PendingFields{Flag: boolPtr(true)})
			return nil
		}
		if clearErr := target.ops.ClearField.Execute(
			ctx, resolved.Path, itemID, "flag",
		); clearErr != nil {
			return newHTTPErrorFrom(clearErr)
		}
		s.recordPending(resolved, kind, itemID, vaultapi.PendingFields{Flag: boolPtr(false)})
		return nil
	}
	if err := s.enqueueWrite(
		ctx, resolved, kind, itemID, write, target.written,
	); err != nil {
		return api.FlagUpdateResponse{}, err
	}
	return api.FlagUpdateResponse{Status: "success", TaskID: itemID, Flag: flag}, nil
}

// UpdateTaskStatus queues a task's status update via the task card menu. The
// route answers 202 before the vault is written.
func (s *service) UpdateTaskStatus(
	ctx context.Context, vault, taskID string, req api.UpdateStatusRequest,
) (api.StatusUpdateResponse, error) {
	if guard := requireSafeID(taskID, "task_id"); guard != nil {
		return api.StatusUpdateResponse{}, guard
	}
	reason, gate := "", ""
	if req.Status == "aborted" || req.Status == "completed" {
		var closeErr *HTTPError
		reason, gate, closeErr = closeoutArgs(req.Status, req.Reason, req.GateSuccessor)
		if closeErr != nil {
			return api.StatusUpdateResponse{}, closeErr
		}
	}
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return api.StatusUpdateResponse{}, err
	}
	if !ok {
		return api.StatusUpdateResponse{}, newHTTPError(400, unknownVault(vault))
	}
	write := func(ctx context.Context) error {
		if setErr := s.opsForVault(resolved).SetField.Execute(
			ctx, resolved.Path, taskID, "status", req.Status, reason, gate, "", false,
		); setErr != nil {
			return newHTTPErrorFrom(setErr)
		}
		s.recordPending(resolved, vaultapi.KindTask, taskID, vaultapi.PendingFields{
			Status: strPtr(req.Status),
		})
		return nil
	}
	if err := s.enqueueWrite(
		ctx, resolved, "task", taskID, write, s.taskWritten(resolved, taskID),
	); err != nil {
		return api.StatusUpdateResponse{}, err
	}
	return api.StatusUpdateResponse{Status: "success", TaskID: taskID, NewStatus: req.Status}, nil
}

// ClearTaskSession queues a clear of a task's claude_session_id and started
// marker. The route answers 202 before the vault is written.
// ClearTaskSession queues a clear of the task's session binding, serialized on
// the same per-card lock as Start new.
func (s *service) ClearTaskSession(
	ctx context.Context, vault, taskID string,
) (api.SessionClearResponse, error) {
	release := s.startNew.lock("task|" + vault + "|" + taskID)
	defer release()
	return s.clearTaskSession(ctx, vault, taskID)
}

func (s *service) clearTaskSession(
	ctx context.Context, vault, taskID string,
) (api.SessionClearResponse, error) {
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return api.SessionClearResponse{}, err
	}
	if !ok {
		return api.SessionClearResponse{}, newHTTPError(500, unknownVault(vault))
	}
	write := func(ctx context.Context) error {
		set := s.opsForVault(resolved)
		// A clear can fail for many reasons — a refused field, an unreachable
		// writer, a guard. Only a genuine miss is a 404; everything else carries
		// its own message. Replacing every cause with "Task not found" is what
		// made a live clear failure undiagnosable.
		if clearErr := set.ClearField.Execute(
			ctx, resolved.Path, taskID, "claude_session_id",
		); clearErr != nil {
			return clearFailure(clearErr, taskID)
		}
		if clearErr := set.ClearField.Execute(
			ctx, resolved.Path, taskID, "claude_session_started",
		); clearErr != nil {
			return clearFailure(clearErr, taskID)
		}
		s.recordPending(resolved, vaultapi.KindTask, taskID, vaultapi.PendingFields{
			ClaudeSessionID: strPtr(""),
		})
		return nil
	}
	if err := s.enqueueWrite(
		ctx, resolved, "task", taskID, write, s.itemWrittenSilently(resolved, taskID),
	); err != nil {
		return api.SessionClearResponse{}, err
	}
	return api.SessionClearResponse{Status: "success", TaskID: taskID}, nil
}

// SetTaskSession queues a write of a task's claude_session_id, resolving
// display names to UUIDs eagerly and refusing to overwrite a different valid
// UUID. The route answers 202 before the vault is written.
// SetTaskSession queues a write of the task's session binding, serialized on
// the same per-card lock as Start new.
func (s *service) SetTaskSession(
	ctx context.Context, vault, taskID string, req api.UpdateSessionRequest,
) (api.SessionSetResponse, error) {
	release := s.startNew.lock("task|" + vault + "|" + taskID)
	defer release()
	return s.setTaskSession(ctx, vault, taskID, req)
}

func (s *service) setTaskSession(
	ctx context.Context, vault, taskID string, req api.UpdateSessionRequest,
) (api.SessionSetResponse, error) {
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return api.SessionSetResponse{}, err
	}
	if !ok {
		return api.SessionSetResponse{}, newHTTPError(404, unknownVault(vault))
	}
	storedValue := req.ClaudeSessionID
	if !sessionresolver.IsUUID(storedValue) {
		if s.deps.LiveNames != nil {
			names, known := s.deps.LiveNames(ctx)
			if known {
				if resolvedID, found := sessionresolver.ResolveSessionID(
					ctx, storedValue, names,
				); found {
					storedValue = resolvedID
				}
			}
		} else {
			// Without a live-name source the name→UUID lookup cannot run, so the
			// display name is stored verbatim. Say so rather than dropping it
			// silently.
			glog.Warningf(
				"[Mutations] No live-name source is wired: storing session name %q verbatim",
				storedValue,
			)
		}
	}
	// The different-session conflict read stays on the request path, without
	// the lock, so the frozen 409 body (parity case set-task-session-conflict)
	// answers synchronously. No vault-cli write, no Cache.Invalidate, no
	// MarkDirty and no frame happens here.
	task, showErr := s.opsForVault(resolved).Show.Execute(
		ctx, resolved.Path, resolved.Name, taskID,
	)
	if showErr != nil {
		return api.SessionSetResponse{}, newHTTPErrorFrom(showErr)
	}
	if conflict := sessionConflict(taskID, task.ClaudeSessionID, storedValue); conflict != nil {
		return api.SessionSetResponse{}, conflict
	}
	write := func(ctx context.Context) error {
		release, lockErr := s.deps.Locks.Lock(ctx, resolved.Name, taskID)
		if lockErr != nil {
			return newHTTPErrorFrom(lockErr)
		}
		defer release()
		set := s.opsForVault(resolved)
		current, readErr := set.Show.Execute(ctx, resolved.Path, resolved.Name, taskID)
		if readErr != nil {
			return newHTTPErrorFrom(readErr)
		}
		if conflict := sessionConflict(taskID, current.ClaudeSessionID, storedValue); conflict != nil {
			return conflict
		}
		if setErr := set.SetField.Execute(
			ctx, resolved.Path, taskID, "claude_session_id", storedValue, "", "", "", false,
		); setErr != nil {
			return newHTTPErrorFrom(setErr)
		}
		s.recordPending(resolved, vaultapi.KindTask, taskID, vaultapi.PendingFields{
			ClaudeSessionID: strPtr(storedValue),
		})
		return nil
	}
	if err := s.enqueueWrite(
		ctx, resolved, "task", taskID, write, s.itemWrittenSilently(resolved, taskID),
	); err != nil {
		return api.SessionSetResponse{}, err
	}
	return api.SessionSetResponse{
		Status: "success", TaskID: taskID, ClaudeSessionID: storedValue,
	}, nil
}
