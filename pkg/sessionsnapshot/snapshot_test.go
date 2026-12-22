// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package sessionsnapshot_test

import (
	"context"
	"sync"
	"time"

	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/pkg/ops"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/board"
	"github.com/bborbe/vault-ui/pkg/heartbeat"
	"github.com/bborbe/vault-ui/pkg/launchregistry"
	"github.com/bborbe/vault-ui/pkg/sessionsnapshot"
	"github.com/bborbe/vault-ui/pkg/sessionsnapshot/mocks"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

// The generated fake must keep satisfying the interface it was generated from.
var _ sessionsnapshot.Snapshot = &mocks.Snapshot{}

const (
	liveSessionID = "11111111-1111-1111-1111-111111111111"
	otherID       = "22222222-2222-2222-2222-222222222222"
)

// baseTime is the fixed clock every spec runs against, so no spec depends on
// the wall clock.
var baseTime = time.Date(2026, time.October, 4, 12, 0, 0, 0, time.UTC)

// countingLiveIDs counts live-id reads and returns a settable set. An unknown
// read is "cannot tell": the wrapper could not be reached.
type countingLiveIDs struct {
	mu      sync.Mutex
	calls   int
	ids     []string
	unknown bool
}

func (l *countingLiveIDs) LiveSessionIDs(_ context.Context) ([]string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls++
	return append([]string{}, l.ids...), !l.unknown
}

func (l *countingLiveIDs) callCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.calls
}

// countingRegistry counts live-session reads and returns a settable set. A set
// unknown is "cannot tell": the store could not be reached.
type countingRegistry struct {
	sessions      []heartbeat.Session
	seen          []string
	seenLocations map[string]string
	unknown       bool
	calls         int
}

func (r *countingRegistry) Get(_ context.Context) (heartbeat.Listing, bool) {
	r.calls++
	return heartbeat.Listing{
		Live:          r.sessions,
		SeenIDs:       r.seen,
		SeenLocations: r.seenLocations,
	}, !r.unknown
}

// countingProbe counts transcript probes and returns a settable mtime.
type countingProbe struct {
	mu    sync.Mutex
	calls int
	value *libtime.DateTime
}

func (p *countingProbe) Probe(_ context.Context, _ string) *libtime.DateTime {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	return p.value
}

func (p *countingProbe) callCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

// mutableClock is a clock a spec advances by hand.
type mutableClock struct {
	now libtime.DateTime
}

func (c *mutableClock) Now() libtime.DateTime { return c.now }

// newSnapshot builds a snapshot over the given fakes with a fixed clock.
func newSnapshot(
	liveIDs *countingLiveIDs,
	registry *countingRegistry,
	probe *countingProbe,
	clock libtime.CurrentDateTimeGetter,
	waiter libtime.WaiterDuration,
) sessionsnapshot.Snapshot {
	return sessionsnapshot.NewSnapshot(sessionsnapshot.Params{
		Registry: registry.Get,
		LiveIDs:  liveIDs,
		Probe:    probe.Probe,
		Clock:    clock,
		Waiter:   waiter,
	})
}

func fixedClock() libtime.CurrentDateTimeGetter {
	return libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime {
		return libtime.DateTime(baseTime).UTC()
	})
}

var _ = Describe("SessionSnapshot", func() {
	var (
		ctx      context.Context
		liveIDs  *countingLiveIDs
		registry *countingRegistry
		probe    *countingProbe
		snapshot sessionsnapshot.Snapshot
	)

	BeforeEach(func() {
		ctx = context.Background()
		liveIDs = &countingLiveIDs{ids: []string{liveSessionID}}
		registry = &countingRegistry{sessions: []heartbeat.Session{{ID: otherID}}}
		probe = &countingProbe{}
		snapshot = newSnapshot(liveIDs, registry, probe, fixedClock(), nil)
	})

	It("reads the registry and the live ids once per refresh", func() {
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())

		Expect(liveIDs.callCount()).To(Equal(1))
		Expect(registry.calls).To(Equal(1))
		Expect(snapshot.ResumeSessionIDs(ctx)).To(Equal([]string{liveSessionID}))
		Expect(snapshot.RegistrySessionIDs(ctx)).To(Equal([]string{otherID}))
		Expect(snapshot.Generation()).To(Equal(uint64(1)))
	})

	It("keeps the last known ids and reports them unknown when the store cannot be reached", func() {
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
		Expect(snapshot.LiveIDsKnown()).To(BeTrue())

		registry.unknown = true
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())

		// "Cannot tell" is not "nothing is live": the ids survive so an
		// already-live session never flips to Resume.
		Expect(snapshot.RegistrySessionIDs(ctx)).To(Equal([]string{otherID}))
		Expect(snapshot.LiveIDsKnown()).To(BeFalse())

		registry.unknown = false
		registry.sessions = []heartbeat.Session{{ID: otherID}, {ID: liveSessionID}}
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
		Expect(snapshot.LiveIDsKnown()).To(BeTrue())
		Expect(snapshot.RegistrySessionIDs(ctx)).To(ConsistOf(otherID, liveSessionID))
	})

	It("keeps the previous live ids when the wrapper cannot be reached", func() {
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
		Expect(snapshot.ResumeSessionIDs(ctx)).To(Equal([]string{liveSessionID}))

		liveIDs.unknown = true
		liveIDs.ids = []string{}
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())

		// A wrapper outage is "cannot tell", not "nothing is live".
		Expect(snapshot.ResumeSessionIDs(ctx)).To(Equal([]string{liveSessionID}))
	})

	It("returns non-nil, non-aliasing slices", func() {
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())

		first := snapshot.RegistrySessionIDs(ctx)
		Expect(first).NotTo(BeNil())
		first[0] = "mutated"
		Expect(snapshot.RegistrySessionIDs(ctx)).To(Equal([]string{otherID}))

		resume := snapshot.ResumeSessionIDs(ctx)
		Expect(resume).NotTo(BeNil())
		resume[0] = "mutated"
		Expect(snapshot.ResumeSessionIDs(ctx)).To(Equal([]string{liveSessionID}))
	})

	It("publishes the registry's locations and keeps them across an unknown read", func() {
		registry.sessions = []heartbeat.Session{{ID: otherID, Location: "local"}}
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
		Expect(snapshot.RegistryLocation(ctx, otherID)).To(Equal("local"))

		registry.unknown = true
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())

		// "Cannot tell" is not "nothing is live": the locations survive so an
		// already-live session never loses its badge location.
		Expect(snapshot.RegistryLocation(ctx, otherID)).To(Equal("local"))
		Expect(snapshot.LiveIDsKnown()).To(BeFalse())
	})

	It("publishes the store's seen ids and keeps them across an unknown read", func() {
		registry.sessions = []heartbeat.Session{{ID: otherID}}
		registry.seen = []string{otherID, "dead-session"}
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
		Expect(snapshot.SeenSessionIDs(ctx)).To(ConsistOf(otherID, "dead-session"))

		registry.unknown = true
		registry.seen = nil
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())

		// "Cannot tell" does not erase what the store previously knew.
		Expect(snapshot.SeenSessionIDs(ctx)).To(ConsistOf(otherID, "dead-session"))
		Expect(snapshot.LiveIDsKnown()).To(BeFalse())
	})

	It("publishes only the store-seen ids whose row was local", func() {
		registry.seen = []string{"local-dead", "pod-dead", "no-location"}
		registry.seenLocations = map[string]string{
			"local-dead": "local",
			"pod-dead":   "pod",
		}
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())

		// A local dead session is resumable here; a pod row and a row with no
		// location are not, so the classifier must not read them quiet.
		Expect(snapshot.SeenLocalSessionIDs(ctx)).To(HaveKey("local-dead"))
		Expect(snapshot.SeenLocalSessionIDs(ctx)).To(HaveLen(1))
	})

	It("returns an empty, non-nil local-seen set before the first refresh", func() {
		local := snapshot.SeenLocalSessionIDs(ctx)
		Expect(local).NotTo(BeNil())
		Expect(local).To(BeEmpty())
	})

	It("returns an empty, non-nil seen set before the first refresh", func() {
		seen := snapshot.SeenSessionIDs(ctx)
		Expect(seen).NotTo(BeNil())
		Expect(seen).To(BeEmpty())
	})

	It("returns an empty location for a session the last refresh did not carry", func() {
		registry.sessions = []heartbeat.Session{{ID: otherID, Location: "local"}}
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())

		Expect(snapshot.RegistryLocation(ctx, "no-such-session")).To(Equal(""))
		Expect(snapshot.RegistryLocation(ctx, "")).To(Equal(""))
	})

	It("returns empty slices, never nil, before the first refresh", func() {
		Expect(snapshot.RegistrySessionIDs(ctx)).NotTo(BeNil())
		Expect(snapshot.RegistrySessionIDs(ctx)).To(BeEmpty())
		Expect(snapshot.LiveIDsKnown()).To(BeTrue(), "empty before the first read is not 'cannot tell'")
		Expect(snapshot.ResumeSessionIDs(ctx)).NotTo(BeNil())
		Expect(snapshot.ResumeSessionIDs(ctx)).To(BeEmpty())
		Expect(snapshot.Generation()).To(Equal(uint64(0)))
	})

	// AC2: a request path read does no live-id read. N reads between refreshes
	// add exactly zero reads; the count rises only across a refresh.
	It("does no live-id read on the read path (AC2)", func() {
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
		Expect(liveIDs.callCount()).To(Equal(1))

		for range 50 {
			snapshot.ResumeSessionIDs(ctx)
			snapshot.RegistrySessionIDs(ctx)
		}
		Expect(liveIDs.callCount()).To(Equal(1))

		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
		Expect(liveIDs.callCount()).To(Equal(2))
	})

	It("refreshes only when the snapshot has been read since the last refresh (AC4)", func() {
		Expect(sessionsnapshot.SessionRefreshInterval).To(BeNumerically(">=", 60*time.Second))

		// Declared first so both the scripted steps and the waiter can close over
		// it; assigned once, after the waiter exists.
		var running sessionsnapshot.Snapshot

		steps := []func(){
			nil, nil, nil, // phase 1: three waits, zero reads
			func() { running.ResumeSessionIDs(ctx) }, // phase 2: one read, then one wait
			nil, nil,                                 // phase 3: two waits, no reads
			func() { running.RegistrySessionIDs(ctx) }, // phase 3: one read, then one wait
		}
		var durations []libtime.Duration
		next := 0
		waiter := libtime.WaiterDurationFunc(func(_ context.Context, d libtime.Duration) error {
			durations = append(durations, d)
			if next >= len(steps) {
				return context.Canceled
			}
			// The boundary assertions live here, immediately before the step runs:
			// a one-line "ever read" latch passes phases 1 and 2 and then keeps
			// refreshing forever, which these catch.
			switch next {
			case 3: // about to perform the phase-2 read
				Expect(liveIDs.callCount()).To(Equal(1))
			case 6: // about to perform the phase-3 read
				Expect(liveIDs.callCount()).To(Equal(2))
			}
			if step := steps[next]; step != nil {
				step()
			}
			next++
			return nil
		})

		running = newSnapshot(liveIDs, registry, probe, fixedClock(), waiter)
		Expect(running.Run(ctx)).To(Succeed())
		Expect(liveIDs.callCount()).To(Equal(3))

		Expect(durations).To(HaveLen(len(steps) + 1))
		for _, duration := range durations {
			Expect(duration).To(Equal(libtime.Duration(sessionsnapshot.SessionRefreshInterval)))
		}
	})

	// AC5: the demand gate did not move the live-id read onto the read path.
	It("does no live-id read on the board read path (AC5)", func() {
		service := newSnapshotBoard(snapshot, &mutableRowStates{state: "live"})

		_, err := service.ListTasks(ctx, board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		_, err = service.ListGoals(ctx, board.GoalQuery{})
		Expect(err).NotTo(HaveOccurred())

		Expect(liveIDs.callCount()).To(Equal(0))

		// Positive control: the same recorder is non-zero after an explicit
		// refresh, proving it can see a read at all.
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
		Expect(liveIDs.callCount()).To(Equal(1))
	})

	It("advances Generation by one per refresh", func() {
		Expect(snapshot.Generation()).To(Equal(uint64(0)))
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
		Expect(snapshot.Generation()).To(Equal(uint64(1)))
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
		Expect(snapshot.Generation()).To(Equal(uint64(2)))
	})

	Describe("SyncRegistry", func() {
		It("swaps in the store listing and advances Generation without a live-id read", func() {
			Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
			before := snapshot.Generation()

			registry.sessions = []heartbeat.Session{{ID: "resumed", Location: "headless"}}
			registry.seen = []string{"resumed", otherID}
			snapshot.SyncRegistry(ctx)

			Expect(liveIDs.callCount()).To(Equal(1))
			Expect(snapshot.Generation()).To(Equal(before + 1))
			Expect(snapshot.RegistrySessionIDs(ctx)).To(Equal([]string{"resumed"}))
			Expect(snapshot.RegistryLocation(ctx, "resumed")).To(Equal("headless"))
			Expect(snapshot.SeenSessionIDs(ctx)).To(Equal([]string{"resumed", otherID}))
			// The live ids belong to the last refresh and are kept.
			Expect(snapshot.ResumeSessionIDs(ctx)).To(Equal([]string{liveSessionID}))
		})

		It("keeps the last known ids and marks them unknown when the store cannot be reached", func() {
			Expect(snapshot.RefreshOnce(ctx)).To(Succeed())

			registry.unknown = true
			snapshot.SyncRegistry(ctx)

			Expect(snapshot.LiveIDsKnown()).To(BeFalse())
			Expect(snapshot.RegistrySessionIDs(ctx)).To(Equal([]string{otherID}))
		})

		It("does not consume the read demand the next timer tick refreshes for", func() {
			var running sessionsnapshot.Snapshot
			waits := 0
			waiter := libtime.WaiterDurationFunc(func(_ context.Context, _ libtime.Duration) error {
				waits++
				if waits > 1 {
					return context.Canceled
				}
				// A board read demands a refresh; a sync in between must not
				// consume it, or the live ids would go stale.
				_ = running.RegistrySessionIDs(ctx)
				running.SyncRegistry(ctx)
				return nil
			})

			running = newSnapshot(liveIDs, registry, probe, fixedClock(), waiter)
			Expect(running.Run(ctx)).To(Succeed())
			// The startup refresh, then the demanded tick.
			Expect(liveIDs.callCount()).To(Equal(2))
		})
	})

	Describe("TranscriptMtime", func() {
		It("returns nil for a blank session id without probing", func() {
			Expect(snapshot.TranscriptMtime(ctx, "")).To(BeNil())
			Expect(probe.callCount()).To(Equal(0))
		})

		It("returns nil when no probe is configured", func() {
			bare := sessionsnapshot.NewSnapshot(sessionsnapshot.Params{
				Registry: registry.Get,
				LiveIDs:  liveIDs,
				Clock:    fixedClock(),
			})
			Expect(bare.RefreshOnce(ctx)).To(Succeed())
			Expect(bare.TranscriptMtime(ctx, liveSessionID)).To(BeNil())
		})

		It("probes a missing transcript once per refresh window and caches the nil", func() {
			Expect(snapshot.RefreshOnce(ctx)).To(Succeed())

			Expect(snapshot.TranscriptMtime(ctx, liveSessionID)).To(BeNil())
			Expect(snapshot.TranscriptMtime(ctx, liveSessionID)).To(BeNil())
			Expect(probe.callCount()).To(Equal(1))
		})

		// DB4: at most one probe per task per refresh, never one per request.
		It("probes at most once per task per refresh (DB4)", func() {
			mtime := libtime.DateTime(baseTime.Add(-time.Minute)).UTC()
			probe.value = mtime.Ptr()
			Expect(snapshot.RefreshOnce(ctx)).To(Succeed())

			Expect(snapshot.TranscriptMtime(ctx, liveSessionID)).
				To(Equal(mtime.Ptr()))
			Expect(snapshot.TranscriptMtime(ctx, liveSessionID)).
				To(Equal(mtime.Ptr()))
			Expect(probe.callCount()).To(Equal(1))

			// A different session is a different cache entry.
			Expect(snapshot.TranscriptMtime(ctx, otherID)).
				To(Equal(mtime.Ptr()))
			Expect(probe.callCount()).To(Equal(2))
		})

		It("probes again after a refresh publishes a new window", func() {
			clock := &mutableClock{now: libtime.DateTime(baseTime).UTC()}
			snapshot = newSnapshot(liveIDs, registry, probe, clock, nil)
			probe.value = libtime.DateTime(baseTime.Add(-time.Minute)).UTC().Ptr()

			Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
			snapshot.TranscriptMtime(ctx, liveSessionID)
			Expect(probe.callCount()).To(Equal(1))

			clock.now = libtime.DateTime(baseTime.Add(2 * time.Minute)).UTC()
			Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
			snapshot.TranscriptMtime(ctx, liveSessionID)
			Expect(probe.callCount()).To(Equal(2))
		})
	})

	// AC5 (container proxy): a refresh re-reads the live set, and a board built
	// on the snapshot stops classifying an ended session as live.
	Describe("re-reading the live set", func() {
		It("serves the new ids after a second refresh and re-reads the board's wrapper answer", func() {
			staleMtime := libtime.DateTime(baseTime.Add(-3 * time.Hour)).UTC()
			probe.value = staleMtime.Ptr()
			registry.sessions = []heartbeat.Session{{ID: liveSessionID}}

			Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
			Expect(snapshot.Generation()).To(Equal(uint64(1)))

			rowStates := &mutableRowStates{state: "live"}
			service := newSnapshotBoard(snapshot, rowStates)
			Expect(classifyFirstTask(ctx, service)).To(Equal("live"))

			// The session ends: it leaves the registry and the live set, and the
			// wrapper now reports the row closing.
			registry.sessions = []heartbeat.Session{}
			liveIDs.ids = nil
			rowStates.setState("closing")
			Expect(snapshot.RefreshOnce(ctx)).To(Succeed())

			Expect(snapshot.RegistrySessionIDs(ctx)).To(BeEmpty())
			Expect(snapshot.ResumeSessionIDs(ctx)).To(BeEmpty())
			Expect(snapshot.Generation()).To(Equal(uint64(2)))
			// A warm board read serves the rows it holds and refreshes behind the
			// caller, so the flip lands on a read that follows the refresh rather
			// than on the one that started it.
			Eventually(func() string {
				return classifyFirstTask(ctx, service)
			}).Should(Equal("closing"))
		})
	})
})

// mutableRowStates is a RowStateSource whose answer a spec can flip.
type mutableRowStates struct {
	mu    sync.Mutex
	state string
}

func (m *mutableRowStates) RowState(
	_ context.Context, vault, kind, name string,
) (wrapperapi.RowState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return wrapperapi.RowState{
		Vault: vault, Kind: kind, Name: name, State: m.state,
	}, nil
}

func (m *mutableRowStates) setState(state string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state = state
}

// newSnapshotBoard builds a board whose session-derived fields come from the
// given snapshot and whose per-row session state comes from the wrapper source,
// so a spec can observe the state the board renders.
func newSnapshotBoard(
	snapshot sessionsnapshot.Snapshot, rowStates board.RowStateSource,
) board.Board {
	return board.New(board.Deps{
		Vaults:    staticVaults{},
		Ops:       staticOps{},
		Launch:    launchregistry.NewRegistry(),
		Clock:     fixedClock(),
		Signals:   snapshot,
		Sessions:  snapshot,
		Index:     staticIndex{},
		RowStates: rowStates,
	})
}

// staticIndex is a page-revision source that never moves: this board is built
// fresh per spec, so the store's first read always builds and no read rebuilds
// behind the spec's back. Every read takes the full build.
type staticIndex struct{}

func (staticIndex) Revision(string) uint64 { return 0 }

// classifyFirstTask lists the single fixture task and returns its rendered
// session state.
func classifyFirstTask(ctx context.Context, service board.Board) string {
	responses, err := service.ListTasks(ctx, board.TaskQuery{UpcomingHours: 8})
	Expect(err).NotTo(HaveOccurred())
	Expect(responses).To(HaveLen(1))
	Expect(responses[0].SessionState).NotTo(BeNil())
	return *responses[0].SessionState
}

var sessionVault = board.Vault{
	Name:         "personal",
	VaultName:    "Personal",
	Path:         "/vault",
	TasksFolder:  "24 Tasks",
	GoalsFolder:  "23 Goals",
	TopicsFolder: "23 Topics",
}

type staticVaults struct{}

func (staticVaults) Vaults(_ context.Context) ([]board.Vault, error) {
	return []board.Vault{sessionVault}, nil
}

type staticList struct{}

func (staticList) Execute(
	_ context.Context,
	_, _, _ string,
	_ []string,
	_ bool,
	_, _ string,
) ([]ops.TaskListItem, error) {
	return []ops.TaskListItem{{
		Name:            "Live",
		Status:          "todo",
		ClaudeSessionID: liveSessionID,
	}}, nil
}

type staticOps struct{}

func (staticOps) List(_ board.Vault) ops.ListOperation { return staticList{} }

func (staticOps) TopicShow(_ board.Vault) ops.EntityShowOperation { return nil }

// countingBatch counts batched activity reads and records the ids each read
// named, so a spec can prove one read per refresh covering the whole set.
type countingBatch struct {
	mu    sync.Mutex
	calls int
	ids   [][]string
	value map[string]*libtime.DateTime
}

func (b *countingBatch) Batch(_ context.Context, ids []string) map[string]*libtime.DateTime {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls++
	b.ids = append(b.ids, append([]string{}, ids...))
	return b.value
}

func (b *countingBatch) callCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.calls
}

var _ = Describe("SessionSnapshot activity prefetch", func() {
	It("issues one batched read per refresh covering registry, live and seen ids", func() {
		ctx := context.Background()
		const seenOnlyID = "33333333-3333-3333-3333-333333333333"
		live := &countingLiveIDs{ids: []string{liveSessionID}}
		registry := &countingRegistry{
			sessions: []heartbeat.Session{{ID: otherID}},
			seen:     []string{seenOnlyID, liveSessionID},
		}
		batch := &countingBatch{}
		snapshot := sessionsnapshot.NewSnapshot(sessionsnapshot.Params{
			Registry: registry.Get,
			LiveIDs:  live,
			Batch:    batch.Batch,
			Clock:    fixedClock(),
			Waiter:   libtime.NewWaiterDuration(),
		})

		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())

		// One read per refresh, never one per session.
		Expect(batch.callCount()).To(Equal(2))
		// The live id is named by both the live set and the seen set; it must be
		// sent once.
		Expect(batch.ids[0]).To(ConsistOf(liveSessionID, otherID, seenOnlyID))
		Expect(batch.ids[0]).To(HaveLen(3))
	})

	It("serves the prefetched value without probing per session", func() {
		ctx := context.Background()
		mtime := libtime.DateTime(baseTime)
		live := &countingLiveIDs{ids: []string{liveSessionID}}
		registry := &countingRegistry{seen: []string{liveSessionID}}
		probe := &countingProbe{}
		batch := &countingBatch{value: map[string]*libtime.DateTime{liveSessionID: &mtime}}
		snapshot := sessionsnapshot.NewSnapshot(sessionsnapshot.Params{
			Registry: registry.Get,
			LiveIDs:  live,
			Probe:    probe.Probe,
			Batch:    batch.Batch,
			Clock:    fixedClock(),
			Waiter:   libtime.NewWaiterDuration(),
		})

		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())

		Expect(snapshot.TranscriptMtime(ctx, liveSessionID)).NotTo(BeNil())
		Expect(probe.callCount()).To(Equal(0), "a prefetched id must not fall through to the lazy probe")
		Expect(batch.callCount()).To(Equal(1))
	})

	It("prefetches the board's deduplicated row session ids on the next refresh", func() {
		ctx := context.Background()
		const (
			rowID  = "44444444-4444-4444-4444-444444444444"
			rowID2 = "55555555-5555-5555-5555-555555555555"
		)
		mtime := libtime.DateTime(baseTime)
		live := &countingLiveIDs{ids: []string{liveSessionID}}
		registry := &countingRegistry{sessions: []heartbeat.Session{{ID: otherID}}}
		probe := &countingProbe{}
		batch := &countingBatch{
			value: map[string]*libtime.DateTime{rowID: &mtime, rowID2: &mtime},
		}
		snapshot := sessionsnapshot.NewSnapshot(sessionsnapshot.Params{
			Registry: registry.Get,
			LiveIDs:  live,
			Probe:    probe.Probe,
			Batch:    batch.Batch,
			Clock:    fixedClock(),
			Waiter:   libtime.NewWaiterDuration(),
		})
		service := board.New(board.Deps{
			Vaults: staticVaults{},
			// The row set names rowID twice: the snapshot must receive it once.
			Ops:      rowOps{ids: []string{rowID, rowID2, rowID}},
			Launch:   launchregistry.NewRegistry(),
			Clock:    fixedClock(),
			Signals:  snapshot,
			Sessions: snapshot,
			Index:    staticIndex{},
		})

		// One board read builds the rows and hands the snapshot the board's own
		// deduplicated row session ids — ids the registry, live and store-seen
		// sets do not contain.
		_, err := service.ListTasks(ctx, board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())

		// The next refresh prefetches the board's row ids in the same single
		// request as the registry and live ids.
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
		Expect(batch.callCount()).To(Equal(1))
		Expect(batch.ids[0]).To(ConsistOf(liveSessionID, otherID, rowID, rowID2))
		Expect(batch.ids[0]).To(HaveLen(4))

		// A lookup for a row id is served from the cache, with no second request
		// and no fall-through to the lazy probe.
		probeCalls := probe.callCount()
		Expect(snapshot.TranscriptMtime(ctx, rowID)).To(Equal(&mtime))
		Expect(probe.callCount()).To(Equal(probeCalls))
		Expect(batch.callCount()).To(Equal(1))
	})

	It("serves lookups from the previous window while a refresh batch is in flight", func() {
		ctx := context.Background()
		mtime := libtime.DateTime(baseTime)
		clock := &mutableClock{now: libtime.DateTime(baseTime).UTC()}
		live := &countingLiveIDs{ids: []string{liveSessionID}}
		registry := &countingRegistry{seen: []string{liveSessionID}}
		probe := &countingProbe{}
		started := make(chan struct{})
		release := make(chan struct{})
		var (
			mu    sync.Mutex
			calls int
		)
		batch := func(_ context.Context, _ []string) map[string]*libtime.DateTime {
			mu.Lock()
			calls++
			call := calls
			mu.Unlock()
			if call > 1 {
				close(started)
				<-release
			}
			return map[string]*libtime.DateTime{liveSessionID: &mtime}
		}
		snapshot := sessionsnapshot.NewSnapshot(sessionsnapshot.Params{
			Registry: registry.Get,
			LiveIDs:  live,
			Probe:    probe.Probe,
			Batch:    batch,
			Clock:    clock,
			Waiter:   libtime.NewWaiterDuration(),
		})

		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
		Expect(snapshot.TranscriptMtime(ctx, liveSessionID)).NotTo(BeNil())

		// A second window starts while the board reads rows.
		clock.now = libtime.DateTime(baseTime.Add(time.Minute)).UTC()
		done := make(chan error, 1)
		go func() { done <- snapshot.RefreshOnce(ctx) }()
		<-started

		// While the batch is in flight a lookup must be served from the previous
		// window's cache, not fall through to the lazy per-session probe.
		Expect(snapshot.TranscriptMtime(ctx, liveSessionID)).To(Equal(&mtime))
		Expect(probe.callCount()).To(Equal(0))

		close(release)
		Expect(<-done).To(Succeed())
		mu.Lock()
		Expect(calls).To(Equal(2))
		mu.Unlock()
		Expect(snapshot.TranscriptMtime(ctx, liveSessionID)).To(Equal(&mtime))
		Expect(probe.callCount()).To(Equal(0))
	})
})

// rowList is a vault list operation over fixed session ids, one row each, so a
// spec can hand the board a row session set the registry and live sets do not
// contain.
type rowList struct{ ids []string }

func (l rowList) Execute(
	_ context.Context,
	_, _, _ string,
	_ []string,
	_ bool,
	_, _ string,
) ([]ops.TaskListItem, error) {
	items := make([]ops.TaskListItem, 0, len(l.ids))
	for _, id := range l.ids {
		items = append(items, ops.TaskListItem{
			Name:            "Row " + id,
			Status:          "todo",
			ClaudeSessionID: id,
		})
	}
	return items, nil
}

// rowOps is an OpsProvider whose list returns rowList.
type rowOps struct{ ids []string }

func (o rowOps) List(_ board.Vault) ops.ListOperation { return rowList{ids: o.ids} }

func (o rowOps) TopicShow(_ board.Vault) ops.EntityShowOperation { return nil }
