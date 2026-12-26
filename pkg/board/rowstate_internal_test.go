// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board

import (
	"context"
	stderrors "errors"
	"fmt"
	"sync"
	"time"

	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault/pkg/ops"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/launchregistry"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// fakeBatchSource is a controllable RowStateBatchSource: it records every batch
// it receives, answers from answers or a default, and can fail, block or return
// a short response.
type fakeBatchSource struct {
	mu      sync.Mutex
	calls   [][]wrapperapi.RowStateQuery
	answers map[string]wrapperapi.RowState
	err     error
	block   chan struct{}
	short   bool
	// errOn fails a call that names this row; every other call answers.
	errOn string
	// deadline records the deadline of the context handed to the last call.
	deadline time.Time
	// now, when set, timestamps each call; calledAt records one time per call.
	now      func() time.Time
	calledAt []time.Time
}

func (f *fakeBatchSource) RowStates(
	ctx context.Context, rows []wrapperapi.RowStateQuery,
) ([]wrapperapi.RowState, error) {
	f.mu.Lock()
	f.calls = append(f.calls, append([]wrapperapi.RowStateQuery(nil), rows...))
	if f.now != nil {
		f.calledAt = append(f.calledAt, f.now())
	}
	block := f.block
	err := f.err
	short := f.short
	for _, query := range rows {
		if f.errOn != "" && query.Name == f.errOn {
			err = stderrors.New("batch of " + f.errOn + " failed")
		}
	}
	if deadline, ok := ctx.Deadline(); ok {
		f.deadline = deadline
	}
	f.mu.Unlock()
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err != nil {
		return nil, err
	}
	if short {
		return nil, nil
	}
	out := make([]wrapperapi.RowState, len(rows))
	for i, query := range rows {
		answer, ok := f.answers[query.Vault+"/"+query.Kind+"/"+query.Name]
		if !ok {
			answer = wrapperapi.RowState{
				Vault: query.Vault, Kind: query.Kind, Name: query.Name, State: "live",
			}
		}
		out[i] = answer
	}
	return out, nil
}

func (f *fakeBatchSource) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeBatchSource) callsCopy() [][]wrapperapi.RowStateQuery {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([][]wrapperapi.RowStateQuery, len(f.calls))
	for i, call := range f.calls {
		out[i] = append([]wrapperapi.RowStateQuery(nil), call...)
	}
	return out
}

func (f *fakeBatchSource) setAnswer(vault, kind, name string, answer wrapperapi.RowState) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.answers == nil {
		f.answers = map[string]wrapperapi.RowState{}
	}
	f.answers[vault+"/"+kind+"/"+name] = answer
}

func (f *fakeBatchSource) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakeBatchSource) setShort(short bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.short = short
}

func (f *fakeBatchSource) callTimes() []time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]time.Time(nil), f.calledAt...)
}

// fakeRowStateTicker is a controllable interval timer: advance delivers one
// tick per interval, so a spec drives the poller's clock without sleeping.
type fakeRowStateTicker struct {
	ticks chan time.Time
	once  sync.Once
}

func newFakeRowStateTicker() *fakeRowStateTicker {
	return &fakeRowStateTicker{ticks: make(chan time.Time, 64)}
}

func (t *fakeRowStateTicker) Chan() <-chan time.Time { return t.ticks }

func (t *fakeRowStateTicker) Stop() {
	t.once.Do(func() {})
}

func (t *fakeRowStateTicker) advance(window, interval time.Duration) {
	for elapsed := time.Duration(0); elapsed < window; elapsed += interval {
		t.ticks <- time.Time{}
	}
}

func keys(vault, kind string, names ...string) []RowStateKey {
	out := make([]RowStateKey, 0, len(names))
	for _, name := range names {
		out = append(out, RowStateKey{Vault: vault, Kind: kind, Name: name})
	}
	return out
}

var _ = Describe("RowStateCache", func() {
	var ctx context.Context
	BeforeEach(func() {
		ctx = context.Background()
	})

	It("returns false for a cold lookup", func() {
		cache := NewRowStateCache(&fakeBatchSource{}, nil)
		fields, ok := cache.Lookup("V", "task", "A")
		Expect(ok).To(BeFalse())
		Expect(fields.sessionState).To(BeNil())
		Expect(fields.stale).To(BeFalse())
	})

	It("fetches many observed rows in one batch call", func() {
		source := &fakeBatchSource{}
		cache := NewRowStateCache(source, nil)
		cache.Observe("V", "task", keys("V", "task", "A", "B", "C", "D", "E"))

		Expect(cache.Update(ctx)).To(Succeed())
		Expect(source.callCount()).To(Equal(1))
		Expect(source.callsCopy()[0]).To(HaveLen(5))
		for _, name := range []string{"A", "B", "C", "D", "E"} {
			fields, ok := cache.Lookup("V", "task", name)
			Expect(ok).To(BeTrue(), name)
			Expect(fields.sessionState).To(HaveValue(Equal("live")), name)
			Expect(fields.stale).To(BeFalse(), name)
		}
	})

	It("splits rows into batches bounded by rowStateMaxBatchRows", func() {
		source := &fakeBatchSource{}
		cache := NewRowStateCache(source, nil)
		names := make([]string, 0, rowStateMaxBatchRows+1)
		for i := 0; i <= rowStateMaxBatchRows; i++ {
			names = append(names, "Row"+string(rune('a'+i%26))+string(rune('0'+i%10))+time.Duration(i).String())
		}
		cache.Observe("V", "task", keys("V", "task", names...))

		Expect(cache.Update(ctx)).To(Succeed())
		calls := source.callsCopy()
		Expect(calls).To(HaveLen(2))
		Expect(calls[0]).To(HaveLen(rowStateMaxBatchRows))
		Expect(calls[1]).To(HaveLen(1))
	})

	It("bounds the whole update with one overall timeout", func() {
		source := &fakeBatchSource{}
		cache := NewRowStateCache(source, nil)
		cache.Observe("V", "task", keys("V", "task", "A"))

		Expect(cache.Update(ctx)).To(Succeed())
		Expect(source.deadline).NotTo(BeZero())
		remaining := time.Until(source.deadline)
		Expect(remaining).To(BeNumerically("<=", rowStateBatchTimeout))
		Expect(remaining).To(BeNumerically(">", rowStateBatchTimeout-time.Second))
	})

	It("treats a short response as an error for the batch", func() {
		source := &fakeBatchSource{}
		source.setShort(true)
		cache := NewRowStateCache(source, nil)
		cache.Observe("V", "task", keys("V", "task", "A"))

		Expect(cache.Update(ctx)).To(HaveOccurred())
		_, ok := cache.Lookup("V", "task", "A")
		Expect(ok).To(BeFalse())
	})

	It("keeps the last answer and marks it stale on error, never unknown", func() {
		source := &fakeBatchSource{}
		source.setAnswer("V", "task", "A", wrapperapi.RowState{
			State: "live", SessionType: "interactive", Pane: "7",
		})
		cache := NewRowStateCache(source, nil)
		cache.Observe("V", "task", keys("V", "task", "A"))
		Expect(cache.Update(ctx)).To(Succeed())

		source.setErr(stderrors.New("wrapper down"))
		Expect(cache.Update(ctx)).To(HaveOccurred())
		fields, ok := cache.Lookup("V", "task", "A")
		Expect(ok).To(BeTrue())
		Expect(fields.sessionState).To(HaveValue(Equal("live")))
		Expect(fields.sessionType).To(HaveValue(Equal("interactive")))
		Expect(fields.jumpPane).To(HaveValue(Equal("7")))
		Expect(fields.stale).To(BeTrue())
	})

	It("updates the other batches when one batch fails", func() {
		source := &fakeBatchSource{}
		publishes := 0
		cache := NewRowStateCache(source, func() { publishes++ })
		names := make([]string, 0, 2*rowStateMaxBatchRows+1)
		for i := 0; i <= 2*rowStateMaxBatchRows; i++ {
			names = append(names, fmt.Sprintf("Row%05d", i))
		}
		first, middle, last := names[0], names[rowStateMaxBatchRows], names[2*rowStateMaxBatchRows]
		cache.Observe("V", "task", keys("V", "task", names...))
		Expect(cache.Update(ctx)).To(Succeed())

		for _, name := range []string{first, middle, last} {
			source.setAnswer("V", "task", name, wrapperapi.RowState{State: "closing"})
		}
		source.errOn = middle
		err := cache.Update(ctx)
		Expect(err).To(MatchError(ContainSubstring("batch of " + middle + " failed")))
		Expect(source.callCount()).To(Equal(6))
		Expect(publishes).To(Equal(2))

		for _, name := range []string{first, last} {
			fields, ok := cache.Lookup("V", "task", name)
			Expect(ok).To(BeTrue(), name)
			Expect(fields.sessionState).To(HaveValue(Equal("closing")), name)
			Expect(fields.stale).To(BeFalse(), name)
		}
		failed, ok := cache.Lookup("V", "task", middle)
		Expect(ok).To(BeTrue())
		Expect(failed.sessionState).To(HaveValue(Equal("live")))
		Expect(failed.stale).To(BeTrue())

		source.errOn = ""
		Expect(cache.Update(ctx)).To(Succeed())
		recovered, _ := cache.Lookup("V", "task", middle)
		Expect(recovered.sessionState).To(HaveValue(Equal("closing")))
		Expect(recovered.stale).To(BeFalse())
	})

	It("lets one batch use its whole request timeout within the overall limit", func() {
		Expect(rowStateBatchTimeout).To(BeNumerically(">=", 2*wrapperapi.RowStatesTimeout))
	})

	It("leaves a row with no prior answer absent on error", func() {
		source := &fakeBatchSource{}
		source.setErr(stderrors.New("wrapper down"))
		cache := NewRowStateCache(source, nil)
		cache.Observe("V", "task", keys("V", "task", "A"))

		Expect(cache.Update(ctx)).To(HaveOccurred())
		_, ok := cache.Lookup("V", "task", "A")
		Expect(ok).To(BeFalse())
	})

	It("publishes once on change and not on an unchanged refresh", func() {
		publishes := 0
		source := &fakeBatchSource{}
		cache := NewRowStateCache(source, func() { publishes++ })
		cache.Observe("V", "task", keys("V", "task", "A"))

		Expect(cache.Update(ctx)).To(Succeed())
		Expect(publishes).To(Equal(1))
		Expect(cache.Generation()).To(Equal(uint64(1)))

		Expect(cache.Update(ctx)).To(Succeed())
		Expect(publishes).To(Equal(1))
		Expect(cache.Generation()).To(Equal(uint64(1)))

		source.setAnswer("V", "task", "A", wrapperapi.RowState{State: "closing"})
		Expect(cache.Update(ctx)).To(Succeed())
		Expect(publishes).To(Equal(2))
		Expect(cache.Generation()).To(Equal(uint64(2)))
	})

	It("counts an observed-set removal as a change and prunes per vault and kind", func() {
		publishes := 0
		source := &fakeBatchSource{}
		cache := NewRowStateCache(source, func() { publishes++ })
		cache.Observe("V", "task", keys("V", "task", "A", "B"))
		cache.Observe("V", "goal", keys("V", "goal", "G"))
		cache.Observe("W", "task", keys("W", "task", "W1"))

		Expect(cache.Update(ctx)).To(Succeed())
		Expect(publishes).To(Equal(1))

		// Replacing the goal set removes G and adds H; the task and other-vault
		// observations are untouched.
		cache.Observe("V", "goal", keys("V", "goal", "H"))
		Expect(cache.Update(ctx)).To(Succeed())
		Expect(publishes).To(Equal(2))
		last := source.callsCopy()[1]
		Expect(last).To(ConsistOf(
			wrapperapi.RowStateQuery{Vault: "V", Kind: "task", Name: "A"},
			wrapperapi.RowStateQuery{Vault: "V", Kind: "task", Name: "B"},
			wrapperapi.RowStateQuery{Vault: "V", Kind: "goal", Name: "H"},
			wrapperapi.RowStateQuery{Vault: "W", Kind: "task", Name: "W1"},
		))
		_, goalRemoved := cache.Lookup("V", "goal", "G")
		Expect(goalRemoved).To(BeFalse())
		_, taskKept := cache.Lookup("V", "task", "A")
		Expect(taskKept).To(BeTrue())
	})
})

var _ = Describe("RowStateCache polling lifecycle", func() {
	const interval = 15 * time.Second

	runCache := func(cache *RowStateCache) (context.CancelFunc, <-chan struct{}) {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer GinkgoRecover()
			defer close(done)
			_ = cache.Run(ctx)
		}()
		return cancel, done
	}

	It("makes no requests while no board client is connected and drops the polled set", func() {
		source := &fakeBatchSource{}
		ticker := newFakeRowStateTicker()
		cache := NewRowStateCacheWithOptions(source, nil, RowStateCacheOptions{
			Interval:  interval,
			NewTicker: func(time.Duration) RowStateTicker { return ticker },
		})
		cancel, done := runCache(cache)
		defer func() {
			cancel()
			<-done
		}()

		cache.ClientConnected()
		cache.Observe("V", "task", keys("V", "task", "A"))
		Eventually(source.callCount).Should(Equal(1))
		ticker.advance(interval, interval)
		Eventually(source.callCount).Should(Equal(2))

		cache.ClientDisconnected()
		Expect(cache.snapshotObserved()).To(BeEmpty())
		_, stillAnswered := cache.Lookup("V", "task", "A")
		Expect(stillAnswered).To(BeFalse())

		connectedCalls := source.callCount()
		ticker.advance(60*time.Second, interval)
		Eventually(func() int { return len(ticker.ticks) }).Should(Equal(0))
		Consistently(source.callCount, 100*time.Millisecond).Should(Equal(connectedCalls))
	})

	It("fetches states after a client connects before the first answer", func() {
		ctx := context.Background()
		now := time.Date(2026, 12, 23, 11, 0, 0, 0, time.UTC)
		source := &fakeBatchSource{now: func() time.Time { return now }}
		cache := NewRowStateCache(source, nil)
		cache.Observe("V", "task", keys("V", "task", "A"))
		source.setAnswer("V", "task", "A", wrapperapi.RowState{State: "live"})
		Expect(cache.Update(ctx)).To(Succeed())
		Expect(source.callCount()).To(Equal(1))

		connectAt := now
		cache.ClientConnected()
		now = now.Add(time.Minute)
		source.setAnswer("V", "task", "A", wrapperapi.RowState{State: "starting"})
		cache.Observe("V", "task", keys("V", "task", "A"))

		fields, ok := cache.Lookup("V", "task", "A")
		Expect(ok).To(BeTrue())
		Expect(fields.sessionState).To(HaveValue(Equal("starting")))
		calls := source.callTimes()
		Expect(calls).To(HaveLen(2))
		Expect(calls[1]).To(BeTemporally(">", connectAt))

		// A second Observe in the same connect epoch serves the fresh answer
		// without another fetch.
		cache.Observe("V", "task", keys("V", "task", "A"))
		Expect(source.callCount()).To(Equal(2))
	})

	It("refreshes immediately when asked, before the interval elapses", func() {
		source := &fakeBatchSource{}
		ticker := newFakeRowStateTicker()
		cache := NewRowStateCacheWithOptions(source, nil, RowStateCacheOptions{
			Interval:  interval,
			NewTicker: func(time.Duration) RowStateTicker { return ticker },
		})
		cancel, done := runCache(cache)
		defer func() {
			cancel()
			<-done
		}()

		cache.ClientConnected()
		cache.Observe("V", "task", keys("V", "task", "A"))
		Eventually(source.callCount).Should(Equal(1))

		cache.RequestRefresh()
		Eventually(source.callCount).Should(Equal(2))
		Expect(len(ticker.ticks)).To(Equal(0))
	})

	It("bounds the request-path fetch and counts a failed attempt", func() {
		source := &fakeBatchSource{block: make(chan struct{})}
		cache := NewRowStateCacheWithOptions(source, nil, RowStateCacheOptions{
			ObserveTimeout: 50 * time.Millisecond,
		})
		cache.ClientConnected()
		cache.Observe("V", "task", keys("V", "task", "A"))
		Expect(source.callCount()).To(Equal(1))
		_, ok := cache.Lookup("V", "task", "A")
		Expect(ok).To(BeFalse())

		// The failed attempt counts for this epoch, so the next request does not
		// wait on another fetch.
		cache.Observe("V", "task", keys("V", "task", "A"))
		Expect(source.callCount()).To(Equal(1))
		close(source.block)
	})

	It("discards a fetch that completes after the last client disconnected", func() {
		source := &fakeBatchSource{block: make(chan struct{})}
		cache := NewRowStateCache(source, nil)
		ctx := context.Background()
		cache.Observe("V", "task", keys("V", "task", "A"))
		cache.ClientConnected()

		done := make(chan error, 1)
		go func() {
			defer GinkgoRecover()
			done <- cache.Update(ctx)
		}()
		Eventually(source.callCount).Should(Equal(1))

		cache.ClientDisconnected()
		close(source.block)
		Expect(<-done).To(Succeed())

		_, ok := cache.Lookup("V", "task", "A")
		Expect(ok).To(BeFalse())
		Expect(cache.Generation()).To(Equal(uint64(0)))
	})

	It("marks cached answers stale when a refresh is requested", func() {
		source := &fakeBatchSource{}
		cache := NewRowStateCache(source, nil)
		cache.ClientConnected()
		cache.Observe("V", "task", keys("V", "task", "A"))
		fields, ok := cache.Lookup("V", "task", "A")
		Expect(ok).To(BeTrue())
		Expect(fields.stale).To(BeFalse())

		cache.RequestRefresh()
		fields, ok = cache.Lookup("V", "task", "A")
		Expect(ok).To(BeTrue())
		Expect(fields.stale).To(BeTrue())
	})
})

// internalVaults is a minimal VaultsProvider for the cache's board-level specs.
type internalVaults struct {
	vaults []Vault
}

func (v internalVaults) Vaults(context.Context) ([]Vault, error) { return v.vaults, nil }

type internalOps struct {
	items map[string][]ops.TaskListItem
}

func (o internalOps) List(Vault) ops.ListOperation { return internalList(o) }

type internalList struct {
	items map[string][]ops.TaskListItem
}

func (l internalList) Execute(
	_ context.Context,
	_, _, pagesDir string,
	_ []string,
	_ bool,
	_, _ string,
	_ bool,
) ([]ops.TaskListItem, error) {
	return l.items[pagesDir], nil
}

type internalIndex struct{}

func (internalIndex) Revision(string) uint64 { return 1 }

var internalVault = Vault{
	Name:         "v1",
	VaultName:    "V1",
	Path:         "/v1",
	TasksFolder:  "Tasks",
	GoalsFolder:  "Goals",
	TopicsFolder: "Topics",
}

func internalTestBoard(
	items map[string][]ops.TaskListItem,
	cache *RowStateCache,
	source *vaultapi.Source,
) Board {
	return New(Deps{
		Vaults: internalVaults{vaults: []Vault{internalVault}},
		Ops:    internalOps{items: items},
		Launch: launchregistry.NewRegistry(),
		Clock: libtime.CurrentDateTimeGetterFunc(
			func() libtime.DateTime { return libtime.DateTime(time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)) },
		),
		Index:     internalIndex{},
		RowStates: cache,
		Source:    source,
	})
}

var _ = Describe("board row-state observation", func() {
	const sessionID = "11111111-1111-1111-1111-111111111111"

	It("observes only rows with a non-empty session id", func() {
		cache := NewRowStateCache(&fakeBatchSource{}, nil)
		service := internalTestBoard(map[string][]ops.TaskListItem{
			"Tasks": {
				{Name: "WithSession", Status: "in_progress", ClaudeSessionID: sessionID},
				{Name: "NoSession", Status: "in_progress"},
			},
		}, cache, nil)

		_, err := service.ListTasks(context.Background(), TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(cache.snapshotObserved()).To(ConsistOf(RowStateKey{
			Vault: "V1", Kind: "task", Name: "WithSession",
		}))
	})

	It("leaves out completed rows no view can show, whatever the request filters", func() {
		cache := NewRowStateCache(&fakeBatchSource{}, nil)
		rows := func(kind string) []ops.TaskListItem {
			return []ops.TaskListItem{
				{Name: kind + "Open", Status: "in_progress", ClaudeSessionID: sessionID},
				{Name: kind + "Today", Status: "completed", CompletedDate: "2026-10-04", ClaudeSessionID: sessionID},
				{Name: kind + "LastWeek", Status: "completed", CompletedDate: "2026-09-27", ClaudeSessionID: sessionID},
				{Name: kind + "Undated", Status: "completed", ClaudeSessionID: sessionID},
			}
		}
		service := internalTestBoard(map[string][]ops.TaskListItem{
			"Tasks": rows("Task"), "Goals": rows("Goal"), "Topics": rows("Topic"),
		}, cache, nil)

		_, err := service.ListTasks(context.Background(), TaskQuery{
			Statuses: []string{"hold"}, UpcomingHours: 8,
		})
		Expect(err).NotTo(HaveOccurred())
		_, err = service.ListGoals(context.Background(), GoalQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		_, err = service.ListTopics(context.Background(), TopicQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(cache.snapshotObserved()).To(ConsistOf(
			RowStateKey{Vault: "V1", Kind: "task", Name: "TaskOpen"},
			RowStateKey{Vault: "V1", Kind: "task", Name: "TaskToday"},
			RowStateKey{Vault: "V1", Kind: "goal", Name: "GoalOpen"},
			RowStateKey{Vault: "V1", Kind: "goal", Name: "GoalToday"},
			RowStateKey{Vault: "V1", Kind: "topic", Name: "TopicOpen"},
			RowStateKey{Vault: "V1", Kind: "topic", Name: "TopicToday"},
		))
	})

	It("does not prune a task observation when a goal or topic list runs", func() {
		cache := NewRowStateCache(&fakeBatchSource{}, nil)
		service := internalTestBoard(map[string][]ops.TaskListItem{
			"Tasks":  {{Name: "TaskRow", Status: "in_progress", ClaudeSessionID: sessionID}},
			"Goals":  {{Name: "GoalRow", Status: "in_progress", ClaudeSessionID: sessionID}},
			"Topics": {{Name: "TopicRow", Status: "in_progress", ClaudeSessionID: sessionID}},
		}, cache, nil)

		_, err := service.ListTasks(context.Background(), TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		_, err = service.ListGoals(context.Background(), GoalQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		_, err = service.ListTopics(context.Background(), TopicQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(cache.snapshotObserved()).To(ConsistOf(
			RowStateKey{Vault: "V1", Kind: "task", Name: "TaskRow"},
			RowStateKey{Vault: "V1", Kind: "goal", Name: "GoalRow"},
			RowStateKey{Vault: "V1", Kind: "topic", Name: "TopicRow"},
		))
	})

	It("does not prune open task rows on an aborted-status request", func() {
		cache := NewRowStateCache(&fakeBatchSource{}, nil)
		source := vaultapi.NewSourceFromData([]vaultapi.Task{{
			Title:           "AbortedRow",
			Vault:           internalVault.VaultName,
			Status:          "aborted",
			ClaudeSessionID: strPtr(sessionID),
		}}, nil, nil, nil)
		service := internalTestBoard(map[string][]ops.TaskListItem{
			"Tasks": {{Name: "OpenRow", Status: "in_progress", ClaudeSessionID: sessionID}},
		}, cache, source)

		_, err := service.ListTasks(context.Background(), TaskQuery{
			Statuses: []string{"aborted"}, UpcomingHours: 8,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(cache.snapshotObserved()).To(ConsistOf(
			RowStateKey{Vault: "V1", Kind: "task", Name: "OpenRow"},
			RowStateKey{Vault: "V1", Kind: "task", Name: "AbortedRow"},
		))
	})

	It("does not prune another vault's observations on a filtered request", func() {
		cache := NewRowStateCache(&fakeBatchSource{}, nil)
		second := Vault{
			Name: "v2", VaultName: "V2", Path: "/v2",
			TasksFolder: "Tasks", GoalsFolder: "Goals", TopicsFolder: "Topics",
		}
		service := New(Deps{
			Vaults: internalVaults{vaults: []Vault{internalVault, second}},
			Ops: internalOps{items: map[string][]ops.TaskListItem{
				"Tasks": {
					{Name: "One", Status: "in_progress", ClaudeSessionID: sessionID},
				},
			}},
			Launch:    launchregistry.NewRegistry(),
			Clock:     libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime { return libtime.DateTime(time.Time{}) }),
			Index:     internalIndex{},
			RowStates: cache,
		})

		_, err := service.ListTasks(context.Background(), TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		_, err = service.ListTasks(context.Background(), TaskQuery{
			Vaults: []string{"v1"}, UpcomingHours: 8,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(cache.snapshotObserved()).To(ConsistOf(
			RowStateKey{Vault: "V1", Kind: "task", Name: "One"},
			RowStateKey{Vault: "V2", Kind: "task", Name: "One"},
		))
	})

	It("renders null session fields for a cold row and never a vault-ui literal", func() {
		cache := NewRowStateCache(&fakeBatchSource{}, nil)
		service := internalTestBoard(map[string][]ops.TaskListItem{
			"Tasks": {
				{Name: "Cold", Status: "in_progress", ClaudeSessionID: sessionID},
				{Name: "NoSession", Status: "in_progress"},
			},
		}, cache, nil)

		responses, err := service.ListTasks(context.Background(), TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(2))
		for _, response := range responses {
			Expect(response.SessionState).To(BeNil())
			Expect(response.SessionStateStale).To(BeNil())
		}
	})
})
