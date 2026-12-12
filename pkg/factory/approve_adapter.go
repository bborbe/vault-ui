// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory

import (
	"context"

	"github.com/bborbe/errors"
	"github.com/bborbe/vault-cli/pkg/ops"
	"github.com/bborbe/vault-cli/pkg/storage"

	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// The three adapters below are vault-ui's own implementations of vault-cli's
// approve operations. They exist so the board reaches vault-api's approve route
// without constructing a vault-cli operation that would write the vault file in
// this process.
//
// The read stays local: the storage passed in is the vault-api storage wrapper,
// whose Find* methods delegate to disk so the adapter sees the page it is about
// to change. Only the write is vault-api's.

// taskApproveAdapter implements ops.TaskApproveOperation over vault-api.
//
// vault-api's approve route records the approval and moves the phase, but the
// only identity it knows is the approver, which it writes as the owner when the
// row has none. vault-cli resolves the owner by a different precedence —
// --assignee, then the row's existing assignee, then the configured current
// user — so the adapter resolves it here and patches it after the approve when
// it differs. Approving with no owner resolvable is refused before any write.
type taskApproveAdapter struct {
	store  storage.TaskStorage
	writer vaultapi.Writer
	vault  string
}

// Execute implements ops.TaskApproveOperation.
func (a *taskApproveAdapter) Execute(
	ctx context.Context,
	vaultPath string,
	taskName string,
	vaultName string,
	approvedBy string,
	assignee string,
	currentUser string,
) (ops.MutationResult, error) {
	// A present-but-blank approved_by is worse than no record at all: refuse it
	// before the read, so nothing is written.
	if approvedBy == "" {
		err := errors.Errorf(
			ctx,
			"approved_by must not be empty: refusing to record a blank approver on task %q",
			taskName,
		)
		return ops.MutationResult{Success: false, Error: err.Error()}, err
	}

	task, err := a.store.FindTaskByName(ctx, vaultPath, taskName)
	if err != nil {
		return ops.MutationResult{
			Success: false,
			Error:   err.Error(),
		}, errors.Wrap(ctx, err, "find task")
	}

	owner, err := resolveTaskOwner(ctx, taskName, task.Assignee(), assignee, currentUser)
	if err != nil {
		return ops.MutationResult{Success: false, Error: err.Error()}, err
	}

	id := writeID(task.TaskIdentifier(), task.Name)
	if err := a.writer.ApproveTask(ctx, a.vault, id, approvedBy); err != nil {
		return ops.MutationResult{
			Success: false,
			Error:   err.Error(),
		}, errors.Wrap(ctx, err, "approve task")
	}

	// Only a row that had no owner needs the owner write: an existing assignee
	// that neither the flag nor currentUser matches is preserved untouched.
	if owner != task.Assignee() {
		if err := a.writer.PatchTask(
			ctx, a.vault, id, map[string]any{"assignee": owner},
		); err != nil {
			return ops.MutationResult{
				Success: false,
				Error:   err.Error(),
			}, errors.Wrap(ctx, err, "write task owner")
		}
	}

	return ops.MutationResult{Success: true, Name: task.Name, Vault: vaultName}, nil
}

// goalApproveAdapter implements ops.GoalApproveOperation over vault-api. Goals
// are not required to have an owner, and this verb does not assign one.
type goalApproveAdapter struct {
	store  storage.GoalStorage
	writer vaultapi.Writer
	vault  string
}

// Execute implements ops.GoalApproveOperation.
func (a *goalApproveAdapter) Execute(
	ctx context.Context,
	vaultPath string,
	goalName string,
	vaultName string,
	approvedBy string,
) (ops.MutationResult, error) {
	if approvedBy == "" {
		err := errors.Errorf(
			ctx,
			"approved_by must not be empty: refusing to record a blank approver on goal %q",
			goalName,
		)
		return ops.MutationResult{Success: false, Error: err.Error()}, err
	}

	goal, err := a.store.FindGoalByName(ctx, vaultPath, goalName)
	if err != nil {
		return ops.MutationResult{
			Success: false,
			Error:   err.Error(),
		}, errors.Wrap(ctx, err, "find goal")
	}

	id := writeID(identifierOf(goal.RawMap(), "goal_identifier"), goal.Name)
	if err := a.writer.ApproveGoal(ctx, a.vault, id, approvedBy); err != nil {
		return ops.MutationResult{
			Success: false,
			Error:   err.Error(),
		}, errors.Wrap(ctx, err, "approve goal")
	}
	return ops.MutationResult{Success: true, Name: goal.Name, Vault: vaultName}, nil
}

// topicApproveAdapter implements ops.TopicApproveOperation over vault-api.
// Topics are not required to have an owner, and this verb does not assign one.
type topicApproveAdapter struct {
	store  storage.TopicStorage
	writer vaultapi.Writer
	vault  string
}

// Execute implements ops.TopicApproveOperation.
func (a *topicApproveAdapter) Execute(
	ctx context.Context,
	vaultPath string,
	topicName string,
	vaultName string,
	approvedBy string,
) (ops.MutationResult, error) {
	if approvedBy == "" {
		err := errors.Errorf(
			ctx,
			"approved_by must not be empty: refusing to record a blank approver on topic %q",
			topicName,
		)
		return ops.MutationResult{Success: false, Error: err.Error()}, err
	}

	topic, err := a.store.FindTopicByName(ctx, vaultPath, topicName)
	if err != nil {
		return ops.MutationResult{
			Success: false,
			Error:   err.Error(),
		}, errors.Wrap(ctx, err, "find topic")
	}

	id := writeID(identifierOf(topic.RawMap(), "topic_identifier"), topic.Name)
	if err := a.writer.ApproveTopic(ctx, a.vault, id, approvedBy); err != nil {
		return ops.MutationResult{
			Success: false,
			Error:   err.Error(),
		}, errors.Wrap(ctx, err, "approve topic")
	}
	return ops.MutationResult{Success: true, Name: topic.Name, Vault: vaultName}, nil
}

// resolveTaskOwner fixes the task's owner by the precedence the approval
// contract states: the assignee argument, else the task's own assignee, else
// the configured current user. It refuses when none of the three names an owner,
// so the caller writes nothing.
func resolveTaskOwner(
	ctx context.Context,
	taskName string,
	existing string,
	assignee string,
	currentUser string,
) (string, error) {
	owner := assignee
	if owner == "" {
		owner = existing
	}
	if owner == "" {
		owner = currentUser
	}
	if owner == "" {
		return "", errors.Errorf(
			ctx,
			"assignee must not be empty: task %q has no assignee, no --assignee was given, and no current_user is configured; refusing to approve an unowned task",
			taskName,
		)
	}
	return owner, nil
}

// writeID is the id a write endpoint resolves: the page's stable identifier when
// it carries one, else the page name.
func writeID(identifier, name string) string {
	if identifier != "" {
		return identifier
	}
	return name
}

// identifierOf reads a page's stable identifier from its raw frontmatter.
func identifierOf(raw map[string]any, key string) string {
	value, _ := raw[key].(string)
	return value
}
