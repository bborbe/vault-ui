// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package pane

import (
	"context"
	"sync"
	"time"

	"github.com/bborbe/run"
	libtime "github.com/bborbe/time"
	"github.com/golang/glog"

	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// DefaultBatchTimeout bounds one whole ResolveAll call. Each request already
// carries the client's per-request timeout; without a batch budget a board with
// N live sessions could hold the request for N×that. A batch that exhausts the
// budget returns what it resolved and leaves the rest unresolved.
const DefaultBatchTimeout = 10 * time.Second

// DefaultResolveConcurrency bounds how many pane lookups ResolveAll keeps in
// flight at once. Each lookup is one HTTP round trip to claude-wrapper, so a
// board with a dozen live sessions resolved sequentially spent seconds on
// /api/goals; the bound keeps a large board from opening one connection per
// session while still costing about one round trip per group instead of one
// per id.
const DefaultResolveConcurrency = 8

// DefaultPaneCacheTTL is how long a resolved pane answer is reused before the
// resolver asks claude-wrapper again. claude-wrapper answers pane lookups one
// at a time (~170ms each), so resolving every live row on every list request
// cost ~2s for a board with a dozen live goals. The cache is keyed by session
// id; the click path never reads it (POST /api/1.0/sessions/{id}/jump resolves
// fresh by session id), and a pane that changes within the TTL heals on the
// next lookup.
const DefaultPaneCacheTTL = 30 * time.Second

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

// paneCacheEntry is one cached answer: the pane id (empty when the wrapper gave
// a definite no-pane/not-found answer) and when it was stored.
type paneCacheEntry struct {
	paneID string
	ok     bool
	at     time.Time
}

// wrapperResolver resolves a session's pane through claude-wrapper. It replaces
// the registry read and direct pane-listing subprocess of the legacy resolver.
type wrapperResolver struct {
	client wrapperapi.Client
	ttl    time.Duration
	clock  libtime.CurrentDateTimeGetter

	mu    sync.Mutex
	cache map[string]paneCacheEntry
}

// NewWrapperResolver creates a Resolver backed by claude-wrapper's pane
// endpoint, caching resolved panes for DefaultPaneCacheTTL. It only stores the
// client — no resolution work happens here.
func NewWrapperResolver(client wrapperapi.Client) Resolver {
	return NewWrapperResolverWithCache(client, DefaultPaneCacheTTL, libtime.NewCurrentDateTime())
}

// NewWrapperResolverWithCache creates a Resolver with an explicit pane-cache
// TTL and clock, so tests can drive expiry without sleeping.
func NewWrapperResolverWithCache(
	client wrapperapi.Client,
	ttl time.Duration,
	clock libtime.CurrentDateTimeGetter,
) Resolver {
	if clock == nil {
		clock = libtime.NewCurrentDateTime()
	}
	return &wrapperResolver{
		client: client,
		ttl:    ttl,
		clock:  clock,
		cache:  map[string]paneCacheEntry{},
	}
}

// Resolve returns ("", false) for every failure and (paneID, true) on a pane
// answer: an empty session id, a `no-pane` answer, a `not_found` answer and any
// other failure all resolve to ("", false), logged at glog.V(4). This matches
// the Resolver contract, which has no error return. A successful answer and a
// definite not-found answer are cached for the resolver's TTL; a transport
// failure is not, so a transient wrapper outage is not pinned as "no pane".
func (r *wrapperResolver) Resolve(ctx context.Context, sessionID string) (string, bool) {
	if sessionID == "" {
		return "", false
	}
	if paneID, ok, hit := r.cached(sessionID); hit {
		return paneID, ok
	}

	pane, err := r.client.Pane(ctx, sessionID)
	if err != nil {
		glog.V(4).Infof("[PaneResolver] wrapper pane lookup failed for session %s: %v", sessionID, err)
		if _, notFound := wrapperapi.IsNotFound(err); notFound {
			r.store(sessionID, "", false)
		}
		return "", false
	}
	if pane.PaneID == "" {
		glog.V(4).Infof("[PaneResolver] wrapper returned an empty pane id for session %s", sessionID)
		r.store(sessionID, "", false)
		return "", false
	}
	r.store(sessionID, pane.PaneID, true)
	return pane.PaneID, true
}

// cached returns the cached answer for sessionID while it is within the TTL.
func (r *wrapperResolver) cached(sessionID string) (string, bool, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.cache[sessionID]
	if !ok {
		return "", false, false
	}
	if r.clock.Now().UTC().Time().Sub(entry.at) >= r.ttl {
		delete(r.cache, sessionID)
		return "", false, false
	}
	return entry.paneID, entry.ok, true
}

// store records one answer for sessionID at the current clock time.
func (r *wrapperResolver) store(sessionID, paneID string, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cache[sessionID] = paneCacheEntry{
		paneID: paneID,
		ok:     ok,
		at:     r.clock.Now().UTC().Time(),
	}
}

// ResolveAll resolves every id in sessionIDs by calling Resolve once per id,
// at most DefaultResolveConcurrency lookups in flight at once, so it makes N
// requests in parallel groups where the legacy resolver made one pane-listing
// subprocess for the whole batch. The trade is the removed subprocess and
// registry read. Only the successful answers are returned, keyed by the
// caller's own id. An empty input yields an empty non-nil map, and the batch
// budget (DefaultBatchTimeout) or a cancelled context stops the remaining
// lookups and returns what was resolved so far.
func (r *wrapperResolver) ResolveAll(
	ctx context.Context,
	sessionIDs []string,
) map[string]string {
	resolved := map[string]string{}
	if len(sessionIDs) == 0 {
		return resolved
	}
	batchCtx, cancel := context.WithTimeout(ctx, DefaultBatchTimeout)
	defer cancel()

	var mu sync.Mutex
	slots := make(chan struct{}, DefaultResolveConcurrency)
	funcs := make([]run.Func, 0, len(sessionIDs))
	for _, sessionID := range sessionIDs {
		funcs = append(funcs, func(ctx context.Context) error {
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return nil
			}
			defer func() { <-slots }()
			if paneID, ok := r.Resolve(ctx, sessionID); ok {
				mu.Lock()
				resolved[sessionID] = paneID
				mu.Unlock()
			}
			return nil
		})
	}
	if err := run.All(batchCtx, funcs...); err != nil {
		glog.V(4).Infof(
			"[PaneResolver] batch stopped with %d of %d session(s) resolved: %v",
			len(resolved), len(sessionIDs), err,
		)
	}
	return resolved
}
