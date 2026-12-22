// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"

	"github.com/bborbe/errors"
	"github.com/bborbe/vault-cli/pkg/storage"
)

//counterfeiter:generate -o ./mocks/unflag_stop_operation.go --fake-name UnflagStopOperation . UnflagStopOperation

// UnflagStopOperation clears a page's flag and writes `running: false` in one
// vault-api request.
type UnflagStopOperation interface {
	// Execute writes the page named name. kind is KindTask, KindGoal or KindTopic.
	Execute(ctx context.Context, vaultPath, kind, name string) error
}

// NewUnflagStop returns an UnflagStopOperation over the vault's three storages.
//
// It names both fields to the Writer itself instead of going through the
// storages' WriteTask/WriteGoal/WriteTopic: those send only the difference to
// the page they read and turn a cleared flag into a separate DELETE, so the two
// changes would reach the page as two writes and a reader could see an unflagged
// page that still asks for a run.
func NewUnflagStop(
	tasks storage.TaskStorage,
	goals storage.GoalStorage,
	topics storage.TopicStorage,
	writer Writer,
	vault string,
) UnflagStopOperation {
	return &unflagStop{tasks: tasks, goals: goals, topics: topics, writer: writer, vault: vault}
}

type unflagStop struct {
	tasks  storage.TaskStorage
	goals  storage.GoalStorage
	topics storage.TopicStorage
	writer Writer
	vault  string
}

// Execute implements UnflagStopOperation. The page is read only to resolve the
// id the write endpoint takes.
func (u *unflagStop) Execute(ctx context.Context, vaultPath, kind, name string) error {
	fields := map[string]any{"flag": false, "running": false}
	switch kind {
	case KindTask:
		task, err := u.tasks.FindTaskByName(ctx, vaultPath, name)
		if err != nil {
			return errors.Wrap(ctx, err, "find task")
		}
		return u.writer.PatchTask(ctx, u.vault, rowID(task.TaskIdentifier(), task.Name), fields)
	case KindGoal:
		goal, err := u.goals.FindGoalByName(ctx, vaultPath, name)
		if err != nil {
			return errors.Wrap(ctx, err, "find goal")
		}
		id := rowID(identifierOf(goal.RawMap(), "goal_identifier"), goal.Name)
		return u.writer.PatchGoal(ctx, u.vault, id, fields)
	case KindTopic:
		topic, err := u.topics.FindTopicByName(ctx, vaultPath, name)
		if err != nil {
			return errors.Wrap(ctx, err, "find topic")
		}
		id := rowID(identifierOf(topic.RawMap(), "topic_identifier"), topic.Name)
		return u.writer.PatchTopic(ctx, u.vault, id, fields)
	}
	return errors.Errorf(ctx, "unknown kind: %s", kind)
}
