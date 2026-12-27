// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"

	"github.com/bborbe/errors"
	"github.com/bborbe/vault/pkg/storage"
)

// pagePatch writes several fields of one page in a single vault-api request.
type pagePatch struct {
	tasks  storage.TaskStorage
	goals  storage.GoalStorage
	topics storage.TopicStorage
	writer Writer
	vault  string
}

// patch reads the page named name and sends the fields that fieldsFor returns
// for its current frontmatter. kind is KindTask, KindGoal or KindTopic.
func (p pagePatch) patch(
	ctx context.Context,
	vaultPath, kind, name string,
	fieldsFor func(frontmatter map[string]any) map[string]any,
) error {
	switch kind {
	case KindTask:
		task, err := p.tasks.FindTaskByName(ctx, vaultPath, name)
		if err != nil {
			return errors.Wrap(ctx, err, "find task")
		}
		id := rowID(task.TaskIdentifier(), task.Name)
		return p.writer.PatchTask(ctx, p.vault, id, fieldsFor(task.RawMap()))
	case KindGoal:
		goal, err := p.goals.FindGoalByName(ctx, vaultPath, name)
		if err != nil {
			return errors.Wrap(ctx, err, "find goal")
		}
		id := rowID(identifierOf(goal.RawMap(), "goal_identifier"), goal.Name)
		return p.writer.PatchGoal(ctx, p.vault, id, fieldsFor(goal.RawMap()))
	case KindTopic:
		topic, err := p.topics.FindTopicByName(ctx, vaultPath, name)
		if err != nil {
			return errors.Wrap(ctx, err, "find topic")
		}
		id := rowID(identifierOf(topic.RawMap(), "topic_identifier"), topic.Name)
		return p.writer.PatchTopic(ctx, p.vault, id, fieldsFor(topic.RawMap()))
	}
	return errors.Errorf(ctx, "unknown kind: %s", kind)
}
