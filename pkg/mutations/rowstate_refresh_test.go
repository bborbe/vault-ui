// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mutations_test

import (
	"context"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/board"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// clickFakeSource is the fake claude-wrapper batch source: it counts the
// row-states requests and answers every row as a sessionless row.
type clickFakeSource struct {
	mu    sync.Mutex
	calls int
}

func (s *clickFakeSource) RowStates(
	_ context.Context, rows []wrapperapi.RowStateQuery,
) ([]wrapperapi.RowState, error) {
	s.mu.Lock()
	s.calls++
	s.mu.Unlock()
	out := make([]wrapperapi.RowState, len(rows))
	for i, query := range rows {
		out[i] = wrapperapi.RowState{
			Vault: query.Vault, Kind: query.Kind, Name: query.Name, State: "no session",
		}
	}
	return out, nil
}

func (s *clickFakeSource) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

// clickFakeTicker never fires: the spec's interval is an hour, so any fetch
// before the test ends came from the click path, not a tick.
type clickFakeTicker struct {
	ch chan time.Time
}

func (t *clickFakeTicker) Chan() <-chan time.Time { return t.ch }

func (t *clickFakeTicker) Stop() {}

var _ = Describe("row-state refresh on clicks", func() {
	It("fetches before the interval elapses on a Start and a Stop click", func() {
		source := &clickFakeSource{}
		ticker := &clickFakeTicker{ch: make(chan time.Time, 1)}
		cache := board.NewRowStateCacheWithOptions(source, nil, board.RowStateCacheOptions{
			Interval:  time.Hour,
			NewTicker: func(time.Duration) board.RowStateTicker { return ticker },
		})
		h := newHarnessWithRowStates(nil, cache)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer GinkgoRecover()
			defer close(done)
			_ = cache.Run(ctx)
		}()
		defer func() {
			cancel()
			<-done
		}()

		cache.ClientConnected()
		cache.Observe(ctx, "Personal", "task", []board.RowStateKey{{
			Vault: "Personal", Kind: "task", Name: taskOneID,
		}})
		Eventually(source.callCount).Should(Equal(1))

		start := true
		_, err := h.service.UpdateRunning(
			ctx, "personal", taskOneID, api.UpdateRunningRequest{Running: &start},
		)
		Expect(err).NotTo(HaveOccurred())
		Eventually(source.callCount).Should(Equal(2))

		stop := false
		_, err = h.service.UpdateRunning(
			ctx, "personal", taskOneID, api.UpdateRunningRequest{Running: &stop},
		)
		Expect(err).NotTo(HaveOccurred())
		Eventually(source.callCount).Should(Equal(3))

		_, err = h.service.UpdateMode(
			ctx, "personal", taskOneID, api.UpdateModeRequest{Mode: "interactive"},
		)
		Expect(err).NotTo(HaveOccurred())
		Eventually(source.callCount).Should(Equal(4))
		Expect(len(ticker.ch)).To(Equal(0))
	})
})
