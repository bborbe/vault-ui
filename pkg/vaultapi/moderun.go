// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"

	"github.com/bborbe/vault/pkg/storage"
)

//counterfeiter:generate -o ./mocks/mode_run_operation.go --fake-name ModeRunOperation . ModeRunOperation

// ModeRunOperation writes a page's `mode` and, when the page has no `running`
// key, `running: true` with it in one vault-api request.
type ModeRunOperation interface {
	// Execute writes the page named name. kind is KindTask, KindGoal or KindTopic.
	Execute(ctx context.Context, vaultPath, kind, name, mode string) error
}

// NewModeRun returns a ModeRunOperation over the vault's three storages.
//
// It serves a mode switch of a live session. The fleet switches only a row that
// should run, and retries a busy session only on such a row, so a page that says
// nothing about running would keep its session in the old mode. A page that does
// carry the key keeps it: `running: false` is a Stop, which a mode switch must
// not undo.
func NewModeRun(
	tasks storage.TaskStorage,
	goals storage.GoalStorage,
	topics storage.TopicStorage,
	writer Writer,
	vault string,
) ModeRunOperation {
	return &modeRun{
		page: pagePatch{tasks: tasks, goals: goals, topics: topics, writer: writer, vault: vault},
	}
}

type modeRun struct {
	page pagePatch
}

// Execute implements ModeRunOperation. The `running` key is looked up when the
// queued write runs, so a Stop queued before it is respected.
func (m *modeRun) Execute(ctx context.Context, vaultPath, kind, name, mode string) error {
	return m.page.patch(ctx, vaultPath, kind, name, func(frontmatter map[string]any) map[string]any {
		fields := map[string]any{"mode": mode}
		if frontmatter["running"] == nil {
			fields["running"] = true
		}
		return fields
	})
}
