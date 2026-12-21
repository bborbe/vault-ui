// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations

import (
	"context"

	"github.com/bborbe/errors"

	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/vaultconfig"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// topicNotFound is the 404 text for a missing topic on the session routes,
// matching the read side's TopicNotFoundError.
func topicNotFound(topicID string) string { return "Topic not found: " + topicID }

// RunTopic starts a Claude session for a topic, mirroring RunGoal.
// RunTopic launches or resumes the topic's Claude session, serialized with
// every other session-binding mutation on the topic's per-card lock.
func (s *service) RunTopic(ctx context.Context, vault, topicID string) (api.SessionResponse, error) {
	release := s.startNew.lock("topic|" + vault + "|" + topicID)
	defer release()
	return s.runTopic(ctx, vault, topicID)
}

func (s *service) runTopic(ctx context.Context, vault, topicID string) (api.SessionResponse, error) {
	if guard := requireSafeID(topicID, "topic_id"); guard != nil {
		return api.SessionResponse{}, guard
	}
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return api.SessionResponse{}, err
	}
	if !ok {
		return api.SessionResponse{}, newHTTPError(500, unknownVault(vault))
	}
	topic, found, err := s.findTopic(ctx, resolved, topicID)
	if err != nil {
		return api.SessionResponse{}, newHTTPErrorFrom(err)
	}
	if !found {
		return api.SessionResponse{}, newHTTPError(404, topicNotFound(topicID))
	}
	set := s.opsForVault(resolved)
	s.deps.Launch.Begin(vault, topicID, kindTopic)
	// Start marks the row `running` before the headless turn blocks, so a request
	// lost mid-turn still leaves the field the tick reads to reopen the session.
	// Every error path below clears it again.
	if err := set.TopicSet.Execute(
		ctx, resolved.Path, topicID, "running", "true", "", "", "",
	); err != nil {
		s.deps.Launch.Finish(vault, topicID)
		return api.SessionResponse{}, newHTTPErrorFrom(err)
	}
	if err := set.TopicSet.Execute(
		ctx, resolved.Path, topicID, "claude_session_started", sessionStartedMarker(), "", "", "",
	); err != nil {
		_ = set.TopicClear.Execute(ctx, resolved.Path, topicID, "running")
		s.deps.Launch.Finish(vault, topicID)
		return api.SessionResponse{}, newHTTPErrorFrom(err)
	}
	result, workErr := set.TopicWorkOn.Execute(
		ctx, resolved.Path, topicID, "", resolved.Name, false, resolved.SessionProjectDir,
		cliVault(resolved),
	)
	if workErr != nil {
		_ = set.TopicClear.Execute(ctx, resolved.Path, topicID, "claude_session_started")
		_ = set.TopicClear.Execute(ctx, resolved.Path, topicID, "running")
		s.deps.Launch.Finish(vault, topicID)
		if s.deps.Launch.WasTakenOver(vault, topicID) {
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
	s.deps.Launch.Finish(vault, topicID)
	_ = set.TopicClear.Execute(ctx, resolved.Path, topicID, "claude_session_started")
	if result.SessionID == "" {
		_ = set.TopicClear.Execute(ctx, resolved.Path, topicID, "running")
		return api.SessionResponse{}, newHTTPError(
			500, "vault-cli topic work-on did not start a claude session: no warnings reported",
		)
	}
	return sessionResponse(resolved, resolved.ClaudeScript, result.SessionID, topic.Name), nil
}

// JumpTopic activates the WezTerm pane a live topic's manager session runs in,
// mirroring JumpTask. sameOrigin carries the handler's same-origin verdict.
func (s *service) JumpTopic(ctx context.Context, vault, topicID string, sameOrigin bool) error {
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
	topic, found, err := s.findTopic(ctx, resolved, topicID)
	if err != nil {
		return newHTTPErrorFrom(err)
	}
	if !found {
		return newHTTPError(404, topicNotFound(topicID))
	}
	return s.jumpToSession(ctx, topic.ClaudeSessionID)
}

// TakeOverTopic terminates a live or starting topic session and returns the
// resume command, mirroring TakeOverGoal.
func (s *service) TakeOverTopic(
	ctx context.Context, vault, topicID string,
) (api.SessionResponse, error) {
	if guard := requireSafeID(topicID, "topic_id"); guard != nil {
		return api.SessionResponse{}, guard
	}
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return api.SessionResponse{}, err
	}
	if !ok {
		return api.SessionResponse{}, newHTTPError(500, unknownVault(vault))
	}
	topic, found, err := s.findTopic(ctx, resolved, topicID)
	if err != nil {
		return api.SessionResponse{}, newHTTPErrorFrom(err)
	}
	if !found {
		return api.SessionResponse{}, newHTTPError(404, topicNotFound(topicID))
	}
	set := s.opsForVault(resolved)
	sessionID := topic.ClaudeSessionID
	terminated := false
	// The status cache indexes Themes/Objectives/Goals/Tasks only, so a topic's
	// claude_session_started is never in it and startingMarker would fall through
	// to an empty file fallback on every take-over — routing an in-flight launch
	// down the resume branch. Read the page's own marker instead.
	fileMarker := ""
	if show, showErr := set.TopicShow.Execute(
		ctx, resolved.Path, resolved.Name, topicID,
	); showErr == nil {
		fileMarker = show.Fields["claude_session_started"]
	}
	if s.startingMarker(vault, topicID, fileMarker) != "" {
		var resolvedID string
		resolvedID, terminated = s.terminateLaunch(ctx, sessionID, topic.Name)
		if resolvedID != "" {
			sessionID = resolvedID
		}
		if err := s.clearStartingMarker(ctx, resolved, set, vault, topicID, kindTopic); err != nil {
			return api.SessionResponse{}, err
		}
		if sessionID != "" {
			s.bindSessionID(ctx, resolved, set, vault, topicID, kindTopic, sessionID)
		}
		if sessionID == "" {
			return api.SessionResponse{}, newHTTPError(
				400,
				"Topic has no Claude session to resume: "+topicID+
					" (launch marker cleared — the card is back to Start)",
			)
		}
	} else {
		if sessionID == "" {
			return api.SessionResponse{}, newHTTPError(
				400, "Topic has no Claude session to take over: "+topicID,
			)
		}
		terminated = s.terminateResumed(ctx, sessionID)
	}
	response := sessionResponse(resolved, resolved.ClaudeScript, sessionID, topic.Name)
	response.Terminated = &terminated
	return response, nil
}

// topicWritten is taskWritten and goalWritten for a publishing topic route:
// status cache, per-file page-index dirty mark, then the topic update frame.
func (s *service) topicWritten(
	vault vaultconfig.Vault, topicID string,
) func(context.Context) {
	return func(ctx context.Context) {
		s.refreshSource(ctx)
		s.deps.Publisher.PublishTopicUpdated(ctx, vault.Name, topicID)
	}
}

// UpdateTopicStatus queues a topic's status update (Abort / Hold / Resume from
// the Topics view's card menu), mirroring UpdateGoalStatus. The route answers
// 202 before the vault is written.
func (s *service) UpdateTopicStatus(
	ctx context.Context, vault, topicID string, req api.UpdateStatusRequest,
) (api.StatusUpdateResponse, error) {
	if guard := requireSafeID(topicID, "topic_id"); guard != nil {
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
	if guard := s.requireTopic(ctx, resolved, topicID); guard != nil {
		return api.StatusUpdateResponse{}, guard
	}
	write := func(ctx context.Context) error {
		if setErr := s.opsForVault(resolved).TopicSet.Execute(
			ctx, resolved.Path, topicID, "status", req.Status, reason, gate, "",
		); setErr != nil {
			return newHTTPErrorFrom(setErr)
		}
		s.recordPending(resolved, vaultapi.KindTopic, topicID, vaultapi.PendingFields{
			Status: strPtr(req.Status),
		})
		return nil
	}
	if err := s.enqueueWrite(
		ctx, resolved, kindTopic, topicID, write, s.topicWritten(resolved, topicID),
	); err != nil {
		return api.StatusUpdateResponse{}, err
	}
	return api.StatusUpdateResponse{Status: "success", TopicID: topicID, NewStatus: req.Status}, nil
}

// ExecuteTopicCommand runs a topic lifecycle command (complete-topic /
// defer-topic), mirroring ExecuteGoalCommand.
func (s *service) ExecuteTopicCommand(
	ctx context.Context, vault, topicID string, req api.ExecuteCommandRequest,
) (api.TopicCommandResponse, error) {
	if guard := requireSafeID(topicID, "topic_id"); guard != nil {
		return api.TopicCommandResponse{}, guard
	}
	if req.Command != "complete-topic" && req.Command != "defer-topic" {
		return api.TopicCommandResponse{}, newHTTPError(400, "Unknown command: "+req.Command)
	}
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return api.TopicCommandResponse{}, err
	}
	if !ok {
		return api.TopicCommandResponse{}, newHTTPError(400, unknownVault(vault))
	}
	if guard := s.requireTopic(ctx, resolved, topicID); guard != nil {
		return api.TopicCommandResponse{}, guard
	}
	set := s.opsForVault(resolved)
	var runErr error
	if req.Command == "defer-topic" {
		tomorrow := s.deps.Clock.Now().AddDate(0, 0, 1).Time().Format("2006-01-02")
		_, runErr = set.TopicDefer.Execute(ctx, resolved.Path, topicID, tomorrow, resolved.Name)
	} else {
		_, runErr = set.TopicComplete.Execute(ctx, resolved.Path, topicID, resolved.Name)
	}
	if runErr != nil {
		return api.TopicCommandResponse{}, newHTTPErrorFrom(runErr)
	}
	s.deps.Publisher.PublishTopicUpdated(ctx, vault, topicID)
	return api.TopicCommandResponse{Status: "success", TopicID: topicID, Command: req.Command}, nil
}

// AssignTopicToMe queues a topic's assignee write to the configured current
// user, mirroring AssignGoalToMe. The route answers 202 before the vault is
// written.
func (s *service) AssignTopicToMe(
	ctx context.Context, vault, topicID string,
) (api.AssignResponse, error) {
	if guard := requireSafeID(topicID, "topic_id"); guard != nil {
		return api.AssignResponse{}, guard
	}
	cfg, err := s.deps.Config.Load(ctx)
	if err != nil {
		return api.AssignResponse{}, err
	}
	if cfg.CurrentUser == "" {
		return api.AssignResponse{}, newHTTPError(
			400, "current_user is not configured; cannot assign topic",
		)
	}
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return api.AssignResponse{}, err
	}
	if !ok {
		return api.AssignResponse{}, newHTTPError(404, unknownVault(vault))
	}
	if guard := s.requireTopic(ctx, resolved, topicID); guard != nil {
		return api.AssignResponse{}, guard
	}
	assignee := cfg.CurrentUser
	write := func(ctx context.Context) error {
		if setErr := s.opsForVault(resolved).TopicSet.Execute(
			ctx, resolved.Path, topicID, "assignee", assignee, "", "", "",
		); setErr != nil {
			return newHTTPErrorFrom(setErr)
		}
		s.recordPending(resolved, vaultapi.KindTopic, topicID, vaultapi.PendingFields{
			Assignee: strPtr(assignee),
		})
		return nil
	}
	if err := s.enqueueWrite(
		ctx, resolved, kindTopic, topicID, write, s.topicWritten(resolved, topicID),
	); err != nil {
		return api.AssignResponse{}, err
	}
	return api.AssignResponse{Status: "success", TopicID: topicID, Assignee: assignee}, nil
}

// ClearTopicSession queues a clear of a topic's claude_session_id (Reset
// Session), mirroring ClearGoalSession. The route answers 202 before the vault
// is written.
// ClearTopicSession queues a clear of the topic's session binding, serialized
// on the same per-card lock as Start new.
func (s *service) ClearTopicSession(
	ctx context.Context, vault, topicID string,
) (api.SessionClearResponse, error) {
	release := s.startNew.lock("topic|" + vault + "|" + topicID)
	defer release()
	return s.clearTopicSession(ctx, vault, topicID)
}

func (s *service) clearTopicSession(
	ctx context.Context, vault, topicID string,
) (api.SessionClearResponse, error) {
	if guard := requireSafeID(topicID, "topic_id"); guard != nil {
		return api.SessionClearResponse{}, guard
	}
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return api.SessionClearResponse{}, err
	}
	if !ok {
		return api.SessionClearResponse{}, newHTTPError(400, unknownVault(vault))
	}
	if guard := s.requireTopic(ctx, resolved, topicID); guard != nil {
		return api.SessionClearResponse{}, guard
	}
	write := func(ctx context.Context) error {
		set := s.opsForVault(resolved)
		if clearErr := set.TopicClear.Execute(
			ctx, resolved.Path, topicID, "claude_session_id",
		); clearErr != nil {
			return newHTTPErrorFrom(clearErr)
		}
		// Best-effort, as for goals: a stale marker self-heals on the next pass.
		_ = set.TopicClear.Execute(ctx, resolved.Path, topicID, "claude_session_started")
		s.recordPending(resolved, vaultapi.KindTopic, topicID, vaultapi.PendingFields{
			ClaudeSessionID: strPtr(""),
		})
		return nil
	}
	if err := s.enqueueWrite(
		ctx, resolved, kindTopic, topicID, write, s.topicWritten(resolved, topicID),
	); err != nil {
		return api.SessionClearResponse{}, err
	}
	return api.SessionClearResponse{Status: "success", TopicID: topicID}, nil
}
