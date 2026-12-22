// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations

import (
	"context"

	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/vaultconfig"
)

// kindTopic is the item kind for topic routes.
const kindTopic = "topic"

// topicNotFound is the 404 text for a missing topic on the session routes,
// matching the read side's TopicNotFoundError.
func topicNotFound(topicID string) string { return "Topic not found: " + topicID }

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
func (s *service) ClearTopicSession(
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
