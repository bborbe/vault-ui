// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations

import (
	"context"

	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/vaultconfig"
)

// modeTarget is one kind's resolved mode write: the frontmatter setter the
// write body runs and the post-write side-effect. Both are resolved in the
// same switch so a kind cannot write through one family and publish another.
type modeTarget struct {
	set     func(ctx context.Context, vaultPath, itemName, key, value string) error
	written func(context.Context)
}

// modeTarget resolves the frontmatter setter and post-write side-effect one
// kind's mode writes go through. An unknown kind reports false so the caller
// can answer 400.
func (s *service) modeTarget(
	vault vaultconfig.Vault, kind, itemID string,
) (modeTarget, bool) {
	set := s.opsForVault(vault)
	switch kind {
	case "task":
		return modeTarget{
			set: func(ctx context.Context, vaultPath, itemName, key, value string) error {
				return set.SetField.Execute(
					ctx, vaultPath, itemName, key, value, "", "", "", false,
				)
			},
			written: s.taskWritten(vault, itemID),
		}, true
	case "goal":
		return modeTarget{
			set: func(ctx context.Context, vaultPath, itemName, key, value string) error {
				return set.GoalSet.Execute(
					ctx, vaultPath, itemName, key, value, "", "", "operator",
				)
			},
			written: s.goalWritten(vault, itemID),
		}, true
	case "topic":
		return modeTarget{
			set: func(ctx context.Context, vaultPath, itemName, key, value string) error {
				return set.TopicSet.Execute(
					ctx, vaultPath, itemName, key, value, "", "", "operator",
				)
			},
			written: s.topicWritten(vault, itemID),
		}, true
	}
	return modeTarget{}, false
}

// UpdateMode queues a write of an item's `mode` field — the page's wanted mode,
// "headless" or "interactive". Kind selects the frontmatter operation family
// ("task", "goal" or "topic"); every kind shares one write body. The route
// answers 202 before the vault is written; the card then nudges claude-wrapper's
// reconcile endpoint, which switches a live session to the wanted mode. With
// Running set, a page without a `running` key also gets `running: true` in the
// same write.
func (s *service) UpdateMode(
	ctx context.Context, vault, itemID string, req api.UpdateModeRequest,
) (api.ModeUpdateResponse, error) {
	kind := req.Kind
	if kind == "" {
		kind = "task"
	}
	if guard := requireSafeID(itemID, kind+"_id"); guard != nil {
		return api.ModeUpdateResponse{}, guard
	}
	if req.Mode != "headless" && req.Mode != "interactive" {
		return api.ModeUpdateResponse{}, newHTTPError(400, "mode must be headless or interactive")
	}
	if req.Running != nil && !*req.Running {
		return api.ModeUpdateResponse{}, newHTTPError(400, "running may only be true with a mode")
	}
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return api.ModeUpdateResponse{}, err
	}
	if !ok {
		return api.ModeUpdateResponse{}, newHTTPError(404, unknownVault(vault))
	}
	switch kind {
	case "goal":
		if guard := s.requireGoal(ctx, resolved, itemID); guard != nil {
			return api.ModeUpdateResponse{}, guard
		}
	case "topic":
		if guard := s.requireTopic(ctx, resolved, itemID); guard != nil {
			return api.ModeUpdateResponse{}, guard
		}
	}
	target, ok := s.modeTarget(resolved, kind, itemID)
	if !ok {
		return api.ModeUpdateResponse{}, newHTTPError(400, "unknown kind: "+kind)
	}
	setMode := func(ctx context.Context) error {
		if req.Running != nil {
			return s.opsForVault(resolved).ModeRun.Execute(ctx, resolved.Path, kind, itemID, req.Mode)
		}
		return target.set(ctx, resolved.Path, itemID, "mode", req.Mode)
	}
	write := func(ctx context.Context) error {
		if setErr := setMode(ctx); setErr != nil {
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
		return api.ModeUpdateResponse{}, err
	}
	return api.ModeUpdateResponse{
		Status: "success", TaskID: itemID, Mode: req.Mode,
	}, nil
}
