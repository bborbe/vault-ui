// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"

	"github.com/bborbe/vault/pkg/storage"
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
	page := pagePatch{tasks: u.tasks, goals: u.goals, topics: u.topics, writer: u.writer, vault: u.vault}
	return page.patch(ctx, vaultPath, kind, name, func(map[string]any) map[string]any {
		return map[string]any{"flag": false, "running": false}
	})
}
