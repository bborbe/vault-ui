// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations

import (
	"context"
	"time"

	"github.com/bborbe/errors"

	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// goalNotFound is the Python 404 text for a missing goal on the run route.
func goalNotFound(goalID string) string { return "Goal not found: " + goalID }

// RunGoal starts a Claude session for a goal, mirroring run_goal.
// RunGoal launches or resumes the goal's Claude session, serialized with every
// other session-binding mutation on the goal's per-card lock.
func (s *service) RunGoal(ctx context.Context, vault, goalID string) (api.SessionResponse, error) {
	release := s.startNew.lock("goal|" + vault + "|" + goalID)
	defer release()
	return s.runGoal(ctx, vault, goalID)
}

func (s *service) runGoal(ctx context.Context, vault, goalID string) (api.SessionResponse, error) {
	if guard := requireSafeID(goalID, "goal_id"); guard != nil {
		return api.SessionResponse{}, guard
	}
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return api.SessionResponse{}, err
	}
	if !ok {
		return api.SessionResponse{}, newHTTPError(500, unknownVault(vault))
	}
	goal, found, err := s.findGoal(ctx, resolved, goalID)
	if err != nil {
		return api.SessionResponse{}, newHTTPErrorFrom(err)
	}
	if !found {
		return api.SessionResponse{}, newHTTPError(404, goalNotFound(goalID))
	}
	set := s.opsForVault(resolved)
	s.deps.Launch.Begin(vault, goalID, "goal")
	// Start marks the row `running` before the headless turn blocks, so a request
	// lost mid-turn still leaves the field the tick reads to reopen the session.
	// Every error path below clears it again.
	if err := set.GoalSet.Execute(
		ctx, resolved.Path, goalID, "running", "true", "", "", "",
	); err != nil {
		s.deps.Launch.Finish(vault, goalID)
		return api.SessionResponse{}, newHTTPErrorFrom(err)
	}
	if err := set.GoalSet.Execute(
		ctx, resolved.Path, goalID, "claude_session_started", sessionStartedMarker(), "", "", "",
	); err != nil {
		_ = set.GoalClear.Execute(ctx, resolved.Path, goalID, "running")
		s.deps.Launch.Finish(vault, goalID)
		return api.SessionResponse{}, newHTTPErrorFrom(err)
	}
	result, workErr := set.GoalWorkOn.Execute(
		ctx, resolved.Path, goalID, "", resolved.Name, false, resolved.SessionProjectDir,
		cliVault(resolved),
	)
	if workErr != nil {
		_ = set.GoalClear.Execute(ctx, resolved.Path, goalID, "claude_session_started")
		_ = set.GoalClear.Execute(ctx, resolved.Path, goalID, "running")
		s.deps.Launch.Finish(vault, goalID)
		if s.deps.Launch.WasTakenOver(vault, goalID) {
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
	s.deps.Launch.Finish(vault, goalID)
	_ = set.GoalClear.Execute(ctx, resolved.Path, goalID, "claude_session_started")
	if result.SessionID == "" {
		_ = set.GoalClear.Execute(ctx, resolved.Path, goalID, "running")
		return api.SessionResponse{}, newHTTPError(
			500, "vault-cli goal work-on did not start a claude session: no warnings reported",
		)
	}
	return sessionResponse(resolved, resolved.ClaudeScript, result.SessionID, goal.Name), nil
}

// JumpGoal activates the WezTerm pane a live goal's manager session runs in,
// mirroring JumpTask. sameOrigin carries the handler's same-origin verdict.
func (s *service) JumpGoal(ctx context.Context, vault, goalID string, sameOrigin bool) error {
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
	goal, found, err := s.findGoal(ctx, resolved, goalID)
	if err != nil {
		return newHTTPErrorFrom(err)
	}
	if !found {
		return newHTTPError(404, goalNotFound(goalID))
	}
	return s.jumpToSession(ctx, goal.ClaudeSessionID)
}

// TakeOverGoal terminates a live or starting goal session and returns the
// resume command, mirroring take_over_goal.
func (s *service) TakeOverGoal(
	ctx context.Context, vault, goalID string,
) (api.SessionResponse, error) {
	if guard := requireSafeID(goalID, "goal_id"); guard != nil {
		return api.SessionResponse{}, guard
	}
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return api.SessionResponse{}, err
	}
	if !ok {
		return api.SessionResponse{}, newHTTPError(500, unknownVault(vault))
	}
	goal, found, err := s.findGoal(ctx, resolved, goalID)
	if err != nil {
		return api.SessionResponse{}, newHTTPErrorFrom(err)
	}
	if !found {
		return api.SessionResponse{}, newHTTPError(404, goalNotFound(goalID))
	}
	set := s.opsForVault(resolved)
	sessionID := goal.ClaudeSessionID
	terminated := false
	if s.startingMarker(vault, goalID, "") != "" {
		var resolvedID string
		resolvedID, terminated = s.terminateLaunch(ctx, sessionID, goal.Name)
		if resolvedID != "" {
			sessionID = resolvedID
		}
		if err := s.clearStartingMarker(ctx, resolved, set, vault, goalID, kindGoal); err != nil {
			return api.SessionResponse{}, err
		}
		if sessionID != "" {
			s.bindSessionID(ctx, resolved, set, vault, goalID, kindGoal, sessionID)
		}
		if sessionID == "" {
			return api.SessionResponse{}, newHTTPError(
				400,
				"Goal has no Claude session to resume: "+goalID+
					" (launch marker cleared — the card is back to Start)",
			)
		}
	} else {
		if sessionID == "" {
			return api.SessionResponse{}, newHTTPError(
				400, "Goal has no Claude session to take over: "+goalID,
			)
		}
		terminated = s.terminateResumed(ctx, sessionID)
	}
	response := sessionResponse(resolved, resolved.ClaudeScript, sessionID, goal.Name)
	response.Terminated = &terminated
	return response, nil
}

// UpdateGoalStatus queues a goal's status update (drag-and-drop on the Goals
// view). The route answers 202 before the vault is written.
func (s *service) UpdateGoalStatus(
	ctx context.Context, vault, goalID string, req api.UpdateStatusRequest,
) (api.StatusUpdateResponse, error) {
	if guard := requireSafeID(goalID, "goal_id"); guard != nil {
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
	if guard := s.requireGoal(ctx, resolved, goalID); guard != nil {
		return api.StatusUpdateResponse{}, guard
	}
	write := func(ctx context.Context) error {
		if setErr := s.opsForVault(resolved).GoalSet.Execute(
			ctx, resolved.Path, goalID, "status", req.Status, reason, gate, "",
		); setErr != nil {
			return newHTTPErrorFrom(setErr)
		}
		s.recordPending(resolved, vaultapi.KindGoal, goalID, vaultapi.PendingFields{
			Status: strPtr(req.Status),
		})
		return nil
	}
	if err := s.enqueueWrite(
		ctx, resolved, "goal", goalID, write, s.goalWritten(resolved, goalID),
	); err != nil {
		return api.StatusUpdateResponse{}, err
	}
	return api.StatusUpdateResponse{Status: "success", GoalID: goalID, NewStatus: req.Status}, nil
}

// ExecuteGoalCommand runs a goal lifecycle command (complete-goal/defer-goal).
func (s *service) ExecuteGoalCommand(
	ctx context.Context, vault, goalID string, req api.ExecuteCommandRequest,
) (api.GoalCommandResponse, error) {
	if guard := requireSafeID(goalID, "goal_id"); guard != nil {
		return api.GoalCommandResponse{}, guard
	}
	if req.Command != "complete-goal" && req.Command != "defer-goal" {
		return api.GoalCommandResponse{}, newHTTPError(400, "Unknown command: "+req.Command)
	}
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return api.GoalCommandResponse{}, err
	}
	if !ok {
		return api.GoalCommandResponse{}, newHTTPError(400, unknownVault(vault))
	}
	if guard := s.requireGoal(ctx, resolved, goalID); guard != nil {
		return api.GoalCommandResponse{}, guard
	}
	set := s.opsForVault(resolved)
	var runErr error
	if req.Command == "defer-goal" {
		tomorrow := time.Now().AddDate(0, 0, 1).Format("2006-01-02")
		_, runErr = set.GoalDefer.Execute(ctx, resolved.Path, goalID, tomorrow, resolved.Name)
	} else {
		reason, gate, closeErr := closeoutArgs("completed", req.Reason, req.GateSuccessor)
		if closeErr != nil {
			return api.GoalCommandResponse{}, closeErr
		}
		_, runErr = set.GoalComplete.Execute(
			ctx, resolved.Path, goalID, resolved.Name, false, reason, gate,
		)
	}
	if runErr != nil {
		return api.GoalCommandResponse{}, newHTTPErrorFrom(runErr)
	}
	// Mark before publishing so a client reacting to the frame never re-fetches
	// stale data; the deferred mark still covers error returns after a partial
	// write, and the extra mark costs at most one extra rebuild.
	s.deps.Publisher.PublishGoalUpdated(ctx, vault, goalID)
	return api.GoalCommandResponse{Status: "success", GoalID: goalID, Command: req.Command}, nil
}

// AssignGoalToMe queues a goal's assignee write to the configured current user.
// The route answers 202 before the vault is written.
func (s *service) AssignGoalToMe(
	ctx context.Context, vault, goalID string,
) (api.AssignResponse, error) {
	if guard := requireSafeID(goalID, "goal_id"); guard != nil {
		return api.AssignResponse{}, guard
	}
	cfg, err := s.deps.Config.Load(ctx)
	if err != nil {
		return api.AssignResponse{}, err
	}
	if cfg.CurrentUser == "" {
		return api.AssignResponse{}, newHTTPError(
			400, "current_user is not configured; cannot assign goal",
		)
	}
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return api.AssignResponse{}, err
	}
	if !ok {
		return api.AssignResponse{}, newHTTPError(404, unknownVault(vault))
	}
	if guard := s.requireGoal(ctx, resolved, goalID); guard != nil {
		return api.AssignResponse{}, guard
	}
	assignee := cfg.CurrentUser
	write := func(ctx context.Context) error {
		if setErr := s.opsForVault(resolved).GoalSet.Execute(
			ctx, resolved.Path, goalID, "assignee", assignee, "", "", "",
		); setErr != nil {
			return newHTTPErrorFrom(setErr)
		}
		s.recordPending(resolved, vaultapi.KindGoal, goalID, vaultapi.PendingFields{
			Assignee: strPtr(assignee),
		})
		return nil
	}
	if err := s.enqueueWrite(
		ctx, resolved, "goal", goalID, write, s.goalWritten(resolved, goalID),
	); err != nil {
		return api.AssignResponse{}, err
	}
	return api.AssignResponse{Status: "success", GoalID: goalID, Assignee: assignee}, nil
}

// ClearGoalSession queues a clear of a goal's claude_session_id (Reset
// Session). The route answers 202 before the vault is written.
// ClearGoalSession queues a clear of the goal's session binding, serialized on
// the same per-card lock as Start new.
func (s *service) ClearGoalSession(
	ctx context.Context, vault, goalID string,
) (api.SessionClearResponse, error) {
	release := s.startNew.lock("goal|" + vault + "|" + goalID)
	defer release()
	return s.clearGoalSession(ctx, vault, goalID)
}

func (s *service) clearGoalSession(
	ctx context.Context, vault, goalID string,
) (api.SessionClearResponse, error) {
	if guard := requireSafeID(goalID, "goal_id"); guard != nil {
		return api.SessionClearResponse{}, guard
	}
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return api.SessionClearResponse{}, err
	}
	if !ok {
		return api.SessionClearResponse{}, newHTTPError(400, unknownVault(vault))
	}
	if guard := s.requireGoal(ctx, resolved, goalID); guard != nil {
		return api.SessionClearResponse{}, guard
	}
	write := func(ctx context.Context) error {
		set := s.opsForVault(resolved)
		if clearErr := set.GoalClear.Execute(
			ctx, resolved.Path, goalID, "claude_session_id",
		); clearErr != nil {
			return newHTTPErrorFrom(clearErr)
		}
		// Best-effort: the id clear already succeeded, so a failure here
		// self-heals on the next cleanup pass rather than failing the reset.
		_ = set.GoalClear.Execute(ctx, resolved.Path, goalID, "claude_session_started")
		s.recordPending(resolved, vaultapi.KindGoal, goalID, vaultapi.PendingFields{
			ClaudeSessionID: strPtr(""),
		})
		return nil
	}
	if err := s.enqueueWrite(
		ctx, resolved, "goal", goalID, write, s.goalWritten(resolved, goalID),
	); err != nil {
		return api.SessionClearResponse{}, err
	}
	return api.SessionClearResponse{Status: "success", GoalID: goalID}, nil
}
