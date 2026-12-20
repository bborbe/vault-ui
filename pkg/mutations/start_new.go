// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations

import (
	"context"

	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// Start new replaces a card's recorded session binding with a fresh session.
//
// The existing Run path resumes a recorded `claude_session_id`; when the
// wrapper has proven that transcript missing a resume can never succeed, so
// the card offers Start new instead. The operation:
//
//  1. re-reads the page and refuses with 409 when the recorded id is no longer
//     the expected one (the card was rendered from a stale binding);
//  2. clears the recorded id and launch marker so the Run path starts fresh;
//  3. launches the fresh session through the normal Run path;
//  4. restores the previous binding when the launch fails, so a failed start
//     loses nothing.
//
// The old id stays on the page until the operator chooses Start new; nothing
// here clears it automatically.

// StartNewGoal replaces a goal's recorded session binding with a fresh session.
func (s *service) StartNewGoal(
	ctx context.Context, vault, goalID, expectedSessionID string,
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
	if expectedSessionID != "" && goal.ClaudeSessionID != expectedSessionID {
		return api.SessionResponse{}, newHTTPError(
			409, "session binding changed since the card was rendered — reload the board",
		)
	}
	if goal.ClaudeSessionID == "" {
		return s.RunGoal(ctx, vault, goalID)
	}
	old := goal.ClaudeSessionID
	set := s.opsForVault(resolved)
	if clearErr := set.GoalClear.Execute(
		ctx, resolved.Path, goalID, "claude_session_id",
	); clearErr != nil {
		return api.SessionResponse{}, newHTTPErrorFrom(clearErr)
	}
	_ = set.GoalClear.Execute(ctx, resolved.Path, goalID, "claude_session_started")
	s.recordPending(resolved, vaultapi.KindGoal, goalID, vaultapi.PendingFields{
		ClaudeSessionID: strPtr(""),
	})
	response, runErr := s.RunGoal(ctx, vault, goalID)
	if runErr != nil {
		// A failed fresh start must not lose the previous binding.
		_ = set.GoalSet.Execute(
			ctx, resolved.Path, goalID, "claude_session_id", old, "", "", "",
		)
		s.recordPending(resolved, vaultapi.KindGoal, goalID, vaultapi.PendingFields{
			ClaudeSessionID: strPtr(old),
		})
		return api.SessionResponse{}, runErr
	}
	return response, nil
}

// StartNewTask replaces a task's recorded session binding with a fresh session.
func (s *service) StartNewTask(
	ctx context.Context, vault, taskID, expectedSessionID string,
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
	if expectedSessionID != "" && task.ClaudeSessionID != expectedSessionID {
		return api.SessionResponse{}, newHTTPError(
			409, "session binding changed since the card was rendered — reload the board",
		)
	}
	if task.ClaudeSessionID == "" {
		return s.RunTask(ctx, vault, taskID)
	}
	old := task.ClaudeSessionID
	if clearErr := set.ClearField.Execute(
		ctx, resolved.Path, taskID, "claude_session_id",
	); clearErr != nil {
		return api.SessionResponse{}, clearFailure(clearErr, taskID)
	}
	_ = set.ClearField.Execute(ctx, resolved.Path, taskID, "claude_session_started")
	s.recordPending(resolved, vaultapi.KindTask, taskID, vaultapi.PendingFields{
		ClaudeSessionID: strPtr(""),
	})
	response, runErr := s.RunTask(ctx, vault, taskID)
	if runErr != nil {
		// A failed fresh start must not lose the previous binding.
		_ = set.SetField.Execute(
			ctx, resolved.Path, taskID, "claude_session_id", old, "", "", "", false,
		)
		s.recordPending(resolved, vaultapi.KindTask, taskID, vaultapi.PendingFields{
			ClaudeSessionID: strPtr(old),
		})
		return api.SessionResponse{}, runErr
	}
	return response, nil
}

// StartNewTopic replaces a topic's recorded session binding with a fresh session.
func (s *service) StartNewTopic(
	ctx context.Context, vault, topicID, expectedSessionID string,
) (api.SessionResponse, error) {
	if guard := requireSafeID(topicID, "topic_id"); guard != nil {
		return api.SessionResponse{}, guard
	}
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return api.SessionResponse{}, err
	}
	if !ok {
		return api.SessionResponse{}, newHTTPError(400, unknownVault(vault))
	}
	topic, found, err := s.findTopic(ctx, resolved, topicID)
	if err != nil {
		return api.SessionResponse{}, newHTTPErrorFrom(err)
	}
	if !found {
		return api.SessionResponse{}, newHTTPError(404, topicNotFound(topicID))
	}
	if expectedSessionID != "" && topic.ClaudeSessionID != expectedSessionID {
		return api.SessionResponse{}, newHTTPError(
			409, "session binding changed since the card was rendered — reload the board",
		)
	}
	if topic.ClaudeSessionID == "" {
		return s.RunTopic(ctx, vault, topicID)
	}
	old := topic.ClaudeSessionID
	set := s.opsForVault(resolved)
	if clearErr := set.TopicClear.Execute(
		ctx, resolved.Path, topicID, "claude_session_id",
	); clearErr != nil {
		return api.SessionResponse{}, newHTTPErrorFrom(clearErr)
	}
	_ = set.TopicClear.Execute(ctx, resolved.Path, topicID, "claude_session_started")
	s.recordPending(resolved, vaultapi.KindTopic, topicID, vaultapi.PendingFields{
		ClaudeSessionID: strPtr(""),
	})
	response, runErr := s.RunTopic(ctx, vault, topicID)
	if runErr != nil {
		// A failed fresh start must not lose the previous binding.
		_ = set.TopicSet.Execute(
			ctx, resolved.Path, topicID, "claude_session_id", old, "", "", "",
		)
		s.recordPending(resolved, vaultapi.KindTopic, topicID, vaultapi.PendingFields{
			ClaudeSessionID: strPtr(old),
		})
		return api.SessionResponse{}, runErr
	}
	return response, nil
}
