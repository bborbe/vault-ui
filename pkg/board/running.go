// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board

import (
	"context"

	"github.com/bborbe/errors"

	"github.com/bborbe/vault-ui/pkg/api"
)

// RowNotFoundError reports a row id the vault-api source does not carry.
type RowNotFoundError struct {
	Kind string
	ID   string
}

func (e RowNotFoundError) Error() string {
	return "Row not found: " + e.ID
}

// RunningRead reads one row's page state directly from the vault-api source,
// independent of the list, snapshot and row-state cache paths. It deliberately
// serves the raw cached rows without the pending-write overlay: the browser
// uses this read as proof that vault-api has the write before it nudges
// claude-wrapper, and an overlay would claim that too early.
func (b *board) RunningRead(
	ctx context.Context, vaultName, kind, id string,
) (api.RunningReadResponse, error) {
	all, err := b.vaults.Vaults(ctx)
	if err != nil {
		return api.RunningReadResponse{}, errors.Wrap(ctx, err, "list vaults")
	}
	vault, ok := b.findVault(all, vaultName)
	if !ok {
		return api.RunningReadResponse{}, UnknownVaultError{Vault: vaultName}
	}
	if b.source == nil {
		return api.RunningReadResponse{}, errors.Errorf(ctx, "no vault-api source")
	}
	switch kind {
	case holdKindTask:
		return b.runningTask(ctx, vault, id)
	case holdKindGoal:
		return b.runningGoal(ctx, vault, id)
	case holdKindTopic:
		return b.runningTopic(ctx, vault, id)
	default:
		return api.RunningReadResponse{}, errors.Errorf(ctx, "unknown kind %q", kind)
	}
}

func (b *board) runningTask(
	ctx context.Context, vault Vault, id string,
) (api.RunningReadResponse, error) {
	for _, task := range b.source.Tasks(vault.VaultName) {
		if rowMatchesID(task.ID, task.Title, id) {
			return api.RunningReadResponse{
				Running:    task.Running,
				RunningSet: task.RunningSet,
				Mode:       stringValue(task.Mode),
				FlagSetBy:  task.FlagSetBy,
			}, nil
		}
	}
	return api.RunningReadResponse{}, RowNotFoundError{Kind: holdKindTask, ID: id}
}

func (b *board) runningGoal(
	ctx context.Context, vault Vault, id string,
) (api.RunningReadResponse, error) {
	for _, goal := range b.source.Goals(vault.VaultName) {
		if rowMatchesID(goal.ID, goal.Title, id) {
			return api.RunningReadResponse{
				Running:    goal.Running,
				RunningSet: goal.RunningSet,
				Mode:       goal.Mode,
				FlagSetBy:  goal.FlagSetBy,
			}, nil
		}
	}
	return api.RunningReadResponse{}, RowNotFoundError{Kind: holdKindGoal, ID: id}
}

func (b *board) runningTopic(
	ctx context.Context, vault Vault, id string,
) (api.RunningReadResponse, error) {
	for _, topic := range b.source.Topics(vault.VaultName) {
		if rowMatchesID(topic.ID, topic.Title, id) {
			return api.RunningReadResponse{
				Running:    topic.Running,
				RunningSet: topic.RunningSet,
				Mode:       topic.Mode,
				FlagSetBy:  topic.FlagSetBy,
			}, nil
		}
	}
	return api.RunningReadResponse{}, RowNotFoundError{Kind: holdKindTopic, ID: id}
}

// rowMatchesID matches id against the row's ID, falling back to its Title as
// the list rows do.
func rowMatchesID(rowID, title, id string) bool {
	if rowID != "" && rowID == id {
		return true
	}
	return title == id
}

// stringValue returns the pointed-to string or "" when nil.
func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
