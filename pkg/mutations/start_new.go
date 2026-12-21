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
//  1. reads the page's current binding through the storage finder — a fresh
//     page read from vault-api, not the board's cached source — and refuses
//     with 409 when it is no longer the expected one (the card was rendered
//     from a stale binding);
//  2. clears the recorded id and launch marker so the Run path starts fresh;
//  3. launches the fresh session through the normal Run path;
//  4. when the launch fails, re-reads the page on a context that survives a
//     cancelled request: a page still recording no session gets the previous
//     binding restored, a page that already records a fresh id keeps it (and
//     the pending overlay is pointed at it). When the re-read itself fails the
//     rollback writes nothing, so a fresh id is never overwritten blind.
//
// The old id stays on the page until the operator chooses Start new; nothing
// here clears it automatically.

// currentBinding reads the page's recorded claude_session_id fresh through the
// storage finder, which fetches the page from vault-api rather than the board's
// cached source. The compare-and-swap and the rollback decision must see the
// file's current binding, not a snapshot that can lag the clear.
func (s *service) currentBinding(
	ctx context.Context, kind string, resolved vaultconfig.Vault, set vaultui.OpSet, id string,
) (string, bool, error) {
	switch kind {
	case "goal":
		goal, err := set.GoalStorage.FindGoalByName(ctx, resolved.Path, id)
		if err != nil {
			return "", false, err
		}
		return goal.ClaudeSessionID(), true, nil
	case "task":
		task, err := set.TaskStorage.FindTaskByName(ctx, resolved.Path, id)
		if err != nil {
			return "", false, err
		}
		return task.ClaudeSessionID(), true, nil
	case "topic":
		topic, err := set.TopicStorage.FindTopicByName(ctx, resolved.Path, id)
		if err != nil {
			return "", false, err
		}
		return topic.GetField("claude_session_id"), true, nil
	}
	return "", false, nil
}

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
	set := s.opsForVault(resolved)
	old, found, readErr := s.currentBinding(ctx, "goal", resolved, set, goalID)
	if readErr != nil || !found {
		return api.SessionResponse{}, newHTTPError(404, goalNotFound(goalID))
	}
	if old != expectedSessionID {
		return api.SessionResponse{}, newHTTPError(
			409, "session binding changed since the card was rendered — reload the board",
		)
	}
	if clearErr := set.GoalClear.Execute(
		ctx, resolved.Path, goalID, "claude_session_id",
	); clearErr != nil {
		return api.SessionResponse{}, newHTTPErrorFrom(clearErr)
	}
	_ = set.GoalClear.Execute(ctx, resolved.Path, goalID, "claude_session_started")
	s.recordPending(resolved, vaultapi.KindGoal, goalID, vaultapi.PendingFields{
		ClaudeSessionID: strPtr(""),
	})
	response, runErr := s.runGoal(ctx, vault, goalID)
	if runErr != nil {
		s.restoreGoalBinding(context.WithoutCancel(ctx), resolved, goalID, old, set)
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
	current, found, err := s.currentBinding(ctx, "goal", resolved, set, goalID)
	if err != nil || !found {
		glog.Errorf("[StartNew] cannot re-read goal %s to decide rollback: %v", goalID, err)
		return
	}
	if current != "" {
		// A fresh session was persisted before the failure: keep it, and point
		// the pending overlay at it instead of the cleared empty id.
		s.recordPending(resolved, vaultapi.KindGoal, goalID, vaultapi.PendingFields{
			ClaudeSessionID: strPtr(current),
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
	old, found, readErr := s.currentBinding(ctx, "task", resolved, set, taskID)
	if readErr != nil || !found {
		return api.SessionResponse{}, newHTTPError(404, taskNotFound(taskID))
	}
	if old != expectedSessionID {
		return api.SessionResponse{}, newHTTPError(
			409, "session binding changed since the card was rendered — reload the board",
		)
	}
	if clearErr := set.ClearField.Execute(
		ctx, resolved.Path, taskID, "claude_session_id",
	); clearErr != nil {
		return api.SessionResponse{}, clearFailure(clearErr, taskID)
	}
	_ = set.ClearField.Execute(ctx, resolved.Path, taskID, "claude_session_started")
	s.recordPending(resolved, vaultapi.KindTask, taskID, vaultapi.PendingFields{
		ClaudeSessionID: strPtr(""),
	})
	response, runErr := s.runTask(ctx, vault, taskID)
	if runErr != nil {
		s.restoreTaskBinding(context.WithoutCancel(ctx), resolved, taskID, old, set)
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
	current, found, err := s.currentBinding(ctx, "task", resolved, set, taskID)
	if err != nil || !found {
		glog.Errorf("[StartNew] cannot re-read task %s to decide rollback: %v", taskID, err)
		return
	}
	if current != "" {
		// A fresh session was persisted before the failure: keep it, and point
		// the pending overlay at it instead of the cleared empty id.
		s.recordPending(resolved, vaultapi.KindTask, taskID, vaultapi.PendingFields{
			ClaudeSessionID: strPtr(current),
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
		return api.SessionResponse{}, newHTTPError(500, unknownVault(vault))
	}
	if resolved.TopicsFolder == "" {
		// A vault with no topics folder has no topics: resolving against an
		// empty directory name would read a vault-root page that shares the name.
		return api.SessionResponse{}, newHTTPError(404, topicNotFound(topicID))
	}
	set := s.opsForVault(resolved)
	old, found, readErr := s.currentBinding(ctx, "topic", resolved, set, topicID)
	if readErr != nil || !found {
		return api.SessionResponse{}, newHTTPError(404, topicNotFound(topicID))
	}
	if old != expectedSessionID {
		return api.SessionResponse{}, newHTTPError(
			409, "session binding changed since the card was rendered — reload the board",
		)
	}
	if clearErr := set.TopicClear.Execute(
		ctx, resolved.Path, topicID, "claude_session_id",
	); clearErr != nil {
		return api.SessionResponse{}, newHTTPErrorFrom(clearErr)
	}
	_ = set.TopicClear.Execute(ctx, resolved.Path, topicID, "claude_session_started")
	s.recordPending(resolved, vaultapi.KindTopic, topicID, vaultapi.PendingFields{
		ClaudeSessionID: strPtr(""),
	})
	response, runErr := s.runTopic(ctx, vault, topicID)
	if runErr != nil {
		s.restoreTopicBinding(context.WithoutCancel(ctx), resolved, topicID, old, set)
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
	current, found, err := s.currentBinding(ctx, "topic", resolved, set, topicID)
	if err != nil || !found {
		glog.Errorf("[StartNew] cannot re-read topic %s to decide rollback: %v", topicID, err)
		return
	}
	if current != "" {
		// A fresh session was persisted before the failure: keep it, and point
		// the pending overlay at it instead of the cleared empty id.
		s.recordPending(resolved, vaultapi.KindTopic, topicID, vaultapi.PendingFields{
			ClaudeSessionID: strPtr(current),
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
