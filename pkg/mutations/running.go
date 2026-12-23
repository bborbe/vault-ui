// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations

import (
	"context"

	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/vaultconfig"
)

// runningTarget is one kind's resolved running write: the frontmatter setter
// the write body runs and the post-write side-effect. Both are resolved in the
// same switch so a kind cannot write through one family and publish another.
type runningTarget struct {
	set     func(ctx context.Context, vaultPath, itemName, key, value string) error
	written func(context.Context)
}

// runningTarget resolves the frontmatter setter and post-write side-effect one
// kind's running writes go through. An unknown kind reports false so the caller
// can answer 400.
func (s *service) runningTarget(
	vault vaultconfig.Vault, kind, itemID string,
) (runningTarget, bool) {
	set := s.opsForVault(vault)
	switch kind {
	case "task":
		return runningTarget{
			set: func(ctx context.Context, vaultPath, itemName, key, value string) error {
				return set.SetField.Execute(
					ctx, vaultPath, itemName, key, value, "", "", "", false,
				)
			},
			written: s.taskWritten(vault, itemID),
		}, true
	case "goal":
		return runningTarget{
			set: func(ctx context.Context, vaultPath, itemName, key, value string) error {
				return set.GoalSet.Execute(
					ctx, vaultPath, itemName, key, value, "", "", "operator",
				)
			},
			written: s.goalWritten(vault, itemID),
		}, true
	case "topic":
		return runningTarget{
			set: func(ctx context.Context, vaultPath, itemName, key, value string) error {
				return set.TopicSet.Execute(
					ctx, vaultPath, itemName, key, value, "", "", "operator",
				)
			},
			written: s.topicWritten(vault, itemID),
		}, true
	}
	return runningTarget{}, false
}

// UpdateRunning queues a write of an item's `running` field — the page's wanted
// state, "a session should be alive on this page". Kind selects the frontmatter
// operation family ("task", "goal" or "topic"); every kind shares one write body.
// The route answers 202 before the vault is written; the card then nudges
// claude-wrapper's reconcile endpoint.
func (s *service) UpdateRunning(
	ctx context.Context, vault, itemID string, req api.UpdateRunningRequest,
) (api.RunningUpdateResponse, error) {
	kind := req.Kind
	if kind == "" {
		kind = "task"
	}
	if guard := requireSafeID(itemID, kind+"_id"); guard != nil {
		return api.RunningUpdateResponse{}, guard
	}
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return api.RunningUpdateResponse{}, err
	}
	if !ok {
		return api.RunningUpdateResponse{}, newHTTPError(404, unknownVault(vault))
	}
	switch kind {
	case "goal":
		if guard := s.requireGoal(ctx, resolved, itemID); guard != nil {
			return api.RunningUpdateResponse{}, guard
		}
	case "topic":
		if guard := s.requireTopic(ctx, resolved, itemID); guard != nil {
			return api.RunningUpdateResponse{}, guard
		}
	}
	target, ok := s.runningTarget(resolved, kind, itemID)
	if !ok {
		return api.RunningUpdateResponse{}, newHTTPError(400, "unknown kind: "+kind)
	}
	running := true
	if req.Running != nil {
		running = *req.Running
	}
	value := "true"
	if !running {
		value = "false"
	}
	write := func(ctx context.Context) error {
		if setErr := target.set(ctx, resolved.Path, itemID, "running", value); setErr != nil {
			return newHTTPErrorFrom(setErr)
		}
		return nil
	}
	written := func(ctx context.Context) {
		target.written(ctx)
		if s.deps.RowStates != nil {
			s.deps.RowStates.RequestRefresh()
		}
	}
	if err := s.enqueueWrite(
		ctx, resolved, kind, itemID, write, written,
	); err != nil {
		return api.RunningUpdateResponse{}, err
	}
	return api.RunningUpdateResponse{
		Status: "success", TaskID: itemID, Running: running, RunningSet: true,
	}, nil
}
