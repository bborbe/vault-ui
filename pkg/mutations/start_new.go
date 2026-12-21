// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations

import (
	"context"
	"sync"

	"github.com/golang/glog"

	vaultui "github.com/bborbe/vault-ui/pkg"
	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/vaultconfig"
)

// startNewLocks serialises Start new for one card: the check of the recorded
// binding, its clear and the fresh launch must not interleave with a second
// Start new carrying the same expected id, or both would pass the check and
// launch duplicate sessions. It is owned by the service, not a package global,
// and an entry leaves the map when its last holder releases it.
type startNewLocks struct {
	mu    sync.Mutex
	locks map[string]*startNewLock
}

type startNewLock struct {
	mu   sync.Mutex
	refs int
}

func newStartNewLocks() *startNewLocks {
	return &startNewLocks{locks: map[string]*startNewLock{}}
}

// lock acquires the per-card mutex and returns its release function.
func (l *startNewLocks) lock(key string) func() {
	l.mu.Lock()
	entry, ok := l.locks[key]
	if !ok {
		entry = &startNewLock{}
		l.locks[key] = entry
	}
	entry.refs++
	l.mu.Unlock()
	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		l.mu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(l.locks, key)
		}
		l.mu.Unlock()
	}
}

// Start new replaces a card's recorded session binding with a fresh session.
//
// The existing Run path resumes a recorded `claude_session_id`; when the
// wrapper has proven that transcript missing a resume can never succeed, so
// the card offers Start new instead. The operation, under a per-card lock:
//
//  1. re-reads the page and refuses with 409 when the recorded id is no longer
//     the expected one (the card was rendered from a stale binding);
//  2. clears the recorded id and launch marker so the Run path starts fresh;
//  3. launches the fresh session through the normal Run path;
//  4. when the launch fails and the page still records no session, restores the
//     previous binding, so a failed start loses nothing. A failed launch that
//     already persisted a fresh id keeps that fresh id.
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
	if expectedSessionID == "" {
		return api.SessionResponse{}, newHTTPError(400, "expected_session_id is required")
	}
	release := s.startNew.lock("goal|" + vault + "|" + goalID)
	defer release()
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
	if goal.ClaudeSessionID != expectedSessionID {
		return api.SessionResponse{}, newHTTPError(
			409, "session binding changed since the card was rendered — reload the board",
		)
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
		s.restoreGoalBinding(ctx, resolved, goalID, old, set)
		return api.SessionResponse{}, runErr
	}
	s.recordPending(resolved, vaultapi.KindGoal, goalID, vaultapi.PendingFields{
		ClaudeSessionID: strPtr(response.SessionID),
	})
	return response, nil
}

// restoreGoalBinding puts the old binding back only when the failed launch
// persisted nothing: a launch that already minted a fresh id keeps it.
func (s *service) restoreGoalBinding(
	ctx context.Context,
	resolved vaultconfig.Vault,
	goalID, old string,
	set vaultui.OpSet,
) {
	current, found, err := s.findGoal(ctx, resolved, goalID)
	if err == nil && found && current.ClaudeSessionID != "" {
		// A fresh session was persisted before the failure: keep it, and point
		// the pending overlay at it instead of the cleared empty id.
		s.recordPending(resolved, vaultapi.KindGoal, goalID, vaultapi.PendingFields{
			ClaudeSessionID: strPtr(current.ClaudeSessionID),
		})
		return
	}
	if setErr := set.GoalSet.Execute(
		ctx, resolved.Path, goalID, "claude_session_id", old, "", "", "",
	); setErr != nil {
		glog.Errorf("[StartNew] cannot restore goal %s session binding: %v", goalID, setErr)
		return
	}
	s.recordPending(resolved, vaultapi.KindGoal, goalID, vaultapi.PendingFields{
		ClaudeSessionID: strPtr(old),
	})
}

// StartNewTask replaces a task's recorded session binding with a fresh session.
func (s *service) StartNewTask(
	ctx context.Context, vault, taskID, expectedSessionID string,
) (api.SessionResponse, error) {
	if guard := requireSafeID(taskID, "task_id"); guard != nil {
		return api.SessionResponse{}, guard
	}
	if expectedSessionID == "" {
		return api.SessionResponse{}, newHTTPError(400, "expected_session_id is required")
	}
	release := s.startNew.lock("task|" + vault + "|" + taskID)
	defer release()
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
	if task.ClaudeSessionID != expectedSessionID {
		return api.SessionResponse{}, newHTTPError(
			409, "session binding changed since the card was rendered — reload the board",
		)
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
		s.restoreTaskBinding(ctx, resolved, taskID, old, set)
		return api.SessionResponse{}, runErr
	}
	s.recordPending(resolved, vaultapi.KindTask, taskID, vaultapi.PendingFields{
		ClaudeSessionID: strPtr(response.SessionID),
	})
	return response, nil
}

// restoreTaskBinding puts the old binding back only when the failed launch
// persisted nothing: a launch that already minted a fresh id keeps it.
func (s *service) restoreTaskBinding(
	ctx context.Context,
	resolved vaultconfig.Vault,
	taskID, old string,
	set vaultui.OpSet,
) {
	current, showErr := set.Show.Execute(ctx, resolved.Path, resolved.Name, taskID)
	if showErr == nil && current.ClaudeSessionID != "" {
		// A fresh session was persisted before the failure: keep it, and point
		// the pending overlay at it instead of the cleared empty id.
		s.recordPending(resolved, vaultapi.KindTask, taskID, vaultapi.PendingFields{
			ClaudeSessionID: strPtr(current.ClaudeSessionID),
		})
		return
	}
	if setErr := set.SetField.Execute(
		ctx, resolved.Path, taskID, "claude_session_id", old, "", "", "", false,
	); setErr != nil {
		glog.Errorf("[StartNew] cannot restore task %s session binding: %v", taskID, setErr)
		return
	}
	s.recordPending(resolved, vaultapi.KindTask, taskID, vaultapi.PendingFields{
		ClaudeSessionID: strPtr(old),
	})
}

// StartNewTopic replaces a topic's recorded session binding with a fresh session.
func (s *service) StartNewTopic(
	ctx context.Context, vault, topicID, expectedSessionID string,
) (api.SessionResponse, error) {
	if guard := requireSafeID(topicID, "topic_id"); guard != nil {
		return api.SessionResponse{}, guard
	}
	if expectedSessionID == "" {
		return api.SessionResponse{}, newHTTPError(400, "expected_session_id is required")
	}
	release := s.startNew.lock("topic|" + vault + "|" + topicID)
	defer release()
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
	if topic.ClaudeSessionID != expectedSessionID {
		return api.SessionResponse{}, newHTTPError(
			409, "session binding changed since the card was rendered — reload the board",
		)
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
		s.restoreTopicBinding(ctx, resolved, topicID, old, set)
		return api.SessionResponse{}, runErr
	}
	s.recordPending(resolved, vaultapi.KindTopic, topicID, vaultapi.PendingFields{
		ClaudeSessionID: strPtr(response.SessionID),
	})
	return response, nil
}

// restoreTopicBinding puts the old binding back only when the failed launch
// persisted nothing: a launch that already minted a fresh id keeps it.
func (s *service) restoreTopicBinding(
	ctx context.Context,
	resolved vaultconfig.Vault,
	topicID, old string,
	set vaultui.OpSet,
) {
	current, found, err := s.findTopic(ctx, resolved, topicID)
	if err == nil && found && current.ClaudeSessionID != "" {
		// A fresh session was persisted before the failure: keep it, and point
		// the pending overlay at it instead of the cleared empty id.
		s.recordPending(resolved, vaultapi.KindTopic, topicID, vaultapi.PendingFields{
			ClaudeSessionID: strPtr(current.ClaudeSessionID),
		})
		return
	}
	if setErr := set.TopicSet.Execute(
		ctx, resolved.Path, topicID, "claude_session_id", old, "", "", "",
	); setErr != nil {
		glog.Errorf("[StartNew] cannot restore topic %s session binding: %v", topicID, setErr)
		return
	}
	s.recordPending(resolved, vaultapi.KindTopic, topicID, vaultapi.PendingFields{
		ClaudeSessionID: strPtr(old),
	})
}
