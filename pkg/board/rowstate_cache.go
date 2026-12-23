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

// rowStateRefreshInterval is the period between background refreshes while a
// board client is connected. It was 3 s, which cost claude-wrapper about a
// fifth of a core in ServeBatch with a board open; 15 s cuts the call rate five
// times, a Start / Stop / mode click refreshes immediately, and a state change
// the board did not trigger still surfaces within 15 s.
const rowStateRefreshInterval = 15 * time.Second

// rowStateObserveTimeout bounds the wait a request-path Observe spends on the
// fresh fetch it triggers after a connect or click, so a slow or down wrapper
// cannot hold a board request for the batch timeout. A timed-out fetch counts
// as an attempt: the answer stays absent or stale, never current.
const rowStateObserveTimeout = 2 * time.Second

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

// RowStateTicker is the interval timer the poller waits on. time.Ticker is
// adapted by rowStateRealTicker; a test supplies a fake clock through
// RowStateCacheOptions.NewTicker.
type RowStateTicker interface {
	Chan() <-chan time.Time
	Stop()
}

type rowStateRealTicker struct {
	ticker *time.Ticker
}

func (t rowStateRealTicker) Chan() <-chan time.Time { return t.ticker.C }

func (t rowStateRealTicker) Stop() { t.ticker.Stop() }

// RowStateCacheOptions tune the cache's background poller. Zero values keep
// the production defaults.
type RowStateCacheOptions struct {
	// Interval is the period between background refreshes while a board client
	// is connected; non-positive falls back to rowStateRefreshInterval.
	Interval time.Duration
	// ObserveTimeout bounds the request-path fetch after a connect or click;
	// non-positive falls back to rowStateObserveTimeout.
	ObserveTimeout time.Duration
	// NewTicker returns the timer the poller waits on; nil uses time.NewTicker.
	NewTicker func(time.Duration) RowStateTicker
}

// RowStateCache holds claude-wrapper's last answer for every observed row. It
// is refreshed off the request path through the batch endpoint. Each batch stands
// alone: the rows of a failed batch keep their last answer, marked stale, and the
// rows of every other batch update. It polls only while a board client is
// connected, drops the observed set when the last client leaves, and fetches at
// once on a client connect or a Start / Stop / mode click.
type RowStateCache struct {
	source         RowStateBatchSource
	onPublish      func()
	interval       time.Duration
	observeTimeout time.Duration
	newTicker      func(time.Duration) RowStateTicker

	// updateLock serializes refreshes so a connect-triggered fetch and the
	// background ticker never issue the same batch twice. It is a one-slot
	// channel so a waiting request can give up on its own context deadline
	// instead of queuing behind a slow fetch.
	updateLock chan struct{}

	mu      sync.RWMutex
	clients int
	// epoch advances on every client connect and every click refresh; a group's
	// answer is fresh only when it was fetched in the current epoch or later.
	epoch      uint64
	groupEpoch map[rowStateGroup]uint64
	observed   map[rowStateGroup]map[string]struct{}
	answers    map[RowStateKey]rowStateFields
	// lastObserved is the observed set of the last update, so a row
	// removed from the observed set counts as a change on that update.
	lastObserved map[RowStateKey]struct{}
	generation   uint64
	wake         chan struct{}
}

// NewRowStateCache returns an empty cache over source. source may be nil (tests).
func NewRowStateCache(source RowStateBatchSource, onPublish func()) *RowStateCache {
	return NewRowStateCacheWithOptions(source, onPublish, RowStateCacheOptions{})
}

// NewRowStateCacheWithOptions returns an empty cache over source with the given
// poller options. source may be nil (tests).
func NewRowStateCacheWithOptions(
	source RowStateBatchSource, onPublish func(), options RowStateCacheOptions,
) *RowStateCache {
	interval := options.Interval
	if interval <= 0 {
		interval = rowStateRefreshInterval
	}
	observeTimeout := options.ObserveTimeout
	if observeTimeout <= 0 {
		observeTimeout = rowStateObserveTimeout
	}
	newTicker := options.NewTicker
	if newTicker == nil {
		newTicker = func(period time.Duration) RowStateTicker {
			return rowStateRealTicker{ticker: time.NewTicker(period)}
		}
	}
	return &RowStateCache{
		source:         source,
		onPublish:      onPublish,
		interval:       interval,
		observeTimeout: observeTimeout,
		newTicker:      newTicker,
		updateLock:     make(chan struct{}, 1),
		observed:       map[rowStateGroup]map[string]struct{}{},
		answers:        map[RowStateKey]rowStateFields{},
		lastObserved:   map[RowStateKey]struct{}{},
		groupEpoch:     map[rowStateGroup]uint64{},
		wake:           make(chan struct{}, 1),
	}
}

// Observe replaces the observed row set for (vault, kind) with keys. Another
// vault's or another kind's observed set is never touched. When a board client
// is connected and this group has no answer from the current connect epoch, it
// fetches under the observe timeout before returning, so the first answer after
// a connect is never a pre-connect cached state.
func (c *RowStateCache) Observe(vault, kind string, keys []RowStateKey) {
	c.observe(context.Background(), vault, kind, keys)
}

// observe is Observe with the board request's context.
func (c *RowStateCache) observe(
	ctx context.Context, vault, kind string, keys []RowStateKey,
) {
	group := rowStateGroup{vault: vault, kind: kind}
	set := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		if key.Name == "" {
			continue
		}
		set[key.Name] = struct{}{}
	}
	c.mu.Lock()
	if len(set) == 0 {
		delete(c.observed, group)
	} else {
		c.observed[group] = set
	}
	c.mu.Unlock()
	observeCtx, cancel := context.WithTimeout(ctx, c.observeTimeout)
	defer cancel()
	c.refreshIfGroupStale(observeCtx, group)
}

// ClientConnected records one board client's event stream opening. The first
// client clears the pre-connect answers and every connect advances the epoch so
// the client's first answer comes from a fetch made after it connected. A
// later client marks the cached answers stale until the fresh fetch lands, so
// a pre-connect state is never presented as current.
func (c *RowStateCache) ClientConnected() {
	c.mu.Lock()
	c.clients++
	c.epoch++
	changed := false
	if c.clients == 1 {
		c.answers = map[RowStateKey]rowStateFields{}
		c.lastObserved = map[RowStateKey]struct{}{}
	} else {
		changed = c.markStaleLocked()
		if changed {
			c.generation++
		}
	}
	c.mu.Unlock()
	if changed && c.onPublish != nil {
		c.onPublish()
	}
	c.signalWake()
}

// ClientDisconnected records one board client's event stream closing. When the
// last client leaves, the polled set and cached answers are dropped, so no
// row-state request is made while nobody is watching.
func (c *RowStateCache) ClientDisconnected() {
	c.mu.Lock()
	if c.clients > 0 {
		c.clients--
	}
	if c.clients == 0 {
		c.observed = map[rowStateGroup]map[string]struct{}{}
		c.answers = map[RowStateKey]rowStateFields{}
		c.lastObserved = map[RowStateKey]struct{}{}
		c.groupEpoch = map[rowStateGroup]uint64{}
	}
	c.mu.Unlock()
}

// RequestRefresh asks the poller to fetch now instead of waiting for the next
// interval — a Start, Stop or mode click changes a row's session state and the
// board must show the wrapper's answer without a tick delay. It advances the
// epoch so the next board answer waits for that fresh fetch, and marks the
// previous answers stale so a pre-click state is never presented as current.
// It never blocks.
func (c *RowStateCache) RequestRefresh() {
	c.mu.Lock()
	c.epoch++
	changed := c.markStaleLocked()
	if changed {
		c.generation++
	}
	c.mu.Unlock()
	if changed && c.onPublish != nil {
		c.onPublish()
	}
	c.signalWake()
}

// markStaleLocked marks every cached answer stale and reports whether any
// changed. The caller holds c.mu.
func (c *RowStateCache) markStaleLocked() bool {
	changed := false
	for key, fields := range c.answers {
		if fields.stale {
			continue
		}
		fields.stale = true
		c.answers[key] = fields
		changed = true
	}
	return changed
}

// signalWake wakes Run for a pending connect or click refresh.
func (c *RowStateCache) signalWake() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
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
	if err := c.lockUpdate(ctx); err != nil {
		return errors.Wrapf(ctx, err, "lock row-state update")
	}
	defer c.unlockUpdate()
	return c.update(ctx)
}

// lockUpdate takes the refresh lock, giving up when ctx ends so a request-path
// wait is bounded by its own deadline.
func (c *RowStateCache) lockUpdate(ctx context.Context) error {
	select {
	case c.updateLock <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *RowStateCache) unlockUpdate() { <-c.updateLock }

// update performs one fetch and applies its answer. The caller holds updateLock.
func (c *RowStateCache) update(ctx context.Context) error {
	if c.source == nil {
		return nil
	}
	fetchEpoch := c.currentEpoch()
	snapshot := c.snapshotObserved()
	answers, err := c.fetchAll(ctx, snapshot)
	c.apply(snapshot, answers, fetchEpoch)
	if err != nil {
		return errors.Wrapf(ctx, err, "update row states")
	}
	return nil
}

// currentEpoch returns the freshness epoch the next fetch is recorded under.
func (c *RowStateCache) currentEpoch() uint64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.epoch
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
// was pruned. It records each fetched group's epoch as fetchEpoch, so a connect
// during the fetch leaves the group stale for the next answer. A fetch that
// started before a connect or click, or whose group the last client dropped
// while it ran, stores nothing.
func (c *RowStateCache) apply(
	snapshot []RowStateKey, answers map[RowStateKey]wrapperapi.RowState, fetchEpoch uint64,
) {
	snapshotSet := make(map[RowStateKey]struct{}, len(snapshot))
	for _, key := range snapshot {
		snapshotSet[key] = struct{}{}
	}

	c.mu.Lock()
	if fetchEpoch < c.epoch {
		c.mu.Unlock()
		return
	}
	changed := false
	for key := range c.lastObserved {
		if _, ok := snapshotSet[key]; !ok {
			changed = true
			delete(c.answers, key)
		}
	}
	activeSet := make(map[RowStateKey]struct{}, len(snapshot))
	activeGroups := make(map[rowStateGroup]struct{})
	for _, key := range snapshot {
		group := rowStateGroup{vault: key.Vault, kind: key.Kind}
		if _, observed := c.observed[group]; !observed {
			continue
		}
		activeGroups[group] = struct{}{}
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
		activeSet[key] = struct{}{}
	}
	c.lastObserved = activeSet
	for group := range activeGroups {
		c.groupEpoch[group] = fetchEpoch
	}
	if changed {
		c.generation++
	}
	c.mu.Unlock()

	if changed && c.onPublish != nil {
		c.onPublish()
	}
}

// Run polls every observed row once per interval while at least one board
// client is connected, and never while none is. A client connect, a click and
// a context cancellation wake it early. A refresh error is logged and marks
// the answers stale; it never exits the process.
func (c *RowStateCache) Run(ctx context.Context) error {
	ticker := c.newTicker(c.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.Chan():
			c.refreshNow(ctx)
		case <-c.wake:
			c.refreshIfStale(ctx)
		}
	}
}

// refreshNow performs one fetch of every observed row while a board client is
// connected. It logs a failed refresh and leaves the answers stale.
func (c *RowStateCache) refreshNow(ctx context.Context) {
	if err := c.lockUpdate(ctx); err != nil {
		return
	}
	defer c.unlockUpdate()
	if !c.hasClients() {
		return
	}
	if err := c.update(ctx); err != nil {
		glog.Warningf("row-state cache refresh failed: %v", err)
	}
}

// refreshIfStale fetches when any observed group has no answer from the
// current connect epoch.
func (c *RowStateCache) refreshIfStale(ctx context.Context) {
	if !c.hasClients() || !c.hasStaleGroup() {
		return
	}
	if err := c.lockUpdate(ctx); err != nil {
		return
	}
	defer c.unlockUpdate()
	if !c.hasClients() || !c.hasStaleGroup() {
		return
	}
	if err := c.update(ctx); err != nil {
		glog.Warningf("row-state cache refresh failed: %v", err)
	}
}

// refreshIfGroupStale fetches when group has no answer from the current
// connect epoch. Observe calls it on the request path so the first answer after
// a client connects is never a pre-connect cached state. The staleness check
// runs before taking the refresh lock, so a normal request never waits behind
// an in-flight background fetch, and the lock wait is bounded by ctx.
func (c *RowStateCache) refreshIfGroupStale(ctx context.Context, group rowStateGroup) {
	if !c.hasClients() || !c.groupIsStale(group) {
		return
	}
	if err := c.lockUpdate(ctx); err != nil {
		c.markGroupAttempt(group)
		return
	}
	defer c.unlockUpdate()
	if !c.hasClients() || !c.groupIsStale(group) {
		return
	}
	if err := c.update(ctx); err != nil {
		glog.Warningf("row-state cache refresh failed: %v", err)
	}
}

// markGroupAttempt records a failed or abandoned request-path attempt for
// group in the current epoch, so later requests do not each wait again; the
// next interval tick still retries.
func (c *RowStateCache) markGroupAttempt(group rowStateGroup) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.observed[group]) > 0 {
		c.groupEpoch[group] = c.epoch
	}
}

// hasClients reports whether a board client is connected.
func (c *RowStateCache) hasClients() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.clients > 0
}

// hasStaleGroup reports whether any observed group has no answer from the
// current connect epoch.
func (c *RowStateCache) hasStaleGroup() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for group, names := range c.observed {
		if len(names) > 0 && c.groupEpoch[group] < c.epoch {
			return true
		}
	}
	return false
}

// groupIsStale reports whether group is observed and has no answer from the
// current connect epoch.
func (c *RowStateCache) groupIsStale(group rowStateGroup) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if len(c.observed[group]) == 0 {
		return false
	}
	return c.groupEpoch[group] < c.epoch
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
func (b *board) observeTaskRows(
	ctx context.Context, vault Vault, rows []taskSnapshotRow, now time.Time,
) {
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
	b.rowStates.observe(ctx, vault.VaultName, holdKindTask, keys)
}

// observeRowStateItems records the showable rows for a goal or topic list.
func (b *board) observeRowStateItems(
	ctx context.Context, vault Vault, kind string, items []ops.TaskListItem, now time.Time,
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
	b.rowStates.observe(ctx, vault.VaultName, kind, keys)
}
