// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory

import (
	"context"
	"net/url"

	"github.com/bborbe/errors"
	"github.com/bborbe/vault-cli/pkg/ops"

	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// OpReader is the three list reads the approve adapters resolve a row's name to
// the id vault-api's write endpoints expect. vaultapi.Client satisfies it, and
// cleanupLister in this package has the identical shape.
type OpReader interface {
	ListTasks(ctx context.Context, query url.Values) ([]vaultapi.Task, error)
	ListGoals(ctx context.Context) ([]vaultapi.Goal, error)
	ListTopics(ctx context.Context) ([]vaultapi.Topic, error)
}

// NewApproveOperation returns vault-ui's task approve operation. It resolves the
// task's id through reader, records the approver on vault-api, and writes the
// owner only when the resolved owner differs from the row's existing assignee.
// The approval timestamp is vault-api's clock; nothing is stamped here.
func NewApproveOperation(
	writer vaultapi.Writer,
	reader OpReader,
	vaultAPIName string,
) ops.TaskApproveOperation {
	return &approveOperation{writer: writer, reader: reader, vaultAPIName: vaultAPIName}
}

// approveOperation implements ops.TaskApproveOperation over vault-api.
type approveOperation struct {
	writer       vaultapi.Writer
	reader       OpReader
	vaultAPIName string
}

// Execute implements ops.TaskApproveOperation. The owner is resolved by the same
// precedence vault-cli uses — the caller's assignee, then the row's assignee,
// then currentUser — and an unresolvable owner refuses before any write, so an
// approval never enters planning ownerless.
func (o *approveOperation) Execute(
	ctx context.Context,
	vaultPath string,
	taskName string,
	vaultName string,
	approvedBy string,
	assignee string,
	currentUser string,
) (ops.MutationResult, error) {
	task, id, err := o.resolveTask(ctx, taskName)
	if err != nil {
		return ops.MutationResult{Success: false, Error: err.Error()}, err
	}

	owner, err := resolveApproveOwner(ctx, taskName, task.Assignee, assignee, currentUser)
	if err != nil {
		return ops.MutationResult{Success: false, Error: err.Error()}, err
	}

	if err := o.writer.ApproveTask(ctx, o.vaultAPIName, id, approvedBy); err != nil {
		return ops.MutationResult{
			Success: false,
			Error:   err.Error(),
		}, errors.Wrapf(ctx, err, "approve task %s", taskName)
	}

	// Parity with vault-cli: the owner is written only when it changes, so an
	// existing assignee that already matches is left untouched.
	if owner != task.Assignee {
		if err := o.writer.PatchTask(
			ctx, o.vaultAPIName, id, map[string]any{"assignee": owner},
		); err != nil {
			return ops.MutationResult{
				Success: false,
				Error:   err.Error(),
			}, errors.Wrapf(ctx, err, "write owner of task %s", taskName)
		}
	}

	return ops.MutationResult{Success: true, Name: taskName, Vault: vaultName}, nil
}

// resolveTask lists the vault's tasks and returns the row addressed by name and
// the id a write resolves. The row is kept so the caller can read its assignee
// without a second list.
func (o *approveOperation) resolveTask(
	ctx context.Context, taskName string,
) (vaultapi.Task, string, error) {
	tasks, err := o.reader.ListTasks(ctx, url.Values{"vault": []string{o.vaultAPIName}})
	if err != nil {
		return vaultapi.Task{}, "", errors.Wrapf(ctx, err, "list tasks for %s", taskName)
	}
	return resolveApproveRow(
		ctx, "task", taskName, o.vaultAPIName, tasks,
		func(task vaultapi.Task) (string, string, string) {
			return task.ID, task.Title, task.Vault
		},
	)
}

// NewGoalApproveOperation returns vault-ui's goal approve operation. Goals take
// no owner, so the verb writes only the approval.
func NewGoalApproveOperation(
	writer vaultapi.Writer,
	reader OpReader,
	vaultAPIName string,
) ops.GoalApproveOperation {
	return &goalApproveOperation{writer: writer, reader: reader, vaultAPIName: vaultAPIName}
}

// goalApproveOperation implements ops.GoalApproveOperation over vault-api.
type goalApproveOperation struct {
	writer       vaultapi.Writer
	reader       OpReader
	vaultAPIName string
}

// Execute implements ops.GoalApproveOperation.
func (o *goalApproveOperation) Execute(
	ctx context.Context,
	vaultPath string,
	goalName string,
	vaultName string,
	approvedBy string,
) (ops.MutationResult, error) {
	goals, err := o.reader.ListGoals(ctx)
	if err != nil {
		return ops.MutationResult{
			Success: false,
			Error:   err.Error(),
		}, errors.Wrapf(ctx, err, "list goals for %s", goalName)
	}
	_, id, err := resolveApproveRow(
		ctx, "goal", goalName, o.vaultAPIName, goals,
		func(goal vaultapi.Goal) (string, string, string) {
			return goal.ID, goal.Title, goal.Vault
		},
	)
	if err != nil {
		return ops.MutationResult{Success: false, Error: err.Error()}, err
	}

	if err := o.writer.ApproveGoal(ctx, o.vaultAPIName, id, approvedBy); err != nil {
		return ops.MutationResult{
			Success: false,
			Error:   err.Error(),
		}, errors.Wrapf(ctx, err, "approve goal %s", goalName)
	}

	return ops.MutationResult{Success: true, Name: goalName, Vault: vaultName}, nil
}

// NewTopicApproveOperation returns vault-ui's topic approve operation. Topics
// take no owner, so the verb writes only the approval.
func NewTopicApproveOperation(
	writer vaultapi.Writer,
	reader OpReader,
	vaultAPIName string,
) ops.TopicApproveOperation {
	return &topicApproveOperation{writer: writer, reader: reader, vaultAPIName: vaultAPIName}
}

// topicApproveOperation implements ops.TopicApproveOperation over vault-api.
type topicApproveOperation struct {
	writer       vaultapi.Writer
	reader       OpReader
	vaultAPIName string
}

// Execute implements ops.TopicApproveOperation.
func (o *topicApproveOperation) Execute(
	ctx context.Context,
	vaultPath string,
	topicName string,
	vaultName string,
	approvedBy string,
) (ops.MutationResult, error) {
	topics, err := o.reader.ListTopics(ctx)
	if err != nil {
		return ops.MutationResult{
			Success: false,
			Error:   err.Error(),
		}, errors.Wrapf(ctx, err, "list topics for %s", topicName)
	}
	_, id, err := resolveApproveRow(
		ctx, "topic", topicName, o.vaultAPIName, topics,
		func(topic vaultapi.Topic) (string, string, string) {
			return topic.ID, topic.Title, topic.Vault
		},
	)
	if err != nil {
		return ops.MutationResult{Success: false, Error: err.Error()}, err
	}

	if err := o.writer.ApproveTopic(ctx, o.vaultAPIName, id, approvedBy); err != nil {
		return ops.MutationResult{
			Success: false,
			Error:   err.Error(),
		}, errors.Wrapf(ctx, err, "approve topic %s", topicName)
	}

	return ops.MutationResult{Success: true, Name: topicName, Vault: vaultName}, nil
}

// resolveApproveRow finds the row in vault addressed by name and returns it
// together with the id a write endpoint resolves. A row is addressed by its
// title, falling back to its id, and its identity is the id when non-empty else
// the title — the same fallback goalIdentity and topicIdentity use.
func resolveApproveRow[T any](
	ctx context.Context,
	kind string,
	name string,
	vault string,
	rows []T,
	fields func(T) (id, title, rowVault string),
) (T, string, error) {
	var zero T
	for _, row := range rows {
		id, title, rowVault := fields(row)
		if !sameVault(rowVault, vault) {
			continue
		}
		if title == name || id == name {
			return row, approveID(id, title), nil
		}
	}
	return zero, "", errors.Errorf(ctx, "%s %q not found in vault %q", kind, name, vault)
}

// approveID is the id a write endpoint resolves: the row's stable id when it
// carries one, else its title.
func approveID(id, title string) string {
	if id != "" {
		return id
	}
	return title
}

// resolveApproveOwner fixes a task's owner by the approval contract's
// precedence — the caller's assignee, else the row's assignee, else the
// configured current user — and refuses when none names an owner, so the caller
// writes nothing.
func resolveApproveOwner(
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
