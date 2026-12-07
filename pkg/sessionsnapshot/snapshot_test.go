// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package sessionsnapshot_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault-cli/pkg/ops"
	"github.com/golang/glog"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/board"
	"github.com/bborbe/vault-ui/pkg/heartbeat"
	"github.com/bborbe/vault-ui/pkg/launchregistry"
	"github.com/bborbe/vault-ui/pkg/sessionsnapshot"
	"github.com/bborbe/vault-ui/pkg/sessionsnapshot/mocks"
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

// psLine renders a `ps` row for a live claude process pinned to sessionID.
func psLine(sessionID string) string {
	return "claude --resume " + sessionID
}

// countingScanner counts `ps` scans and returns a settable output/error.
type countingScanner struct {
	mu     sync.Mutex
	calls  int
	output string
	err    error
}

func (s *countingScanner) Scan(_ context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	return s.output, s.err
}

func (s *countingScanner) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

// countingRegistry counts live-session reads and returns a settable set. A set
// unknown is "cannot tell": the store could not be reached.
type countingRegistry struct {
	sessions []heartbeat.Session
	seen     []string
	unknown  bool
	calls    int
}

func (r *countingRegistry) Get(_ context.Context) (heartbeat.Listing, bool) {
	r.calls++
	return heartbeat.Listing{Live: r.sessions, SeenIDs: r.seen}, !r.unknown
}

// countingProbe counts transcript probes and returns a settable mtime.
type countingProbe struct {
	mu    sync.Mutex
	calls int
	value *libtime.DateTime
}

func (p *countingProbe) Probe(_ context.Context, _, _, _ string) *libtime.DateTime {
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
	scanner *countingScanner,
	registry *countingRegistry,
	probe *countingProbe,
	clock libtime.CurrentDateTimeGetter,
	waiter libtime.WaiterDuration,
) sessionsnapshot.Snapshot {
	return sessionsnapshot.NewSnapshot(sessionsnapshot.Params{
		Registry: registry.Get,
		Scanner:  scanner.Scan,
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

// captureStderr runs fn with os.Stderr redirected into a pipe and returns what
// was written. glog's stderr sink resolves os.Stderr at write time, so an
// error-level line lands in the pipe.
func captureStderr(fn func()) string {
	old := os.Stderr
	reader, writer, err := os.Pipe()
	Expect(err).NotTo(HaveOccurred())
	os.Stderr = writer

	fn()
	glog.Flush()
	Expect(writer.Close()).To(Succeed())
	os.Stderr = old

	data, err := io.ReadAll(reader)
	Expect(err).NotTo(HaveOccurred())
	Expect(reader.Close()).To(Succeed())
	return string(data)
}

var _ = Describe("SessionSnapshot", func() {
	var (
		ctx      context.Context
		scanner  *countingScanner
		registry *countingRegistry
		probe    *countingProbe
		snapshot sessionsnapshot.Snapshot
	)

	BeforeEach(func() {
		ctx = context.Background()
		scanner = &countingScanner{output: psLine(liveSessionID)}
		registry = &countingRegistry{sessions: []heartbeat.Session{{ID: otherID}}}
		probe = &countingProbe{}
		snapshot = newSnapshot(scanner, registry, probe, fixedClock(), nil)
	})

	It("reads the registry and the process table once per refresh", func() {
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())

		Expect(scanner.callCount()).To(Equal(1))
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

	// AC2: a request path read spawns no `ps`. N reads between refreshes add
	// exactly zero scans; the count rises only across a refresh.
	It("spawns no ps scan on the read path (AC2)", func() {
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
		Expect(scanner.callCount()).To(Equal(1))

		for range 50 {
			snapshot.ResumeSessionIDs(ctx)
			snapshot.RegistrySessionIDs(ctx)
		}
		Expect(scanner.callCount()).To(Equal(1))

		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
		Expect(scanner.callCount()).To(Equal(2))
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
				Expect(scanner.callCount()).To(Equal(1))
			case 6: // about to perform the phase-3 read
				Expect(scanner.callCount()).To(Equal(2))
			}
			if step := steps[next]; step != nil {
				step()
			}
			next++
			return nil
		})

		running = newSnapshot(scanner, registry, probe, fixedClock(), waiter)
		Expect(running.Run(ctx)).To(Succeed())
		Expect(scanner.callCount()).To(Equal(3))

		Expect(durations).To(HaveLen(len(steps) + 1))
		for _, duration := range durations {
			Expect(duration).To(Equal(libtime.Duration(sessionsnapshot.SessionRefreshInterval)))
		}
	})

	// AC5: the demand gate did not move the `ps` spawn onto the read path.
	It("spawns no ps scan on the board read path (AC5)", func() {
		service := newSnapshotBoard(snapshot)

		_, err := service.ListTasks(ctx, board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		_, err = service.ListGoals(ctx, board.GoalQuery{})
		Expect(err).NotTo(HaveOccurred())

		Expect(scanner.callCount()).To(Equal(0))

		// Positive control: the same recorder is non-zero after an explicit
		// refresh, proving it can see a scan at all.
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
		Expect(scanner.callCount()).To(Equal(1))
	})

	It("keeps the previous values when a refresh fails", func() {
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
		before := snapshot.Generation()

		cause := errors.New("ps exploded")
		scanner.err = cause

		var returned error
		output := captureStderr(func() {
			returned = snapshot.RefreshOnce(ctx)
		})

		Expect(returned).To(HaveOccurred())
		Expect(errors.Is(returned, cause)).To(BeTrue())
		Expect(output).To(ContainSubstring("refresh failed"))
		Expect(output).To(ContainSubstring(sessionsnapshot.SessionRefreshInterval.String()))
		Expect(output).To(ContainSubstring("ps exploded"))

		// The previous values stay served and Generation does not advance.
		Expect(snapshot.RegistrySessionIDs(ctx)).To(Equal([]string{otherID}))
		Expect(snapshot.ResumeSessionIDs(ctx)).To(Equal([]string{liveSessionID}))
		Expect(snapshot.Generation()).To(Equal(before))
	})

	It("advances Generation by one per successful refresh only", func() {
		Expect(snapshot.Generation()).To(Equal(uint64(0)))
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
		Expect(snapshot.Generation()).To(Equal(uint64(1)))
		Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
		Expect(snapshot.Generation()).To(Equal(uint64(2)))

		scanner.err = errors.New("boom")
		Expect(snapshot.RefreshOnce(ctx)).NotTo(Succeed())
		Expect(snapshot.Generation()).To(Equal(uint64(2)))
	})

	Describe("SyncRegistry", func() {
		It("swaps in the store listing and advances Generation without a ps scan", func() {
			Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
			before := snapshot.Generation()

			registry.sessions = []heartbeat.Session{{ID: "resumed", Location: "headless"}}
			registry.seen = []string{"resumed", otherID}
			snapshot.SyncRegistry(ctx)

			Expect(scanner.callCount()).To(Equal(1))
			Expect(snapshot.Generation()).To(Equal(before + 1))
			Expect(snapshot.RegistrySessionIDs(ctx)).To(Equal([]string{"resumed"}))
			Expect(snapshot.RegistryLocation(ctx, "resumed")).To(Equal("headless"))
			Expect(snapshot.SeenSessionIDs(ctx)).To(Equal([]string{"resumed", otherID}))
			// The resume ids belong to the last ps scan and are kept.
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
				// consume it, or the resume ids would go stale.
				_ = running.RegistrySessionIDs(ctx)
				running.SyncRegistry(ctx)
				return nil
			})

			running = newSnapshot(scanner, registry, probe, fixedClock(), waiter)
			Expect(running.Run(ctx)).To(Succeed())
			// The startup refresh, then the demanded tick.
			Expect(scanner.callCount()).To(Equal(2))
		})
	})

	Describe("TranscriptMtime", func() {
		var (
			projectDir   string
			projectsRoot string
		)

		BeforeEach(func() {
			projectDir = "/vault/projects/-vault"
			projectsRoot = "/vault/projects"
		})

		It("returns nil for a blank session id without probing", func() {
			Expect(snapshot.TranscriptMtime(ctx, "", projectDir, projectsRoot)).To(BeNil())
			Expect(probe.callCount()).To(Equal(0))
		})

		It("probes a missing transcript once per refresh window and caches the nil", func() {
			Expect(snapshot.RefreshOnce(ctx)).To(Succeed())

			Expect(snapshot.TranscriptMtime(ctx, liveSessionID, projectDir, projectsRoot)).To(BeNil())
			Expect(snapshot.TranscriptMtime(ctx, liveSessionID, projectDir, projectsRoot)).To(BeNil())
			Expect(probe.callCount()).To(Equal(1))
		})

		// DB4: at most one probe per task per refresh, never one per request.
		It("probes at most once per task per refresh (DB4)", func() {
			mtime := libtime.DateTime(baseTime.Add(-time.Minute)).UTC()
			probe.value = mtime.Ptr()
			Expect(snapshot.RefreshOnce(ctx)).To(Succeed())

			Expect(snapshot.TranscriptMtime(ctx, liveSessionID, projectDir, projectsRoot)).
				To(Equal(mtime.Ptr()))
			Expect(snapshot.TranscriptMtime(ctx, liveSessionID, projectDir, projectsRoot)).
				To(Equal(mtime.Ptr()))
			Expect(probe.callCount()).To(Equal(1))

			// A different session is a different cache entry.
			Expect(snapshot.TranscriptMtime(ctx, otherID, projectDir, projectsRoot)).
				To(Equal(mtime.Ptr()))
			Expect(probe.callCount()).To(Equal(2))
		})

		It("probes again after a refresh publishes a new window", func() {
			clock := &mutableClock{now: libtime.DateTime(baseTime).UTC()}
			snapshot = newSnapshot(scanner, registry, probe, clock, nil)
			probe.value = libtime.DateTime(baseTime.Add(-time.Minute)).UTC().Ptr()

			Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
			snapshot.TranscriptMtime(ctx, liveSessionID, projectDir, projectsRoot)
			Expect(probe.callCount()).To(Equal(1))

			clock.now = libtime.DateTime(baseTime.Add(2 * time.Minute)).UTC()
			Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
			snapshot.TranscriptMtime(ctx, liveSessionID, projectDir, projectsRoot)
			Expect(probe.callCount()).To(Equal(2))
		})

		It("resolves through the projects-root listing when no probe is injected", func() {
			tmp := GinkgoT().TempDir()
			root := filepath.Join(tmp, "projects")
			Expect(os.MkdirAll(filepath.Join(root, "-vault"), 0o750)).To(Succeed())
			path := filepath.Join(root, "-vault", liveSessionID+".jsonl")
			Expect(os.WriteFile(path, []byte("{}\n"), 0o600)).To(Succeed())

			bare := sessionsnapshot.NewSnapshot(sessionsnapshot.Params{
				Registry: registry.Get,
				Scanner:  scanner.Scan,
				Clock:    fixedClock(),
			})
			Expect(bare.RefreshOnce(ctx)).To(Succeed())

			// A projectDir holding no transcript, so the lookup falls through to
			// the epoch's listing rather than resolving on the direct stat —
			// the branch that would otherwise never run here.
			missing := filepath.Join(tmp, "no-such-project")
			Expect(bare.TranscriptMtime(ctx, liveSessionID, missing, root)).NotTo(BeNil())
			Expect(bare.TranscriptMtime(ctx, "no-such-session", missing, root)).To(BeNil())
		})

		It("reuses the epoch's listing and drops it on the next refresh", func() {
			tmp := GinkgoT().TempDir()
			root := filepath.Join(tmp, "projects")
			Expect(os.MkdirAll(filepath.Join(root, "-vault"), 0o750)).To(Succeed())
			missing := filepath.Join(tmp, "no-such-project")

			// A clock the spec advances: the per-session verdict cache expires
			// against refreshedAt, so a fixed clock would keep one epoch open
			// for the whole spec and hide the refresh.
			clock := &mutableClock{now: libtime.DateTime(baseTime).UTC()}
			bare := sessionsnapshot.NewSnapshot(sessionsnapshot.Params{
				Registry: registry.Get,
				Scanner:  scanner.Scan,
				Clock:    clock,
			})
			Expect(bare.RefreshOnce(ctx)).To(Succeed())

			// Build the epoch's listing first: it is taken lazily on the first
			// lookup, so a file written before that point is legitimately in it.
			Expect(bare.TranscriptMtime(ctx, "no-such-session", missing, root)).To(BeNil())

			// A transcript written after the listing was taken is not seen: one
			// listing serves the whole epoch, which is what makes the lookup
			// cheap rather than a re-read of the projects root per session.
			Expect(os.WriteFile(
				filepath.Join(root, "-vault", otherID+".jsonl"), []byte("{}\n"), 0o600,
			)).To(Succeed())
			Expect(bare.TranscriptMtime(ctx, otherID, missing, root)).To(BeNil())

			// A refresh drops the listing with the epoch, so the same lookup
			// finds it now — the freshness half of the same contract, and the
			// guard against trading a dead session's verdict for speed.
			clock.now = libtime.DateTime(baseTime.Add(time.Minute)).UTC()
			Expect(bare.RefreshOnce(ctx)).To(Succeed())
			Expect(bare.TranscriptMtime(ctx, otherID, missing, root)).NotTo(BeNil())
		})

		It("does not cache a listing abandoned by a cancelled request", func() {
			tmp := GinkgoT().TempDir()
			root := filepath.Join(tmp, "projects")
			Expect(os.MkdirAll(filepath.Join(root, "-vault"), 0o750)).To(Succeed())
			Expect(os.WriteFile(
				filepath.Join(root, "-vault", liveSessionID+".jsonl"), []byte("{}\n"), 0o600,
			)).To(Succeed())
			missing := filepath.Join(tmp, "no-such-project")

			bare := sessionsnapshot.NewSnapshot(sessionsnapshot.Params{
				Registry: registry.Get,
				Scanner:  scanner.Scan,
				Clock:    fixedClock(),
			})
			Expect(bare.RefreshOnce(ctx)).To(Succeed())

			// A request cancelled while the listing is being built. This is
			// reachable in production: /api/goals passes a cancellable
			// per-request context straight down to the probe, unlike /api/tasks,
			// whose build detaches cancellation.
			cancelled, cancel := context.WithCancel(ctx)
			cancel()
			Expect(bare.TranscriptMtime(cancelled, otherID, missing, root)).To(BeNil())

			// A later live request must still resolve. A different session id,
			// so the per-session verdict cache cannot mask the index: if the
			// truncated listing had been published for the epoch, this lookup
			// would take the cached path and report a present session absent.
			Expect(bare.TranscriptMtime(ctx, liveSessionID, missing, root)).NotTo(BeNil())
		})
	})

	// AC5 (container proxy): a refresh re-reads the live set, and a board built
	// on the snapshot stops classifying an ended session as live.
	Describe("re-reading the live set", func() {
		It("serves the new ids after a second refresh and flips the board", func() {
			staleMtime := libtime.DateTime(baseTime.Add(-3 * time.Hour)).UTC()
			probe.value = staleMtime.Ptr()
			registry.sessions = []heartbeat.Session{{ID: liveSessionID}}

			Expect(snapshot.RefreshOnce(ctx)).To(Succeed())
			Expect(snapshot.Generation()).To(Equal(uint64(1)))

			service := newSnapshotBoard(snapshot)
			Expect(classifyFirstTask(ctx, service)).To(Equal("live"))

			// The session ends: it leaves the registry and the process table.
			registry.sessions = []heartbeat.Session{}
			scanner.output = ""
			Expect(snapshot.RefreshOnce(ctx)).To(Succeed())

			Expect(snapshot.RegistrySessionIDs(ctx)).To(BeEmpty())
			Expect(snapshot.ResumeSessionIDs(ctx)).To(BeEmpty())
			Expect(snapshot.Generation()).To(Equal(uint64(2)))
			// A warm board read serves the rows it holds and refreshes behind the
			// caller, so the flip lands on a read that follows the refresh rather
			// than on the one that started it.
			Eventually(func() string {
				return classifyFirstTask(ctx, service)
			}).Should(Equal("quiet"))
		})
	})
})

// newSnapshotBoard builds a board whose session-derived fields come from the
// given snapshot, so a spec can observe the classification the board renders.
func newSnapshotBoard(snapshot sessionsnapshot.Snapshot) board.Board {
	return board.New(board.Deps{
		Vaults:   staticVaults{},
		Ops:      staticOps{},
		Launch:   launchregistry.NewRegistry(),
		Clock:    fixedClock(),
		Signals:  snapshot,
		Sessions: snapshot,
		Index:    staticIndex{},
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
