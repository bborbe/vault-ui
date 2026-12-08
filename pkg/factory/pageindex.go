// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory

import (
	"context"
	"sync"

	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/pkg/index"
	"github.com/bborbe/vault-cli/pkg/storage"
	"github.com/golang/glog"
)

// PageIndexMetrics is a thread-safe counter implementing vault-cli's
// index.Metrics. FileReads reports the running total so the cleanup sweep can
// log how many page files were actually read between two passes.
type PageIndexMetrics struct {
	mu                    sync.Mutex
	fileReads             int64
	changedPagesUnbounded int64
}

// NewPageIndexMetrics returns an empty counter.
func NewPageIndexMetrics() *PageIndexMetrics {
	return &PageIndexMetrics{}
}

// FileRead counts one single-file page read.
func (m *PageIndexMetrics) FileRead(reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fileReads++
}

// ChangedPagesUnbounded counts one refused changed-set bound.
func (m *PageIndexMetrics) ChangedPagesUnbounded(reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.changedPagesUnbounded++
}

// FileReads returns the total number of single-file page reads counted since
// the process started.
func (m *PageIndexMetrics) FileReads() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.fileReads
}

// ChangedPagesUnboundedCount returns the total number of refused changed-set
// bounds counted since the process started.
func (m *PageIndexMetrics) ChangedPagesUnboundedCount() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.changedPagesUnbounded
}

// CreatePageIndex returns the process-wide page index. It is built once in
// main's composition and shared by every vault's cleanup ops; building it in
// CreateOpSet would cold-rebuild it on every cleanup pass and every mutation
// request.
func CreatePageIndex(
	ctx context.Context,
	pageStorage storage.PageStorage,
	currentDateTime libtime.CurrentDateTimeGetter,
	waiter libtime.WaiterDuration,
	metrics index.Metrics,
) index.PageIndex {
	return CreatePageIndexWithStore(
		pageStorage, currentDateTime, waiter, metrics, openPageIndexStore(ctx),
	)
}

// CreatePageIndexWithStore is CreatePageIndex over an explicit store, so a test
// can point at a temporary file instead of the process-wide user cache.
func CreatePageIndexWithStore(
	pageStorage storage.PageStorage,
	currentDateTime libtime.CurrentDateTimeGetter,
	waiter libtime.WaiterDuration,
	metrics index.Metrics,
	store index.Store,
) index.PageIndex {
	return index.NewPageIndexWithStore(
		index.NewPageReader(pageStorage),
		index.NewDirectoryLister(),
		currentDateTime,
		waiter,
		metrics,
		store,
	)
}

// openPageIndexStore opens the on-disk page index cache so a restart hydrates
// each key instead of re-parsing every vault file. Without it a cold start
// re-reads the whole population: measured 2026-12-08 on the live service, the
// first pass read 91 553 files over 6 h 08 m, while every later pass read 22-134.
//
// The store is a cache by contract: vault-cli discards one that is missing,
// empty, damaged, unreadable or written by a different parser, and falls back
// to a full parse. A failure here therefore costs a cold start, never a wrong
// answer — which is why this returns nil rather than propagating an error.
func openPageIndexStore(ctx context.Context) index.Store {
	path, err := index.DefaultStorePath("vault-ui")
	if err != nil {
		glog.Warningf("page index store disabled, no user cache dir: %v", err)
		return nil
	}
	return index.NewBoltStore(
		ctx,
		path,
		index.CurrentWriterIdentity(ctx),
		glog.Warningf,
		glog.V(2).Infof,
	)
}
