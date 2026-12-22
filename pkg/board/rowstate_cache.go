// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board

import (
	"context"
	"reflect"
	"sort"
	"sync"
	"time"

	"github.com/bborbe/errors"
	"github.com/bborbe/vault-cli/pkg/ops"
	"github.com/golang/glog"

	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// rowStateMaxBatchRows matches claude-wrapper's MaxRowStateBatchRows, so a
// batch is never larger than the wrapper accepts.
const rowStateMaxBatchRows = 2000

// rowStateBatchTimeout is the one overall limit a whole Update may take across
// every batch.
const rowStateBatchTimeout = 10 * time.Second

// rowStateRefreshInterval is the period between background refreshes.
const rowStateRefreshInterval = 3 * time.Second

// RowStateKey identifies one observed row: the vault-cli name, the kind and the
// page name.
type RowStateKey struct {
	Vault string
	Kind  string
	Name  string
}

// RowStateBatchSource reads claude-wrapper's batch session state for many rows.
type RowStateBatchSource interface {
	RowStates(ctx context.Context, rows []wrapperapi.RowStateQuery) ([]wrapperapi.RowState, error)
}

// rowStateFields is the subset of the wrapper's per-row answer the board renders.
type rowStateFields struct {
	sessionState *string
	sessionType  *string
	jumpPane     *string
	detachable   bool
	stale        bool
}

type rowStateGroup struct {
	vault string
	kind  string
}

// RowStateCache holds claude-wrapper's last answer for every observed row. It
// is refreshed off the request path through the batch endpoint, keeping the last
// answer and marking it stale when a refresh fails.
type RowStateCache struct {
	source    RowStateBatchSource
	onPublish func()

	mu       sync.RWMutex
	observed map[rowStateGroup]map[string]struct{}
	answers  map[RowStateKey]rowStateFields
	// lastObserved is the observed set of the last successful update, so a row
	// removed from the observed set counts as a change on that update.
	lastObserved map[RowStateKey]struct{}
	generation   uint64
}

// NewRowStateCache returns an empty cache over source. source may be nil (tests).
func NewRowStateCache(source RowStateBatchSource, onPublish func()) *RowStateCache {
	return &RowStateCache{
		source:       source,
		onPublish:    onPublish,
		observed:     map[rowStateGroup]map[string]struct{}{},
		answers:      map[RowStateKey]rowStateFields{},
		lastObserved: map[RowStateKey]struct{}{},
	}
}

// Observe replaces the observed row set for (vault, kind) with keys. Another
// vault's or another kind's observed set is never touched.
func (c *RowStateCache) Observe(vault, kind string, keys []RowStateKey) {
	group := rowStateGroup{vault: vault, kind: kind}
	set := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		if key.Name == "" {
			continue
		}
		set[key.Name] = struct{}{}
	}
	c.mu.Lock()
	c.observed[group] = set
	c.mu.Unlock()
}

// Lookup returns the last answer for the row and whether one exists. It returns
// false when the wrapper has never answered for the row.
func (c *RowStateCache) Lookup(vault, kind, name string) (rowStateFields, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	fields, ok := c.answers[RowStateKey{Vault: vault, Kind: kind, Name: name}]
	return fields, ok
}

// Generation returns the cache's change counter.
func (c *RowStateCache) Generation() uint64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.generation
}

// Update refreshes every observed row through the batch source under one
// overall timeout. On success it stores each answer and clears stale; on error
// it keeps the previous answers and marks them stale. It calls OnPublish once
// when the generation changed.
func (c *RowStateCache) Update(ctx context.Context) error {
	if c.source == nil {
		return nil
	}
	snapshot := c.snapshotObserved()
	if len(snapshot) == 0 {
		c.applySuccess(snapshot, nil)
		return nil
	}
	answers, err := c.fetchAll(ctx, snapshot)
	if err != nil {
		return c.applyError(ctx, err)
	}
	c.applySuccess(snapshot, answers)
	return nil
}

// snapshotObserved returns the current observed rows in a deterministic order.
func (c *RowStateCache) snapshotObserved() []RowStateKey {
	c.mu.RLock()
	defer c.mu.RUnlock()
	keys := make([]RowStateKey, 0)
	for group, names := range c.observed {
		for name := range names {
			keys = append(keys, RowStateKey{Vault: group.vault, Kind: group.kind, Name: name})
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].Vault != keys[j].Vault {
			return keys[i].Vault < keys[j].Vault
		}
		if keys[i].Kind != keys[j].Kind {
			return keys[i].Kind < keys[j].Kind
		}
		return keys[i].Name < keys[j].Name
	})
	return keys
}

// fetchAll splits snapshot into batches and pairs the answers with the request
// under one overall timeout.
func (c *RowStateCache) fetchAll(
	ctx context.Context, snapshot []RowStateKey,
) ([]wrapperapi.RowState, error) {
	batchCtx, cancel := context.WithTimeout(ctx, rowStateBatchTimeout)
	defer cancel()
	answers := make([]wrapperapi.RowState, 0, len(snapshot))
	for start := 0; start < len(snapshot); start += rowStateMaxBatchRows {
		end := start + rowStateMaxBatchRows
		if end > len(snapshot) {
			end = len(snapshot)
		}
		result, err := c.fetchBatch(batchCtx, snapshot[start:end])
		if err != nil {
			return nil, err
		}
		answers = append(answers, result...)
	}
	return answers, nil
}

// fetchBatch asks the source for one batch and checks the answer's length.
func (c *RowStateCache) fetchBatch(
	ctx context.Context, batch []RowStateKey,
) ([]wrapperapi.RowState, error) {
	queries := make([]wrapperapi.RowStateQuery, len(batch))
	for i, key := range batch {
		queries[i] = wrapperapi.RowStateQuery{
			Vault: key.Vault,
			Kind:  key.Kind,
			Name:  key.Name,
		}
	}
	result, err := c.source.RowStates(ctx, queries)
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "row-states batch of %d", len(batch))
	}
	if len(result) != len(batch) {
		return nil, errors.Errorf(
			ctx, "row-states batch returned %d rows for %d queries", len(result), len(batch),
		)
	}
	return result, nil
}

// applySuccess stores the answers and advances the generation only when a row's
// answer or stale flag changed, a row moved from absent to answered, or a
// removed observed row was pruned.
func (c *RowStateCache) applySuccess(
	snapshot []RowStateKey, answers []wrapperapi.RowState,
) {
	snapshotSet := make(map[RowStateKey]struct{}, len(snapshot))
	for _, key := range snapshot {
		snapshotSet[key] = struct{}{}
	}

	c.mu.Lock()
	changed := false
	for key := range c.lastObserved {
		if _, ok := snapshotSet[key]; !ok {
			changed = true
			delete(c.answers, key)
		}
	}
	for i, key := range snapshot {
		answer := answers[i]
		next := rowStateFields{
			sessionState: stringPtr(answer.State),
			sessionType:  strPtr(answer.SessionType),
			jumpPane:     strPtr(answer.Pane),
			detachable:   answer.Dtach,
			stale:        false,
		}
		previous, existed := c.answers[key]
		if !existed || !reflect.DeepEqual(previous, next) {
			changed = true
		}
		c.answers[key] = next
	}
	c.lastObserved = snapshotSet
	if changed {
		c.generation++
	}
	c.mu.Unlock()

	if changed && c.onPublish != nil {
		c.onPublish()
	}
}

// applyError keeps the previous answers and marks every observed row that has
// one stale. A row with no prior answer stays absent. It advances the generation
// and publishes once when a stale flag changed, and returns the wrapped error.
func (c *RowStateCache) applyError(ctx context.Context, err error) error {
	c.mu.Lock()
	changed := false
	for group, names := range c.observed {
		for name := range names {
			key := RowStateKey{Vault: group.vault, Kind: group.kind, Name: name}
			fields, ok := c.answers[key]
			if !ok || fields.stale {
				continue
			}
			fields.stale = true
			c.answers[key] = fields
			changed = true
		}
	}
	if changed {
		c.generation++
	}
	c.mu.Unlock()

	if changed && c.onPublish != nil {
		c.onPublish()
	}
	return errors.Wrapf(ctx, err, "update row states")
}

// Run updates immediately and then every rowStateRefreshInterval until ctx is
// done. A refresh error is logged and marks stale; it never exits the process.
func (c *RowStateCache) Run(ctx context.Context) error {
	c.refresh(ctx)
	ticker := time.NewTicker(rowStateRefreshInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			c.refresh(ctx)
		}
	}
}

// refresh performs one update and logs its error.
func (c *RowStateCache) refresh(ctx context.Context) {
	if err := c.Update(ctx); err != nil {
		glog.Warningf("row-state cache refresh failed: %v", err)
	}
}

// stringPtr returns a pointer to a copy of value, always non-nil.
func stringPtr(value string) *string {
	copied := value
	return &copied
}

// cachedRowState returns the cache's last answer for a row, or zero fields when
// no cache is wired or it has no answer.
func (b *board) cachedRowState(vault Vault, kind, name string) (rowStateFields, bool) {
	if b.rowStates == nil {
		return rowStateFields{}, false
	}
	return b.rowStates.Lookup(vault.VaultName, kind, name)
}

// sessionStateFields returns the cached session fields and stale flag for a
// response row. The stale flag is null when the cache has no answer.
func (b *board) sessionStateFields(
	vault Vault, kind, name string,
) (*string, *string, *string, *bool) {
	fields, ok := b.cachedRowState(vault, kind, name)
	if !ok {
		return nil, nil, nil, nil
	}
	stale := fields.stale
	return fields.sessionState, fields.sessionType, fields.jumpPane, &stale
}

// responseRowState is the session-state field set one response row carries.
type responseRowState struct {
	sessionState      *string
	sessionType       *string
	jumpPane          *string
	detachable        bool
	sessionStateStale *bool
}

// cachedRowStateFields returns the response row's cached session fields.
func (b *board) cachedRowStateFields(vault Vault, kind, name string) responseRowState {
	sessionState, sessionType, jumpPane, stale := b.sessionStateFields(vault, kind, name)
	fields, _ := b.cachedRowState(vault, kind, name)
	return responseRowState{
		sessionState:      sessionState,
		sessionType:       sessionType,
		jumpPane:          jumpPane,
		detachable:        fields.detachable,
		sessionStateStale: stale,
	}
}

// observeTaskRows records the observed task rows for the vault, including any
// aborted rows fetched for the request.
func (b *board) observeTaskRows(vault Vault, rows []taskSnapshotRow) {
	if b.rowStates == nil {
		return
	}
	keys := make([]RowStateKey, 0, len(rows))
	for _, row := range rows {
		if row.item.ClaudeSessionID == "" || row.item.Name == "" {
			continue
		}
		keys = append(keys, RowStateKey{
			Vault: vault.VaultName,
			Kind:  holdKindTask,
			Name:  row.item.Name,
		})
	}
	b.rowStates.Observe(vault.VaultName, holdKindTask, keys)
}

// observeRowStateItems records the observed rows for a goal or topic list.
func (b *board) observeRowStateItems(vault Vault, kind string, items []ops.TaskListItem) {
	if b.rowStates == nil {
		return
	}
	keys := make([]RowStateKey, 0, len(items))
	for _, item := range items {
		if item.ClaudeSessionID == "" || item.Name == "" {
			continue
		}
		keys = append(keys, RowStateKey{
			Vault: vault.VaultName,
			Kind:  kind,
			Name:  item.Name,
		})
	}
	b.rowStates.Observe(vault.VaultName, kind, keys)
}
