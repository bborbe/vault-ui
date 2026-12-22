// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations

import (
	"context"

	"github.com/bborbe/errors"
	"github.com/golang/glog"

	"github.com/bborbe/vault-ui/pkg/pageerr"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// SessionTabClient opens and closes a running session's WezTerm tab. It is
// addressed by session id: claude-wrapper owns the terminal and every decision
// about it.
type SessionTabClient interface {
	SessionTab(ctx context.Context, sessionID string, action wrapperapi.SessionTabAction) error
}

// SessionTab opens (attach) or closes (detach) the tab of the session a task,
// goal or topic card carries. A refusal answers 409 with the wrapper's own
// reason, so the card shows why nothing happened.
func (s *service) SessionTab(
	ctx context.Context,
	vault, kind, id string,
	action wrapperapi.SessionTabAction,
	sameOrigin bool,
) error {
	if !sameOrigin {
		return newHTTPError(403, "cross-origin "+string(action)+" request rejected")
	}
	sessionID, err := s.cardSessionID(ctx, vault, kind, id)
	if err != nil {
		return err
	}
	if sessionID == "" {
		return newHTTPError(409, "this card has no session")
	}
	if err := s.deps.SessionTabs.SessionTab(ctx, sessionID, action); err != nil {
		if reason, refused := wrapperapi.IsRefused(err); refused {
			return newHTTPError(409, reason)
		}
		if reason, failed := wrapperapi.IsFailed(err); failed {
			glog.Warningf("[SessionTab] %s session %s failed: %s", action, sessionID, reason)
			return newHTTPError(502, string(action)+" failed: "+reason)
		}
		glog.Warningf("[SessionTab] %s session %s failed: %v", action, sessionID, err)
		return newHTTPError(502, "claude-wrapper could not "+string(action)+" the session")
	}
	return nil
}

// cardSessionID returns the session id a card's page records.
func (s *service) cardSessionID(ctx context.Context, vault, kind, id string) (string, error) {
	resolved, ok, err := s.vaultByName(ctx, vault)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", newHTTPError(500, unknownVault(vault))
	}
	switch kind {
	case "goal":
		goal, found, err := s.findGoal(ctx, resolved, id)
		if err != nil {
			return "", newHTTPErrorFrom(err)
		}
		if !found {
			return "", newHTTPError(404, goalNotFound(id))
		}
		return goal.ClaudeSessionID, nil
	case "topic":
		topic, found, err := s.findTopic(ctx, resolved, id)
		if err != nil {
			return "", newHTTPErrorFrom(err)
		}
		if !found {
			return "", newHTTPError(404, topicNotFound(id))
		}
		return topic.ClaudeSessionID, nil
	default:
		task, err := s.opsForVault(resolved).Show.Execute(ctx, resolved.Path, resolved.Name, id)
		if err != nil {
			if errors.Is(err, pageerr.ErrNotFound) {
				return "", newHTTPError(404, taskNotFound(id))
			}
			return "", newHTTPErrorFrom(err)
		}
		// vault-cli falls back to a substring match. Closing a tab must not follow it
		// to another task than the card shows.
		if task.Name != id {
			return "", newHTTPError(404, taskNotFound(id))
		}
		return task.ClaudeSessionID, nil
	}
}
