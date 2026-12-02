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

	"github.com/bborbe/vault-cli/pkg/ops"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// fakeRevisions is a mutable IndexRevisions.
type fakeRevisions struct {
	mu    sync.Mutex
	value uint64
	// asked records the vault name of each Revision call, so a spec can prove
	// the store asks for the vault it is about to build.
	asked []string
	// changed is the set ChangedPagesSince reports and changedOK whether it can
	// bound it. A test sets them to simulate a per-file mark or a folder-level
	// one.
	changed   []string
	changedOK bool
	// pageReads counts ListEntries calls. The store never makes one — the page
	// read belongs to the board's patch func — so a non-zero count is a bug.
	pageReads int
}

func (f *fakeRevisions) Revision(vaultName string) uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, vaultName)
	return f.value
}

// lastAsked returns the vault name of the most recent Revision call.
func (f *fakeRevisions) lastAsked() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.asked) == 0 {
		return ""
	}
	return f.asked[len(f.asked)-1]
}

func (f *fakeRevisions) bump() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.value++
}

// markPages advances the revision and reports the given pages as changed.
func (f *fakeRevisions) markPages(names ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.value++
	f.changed = append([]string(nil), names...)
	f.changedOK = true
}

// markFolder advances the revision without bounding the changed set.
func (f *fakeRevisions) markFolder() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.value++
	f.changed = nil
	f.changedOK = false
}

// PageReads reports how many ListEntries calls the store made.
func (f *fakeRevisions) PageReads() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pageReads
}

// fakeGenerations is a mutable generationSource.
type fakeGenerations struct {
	mu    sync.Mutex
	value uint64
	// asked records the vault name of each Generation call.
	asked []string
}

func (f *fakeGenerations) Generation(vaultName string) uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, vaultName)
	return f.value
}

// lastAsked returns the vault name of the most recent Generation call.
func (f *fakeGenerations) lastAsked() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.asked) == 0 {
		return ""
	}
	return f.asked[len(f.asked)-1]
}

// fakeSessionSnapshot is a sessionGenerationSource — the session snapshot's
// vault-agnostic refresh count.
type fakeSessionSnapshot struct {
	value uint64
}

func (f fakeSessionSnapshot) Generation() uint64 { return f.value }

// namedGenerations is a generationSource whose value is per vault name, so a
// spec can move one vault's generation and leave another's alone.
type namedGenerations struct {
	mu     sync.Mutex
	values map[string]uint64
}

func (n *namedGenerations) Generation(vaultName string) uint64 {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.values[vaultName]
}

func (n *namedGenerations) bump(vaultName string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.values[vaultName]++
}

func (f *fakeGenerations) bump() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.value++
}

// snapshotHarness wires the store under test to the two fakes and counts the
// builds it runs. The build callback's third argument is the build's ordinal.
type snapshotHarness struct {
	store       *taskSnapshotStore
	revisions   *fakeRevisions
	generations *fakeGenerations

	mu         sync.Mutex
	builds     int
	patches    int
	refreshes  int
	patchNames []string
	publishes  int
}

// snapshotHooks carries the store's optional cheaper rebuild funcs. A nil hook
// leaves that path off, which is the "always rebuild in full" configuration for
// it.
type snapshotHooks struct {
	refresh taskSnapshotRefreshFunc
}

func newSnapshotHarness(
	build func(ctx context.Context, vault Vault, n int) ([]taskSnapshotRow, error),
	timeout time.Duration,
) *snapshotHarness {
	return newSnapshotHarnessWithHooks(build, snapshotHooks{}, timeout)
}

// newSnapshotHarnessWithHooks is newSnapshotHarness with the cheaper rebuild
// paths wired, so a test can drive them.
func newSnapshotHarnessWithHooks(
	build func(ctx context.Context, vault Vault, n int) ([]taskSnapshotRow, error),
	hooks snapshotHooks,
	timeout time.Duration,
) *snapshotHarness {
	h := &snapshotHarness{
		revisions:   &fakeRevisions{},
		generations: &fakeGenerations{},
	}
	params := taskSnapshotParams{
		Build: func(ctx context.Context, vault Vault) ([]taskSnapshotRow, error) {
			h.mu.Lock()
			h.builds++
			n := h.builds
			h.mu.Unlock()
			return build(ctx, vault, n)
		},
		Revisions:   h.revisions,
		Generations: h.generations,
		Timeout:     timeout,
		OnPublish: func() {
			h.mu.Lock()
			h.publishes++
			h.mu.Unlock()
		},
	}
	if hooks.refresh != nil {
		params.Refresh = func(
			ctx context.Context, vault Vault, rows []taskSnapshotRow,
		) ([]taskSnapshotRow, error) {
			h.mu.Lock()
			h.refreshes++
			h.mu.Unlock()
			return hooks.refresh(ctx, vault, rows)
		}
	}
	h.store = newTaskSnapshotStore(params)
	return h
}

func (h *snapshotHarness) Builds() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.builds
}

// waitForBuildsTimeout bounds a spec's await of a background rebuild, so a hung
// build fails the spec instead of hanging CI.
const waitForBuildsTimeout = 10 * time.Second

// WaitForBuilds awaits every in-flight build. A warm read serves the held rows
// and rebuilds behind the caller, so a spec that asserts on what a rebuild
// published has to await it first.
func (h *snapshotHarness) WaitForBuilds() {
	Expect(h.store.WaitForBuilds(waitForBuildsTimeout)).To(Succeed())
}

// Publishes reports how many content-changing publications fired OnPublish.
func (h *snapshotHarness) Publishes() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.publishes
}

// Patches reports how many row patches ran, and the changed set the last one was
// given.
func (h *snapshotHarness) Patches() (int, []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.patches, append([]string(nil), h.patchNames...)
}

// Refreshes reports how many session-only refreshes ran.
func (h *snapshotHarness) Refreshes() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.refreshes
}

// snapshotRow builds a precomputed row carrying just a name.
func snapshotRow(name string) taskSnapshotRow {
	return taskSnapshotRow{item: ops.TaskListItem{Name: name}}
}

// numberedRows returns count rows all carrying the same marker, so a reader can
// tell one published set from a mixture of two.
func numberedRows(marker string, count int) []taskSnapshotRow {
	rows := make([]taskSnapshotRow, 0, count)
	for i := 0; i < count; i++ {
		rows = append(rows, snapshotRow(marker))
	}
	return rows
}

var snapshotVaultA = Vault{Name: "vault-a", VaultName: "vault-a", Path: "/vault-a", TasksFolder: "24 Tasks"}
var snapshotVaultB = Vault{Name: "vault-b", VaultName: "vault-b", Path: "/vault-b", TasksFolder: "24 Tasks"}

var _ = Describe("taskSnapshotStore", func() {
	var ctx context.Context

	BeforeEach(func() {
		ctx = context.Background()
	})

	It("builds once and serves the identical slice on a warm read", func() {
		h := newSnapshotHarness(
			func(_ context.Context, vault Vault, n int) ([]taskSnapshotRow, error) {
				return numberedRows(fmt.Sprintf("%s-%d", vault.Name, n), 1), nil
			},
			0,
		)

		first, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(first).To(HaveLen(1))
		Expect(first[0].item.Name).To(Equal("vault-a-1"))
		Expect(h.Builds()).To(Equal(1))

		second, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(second).To(HaveLen(1))
		Expect(&second[0]).To(BeIdenticalTo(&first[0]))
		Expect(h.Builds()).To(Equal(1))
	})

	It("AC6 shares one build across concurrent cold reads", func() {
		entered := make(chan struct{}, 8)
		release := make(chan struct{})
		h := newSnapshotHarness(
			func(_ context.Context, _ Vault, _ int) ([]taskSnapshotRow, error) {
				entered <- struct{}{}
				<-release
				return numberedRows("shared", 1), nil
			},
			0,
		)

		results := make([][]taskSnapshotRow, 2)
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				defer GinkgoRecover()
				results[i], errs[i] = h.store.List(ctx, snapshotVaultA)
			}(i)
		}

		Eventually(entered).Should(Receive())
		Consistently(h.Builds, "100ms").Should(Equal(1))
		close(release)
		wg.Wait()

		Expect(h.Builds()).To(Equal(1))
		for i := range results {
			Expect(errs[i]).To(BeNil())
			Expect(results[i]).To(HaveLen(1))
		}
		Expect(&results[0][0]).To(BeIdenticalTo(&results[1][0]))
	})

	It("rebuilds when the page-index revision moves", func() {
		h := newSnapshotHarness(
			func(_ context.Context, _ Vault, n int) ([]taskSnapshotRow, error) {
				return numberedRows(fmt.Sprintf("row-%d", n), 1), nil
			},
			0,
		)

		first, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(first[0].item.Name).To(Equal("row-1"))

		h.revisions.bump()
		// The warm read serves the held rows and rebuilds behind it.
		held, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(&held[0]).To(BeIdenticalTo(&first[0]))
		h.WaitForBuilds()
		Expect(h.Builds()).To(Equal(2))

		rebuilt, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(rebuilt[0].item.Name).To(Equal("row-2"))
	})

	It("rebuilds when the session generation moves", func() {
		h := newSnapshotHarness(
			func(_ context.Context, _ Vault, n int) ([]taskSnapshotRow, error) {
				return numberedRows(fmt.Sprintf("row-%d", n), 1), nil
			},
			0,
		)

		_, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(h.Builds()).To(Equal(1))

		h.generations.bump()
		_, err = h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		h.WaitForBuilds()
		Expect(h.Builds()).To(Equal(2))

		second, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(second[0].item.Name).To(Equal("row-2"))
	})

	It("keeps the previous rows when a background rebuild fails and retries on the next read", func() {
		h := newSnapshotHarness(
			func(_ context.Context, _ Vault, n int) ([]taskSnapshotRow, error) {
				if n == 2 {
					return nil, stderrors.New("boom")
				}
				return numberedRows(fmt.Sprintf("row-%d", n), 1), nil
			},
			0,
		)

		first, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(first[0].item.Name).To(Equal("row-1"))

		h.revisions.bump()
		// The warm read is served the held rows and starts the failing rebuild
		// behind it; the failure is not the reader's.
		retained, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(&retained[0]).To(BeIdenticalTo(&first[0]))
		h.WaitForBuilds()
		Expect(h.Builds()).To(Equal(2))

		// The failed build left the key dirty, so the next read retries, and the
		// previous rows keep serving until the retry publishes.
		_, err = h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		h.WaitForBuilds()
		Expect(h.Builds()).To(Equal(3))

		retried, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(retried[0].item.Name).To(Equal("row-3"))
	})

	It("advances the published-rows signal only when a rebuild changes the rows", func() {
		key := vaultapi.NewSnapshotKey(
			snapshotVaultA.VaultName, snapshotVaultA.Path, snapshotVaultA.TasksFolder,
		)
		h := newSnapshotHarness(
			func(_ context.Context, _ Vault, n int) ([]taskSnapshotRow, error) {
				switch n {
				case 2:
					// Byte-identical to the first publication: the content gate
					// must leave the signal put.
					return numberedRows("row-1", 1), nil
				case 3:
					return numberedRows("row-2", 1), nil
				case 4:
					return nil, stderrors.New("boom")
				default:
					return numberedRows("row-1", 1), nil
				}
			},
			0,
		)

		// 1. The first read publishes rows and advances the signal.
		_, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(h.store.Signal(key)).To(Equal(uint64(1)))

		// 2. A revision move whose build reproduces identical rows: the content
		// gate leaves the signal untouched.
		h.revisions.bump()
		_, err = h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		h.WaitForBuilds()
		Expect(h.store.Signal(key)).To(Equal(uint64(1)))

		// 3. A revision move whose build returns different rows advances it.
		h.revisions.bump()
		_, err = h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		h.WaitForBuilds()
		Expect(h.store.Signal(key)).To(Equal(uint64(2)))

		// 4. A failed build advances nothing and keeps the previous rows serving.
		h.revisions.bump()
		_, err = h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		h.WaitForBuilds()
		Expect(h.store.Signal(key)).To(Equal(uint64(2)))
	})

	It("wakes clients only when a rebuild publishes different rows", func() {
		h := newSnapshotHarness(
			func(_ context.Context, _ Vault, n int) ([]taskSnapshotRow, error) {
				switch n {
				case 2:
					// Byte-identical to the first publication: nothing a client
					// would render changed, so nothing must wake it.
					return numberedRows("row-1", 1), nil
				case 3:
					return numberedRows("row-2", 1), nil
				default:
					return numberedRows("row-1", 1), nil
				}
			},
			0,
		)

		// 1. The cold publication is content-changing, so it wakes the clients.
		_, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(h.Publishes()).To(Equal(1))

		// 2. A rebuild that reproduces the held rows publishes nothing new: the
		// content gate leaves the clients alone.
		h.revisions.bump()
		_, err = h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		h.WaitForBuilds()
		Expect(h.Publishes()).To(Equal(1))

		// 3. A rebuild that publishes different rows wakes the clients.
		h.revisions.bump()
		_, err = h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		h.WaitForBuilds()
		Expect(h.Publishes()).To(Equal(2))
	})

	It("rebuilds again when a write lands during a rebuild that publishes identical rows", func() {
		key := vaultapi.NewSnapshotKey(
			snapshotVaultA.VaultName, snapshotVaultA.Path, snapshotVaultA.TasksFolder,
		)
		var h *snapshotHarness
		h = newSnapshotHarness(
			func(_ context.Context, _ Vault, n int) ([]taskSnapshotRow, error) {
				switch n {
				case 2:
					// A second write lands while this build runs, after the read
					// that started it had already taken the revision.
					h.revisions.bump()
					// Byte-identical to the held rows, so the content gate fires
					// no wake-up for this publication.
					return numberedRows("row-1", 1), nil
				case 3:
					return numberedRows("row-2", 1), nil
				default:
					return numberedRows("row-1", 1), nil
				}
			},
			0,
		)

		// The cold read publishes row-1 and wakes the clients.
		_, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(h.store.Signal(key)).To(Equal(uint64(1)))
		Expect(h.Publishes()).To(Equal(1))

		// The write the warm read starts its rebuild for.
		h.revisions.bump()
		held, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(held[0].item.Name).To(Equal("row-1"))

		// Build 2 publishes rows identical to the held ones while a second write
		// is already pending, so it broadcasts nothing and the key stays dirty.
		// With no client polling, no read would ever arrive to pick that write up
		// — the follow-up build is the only thing that can, and it must start on
		// its own.
		h.WaitForBuilds()
		Expect(h.Builds()).To(Equal(3))
		Expect(h.store.Signal(key)).To(Equal(uint64(2)))
		Expect(h.Publishes()).To(Equal(2))

		// No reader asked between that publish and here: the follow-up alone
		// carried the write into the published rows.
		rows, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(rows[0].item.Name).To(Equal("row-2"))
		Expect(h.Builds()).To(Equal(3))
	})

	It("bounds the follow-up chain when every rebuild is invalidated again", func() {
		var mu sync.Mutex
		active, peak := 0, 0
		var h *snapshotHarness
		h = newSnapshotHarness(
			func(_ context.Context, _ Vault, n int) ([]taskSnapshotRow, error) {
				mu.Lock()
				active++
				if active > peak {
					peak = active
				}
				mu.Unlock()
				defer func() {
					mu.Lock()
					active--
					mu.Unlock()
				}()
				// Every build is invalidated again while it runs.
				h.revisions.bump()
				return numberedRows(fmt.Sprintf("row-%d", n), 1), nil
			},
			0,
		)

		_, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		h.WaitForBuilds()

		// The cold build plus the bounded chain of follow-ups, and no more.
		Expect(h.Builds()).To(Equal(1 + maxSnapshotFollowUps))
		// The chain is serial: a follow-up starts only after the build that
		// scheduled it has finished, so a key never runs two builds at once.
		mu.Lock()
		Expect(peak).To(Equal(1))
		mu.Unlock()

		// The key is left dirty at the bound, so the next read restarts the
		// chain rather than the key being stranded without one.
		_, err = h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		h.WaitForBuilds()
		Expect(h.Builds()).To(Equal(2 * (1 + maxSnapshotFollowUps)))
	})

	It("survives a panicking background build and keeps the previous rows serving", func() {
		h := newSnapshotHarness(
			func(_ context.Context, _ Vault, n int) ([]taskSnapshotRow, error) {
				if n == 2 {
					panic("boom")
				}
				return numberedRows(fmt.Sprintf("row-%d", n), 1), nil
			},
			0,
		)

		first, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(first[0].item.Name).To(Equal("row-1"))

		// The rebuild this warm read starts behind it panics. The recover must
		// turn it into the ordinary failure path instead of unwinding the
		// background goroutine and killing the process — reaching the assertion
		// below is the proof it did not panic the test.
		h.revisions.bump()
		held, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(&held[0]).To(BeIdenticalTo(&first[0]))
		h.WaitForBuilds()

		// The failure left the key dirty, so the next read retries; the store is
		// still usable and publishes the retry's rows.
		_, err = h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		h.WaitForBuilds()

		recovered, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(recovered[0].item.Name).To(Equal("row-3"))
	})

	It("returns the error of a failed cold build and retries the next read", func() {
		h := newSnapshotHarness(
			func(_ context.Context, _ Vault, _ int) ([]taskSnapshotRow, error) {
				return nil, stderrors.New("boom")
			},
			0,
		)

		_, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("build task snapshot for vault vault-a"))

		_, err = h.store.List(ctx, snapshotVaultA)
		Expect(err).To(HaveOccurred())
		Expect(h.Builds()).To(Equal(2))
	})

	It("blocks a cold read until its build publishes the rows", func() {
		entered := make(chan struct{}, 1)
		release := make(chan struct{})
		h := newSnapshotHarness(
			func(_ context.Context, _ Vault, _ int) ([]taskSnapshotRow, error) {
				entered <- struct{}{}
				<-release
				return numberedRows("cold", 1), nil
			},
			0,
		)

		returned := make(chan []taskSnapshotRow, 1)
		go func() {
			defer GinkgoRecover()
			rows, err := h.store.List(ctx, snapshotVaultA)
			Expect(err).To(BeNil())
			returned <- rows
		}()

		// A cold key has nothing to serve, so the read waits for the build.
		Eventually(entered).Should(Receive())
		Consistently(returned, "100ms").ShouldNot(Receive())

		close(release)
		Eventually(returned, "5s").Should(Receive(HaveLen(1)))
	})

	It("serves a reader that arrives mid-build the held rows without a second build", func() {
		entered := make(chan struct{}, 2)
		release := make(chan struct{})
		h := newSnapshotHarness(
			func(_ context.Context, _ Vault, n int) ([]taskSnapshotRow, error) {
				if n > 1 {
					entered <- struct{}{}
					<-release
				}
				return numberedRows(fmt.Sprintf("row-%d", n), 1), nil
			},
			0,
		)

		first, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(first[0].item.Name).To(Equal("row-1"))

		h.revisions.bump()
		// The first read of the dirty key serves the held rows and starts the
		// rebuild behind them.
		held, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(&held[0]).To(BeIdenticalTo(&first[0]))
		Eventually(entered).Should(Receive())

		// The reader that arrives while that build runs is served the same held
		// rows at once, and starts nothing of its own.
		second, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(&second[0]).To(BeIdenticalTo(&first[0]))
		Consistently(h.Builds, "100ms").Should(Equal(2))

		close(release)
		h.WaitForBuilds()
		Expect(h.Builds()).To(Equal(2))

		rebuilt, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(rebuilt[0].item.Name).To(Equal("row-2"))
	})

	It("does not clear an invalidation recorded while a build was in flight", func() {
		var h *snapshotHarness
		h = newSnapshotHarness(
			func(_ context.Context, _ Vault, n int) ([]taskSnapshotRow, error) {
				if n == 1 {
					h.revisions.bump()
				}
				return numberedRows(fmt.Sprintf("row-%d", n), 1), nil
			},
			0,
		)

		first, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(first[0].item.Name).To(Equal("row-1"))

		// The bump inside build 1 left the key dirty: the next read serves the
		// held rows and rebuilds behind it.
		second, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(second[0].item.Name).To(Equal("row-1"))
		h.WaitForBuilds()
		Expect(h.Builds()).To(Equal(2))

		third, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(third[0].item.Name).To(Equal("row-2"))
	})

	It("never mixes two published row sets under a concurrent reader", func() {
		h := newSnapshotHarness(
			func(_ context.Context, _ Vault, n int) ([]taskSnapshotRow, error) {
				return numberedRows(fmt.Sprintf("row-%d", n), 3), nil
			},
			0,
		)

		var mu sync.Mutex
		var observed [][]taskSnapshotRow
		var wg sync.WaitGroup
		stop := make(chan struct{})

		wg.Add(1)
		go func() {
			defer wg.Done()
			defer GinkgoRecover()
			for {
				select {
				case <-stop:
					return
				default:
				}
				rows, err := h.store.List(ctx, snapshotVaultA)
				Expect(err).To(BeNil())
				mu.Lock()
				observed = append(observed, rows)
				mu.Unlock()
				time.Sleep(100 * time.Microsecond)
			}
		}()

		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				h.revisions.bump()
				time.Sleep(time.Millisecond)
			}
			close(stop)
		}()
		wg.Wait()
		// Drain the rebuild the last read started, so no background build outlives
		// the spec.
		h.WaitForBuilds()

		mu.Lock()
		defer mu.Unlock()
		Expect(observed).NotTo(BeEmpty())
		for _, rows := range observed {
			Expect(rows).To(HaveLen(3))
			for _, row := range rows {
				Expect(row.item.Name).To(Equal(rows[0].item.Name))
			}
		}
	})

	It("bounds a hung build by the timeout", func() {
		h := newSnapshotHarness(
			func(ctx context.Context, _ Vault, _ int) ([]taskSnapshotRow, error) {
				<-ctx.Done()
				return nil, ctx.Err()
			},
			20*time.Millisecond,
		)

		done := make(chan error, 1)
		go func() {
			defer GinkgoRecover()
			_, err := h.store.List(ctx, snapshotVaultA)
			done <- err
		}()
		Eventually(done, "5s").Should(Receive(HaveOccurred()))
	})

	It("returns a wrapped error when a waiting caller's ctx is cancelled", func() {
		entered := make(chan struct{}, 1)
		release := make(chan struct{})
		h := newSnapshotHarness(
			func(_ context.Context, _ Vault, _ int) ([]taskSnapshotRow, error) {
				entered <- struct{}{}
				<-release
				return numberedRows("shared", 1), nil
			},
			0,
		)

		ownerDone := make(chan struct{})
		go func() {
			defer GinkgoRecover()
			defer close(ownerDone)
			_, err := h.store.List(context.Background(), snapshotVaultA)
			Expect(err).To(BeNil())
		}()
		Eventually(entered).Should(Receive())

		waitCtx, cancel := context.WithCancel(ctx)
		cancel()
		_, err := h.store.List(waitCtx, snapshotVaultA)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("wait for task snapshot build"))

		close(release)
		Eventually(ownerDone, "5s").Should(BeClosed())
	})

	It("keeps different keys independent", func() {
		entered := make(chan struct{}, 1)
		release := make(chan struct{})
		h := newSnapshotHarness(
			func(_ context.Context, vault Vault, _ int) ([]taskSnapshotRow, error) {
				if vault.Name == "vault-a" {
					entered <- struct{}{}
					<-release
				}
				return numberedRows(vault.Name, 1), nil
			},
			0,
		)

		blocked := make(chan struct{})
		go func() {
			defer GinkgoRecover()
			defer close(blocked)
			_, err := h.store.List(ctx, snapshotVaultA)
			Expect(err).To(BeNil())
		}()
		Eventually(entered).Should(Receive())

		rows, err := h.store.List(ctx, snapshotVaultB)
		Expect(err).To(BeNil())
		Expect(rows[0].item.Name).To(Equal("vault-b"))
		Expect(h.Builds()).To(Equal(2))
		Consistently(blocked, "100ms").ShouldNot(BeClosed())

		close(release)
		Eventually(blocked, "5s").Should(BeClosed())
	})

	It("keys entries by vault name so two vaults sharing a path do not share rows", func() {
		h := newSnapshotHarness(
			func(_ context.Context, vault Vault, _ int) ([]taskSnapshotRow, error) {
				return numberedRows(vault.Name, 1), nil
			},
			0,
		)
		// Same path and folder, different vault identity: the entry key and the
		// revision/generation lookups must agree, or the second vault is served
		// the first's rows.
		sharedA := Vault{
			Name: "vault-a", VaultName: "vault-a", Path: "/shared", TasksFolder: "24 Tasks",
		}
		sharedB := Vault{
			Name: "vault-b", VaultName: "vault-b", Path: "/shared", TasksFolder: "24 Tasks",
		}

		rowsA, err := h.store.List(ctx, sharedA)
		Expect(err).To(BeNil())
		Expect(rowsA[0].item.Name).To(Equal("vault-a"))

		rowsB, err := h.store.List(ctx, sharedB)
		Expect(err).To(BeNil())
		Expect(rowsB[0].item.Name).To(Equal("vault-b"))
		Expect(h.Builds()).To(Equal(2))
	})

	It("asks the revision and generation sources for the vault it builds", func() {
		h := newSnapshotHarness(rowsBuilder("row"), 0)

		_, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(h.revisions.lastAsked()).To(Equal("vault-a"))
		Expect(h.generations.lastAsked()).To(Equal("vault-a"))
	})

	It("takes the refresh path when only the session generation moves", func() {
		h := newSnapshotHarnessWithHooks(
			rowsBuilder("row"),
			snapshotHooks{refresh: allStatusRefresh("refreshed")},
			0,
		)

		_, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(h.Builds()).To(Equal(1))

		h.generations.bump()
		held, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		// The warm read serves the held rows and refreshes behind it.
		Expect(held[0].item.Status).To(Equal(""))
		h.WaitForBuilds()
		Expect(h.Builds()).To(Equal(1))
		Expect(h.Refreshes()).To(Equal(1))

		rows, err := h.store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(rows[0].item.Status).To(Equal("refreshed"))
	})

	It("refreshes only the vault whose session generation moved", func() {
		var builds, refreshes int
		gens := &namedGenerations{values: map[string]uint64{}}
		store := newTaskSnapshotStore(taskSnapshotParams{
			Build: func(_ context.Context, vault Vault) ([]taskSnapshotRow, error) {
				builds++
				return namedRows(vault.Name), nil
			},
			Refresh: func(
				_ context.Context, _ Vault, rows []taskSnapshotRow,
			) ([]taskSnapshotRow, error) {
				refreshes++
				return rows, nil
			},
			Revisions:   &fakeRevisions{},
			Generations: gens,
		})

		_, err := store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		_, err = store.List(ctx, snapshotVaultB)
		Expect(err).To(BeNil())
		Expect(builds).To(Equal(2))

		// A move in vault-b's generation leaves vault-a's rows alone.
		gens.bump("vault-b")
		_, err = store.List(ctx, snapshotVaultA)
		Expect(err).To(BeNil())
		Expect(builds).To(Equal(2))
		Expect(refreshes).To(Equal(0))

		// vault-b takes the cheap refresh rather than a rebuild.
		_, err = store.List(ctx, snapshotVaultB)
		Expect(err).To(BeNil())
		Expect(store.WaitForBuilds(waitForBuildsTimeout)).To(Succeed())
		Expect(builds).To(Equal(2))
		Expect(refreshes).To(Equal(1))
	})

	It("combines the session snapshot generation with the vault's session revision", func() {
		sessions := fakeSessionSnapshot{value: 5}
		source := vaultapi.NewSourceFromData(
			[]vaultapi.Task{{Title: "T", Vault: "vault-a"}}, nil, nil, nil,
		)
		gens := taskGenerations{sessions: sessions, source: source}

		// vault-a carries one session revision on top of the snapshot's five.
		Expect(gens.Generation("vault-a")).To(Equal(uint64(6)))
		// A vault the source has not seen contributes only the snapshot's count.
		Expect(gens.Generation("vault-zzz")).To(Equal(uint64(5)))
	})
})

// namedRows returns one row per name, each with an empty status, so a patch can
// be seen to change exactly one of them.
func namedRows(names ...string) []taskSnapshotRow {
	rows := make([]taskSnapshotRow, 0, len(names))
	for _, name := range names {
		rows = append(rows, snapshotRow(name))
	}
	return rows
}

// rowsBuilder is a Build func returning the given rows whatever the ordinal.
func rowsBuilder(names ...string) func(context.Context, Vault, int) ([]taskSnapshotRow, error) {
	return func(_ context.Context, _ Vault, _ int) ([]taskSnapshotRow, error) {
		return namedRows(names...), nil
	}
}

// allStatusRefresh returns a refresh func that marks every row as refreshed.
func allStatusRefresh(status string) taskSnapshotRefreshFunc {
	return func(_ context.Context, _ Vault, rows []taskSnapshotRow) ([]taskSnapshotRow, error) {
		refreshed := make([]taskSnapshotRow, len(rows))
		copy(refreshed, rows)
		for i := range refreshed {
			refreshed[i].item.Status = status
		}
		return refreshed, nil
	}
}
