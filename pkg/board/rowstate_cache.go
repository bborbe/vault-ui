// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board

import (
	"context"
	stderrors "errors"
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
// every batch. It leaves room for more than one batch to use its own
// wrapperapi.RowStatesTimeout.
const rowStateBatchTimeout = 3 * wrapperapi.RowStatesTimeout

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
// is refreshed off the request path through the batch endpoint. Each batch stands
// alone: the rows of a failed batch keep their last answer, marked stale, and the
// rows of every other batch update.
type RowStateCache struct {
	source    RowStateBatchSource
	onPublish func()

	mu       sync.RWMutex
	observed map[rowStateGroup]map[string]struct{}
	answers  map[RowStateKey]rowStateFields
	// lastObserved is the observed set of the last update, so a row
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
// overall timeout. It stores each batch's answers and clears stale; the rows of
// a failed batch keep their previous answers, marked stale. It calls OnPublish
// once when the generation changed and returns the failed batches' errors.
func (c *RowStateCache) Update(ctx context.Context) error {
	if c.source == nil {
		return nil
	}
	snapshot := c.snapshotObserved()
	answers, err := c.fetchAll(ctx, snapshot)
	c.apply(snapshot, answers)
	if err != nil {
		return errors.Wrapf(ctx, err, "update row states")
	}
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

// fetchAll splits snapshot into batches and returns the answers of every batch
// that succeeded, with the joined errors of those that did not. A row without
// an entry got no answer.
func (c *RowStateCache) fetchAll(
	ctx context.Context, snapshot []RowStateKey,
) (map[RowStateKey]wrapperapi.RowState, error) {
	batchCtx, cancel := context.WithTimeout(ctx, rowStateBatchTimeout)
	defer cancel()
	answers := make(map[RowStateKey]wrapperapi.RowState, len(snapshot))
	var errs []error
	for start := 0; start < len(snapshot); start += rowStateMaxBatchRows {
		batch := snapshot[start:min(start+rowStateMaxBatchRows, len(snapshot))]
		result, err := c.fetchBatch(batchCtx, batch)
		if err != nil {
			errs = append(errs, err)
			if batchCtx.Err() != nil {
				break
			}
			continue
		}
		for i, key := range batch {
			answers[key] = result[i]
		}
	}
	return answers, stderrors.Join(errs...)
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

// apply stores the answers and marks every snapshot row without one stale,
// keeping its previous answer; a row that never had one stays absent. It
// advances the generation, and publishes once, only when a row's answer or stale
// flag changed, a row moved from absent to answered, or a removed observed row
// was pruned.
func (c *RowStateCache) apply(
	snapshot []RowStateKey, answers map[RowStateKey]wrapperapi.RowState,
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
	for _, key := range snapshot {
		previous, existed := c.answers[key]
		next := previous
		if answer, ok := answers[key]; ok {
			next = rowStateFields{
				sessionState: stringPtr(answer.State),
				sessionType:  strPtr(answer.SessionType),
				jumpPane:     strPtr(answer.Pane),
				detachable:   answer.Dtach,
			}
		} else if existed {
			next.stale = true
		} else {
			continue
		}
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

// showable reports whether some board view can show the row at now. A completed
// row outside the Done window is hidden from every view, and those rows are the
// vaults' whole history: observing them asked claude-wrapper for some 21,000
// states to show about 500.
func showable(item ops.TaskListItem, now time.Time) bool {
	return item.Status != "completed" || completedInWindow(item.CompletedDate, now)
}

// observeTaskRows records the showable task rows for the vault, including any
// aborted rows fetched for the request. The request's filters play no other part:
// only aborted rows depend on them, so a list without the aborted status prunes
// the aborted rows another client shows until that client's next list.
func (b *board) observeTaskRows(vault Vault, rows []taskSnapshotRow, now time.Time) {
	if b.rowStates == nil {
		return
	}
	keys := make([]RowStateKey, 0, len(rows))
	for _, row := range rows {
		if row.item.ClaudeSessionID == "" || row.item.Name == "" || !showable(row.item, now) {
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

// observeRowStateItems records the showable rows for a goal or topic list.
func (b *board) observeRowStateItems(
	vault Vault, kind string, items []ops.TaskListItem, now time.Time,
) {
	if b.rowStates == nil {
		return
	}
	keys := make([]RowStateKey, 0, len(items))
	for _, item := range items {
		if item.ClaudeSessionID == "" || item.Name == "" || !showable(item, now) {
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
