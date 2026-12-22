// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board

import (
	"context"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// blockingRowStates blocks each RowState call until release closes or the
// context ends, counting how many calls are in flight at once.
type blockingRowStates struct {
	release  chan struct{}
	mu       sync.Mutex
	inFlight int
	max      int
	calls    int
}

func (f *blockingRowStates) RowState(
	ctx context.Context, _, _, _ string,
) (wrapperapi.RowState, error) {
	f.mu.Lock()
	f.calls++
	f.inFlight++
	if f.inFlight > f.max {
		f.max = f.inFlight
	}
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.inFlight--
		f.mu.Unlock()
	}()
	select {
	case <-f.release:
		return wrapperapi.RowState{State: "live"}, nil
	case <-ctx.Done():
		return wrapperapi.RowState{}, ctx.Err()
	}
}

func (f *blockingRowStates) maxConcurrency() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.max
}

func (f *blockingRowStates) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

var _ = Describe("resolveRowState", func() {
	const sessionID = "11111111-1111-1111-1111-111111111111"

	It("does not call the wrapper for an empty kind or name", func() {
		source := &blockingRowStates{release: make(chan struct{})}
		close(source.release)
		b := &board{
			rowStates:       source,
			rowStateSlots:   make(chan struct{}, rowStateConcurrency),
			rowStateTimeout: time.Second,
		}
		for _, args := range [][3]string{
			{"", "Live", sessionID},
			{"task", "", sessionID},
		} {
			fields := b.resolveRowState(
				context.Background(), Vault{VaultName: "Personal"},
				args[0], args[1], args[2], "in_progress",
			)
			Expect(fields.sessionState).To(HaveValue(Equal("no session")))
		}
		Expect(source.callCount()).To(Equal(0))
	})

	It("bounds the per-call timeout", func() {
		source := &blockingRowStates{release: make(chan struct{})}
		b := &board{
			rowStates:       source,
			rowStateSlots:   make(chan struct{}, rowStateConcurrency),
			rowStateTimeout: 20 * time.Millisecond,
		}
		start := time.Now()
		fields := b.resolveRowState(
			context.Background(), Vault{VaultName: "Personal"},
			"task", "Live", sessionID, "in_progress",
		)
		Expect(fields.sessionState).To(HaveValue(Equal("unknown")))
		Expect(time.Since(start)).To(BeNumerically("<", time.Second))
	})

	It("keeps at most rowStateConcurrency calls in flight", func() {
		source := &blockingRowStates{release: make(chan struct{})}
		b := &board{
			rowStates:       source,
			rowStateSlots:   make(chan struct{}, rowStateConcurrency),
			rowStateTimeout: 5 * time.Second,
		}
		const total = rowStateConcurrency * 3
		done := make(chan struct{}, total)
		for i := 0; i < total; i++ {
			go func() {
				defer GinkgoRecover()
				b.resolveRowState(
					context.Background(), Vault{VaultName: "Personal"},
					"task", "Live", sessionID, "in_progress",
				)
				done <- struct{}{}
			}()
		}
		Eventually(source.callCount).Should(Equal(rowStateConcurrency))
		Consistently(source.maxConcurrency, "50ms").Should(Equal(rowStateConcurrency))
		close(source.release)
		for i := 0; i < total; i++ {
			<-done
		}
		Expect(source.maxConcurrency()).To(Equal(rowStateConcurrency))
		Expect(source.callCount()).To(Equal(total))
	})
})
