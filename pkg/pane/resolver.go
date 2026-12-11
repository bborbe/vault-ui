// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package pane

import (
	"context"
	"time"

	"github.com/golang/glog"

	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// DefaultBatchTimeout bounds one whole ResolveAll call. Each request already
// carries the client's per-request timeout; without a batch budget a board with
// N live sessions could hold the request for N×that. A batch that exhausts the
// budget returns what it resolved and leaves the rest unresolved.
const DefaultBatchTimeout = 10 * time.Second

// Resolver resolves a live session id to its WezTerm pane id.
type Resolver interface {
	Resolve(ctx context.Context, sessionID string) (string, bool)
	// ResolveAll resolves every id in sessionIDs. The result is keyed by the
	// caller's own session id and an id that resolves to nothing is simply
	// absent. An empty input, a failed lookup and a cancelled context all yield
	// an empty non-nil map (or what was resolved before cancellation); the
	// signature carries no error on purpose. How many underlying lookups this
	// costs is an implementation detail, not part of the contract.
	ResolveAll(ctx context.Context, sessionIDs []string) map[string]string
}

// wrapperResolver resolves a session's pane through claude-wrapper. It replaces
// the registry read and direct pane-listing subprocess of the legacy resolver.
type wrapperResolver struct {
	client wrapperapi.Client
}

// NewWrapperResolver creates a Resolver backed by claude-wrapper's pane
// endpoint. It only stores the client — no resolution work happens here.
func NewWrapperResolver(client wrapperapi.Client) Resolver {
	return &wrapperResolver{client: client}
}

// Resolve returns ("", false) for every failure and (paneID, true) on a pane
// answer: an empty session id, a `no-pane` answer, a `not_found` answer and any
// other failure all resolve to ("", false), logged at glog.V(4). This matches
// the Resolver contract, which has no error return.
func (r *wrapperResolver) Resolve(ctx context.Context, sessionID string) (string, bool) {
	if sessionID == "" {
		return "", false
	}

	pane, err := r.client.Pane(ctx, sessionID)
	if err != nil {
		glog.V(4).Infof("[PaneResolver] wrapper pane lookup failed for session %s: %v", sessionID, err)
		return "", false
	}
	if pane.PaneID == "" {
		glog.V(4).Infof("[PaneResolver] wrapper returned an empty pane id for session %s", sessionID)
		return "", false
	}
	return pane.PaneID, true
}

// ResolveAll resolves every id in sessionIDs by calling Resolve once per id, so
// it makes N requests where the legacy resolver made one pane-listing subprocess
// for the whole batch. The trade is the removed subprocess and registry read. Only
// the successful answers are returned, keyed by the caller's own id. An empty
// input yields an empty non-nil map, and a cancelled context stops the loop and
// returns what it has resolved so far.
func (r *wrapperResolver) ResolveAll(
	ctx context.Context,
	sessionIDs []string,
) map[string]string {
	resolved := map[string]string{}
	batchCtx, cancel := context.WithTimeout(ctx, DefaultBatchTimeout)
	defer cancel()
	for _, sessionID := range sessionIDs {
		select {
		case <-batchCtx.Done():
			glog.V(4).Infof(
				"[PaneResolver] batch budget exhausted after %d of %d session(s)",
				len(resolved), len(sessionIDs),
			)
			return resolved
		default:
		}
		if paneID, ok := r.Resolve(batchCtx, sessionID); ok {
			resolved[sessionID] = paneID
		}
	}
	return resolved
}
