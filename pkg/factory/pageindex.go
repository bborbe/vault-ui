// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory

import (
	"sync"

	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/pkg/index"
	"github.com/bborbe/vault-cli/pkg/storage"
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
	pageStorage storage.PageStorage,
	currentDateTime libtime.CurrentDateTimeGetter,
	waiter libtime.WaiterDuration,
	metrics index.Metrics,
) index.PageIndex {
	return index.NewPageIndex(
		index.NewPageReader(pageStorage),
		index.NewDirectoryLister(),
		currentDateTime,
		waiter,
		metrics,
	)
}
