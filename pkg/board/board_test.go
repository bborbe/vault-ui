// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package board_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	libtime "github.com/bborbe/time"
	"github.com/bborbe/vault/pkg/domain"
	"github.com/bborbe/vault/pkg/ops"
	"github.com/bborbe/vault/pkg/storage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/activity"
	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/board"
	"github.com/bborbe/vault-ui/pkg/flaggedstate"
	"github.com/bborbe/vault-ui/pkg/launchregistry"
	"github.com/bborbe/vault-ui/pkg/openable"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
	"github.com/bborbe/vault-ui/pkg/wrapperapi"
)

var baseTime = time.Date(2026, time.October, 4, 12, 0, 0, 0, time.UTC)

type fakeVaults struct {
	vaults []board.Vault
	err    error
}

func (f fakeVaults) Vaults(_ context.Context) ([]board.Vault, error) {
	return f.vaults, f.err
}

// listCounter counts the vault-cli list walks the board runs. It is shared by
// pointer, so a value copy of fakeList still increments the same counter.
type listCounter struct {
	mu sync.Mutex
	n  int
}

func (c *listCounter) inc() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n++
}

func (c *listCounter) get() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

type fakeList struct {
	items   map[string][]ops.TaskListItem
	err     error
	counter *listCounter
}

func (f fakeList) Execute(
	_ context.Context,
	_, _, pagesDir string,
	_ []string,
	_ bool,
	_, _ string,
	_ bool,
) ([]ops.TaskListItem, error) {
	if f.counter != nil {
		f.counter.inc()
	}
	if f.err != nil {
		return nil, f.err
	}
	return f.items[pagesDir], nil
}

type fakeShow struct {
	result ops.EntityShowResult
	err    error
}

func (f fakeShow) Execute(
	_ context.Context,
	_, _, _ string,
) (ops.EntityShowResult, error) {
	return f.result, f.err
}

type fakeOps struct {
	list fakeList
	show fakeShow
}

func (f fakeOps) List(_ board.Vault) ops.ListOperation { return f.list }

func (f fakeOps) TopicShow(_ board.Vault) ops.EntityShowOperation { return f.show }

// seamCounter counts the calls a spec makes to one injected seam. A nil counter
// counts nothing, so a spec that does not care pays nothing.
type seamCounter struct {
	mu sync.Mutex
	n  int
}

func (c *seamCounter) inc() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n++
}

func (c *seamCounter) get() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

// fakeProbe is the injected session probe: it returns a fixed mtime and never
// touches the filesystem, so a spec can prove the board reads the probe. Its
// generation is a settable counter, so a spec can simulate a session refresh.
type fakeProbe struct {
	mu         sync.Mutex
	mtime      *libtime.DateTime
	mtimes     map[string]*libtime.DateTime
	generation uint64
	// transcriptCalls counts TranscriptMtime calls, so a spec can prove a path
	// never probed a transcript.
	transcriptCalls seamCounter
}

func (f *fakeProbe) TranscriptMtime(
	_ context.Context,
	sessionID string,
) *libtime.DateTime {
	f.transcriptCalls.inc()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.mtimes != nil {
		return f.mtimes[sessionID]
	}
	return f.mtime
}

// setMtime swaps the probe's transcript mtime.
func (f *fakeProbe) setMtime(value *libtime.DateTime) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mtime = value
}

// fakeIndex is the injected page-index revision source: a settable counter
// behind a mutex, plus the changed set and the pages the index holds. bump
// simulates an unbounded revision move, markPages a per-file one.
type fakeIndex struct {
	mu    sync.Mutex
	value uint64
	// changed is the set ChangedPagesSince reports and changedOK whether it can
	// bound it.
	changed   []string
	changedOK bool
	// pages is what ListEntries serves: the pages the index already holds.
	pages []*domain.Page
	// pageReads counts ListEntries calls, so a spec can prove a patch read the
	// pages the index holds instead of listing the vault.
	pageReads int
}

func (f *fakeIndex) Revision(string) uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.value
}

func (f *fakeIndex) bump() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.value++
	f.changed = nil
	f.changedOK = false
}

// markPages advances the revision and reports the given pages as changed, the
// effect of a per-file write mark or a single-file watcher read.
func (f *fakeIndex) markPages(names ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.value++
	f.changed = append([]string(nil), names...)
	f.changedOK = true
}

// setPages swaps the pages ListEntries serves.
func (f *fakeIndex) setPages(pages ...*domain.Page) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pages = pages
}

// PageReads reports how many ListEntries calls the board made against the index.
func (f *fakeIndex) PageReads() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pageReads
}

type fakeCache struct {
	statuses map[string]string
	started  map[string]string
}

func (c fakeCache) LoadVault(_, _, _ string) error { return nil }

func (c fakeCache) GetStatus(_, itemID string) (string, bool) {
	status, ok := c.statuses[itemID]
	return status, ok
}

func (c fakeCache) GetSessionStarted(_, itemID string) (string, bool) {
	started, ok := c.started[itemID]
	return started, ok
}

func (c fakeCache) Count(_ string) int { return len(c.statuses) }

func (c fakeCache) Invalidate(_, _ string) {}

var vault = board.Vault{
	Name:         "personal",
	VaultName:    "Personal",
	Path:         "/vault",
	TasksFolder:  "24 Tasks",
	GoalsFolder:  "23 Goals",
	TopicsFolder: "23 Topics",
}

// localNaive renders t the way Obsidian's date-time property writes it: the
// local wall clock with a "T" separator and no offset.
func localNaive(t time.Time) string {
	return t.In(time.Local).Format("2006-01-02T15:04:05")
}

func item(name string, mutate ...func(*ops.TaskListItem)) ops.TaskListItem {
	entry := ops.TaskListItem{Name: name, Status: "todo"}
	for _, fn := range mutate {
		fn(&entry)
	}
	return entry
}

type harness struct {
	board    board.Board
	list     *fakeList
	show     *fakeShow
	cache    fakeCache
	sessions *fakeProbe
	index    *fakeIndex
	source   *vaultapi.Source
	counter  *listCounter
	launch   launchregistry.Registry
	// vaults overrides the configured set build hands the board, so a test can
	// exercise a vault whose display Name and VaultName differ.
	vaults []board.Vault
	// holds is the claude-wrapper hold lookup; nil leaves every hold_reason null.
	holds openable.Lookup
	// flaggedStates is the claude-wrapper verdict lookup; nil leaves every
	// flagged_state null.
	flaggedStates flaggedstate.Lookup
	// rowStateSource is the claude-wrapper batch source the cache reads.
	rowStateSource *fakeRowStateSource
	// rowStates is the row-state cache; nil leaves session fields null.
	rowStates *board.RowStateCache
	// realOps, when set, backs the board's Ops with the real
	// vaultapi.NewListOperation over the harness source, so the build path's
	// TaskListItem overlay runs. The fake list bypasses it.
	realOps bool
	// blockedOps, when non-nil, gates the real list operation's Execute so a
	// spec can hold a snapshot rebuild and prove the body cache invalidated on
	// the pending version, not on a published rebuild.
	blockedOps *atomic.Bool
	releaseOps chan struct{}
}

func newHarness(entries ...ops.TaskListItem) *harness {
	counter := &listCounter{}
	list := &fakeList{
		items:   map[string][]ops.TaskListItem{"24 Tasks": entries},
		counter: counter,
	}
	show := &fakeShow{}
	cache := fakeCache{statuses: map[string]string{}, started: map[string]string{}}
	launch := launchregistry.NewRegistry()
	rowStateSource := &fakeRowStateSource{}
	h := &harness{
		list:           list,
		show:           show,
		cache:          cache,
		sessions:       &fakeProbe{},
		index:          &fakeIndex{},
		counter:        counter,
		launch:         launch,
		vaults:         []board.Vault{vault},
		rowStateSource: rowStateSource,
		rowStates:      board.NewRowStateCache(rowStateSource, nil),
	}
	h.build()
	return h
}

// page builds one in-memory vault page with real markdown content, so the
// board's open-questions read runs storage.ParseOpenQuestions against it.
func page(name, content string) *domain.Page {
	return domain.NewPage(
		map[string]any{"status": "todo"},
		domain.FileMetadata{Name: name},
		domain.Content(content),
	)
}

// pageWithFrontmatter builds one in-memory vault page with the given frontmatter,
// so a test can exercise a key the fixed {"status": "todo"} of page does not
// carry.
func pageWithFrontmatter(
	name string, frontmatter map[string]any, content string,
) *domain.Page {
	return domain.NewPage(
		frontmatter,
		domain.FileMetadata{Name: name},
		domain.Content(content),
	)
}

// asEntries converts in-memory pages into what the page index serves: each page
// with its Open Questions pre-parsed off the body and its Content dropped, so a
// test proves the board reads the questions from the entry, never the body.

// fakeRowStateSource is the board's RowStateBatchSource double. It records every
// batch, answers from responses keyed kind+"/"+name, and otherwise returns
// defaultState (or "no session").
type fakeRowStateSource struct {
	mu           sync.Mutex
	calls        [][]wrapperapi.RowStateQuery
	responses    map[string]wrapperapi.RowState
	err          error
	defaultState string
}

func (f *fakeRowStateSource) RowStates(
	ctx context.Context, rows []wrapperapi.RowStateQuery,
) ([]wrapperapi.RowState, error) {
	f.mu.Lock()
	f.calls = append(f.calls, append([]wrapperapi.RowStateQuery(nil), rows...))
	err := f.err
	defaultState := f.defaultState
	responses := make(map[string]wrapperapi.RowState, len(rows))
	for _, row := range rows {
		if state, ok := f.responses[row.Kind+"/"+row.Name]; ok {
			responses[row.Kind+"/"+row.Name] = state
		}
	}
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if defaultState == "" {
		defaultState = "no session"
	}
	out := make([]wrapperapi.RowState, len(rows))
	for i, row := range rows {
		answer, ok := responses[row.Kind+"/"+row.Name]
		if !ok {
			answer = wrapperapi.RowState{
				Vault: row.Vault, Kind: row.Kind, Name: row.Name, State: defaultState,
			}
		}
		out[i] = answer
	}
	return out, nil
}

func (f *fakeRowStateSource) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeRowStateSource) callsCopy() [][]wrapperapi.RowStateQuery {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([][]wrapperapi.RowStateQuery, len(f.calls))
	for i, call := range f.calls {
		out[i] = append([]wrapperapi.RowStateQuery(nil), call...)
	}
	return out
}

func (f *fakeRowStateSource) setResponse(kind, name string, state wrapperapi.RowState) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.responses == nil {
		f.responses = map[string]wrapperapi.RowState{}
	}
	f.responses[kind+"/"+name] = state
}

func (f *fakeRowStateSource) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

// seedRowStates observes the harness's current list items and refreshes the
// cache, so a spec starts from wrapper answers for the fixture rows.
func (h *harness) seedRowStates() {
	if h.rowStates == nil {
		return
	}
	keysFor := func(folder string) []board.RowStateKey {
		items := h.list.items[folder]
		keys := make([]board.RowStateKey, 0, len(items))
		for _, entry := range items {
			if entry.Name == "" || entry.ClaudeSessionID == "" {
				continue
			}
			keys = append(keys, board.RowStateKey{Name: entry.Name})
		}
		return keys
	}
	for _, v := range h.vaults {
		taskKeys := keysFor(v.TasksFolder)
		for i := range taskKeys {
			taskKeys[i].Vault, taskKeys[i].Kind = v.VaultName, "task"
		}
		h.rowStates.Observe(v.VaultName, "task", taskKeys)
		goalKeys := keysFor(v.GoalsFolder)
		for i := range goalKeys {
			goalKeys[i].Vault, goalKeys[i].Kind = v.VaultName, "goal"
		}
		h.rowStates.Observe(v.VaultName, "goal", goalKeys)
		topicKeys := keysFor(v.TopicsFolder)
		for i := range topicKeys {
			topicKeys[i].Vault, topicKeys[i].Kind = v.VaultName, "topic"
		}
		h.rowStates.Observe(v.VaultName, "topic", topicKeys)
	}
	_ = h.rowStates.Update(context.Background())
}

// build (re)constructs the board from the current fakes, so a test can mutate a
// fake and rebuild.
func (h *harness) build() {
	opsDep := board.OpsProvider(fakeOps{list: *h.list, show: *h.show})
	indexDep := board.IndexRevisions(h.index)
	if h.realOps {
		opsDep = realOpsProvider{source: h.source, vault: vault}
		// The real source folds the pending-write overlay into Revision, so the
		// snapshot key goes dirty on a recorded write exactly as in production.
		indexDep = h.source
		if h.blockedOps != nil {
			opsDep = blockingOpsProvider{inner: opsDep, blocked: h.blockedOps, release: h.releaseOps}
		}
	}
	var transcriptProbe activity.TranscriptMtimeGetter
	if h.sessions != nil {
		transcriptProbe = h.sessions.TranscriptMtime
	}
	h.board = board.New(board.Deps{
		Vaults:          fakeVaults{vaults: h.vaults},
		Ops:             opsDep,
		Launch:          h.launch,
		Clock:           libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime { return libtime.DateTime(baseTime) }),
		RowStates:       h.rowStates,
		TranscriptProbe: transcriptProbe,
		Index:           indexDep,
		Source:          h.source,
		Holds:           h.holds,
		FlaggedStates:   h.flaggedStates,
	})
	h.seedRowStates()
}

// realOpsProvider backs the board's Ops with the real vaultapi.NewListOperation
// over a source, so a spec drives the same build path production uses —
// TaskListItem's build-time overlay — instead of the fake list, which returns
// pre-built items and bypasses it.
type realOpsProvider struct {
	source *vaultapi.Source
	vault  board.Vault
}

func (r realOpsProvider) List(board.Vault) ops.ListOperation {
	return vaultapi.NewListOperation(r.source, r.vault.VaultName, r.vault.TasksFolder, r.vault.GoalsFolder, r.vault.TopicsFolder)
}

// useRealOps switches the board to the real list operation over its source and
// rebuilds, so the build path's pending-write overlay actually runs.
func (h *harness) useRealOps() {
	h.realOps = true
	h.build()
}

// useBlockingOps is useRealOps with the list operation's Execute gated: while
// blocked is set, a rebuild blocks on release, so a spec can hold a snapshot
// rebuild and prove the body cache invalidated on the pending version.
func (h *harness) useBlockingOps(blocked *atomic.Bool, release chan struct{}) {
	h.realOps = true
	h.blockedOps = blocked
	h.releaseOps = release
	h.build()
}

// blockingOpsProvider wraps a real OpsProvider and gates Execute on blocked.
type blockingOpsProvider struct {
	inner   board.OpsProvider
	blocked *atomic.Bool
	release chan struct{}
}

func (b blockingOpsProvider) List(v board.Vault) ops.ListOperation {
	return blockingList{inner: b.inner.List(v), blocked: b.blocked, release: b.release}
}

// blockingList blocks Execute while blocked is set, until release closes or the
// context ends.
type blockingList struct {
	inner   ops.ListOperation
	blocked *atomic.Bool
	release chan struct{}
}

func (b blockingList) Execute(
	ctx context.Context,
	vaultPath, vaultName, pagesDir string,
	statusFilters []string,
	showAll bool,
	assigneeFilter, goalFilter string,
	archived bool,
) ([]ops.TaskListItem, error) {
	if b.blocked.Load() {
		select {
		case <-b.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return b.inner.Execute(
		ctx, vaultPath, vaultName, pagesDir, statusFilters, showAll, assigneeFilter, goalFilter, archived,
	)
}

// usePages primes the board's vault-api source from the given pages — the
// jira/mode/open-questions the board now reads from the source — and rebuilds
// the board against it.
func (h *harness) usePages(pages ...*domain.Page) {
	h.source = sourceFromPages(pages)
	h.build()
}

// useAssigneesAPI points the board at a real vault-api client backed by srv, so
// ListAssignees reads the assignee endpoint rather than the task snapshot.
func (h *harness) useAssigneesAPI(srv *httptest.Server) {
	h.source = vaultapi.NewSource(
		vaultapi.New(vaultapi.Config{BaseURL: srv.URL}),
		libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime {
			return libtime.DateTime(baseTime)
		}),
	)
	h.build()
}

// setStatuses primes the board's source with page-name → status, so blocker
// resolution (which reads statuses from the source) sees them.
func (h *harness) setStatuses(statuses map[string]string) {
	tasks := make([]vaultapi.Task, 0, len(statuses))
	for name, status := range statuses {
		tasks = append(tasks, vaultapi.Task{Title: name, Vault: vault.VaultName, Status: status})
	}
	h.source = vaultapi.NewSourceFromData(tasks, nil, nil, nil)
	h.build()
}

// sourceFromPages builds a vault-api source carrying the same task fields the
// page index used to serve: jira/mode from the frontmatter and Open Questions
// parsed off the body.
func sourceFromPages(pages []*domain.Page) *vaultapi.Source {
	tasks := make([]vaultapi.Task, 0, len(pages))
	goals := make([]vaultapi.Goal, 0, len(pages))
	topics := make([]vaultapi.Topic, 0, len(pages))
	for _, p := range pages {
		items, err := storage.ParseOpenQuestions(context.Background(), p.Content.String())
		Expect(err).NotTo(HaveOccurred())
		questions := make([]vaultapi.OpenQuestion, 0, len(items))
		for _, it := range items {
			questions = append(questions, vaultapi.OpenQuestion{Index: it.Index, Text: it.Question})
		}
		title := p.FileMetadata.Name
		mode := p.FrontmatterMap.GetString("mode")
		jira := p.FrontmatterMap.GetString("jira")
		task := vaultapi.Task{Title: title, Vault: vault.VaultName, OpenQuestions: questions}
		if jira != "" {
			task.Jira = &jira
		}
		if mode != "" {
			task.Mode = &mode
		}
		tasks = append(tasks, task)
		// The goal/topic list paths read the same page set, so prime those lists
		// with the page's mode too; a test that lists one kind ignores the others.
		goals = append(goals, vaultapi.Goal{Title: title, Vault: vault.VaultName, Mode: mode})
		topics = append(topics, vaultapi.Topic{Title: title, Vault: vault.VaultName, Mode: mode})
	}
	return vaultapi.NewSourceFromData(tasks, goals, topics, nil)
}

var _ = Describe("ListVaults", func() {
	It("returns the configured vaults", func() {
		h := newHarness()
		responses, err := h.board.ListVaults(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].Name).To(Equal("personal"))
		Expect(responses[0].VaultPath).To(Equal("/vault"))
		Expect(responses[0].TasksFolder).To(Equal("24 Tasks"))
		Expect(responses[0].ClaudeScript).To(Equal(""))
	})

	It("marks a vault the coverage set names as served", func() {
		h := newHarness()
		h.source = vaultapi.NewSourceFromData(nil, nil, nil, []string{"personal"})
		h.build()
		responses, err := h.board.ListVaults(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].Source).NotTo(BeNil())
		Expect(*responses[0].Source).To(BeTrue())
	})

	It("joins the coverage set on VaultName, not the display Name", func() {
		// A vault whose display label and vault-api identity differ — the shape
		// the live config takes whenever `vault_name:` overrides the key. The
		// coverage set carries vault-api identities, so joining on Name would
		// report this served vault as unserved.
		h := newHarness()
		h.vaults = []board.Vault{{
			Name:        "Display Label",
			VaultName:   "identity",
			Path:        "/vault",
			TasksFolder: "24 Tasks",
		}}
		h.source = vaultapi.NewSourceFromData(nil, nil, nil, []string{"identity"})
		h.build()
		responses, err := h.board.ListVaults(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].Source).NotTo(BeNil())
		Expect(*responses[0].Source).To(BeTrue())
	})

	It("marks a vault the coverage set omits as unserved", func() {
		h := newHarness()
		h.source = vaultapi.NewSourceFromData(nil, nil, nil, []string{"other"})
		h.build()
		responses, err := h.board.ListVaults(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].Source).NotTo(BeNil())
		Expect(*responses[0].Source).To(BeFalse())
	})

	It("marks every configured vault unserved when the coverage set is empty", func() {
		h := newHarness()
		h.source = vaultapi.NewSourceFromData(nil, nil, nil, []string{})
		h.build()
		responses, err := h.board.ListVaults(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].Source).NotTo(BeNil())
		Expect(*responses[0].Source).To(BeFalse())
	})

	It("leaves Source nil when the coverage set is unknown", func() {
		h := newHarness()
		h.source = vaultapi.NewSourceFromData(nil, nil, nil, nil)
		h.build()
		responses, err := h.board.ListVaults(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].Source).To(BeNil())
	})
})

var _ = Describe("ListTasks", func() {
	It("applies the default status set", func() {
		h := newHarness(
			item("Keep", func(i *ops.TaskListItem) { i.Status = "in_progress" }),
			item("Drop", func(i *ops.TaskListItem) { i.Status = "backlog" }),
		)
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].ID).To(Equal("Keep"))
	})

	It("filters by an explicit status list", func() {
		h := newHarness(
			item("Todo", func(i *ops.TaskListItem) { i.Status = "todo" }),
			item("Done", func(i *ops.TaskListItem) {
				i.Status = "completed"
				i.CompletedDate = baseTime.Add(-time.Hour).Format(time.RFC3339)
			}),
		)
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{
			Statuses: []string{"completed"}, UpcomingHours: 8,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].ID).To(Equal("Done"))
	})

	It("splits comma-separated and repeated status values, dropping empties", func() {
		h := newHarness(
			item("Todo", func(i *ops.TaskListItem) { i.Status = "todo" }),
			item("Next", func(i *ops.TaskListItem) { i.Status = "next" }),
			item("Hold", func(i *ops.TaskListItem) { i.Status = "hold" }),
		)
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{
			Statuses: []string{"todo,next", "hold", " , "}, UpcomingHours: 8,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(3))
	})

	DescribeTable("filters by phase",
		func(phase string, expected []string) {
			h := newHarness(
				item("Exec", func(i *ops.TaskListItem) { i.Phase = "execution" }),
				item("Weird", func(i *ops.TaskListItem) { i.Phase = "bogus" }),
				item("None", func(i *ops.TaskListItem) { i.Phase = "" }),
			)
			responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{
				Phases: []string{phase}, UpcomingHours: 8,
			})
			Expect(err).NotTo(HaveOccurred())
			names := make([]string, 0, len(responses))
			for _, response := range responses {
				names = append(names, response.ID)
			}
			Expect(names).To(ConsistOf(expected))
		},
		Entry("valid phase", "execution", []string{"Exec"}),
		Entry("todo matches unknown phases", "todo", []string{"Weird", "None"}),
	)

	It("keeps an empty assignee token as the unassigned match", func() {
		h := newHarness(
			item("Assigned", func(i *ops.TaskListItem) { i.Assignee = "alice" }),
			item("Unassigned"),
		)
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{
			Assignees: []string{""}, UpcomingHours: 8,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].ID).To(Equal("Unassigned"))
	})

	It("filters by goal, stripping wikilink brackets", func() {
		h := newHarness(
			item("Tracked", func(i *ops.TaskListItem) { i.Goals = []string{"[[GoalOne]]"} }),
			item("Other", func(i *ops.TaskListItem) { i.Goals = []string{"[[GoalTwo]]"} }),
		)
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{
			Goals: []string{"GoalOne"}, UpcomingHours: 8,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].ID).To(Equal("Tracked"))
	})

	DescribeTable("applies the defer/upcoming window",
		func(deferDate string, hours int, visible, upcoming, deferred bool) {
			h := newHarness(item("Task", func(i *ops.TaskListItem) { i.DeferDate = deferDate }))
			responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{
				UpcomingHours: hours,
			})
			Expect(err).NotTo(HaveOccurred())
			if !visible {
				Expect(responses).To(BeEmpty())
				return
			}
			Expect(responses).To(HaveLen(1))
			Expect(responses[0].Upcoming).To(Equal(upcoming))
			if deferred {
				Expect(responses[0].Deferred).To(BeTrue())
			} else {
				Expect(responses[0].Deferred).To(BeFalse())
			}
		},
		Entry("no defer date", "", 8, true, false, false),
		Entry("deferred in the past", "2020-01-01", 8, true, false, false),
		Entry("deferred far future", "2099-01-01", 8, true, false, true),
		Entry("deferred inside the window", "2026-10-05", 168, true, true, false),
		// Obsidian writes a date-time property with no offset; the row must
		// still be placed in the window rather than failing the whole list.
		Entry("Obsidian zone-less datetime inside the window", localNaive(baseTime.Add(2*time.Hour)), 8, true, true, false),
		// An unparseable value is shown as ordinary active work, never a 500.
		Entry("unparseable defer date is shown, not fatal", "not-a-date", 8, true, false, false),
	)

	It("moves a row from deferred to upcoming as the window widens", func() {
		deferDate := baseTime.Add(100 * time.Hour).Format(time.RFC3339)
		h := newHarness(item("Task", func(i *ops.TaskListItem) { i.DeferDate = deferDate }))

		narrow, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(narrow).To(HaveLen(1))
		Expect(narrow[0].Deferred).To(BeTrue())
		Expect(narrow[0].Upcoming).To(BeFalse())

		wide, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 168})
		Expect(err).NotTo(HaveOccurred())
		Expect(wide).To(HaveLen(1))
		Expect(wide[0].Deferred).To(BeFalse())
		Expect(wide[0].Upcoming).To(BeTrue())
	})

	It("marks a recently completed task done and forces phase done", func() {
		h := newHarness(item("Done", func(i *ops.TaskListItem) {
			i.Status = "completed"
			i.CompletedDate = baseTime.Add(-time.Hour).Format(time.RFC3339)
			i.Phase = "execution"
		}))
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].RecentlyCompleted).To(BeTrue())
		Expect(responses[0].Phase).NotTo(BeNil())
		Expect(*responses[0].Phase).To(Equal("done"))
	})

	It("reads a completed_date in the Obsidian zone-less form", func() {
		h := newHarness(item("Done", func(i *ops.TaskListItem) {
			i.Status = "completed"
			i.CompletedDate = localNaive(baseTime.Add(-time.Hour))
			i.Phase = "execution"
		}))
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].RecentlyCompleted).To(BeTrue())
	})

	It("drops a completed task older than the lookback window", func() {
		h := newHarness(item("Old", func(i *ops.TaskListItem) {
			i.Status = "completed"
			i.CompletedDate = baseTime.Add(-48 * time.Hour).Format(time.RFC3339)
		}))
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(BeEmpty())
	})

	It("hides a completed task that carries no completion date, however fresh its index stamp", func() {
		// The defect this guards: ModifiedDate is vault-api's updated_at, which moves
		// whenever a page is re-indexed. Using it as a completion date made every
		// completed row read as freshly done. A row with no completed_date must be
		// hidden, not stamped.
		h := newHarness(item("Undated", func(i *ops.TaskListItem) {
			i.Status = "completed"
			i.CompletedDate = ""
			i.ModifiedDate = baseTime.Add(-time.Minute).Format(time.RFC3339)
		}))
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(BeEmpty())
	})

	It("hides an old completion even when its index stamp is fresh", func() {
		h := newHarness(item("Stale", func(i *ops.TaskListItem) {
			i.Status = "completed"
			i.CompletedDate = baseTime.Add(-48 * time.Hour).Format(time.RFC3339)
			i.ModifiedDate = baseTime.Add(-time.Minute).Format(time.RFC3339)
		}))
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(BeEmpty())
	})

	It("derives blocked and blockers from the status cache", func() {
		h := newHarness(
			item("Blocked", func(i *ops.TaskListItem) {
				i.BlockedBy = []string{"[[Open]]", "[[Closed]]"}
			}),
			item("Open"),
		)
		h.setStatuses(map[string]string{"Open": "in_progress", "Closed": "completed"})
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		var blocked boardTask
		for _, response := range responses {
			if response.ID == "Blocked" {
				blocked = boardTask{blocked: response.Blocked, blockers: response.Blockers}
			}
		}
		Expect(blocked.blocked).To(BeTrue())
		Expect(blocked.blockers).To(Equal([]string{"Open"}))
	})

	It("treats a blocker absent from the polled set as resolved", func() {
		h := newHarness(item("Blocked", func(i *ops.TaskListItem) {
			i.BlockedBy = []string{"[[CompletedBeforeWindow]]"}
		}))
		// A task completed before the 8 h window is not in the poll, so its
		// status is absent from the map — the badge must not render.
		h.setStatuses(map[string]string{})
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].Blockers).To(BeEmpty())
		Expect(responses[0].Blocked).To(BeFalse())
	})

	It("reports a backlog blocker as uncompleted", func() {
		h := newHarness(item("Blocked", func(i *ops.TaskListItem) {
			i.BlockedBy = []string{"[[Gate]]"}
		}))
		h.setStatuses(map[string]string{"Gate": "backlog"})
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].Blockers).To(Equal([]string{"Gate"}))
		Expect(responses[0].Blocked).To(BeTrue())
	})

	It("reports an in_progress blocker as uncompleted", func() {
		h := newHarness(item("Blocked", func(i *ops.TaskListItem) {
			i.BlockedBy = []string{"[[Gate]]"}
		}))
		h.setStatuses(map[string]string{"Gate": "in_progress"})
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].Blockers).To(Equal([]string{"Gate"}))
		Expect(responses[0].Blocked).To(BeTrue())
	})

	It("renders the wrapper's per-row state verbatim and passes the vault-cli name", func() {
		const sessionID = "11111111-1111-1111-1111-111111111111"
		h := newHarness(item("Live", func(i *ops.TaskListItem) {
			i.ClaudeSessionID = sessionID
		}))
		h.rowStateSource.setResponse("task", "Live", wrapperapi.RowState{
			State:       "live",
			SessionType: "interactive",
			Pane:        "7",
		})
		h.build()

		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].SessionState).NotTo(BeNil())
		Expect(*responses[0].SessionState).To(Equal("live"))
		Expect(responses[0].SessionType).To(HaveValue(Equal("interactive")))
		Expect(responses[0].JumpPane).To(HaveValue(Equal("7")))
		Expect(responses[0].SessionReason).To(BeNil())
		Expect(responses[0].Location).To(BeNil())

		calls := h.rowStateSource.callsCopy()
		Expect(calls).NotTo(BeEmpty())
		Expect(calls[len(calls)-1]).To(Equal([]wrapperapi.RowStateQuery{{
			Vault: vault.VaultName, Kind: "task", Name: "Live",
		}}))
	})

	It("maps an empty wrapper session_type and pane to null", func() {
		const sessionID = "22222222-2222-2222-2222-222222222222"
		h := newHarness(item("Headless", func(i *ops.TaskListItem) {
			i.ClaudeSessionID = sessionID
		}))
		h.rowStateSource.setResponse("task", "Headless", wrapperapi.RowState{State: "live"})
		h.build()

		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(*responses[0].SessionState).To(Equal("live"))
		Expect(responses[0].SessionType).To(BeNil())
		Expect(responses[0].JumpPane).To(BeNil())
	})

	It("leaves session_state null when the wrapper refresh fails with no prior answer", func() {
		const sessionID = "22222222-2222-2222-2222-222222222222"
		h := newHarness(item("Broken", func(i *ops.TaskListItem) {
			i.ClaudeSessionID = sessionID
		}))
		h.rowStateSource.setErr(errors.New("wrapper down"))
		h.rowStates = board.NewRowStateCache(h.rowStateSource, nil)
		h.build()

		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].SessionState).To(BeNil())
		Expect(responses[0].SessionStateStale).To(BeNil())
	})

	It("observes a non-UUID session id and renders the wrapper's answer", func() {
		h := newHarness(item("Malformed", func(i *ops.TaskListItem) {
			i.ClaudeSessionID = "not-a-uuid"
		}))
		h.rowStateSource.setResponse("task", "Malformed", wrapperapi.RowState{State: "live"})
		h.build()
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].SessionState).To(HaveValue(Equal("live")))
		Expect(h.rowStateSource.callCount()).To(Equal(2))
	})

	It("observes a finished-status row with a session id", func() {
		const sessionID = "22222222-2222-2222-2222-222222222222"
		h := newHarness(item("Done", func(i *ops.TaskListItem) {
			i.Status = "completed"
			i.ClaudeSessionID = sessionID
			i.CompletedDate = baseTime.Format(time.RFC3339)
		}))
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].SessionState).To(HaveValue(Equal("no session")))
		Expect(h.rowStateSource.callCount()).To(Equal(1))
	})

	It("leaves a row with an empty name unobserved and its session fields null", func() {
		h := newHarness(item("", func(i *ops.TaskListItem) {
			i.ClaudeSessionID = "22222222-2222-2222-2222-222222222222"
		}))
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].SessionState).To(BeNil())
		Expect(h.rowStateSource.callCount()).To(Equal(0))
	})

	It("leaves session_state null when no row-state source is wired", func() {
		h := newHarness(item("Live", func(i *ops.TaskListItem) {
			i.ClaudeSessionID = "11111111-1111-1111-1111-111111111111"
		}))
		h.rowStates = nil
		h.build()
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].SessionState).To(BeNil())
	})

	It("still derives activity_date from the injected transcript probe", func() {
		h := newHarness(item("Probed", func(i *ops.TaskListItem) {
			i.ClaudeSessionID = "22222222-2222-2222-2222-222222222222"
		}))
		// No transcript exists on disk anywhere; only the probe supplies one.
		h.sessions = &fakeProbe{mtime: libtime.DateTime(baseTime).UTC().Ptr()}
		h.build()
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].ActivityDate).NotTo(BeNil())
	})

	It("uses a newer transcript mtime from the injected probe for activity_date", func() {
		h := newHarness(item("Probed", func(i *ops.TaskListItem) {
			i.ClaudeSessionID = "22222222-2222-2222-2222-222222222222"
			i.ModifiedDate = "2026-10-04T11:00:00Z"
		}))
		newer := libtime.DateTime(baseTime.Add(time.Hour))
		h.sessions = &fakeProbe{mtime: &newer}
		h.build()
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].ActivityDate).To(HaveValue(Equal("2026-10-04T13:00:00Z")))
	})

	It("reads a missing transcript from the injected probe, not the filesystem", func() {
		h := newHarness(item("Probed", func(i *ops.TaskListItem) {
			i.ClaudeSessionID = "22222222-2222-2222-2222-222222222222"
		}))
		h.sessions = &fakeProbe{mtime: nil}
		h.build()
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses[0].ActivityDate).To(BeNil())
	})

	It("filters to live sessions only", func() {
		h := newHarness(
			item("Live", func(i *ops.TaskListItem) {
				i.ClaudeSessionID = "11111111-1111-1111-1111-111111111111"
			}),
			item("Human"),
		)
		h.rowStateSource.setResponse("task", "Live", wrapperapi.RowState{State: "live"})
		h.build()
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{
			UpcomingHours: 8, SessionLive: true,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].ID).To(Equal("Live"))
	})

	It("builds the Obsidian URL with percent-encoded folder and file", func() {
		h := newHarness(item("Task With Space"))
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses[0].ObsidianURL).To(Equal(
			"obsidian://open?vault=Personal&file=24%20Tasks/Task%20With%20Space.md",
		))
	})

	It("builds the Obsidian URL from the archived path for an archived row", func() {
		h := newHarness(item("Archived"))
		h.source = vaultapi.NewSourceFromData(
			[]vaultapi.Task{{
				Title: "Archived", Status: "in_progress", Vault: "Personal",
				Path: "24 Tasks/archive/2026/12/01/Archived.md",
			}},
			nil, nil, nil,
		)
		h.build()
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].ObsidianURL).To(Equal(
			"obsidian://open?vault=Personal&file=24%20Tasks/archive/2026/12/01/Archived.md",
		))
	})

	It("keeps the live tasks-folder URL for a live row", func() {
		h := newHarness(item("Live"))
		h.source = vaultapi.NewSourceFromData(
			[]vaultapi.Task{{
				Title: "Live", Status: "next", Vault: "Personal", Path: "24 Tasks/Live.md",
			}},
			nil, nil, nil,
		)
		h.build()
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].ObsidianURL).To(Equal(
			"obsidian://open?vault=Personal&file=24%20Tasks/Live.md",
		))
	})

	It("keeps each same-title row bound to its own page path", func() {
		h := newHarness()
		h.source = vaultapi.NewSourceFromData(
			[]vaultapi.Task{
				{
					Title: "Dup", Status: "next", Vault: "Personal",
					Path: "24 Tasks/Dup.md",
				},
				{
					Title: "Dup", Status: "in_progress", Vault: "Personal",
					Path: "24 Tasks/archive/2026/12/01/Dup.md",
				},
			},
			nil, nil, nil,
		)
		h.useRealOps()
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(2))
		Expect(responses[0].ObsidianURL).To(Equal(
			"obsidian://open?vault=Personal&file=24%20Tasks/Dup.md",
		))
		Expect(responses[1].ObsidianURL).To(Equal(
			"obsidian://open?vault=Personal&file=24%20Tasks/archive/2026/12/01/Dup.md",
		))
	})

	It("emits null for an absent priority and a number otherwise", func() {
		h := newHarness(
			item("NoPriority"),
			item("Priority", func(i *ops.TaskListItem) { i.Priority = 2 }),
		)
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses[0].Priority).To(BeNil())
		Expect(responses[1].Priority).To(Equal(2))
	})

	It("skips an unknown vault instead of failing", func() {
		h := newHarness(item("Task"))
		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{
			Vaults: []string{"Nope"}, UpcomingHours: 8,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(BeEmpty())
	})

	It("propagates a list failure", func() {
		h := newHarness()
		h.list.err = errors.New("boom")
		h.build()
		_, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).To(HaveOccurred())
	})
})

var _ = Describe("ListTasks snapshot", func() {
	It("DB1: serves a warm read without a second vault list walk", func() {
		h := newHarness(item("Task"))

		first, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(first).To(HaveLen(1))
		// The first request pays for exactly one build, and that build is the
		// only vault-cli list walk.
		Expect(h.counter.get()).To(Equal(1))

		second, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(second).To(Equal(first))
		// The warm read adds no list walk.
		Expect(h.counter.get()).To(Equal(1))
	})

	It("DB7: sees a write through the next read once the revision moves", func() {
		h := newHarness(item("Before"))
		first, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(first).To(HaveLen(1))
		Expect(first[0].ID).To(Equal("Before"))
		Expect(h.counter.get()).To(Equal(1))

		// The write path marks the page index dirty before publishing its frame;
		// the mark advances the revision the store rebuilds on, and the rebuild's
		// list walk resolves the mark before reading. A warm read serves the held
		// rows and rebuilds behind the caller, so the write shows on a read that
		// follows the rebuild rather than on the one that started it.
		h.list.items["24 Tasks"] = []ops.TaskListItem{item("After")}
		h.index.bump()

		Eventually(func() string {
			responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
			Expect(err).NotTo(HaveOccurred())
			if len(responses) != 1 {
				return ""
			}
			return responses[0].ID
		}).Should(Equal("After"))
		Expect(h.counter.get()).To(Equal(2))
	})

	It("AC7: rebuilds after a watcher publication and not otherwise", func() {
		h := newHarness(item("Task"))
		_, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(h.counter.get()).To(Equal(1))

		// A read that moves nothing serves the published rows unchanged.
		_, err = h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(h.counter.get()).To(Equal(1))

		// A watcher's RefreshFile publishes a page snapshot, which moves the
		// revision; the next read rebuilds, behind the caller.
		h.index.bump()
		_, err = h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Eventually(h.counter.get).Should(Equal(2))
	})

	It("re-lists the vault when the page revision moves", func() {
		h := newHarness(item("Either"))

		_, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(h.counter.get()).To(Equal(1))

		// Page move: a full rebuild, which does re-list. The read is part of the
		// poll: one that lands while the earlier refresh is still in flight is
		// served the held rows and starts nothing, so the poll repeats until a
		// read starts the full build.
		h.index.bump()
		Eventually(func() int {
			_, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
			Expect(err).NotTo(HaveOccurred())
			return h.counter.get()
		}).Should(Equal(2))
	})
})

type boardTask struct {
	blocked  bool
	blockers []string
}

var _ = Describe("ListGoals", func() {
	It("filters by status and assignee", func() {
		h := newHarness()
		h.list.items["23 Goals"] = []ops.TaskListItem{
			{Name: "GoalOne", Status: "in_progress", Assignee: "alice", Phase: "planning"},
			{Name: "GoalTwo", Status: "completed"},
		}
		responses, err := h.board.ListGoals(context.Background(), board.GoalQuery{
			Statuses: []string{"in_progress"}, Assignees: []string{"alice"}, UpcomingHours: 8,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].ID).To(Equal("GoalOne"))
		Expect(responses[0].TargetDate).To(BeNil())
		// The goal's phase is served so the board can group goals into phase
		// columns exactly as it groups tasks.
		Expect(responses[0].Phase).NotTo(BeNil())
		Expect(*responses[0].Phase).To(Equal("planning"))
		Expect(responses[0].ObsidianURL).To(Equal(
			"obsidian://open?vault=Personal&file=23%20Goals/GoalOne.md",
		))
	})

	// A goal with no phase carries a null phase, not an invented one: the board
	// renders it in the "—" column rather than guessing a workflow stage.
	It("serves a null phase for a goal that carries none", func() {
		h := newHarness()
		h.list.items["23 Goals"] = []ops.TaskListItem{{Name: "GoalOne", Status: "in_progress"}}
		responses, err := h.board.ListGoals(context.Background(), board.GoalQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].Phase).To(BeNil())
	})

	// An unrecognised goal status reaches the renderer as an empty string.
	// Python serialises it as "", so Go must too: a nil pointer here would
	// render null and diverge. The non-empty entry keeps the empty case from
	// being satisfied by ignoring the field entirely.
	DescribeTable("renders the status as a string, never null",
		func(status, expected string) {
			h := newHarness()
			h.list.items["23 Goals"] = []ops.TaskListItem{
				{Name: "Goal", Status: status},
			}
			responses, err := h.board.ListGoals(context.Background(), board.GoalQuery{UpcomingHours: 8})
			Expect(err).NotTo(HaveOccurred())
			Expect(responses).To(HaveLen(1))
			Expect(responses[0].Status).NotTo(BeNil())
			Expect(*responses[0].Status).To(Equal(expected))
		},
		Entry("unrecognised status renders as an empty string", "", ""),
		Entry("non-empty status passes through unchanged", "in_progress", "in_progress"),
	)

	It("keeps recently completed and undated goals visible and marks far ones deferred", func() {
		h := newHarness()
		h.list.items["23 Goals"] = []ops.TaskListItem{
			{Name: "Done", Status: "completed", CompletedDate: "2026-10-04"},
			{Name: "Undated", Status: "in_progress"},
			{Name: "Past", Status: "in_progress", DeferDate: "2020-01-01"},
			{Name: "Soon", Status: "in_progress", DeferDate: "2026-10-05"},
			{Name: "Far", Status: "in_progress", DeferDate: "2099-01-01"},
		}
		responses, err := h.board.ListGoals(context.Background(), board.GoalQuery{UpcomingHours: 168})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(5))
		upcoming := map[string]bool{}
		deferred := map[string]bool{}
		for _, response := range responses {
			upcoming[response.ID] = response.Upcoming
			deferred[response.ID] = response.Deferred
		}
		Expect(upcoming["Soon"]).To(BeTrue())
		Expect(upcoming["Past"]).To(BeFalse())
		Expect(deferred["Far"]).To(BeTrue())
		Expect(deferred["Soon"]).To(BeFalse())
	})

	// The Done window is the task rule: today's dated completion shows, an older
	// one and an undated one do not. baseTime is 2026-10-04 12:00 UTC.
	It("shows a completed goal only inside the Done window", func() {
		h := newHarness()
		h.list.items["23 Goals"] = []ops.TaskListItem{
			{Name: "Today", Status: "completed", CompletedDate: "2026-10-04"},
			{Name: "LastWeek", Status: "completed", CompletedDate: "2026-09-27"},
			{Name: "Undated", Status: "completed"},
		}
		responses, err := h.board.ListGoals(context.Background(), board.GoalQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		ids := make([]string, 0, len(responses))
		for _, response := range responses {
			ids = append(ids, response.ID)
		}
		Expect(ids).To(ConsistOf("Today"))
	})

	It("shows a completed topic only inside the Done window, carrying its date", func() {
		h := newHarness()
		h.list.items["23 Topics"] = []ops.TaskListItem{
			{Name: "Today", Status: "completed", CompletedDate: "2026-10-04"},
			{Name: "LastWeek", Status: "completed", CompletedDate: "2026-09-27"},
			{Name: "Undated", Status: "completed"},
			{Name: "Open", Status: "in_progress"},
		}
		responses, err := h.board.ListTopics(context.Background(), board.TopicQuery{})
		Expect(err).NotTo(HaveOccurred())
		byID := map[string]api.TopicResponse{}
		for _, response := range responses {
			byID[response.ID] = response
		}
		Expect(byID).To(HaveLen(2))
		Expect(byID).To(HaveKey("Open"))
		Expect(byID).To(HaveKey("Today"))
		Expect(byID["Today"].CompletedDate).NotTo(BeNil())
		Expect(*byID["Today"].CompletedDate).To(Equal("2026-10-04"))
	})

	DescribeTable("applies the defer/upcoming window to goals",
		func(deferDate string, hours int, visible, upcoming, deferred bool) {
			h := newHarness()
			h.list.items["23 Goals"] = []ops.TaskListItem{
				{Name: "Goal", Status: "in_progress", DeferDate: deferDate},
			}
			responses, err := h.board.ListGoals(context.Background(), board.GoalQuery{UpcomingHours: hours})
			Expect(err).NotTo(HaveOccurred())
			if !visible {
				Expect(responses).To(BeEmpty())
				return
			}
			Expect(responses).To(HaveLen(1))
			Expect(responses[0].Upcoming).To(Equal(upcoming))
			if deferred {
				Expect(responses[0].Deferred).To(BeTrue())
			} else {
				Expect(responses[0].Deferred).To(BeFalse())
			}
		},
		Entry("no defer date", "", 8, true, false, false),
		Entry("deferred in the past", "2020-01-01", 8, true, false, false),
		Entry("deferred far future", "2099-01-01", 8, true, false, true),
		Entry("deferred inside the window", "2026-10-05", 168, true, true, false),
		// Obsidian writes a date-time property with no offset; the row must
		// still be placed in the window rather than failing the whole list.
		Entry("Obsidian zone-less datetime inside the window", localNaive(baseTime.Add(2*time.Hour)), 8, true, true, false),
		// An unparseable value is shown as ordinary active work, never a 500.
		Entry("unparseable defer date is shown, not fatal", "not-a-date", 8, true, false, false),
	)

	It("keeps only live goals when SessionLive is set", func() {
		const (
			liveID   = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
			closedID = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
		)
		h := newHarness()
		h.list.items["23 Goals"] = []ops.TaskListItem{
			{Name: "Live", Status: "in_progress", ClaudeSessionID: liveID},
			{Name: "Closed", Status: "in_progress", ClaudeSessionID: closedID},
			{Name: "None", Status: "in_progress"},
		}
		h.rowStateSource.setResponse("goal", "Live", wrapperapi.RowState{State: "live"})
		h.rowStateSource.setResponse("goal", "Closed", wrapperapi.RowState{State: "closing"})
		h.build()

		live, err := h.board.ListGoals(context.Background(), board.GoalQuery{
			UpcomingHours: 8, SessionLive: true,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(live).To(HaveLen(1))
		Expect(live[0].ID).To(Equal("Live"))

		all, err := h.board.ListGoals(context.Background(), board.GoalQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(all).To(HaveLen(3))
	})
})

var _ = Describe("goal session id", func() {
	const (
		sessionID = "11111111-1111-1111-1111-111111111111"
		retiredID = "22222222-2222-2222-2222-222222222222"
	)

	fresh := libtime.DateTime(baseTime)

	goalItem := func(sessionID string) ops.TaskListItem {
		return ops.TaskListItem{
			Name:            "Goal",
			Status:          "in_progress",
			ClaudeSessionID: sessionID,
		}
	}

	listGoal := func(h *harness) api.GoalResponse {
		responses, err := h.board.ListGoals(
			context.Background(), board.GoalQuery{UpcomingHours: 8},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		return responses[0]
	}

	It("serves the session host on task, goal and topic rows, and null when unknown", func() {
		item := func(name, host string) ops.TaskListItem {
			return ops.TaskListItem{
				Name: name, Status: "in_progress", ClaudeSessionID: sessionID, ClaudeSessionHost: host,
			}
		}
		hosts := func(known string) []*string {
			h := newHarness()
			h.list.items["24 Tasks"] = []ops.TaskListItem{item("Task", known)}
			h.list.items["23 Goals"] = []ops.TaskListItem{item("Goal", known)}
			h.list.items["23 Topics"] = []ops.TaskListItem{item("Topic", known)}
			h.build()
			tasks, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
			Expect(err).NotTo(HaveOccurred())
			Expect(tasks).To(HaveLen(1))
			topics, err := h.board.ListTopics(context.Background(), board.TopicQuery{})
			Expect(err).NotTo(HaveOccurred())
			Expect(topics).To(HaveLen(1))
			return []*string{
				tasks[0].ClaudeSessionHost,
				listGoal(h).ClaudeSessionHost,
				topics[0].ClaudeSessionHost,
			}
		}
		Expect(hosts("k8s/nukedev")).To(HaveEach(HaveValue(Equal("k8s/nukedev"))))
		Expect(hosts("")).To(HaveEach(BeNil()))
	})

	DescribeTable("renders the wrapper's state verbatim for the goal row",
		func(state string) {
			h := newHarness()
			h.list.items["23 Goals"] = []ops.TaskListItem{goalItem(sessionID)}
			h.rowStateSource.setResponse("goal", "Goal", wrapperapi.RowState{
				State:       state,
				SessionType: "headless",
				Pane:        "9",
			})
			h.build()

			response := listGoal(h)
			Expect(response.SessionState).To(HaveValue(Equal(state)))
			Expect(response.SessionType).To(HaveValue(Equal("headless")))
			Expect(response.JumpPane).To(HaveValue(Equal("9")))
			calls := h.rowStateSource.callsCopy()
			Expect(calls).To(HaveLen(1))
			Expect(calls[0]).To(Equal([]wrapperapi.RowStateQuery{{
				Vault: vault.VaultName, Kind: "goal", Name: "Goal",
			}}))
		},
		Entry("no session", "no session"),
		Entry("starting", "starting"),
		Entry("live", "live"),
		Entry("closing", "closing"),
		Entry("unknown", "unknown"),
	)

	It("leaves a goal with no session id unobserved and its session fields null", func() {
		h := newHarness()
		h.list.items["23 Goals"] = []ops.TaskListItem{goalItem("")}
		h.build()

		response := listGoal(h)
		Expect(response.SessionState).To(BeNil())
		Expect(response.SessionStateStale).To(BeNil())
		Expect(h.rowStateSource.callCount()).To(Equal(0))
		encoded, err := json.Marshal(response)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(encoded)).To(ContainSubstring(`"session_state":null`))
	})

	It("ignores the retired manager_session_id", func() {
		h := newHarness()
		h.list.items["23 Goals"] = []ops.TaskListItem{{
			Name:   "Goal",
			Status: "in_progress",
		}}
		h.build()

		response := listGoal(h)
		Expect(response.SessionState).To(BeNil())
		Expect(h.rowStateSource.callCount()).To(Equal(0))
	})

	It("observes a malformed id and renders the wrapper's answer", func() {
		const malformed = "not-a-uuid"
		h := newHarness()
		h.list.items["23 Goals"] = []ops.TaskListItem{goalItem(malformed)}
		h.rowStateSource.setResponse("goal", "Goal", wrapperapi.RowState{State: "live"})
		h.sessions = &fakeProbe{
			mtimes: map[string]*libtime.DateTime{malformed: &fresh},
		}
		h.build()

		response := listGoal(h)
		Expect(response.SessionState).To(HaveValue(Equal("live")))
		Expect(response.Location).To(BeNil())
		Expect(h.rowStateSource.callCount()).To(Equal(1))
	})

	It("leaves session fields null when the wrapper refresh fails cold", func() {
		h := newHarness()
		h.list.items["23 Goals"] = []ops.TaskListItem{goalItem(sessionID)}
		h.rowStateSource.setErr(errors.New("wrapper down"))
		h.build()

		response := listGoal(h)
		Expect(response.SessionState).To(BeNil())
		Expect(response.SessionType).To(BeNil())
		Expect(response.JumpPane).To(BeNil())
	})

	It("leaves location null even when the wrapper reports live", func() {
		h := newHarness()
		h.list.items["23 Goals"] = []ops.TaskListItem{goalItem(sessionID)}
		h.rowStateSource.setResponse("goal", "Goal", wrapperapi.RowState{State: "live"})
		h.build()

		response := listGoal(h)
		Expect(response.SessionState).To(HaveValue(Equal("live")))
		Expect(response.Location).To(BeNil())
	})

	It("derives activity_date from the page's own id, never from a retired one", func() {
		h := newHarness()
		h.list.items["23 Goals"] = []ops.TaskListItem{{
			Name:            "Goal",
			Status:          "in_progress",
			ClaudeSessionID: sessionID,
			ModifiedDate:    "2026-10-04T11:00:00Z",
		}}
		h.rowStateSource.setResponse("goal", "Goal", wrapperapi.RowState{State: "live"})
		h.sessions = &fakeProbe{
			mtimes: map[string]*libtime.DateTime{sessionID: &fresh},
		}
		h.build()

		response := listGoal(h)
		Expect(response.SessionState).To(HaveValue(Equal("live")))
		Expect(response.ClaudeSessionID).NotTo(BeNil())
		Expect(*response.ClaudeSessionID).To(Equal(sessionID))
		Expect(response.ActivityDate).NotTo(BeNil())
		Expect(*response.ActivityDate).To(Equal("2026-10-04T12:00:00Z"))
	})

	It("probes a shared goal session once, not once per row", func() {
		const sharedID = "77777777-7777-7777-7777-777777777777"
		freshLater := libtime.DateTime(baseTime.Add(time.Hour))
		h := newHarness()
		h.list.items["23 Goals"] = []ops.TaskListItem{
			{Name: "One", Status: "in_progress", ClaudeSessionID: sharedID},
			{Name: "Two", Status: "in_progress", ClaudeSessionID: sharedID},
		}
		h.rowStateSource.defaultState = "live"
		h.sessions = &fakeProbe{mtimes: map[string]*libtime.DateTime{sharedID: &freshLater}}
		h.build()

		responses, err := h.board.ListGoals(context.Background(), board.GoalQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(2))
		Expect(h.sessions.transcriptCalls.get()).To(Equal(1))
		// Both goal rows are observed and fetched in one batch.
		Expect(h.rowStateSource.callCount()).To(Equal(1))
	})

	It("does not probe a completed goal and renders its cached answer", func() {
		const doneID = "88888888-8888-8888-8888-888888888888"
		freshLater := libtime.DateTime(baseTime.Add(time.Hour))
		h := newHarness()
		h.list.items["23 Goals"] = []ops.TaskListItem{
			{
				Name: "Done", Status: "completed", CompletedDate: "2026-10-04",
				ClaudeSessionID: doneID,
			},
		}
		h.sessions = &fakeProbe{mtimes: map[string]*libtime.DateTime{doneID: &freshLater}}
		h.build()

		responses, err := h.board.ListGoals(context.Background(), board.GoalQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].SessionState).To(HaveValue(Equal("no session")))
		Expect(h.sessions.transcriptCalls.get()).To(Equal(0))
		Expect(h.rowStateSource.callCount()).To(Equal(1))
	})
})

var _ = Describe("goal flag mapping", func() {
	It("carries the flag from the goal row onto the response", func() {
		h := newHarness()
		h.list.items["23 Goals"] = []ops.TaskListItem{
			{Name: "FlaggedGoal", Status: "in_progress", Flag: true},
			{Name: "PlainGoal", Status: "in_progress"},
		}
		responses, err := h.board.ListGoals(
			context.Background(), board.GoalQuery{UpcomingHours: 8},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(2))
		byID := map[string]bool{}
		for _, response := range responses {
			byID[response.ID] = response.Flag
		}
		Expect(byID).To(Equal(map[string]bool{"FlaggedGoal": true, "PlainGoal": false}))
	})
})

var _ = Describe("ListTopics", func() {
	It("lists topics from the configured folder", func() {
		h := newHarness()
		h.list.items["23 Topics"] = []ops.TaskListItem{
			{Name: "TopicOne", Status: "in_progress", Phase: "execution"},
		}
		responses, err := h.board.ListTopics(context.Background(), board.TopicQuery{})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].ObsidianURL).To(Equal(
			"obsidian://open?vault=Personal&file=23%20Topics/TopicOne.md",
		))
		// The topic's phase is served for the same reason the goal's is: the
		// Topics view groups by phase, exactly as the Tasks view does.
		Expect(responses[0].Phase).NotTo(BeNil())
		Expect(*responses[0].Phase).To(Equal("execution"))
	})

	DescribeTable("applies the defer/upcoming window to topics",
		func(deferDate string, hours int, visible, upcoming, deferred bool) {
			h := newHarness()
			h.list.items["23 Topics"] = []ops.TaskListItem{
				{Name: "Topic", Status: "in_progress", DeferDate: deferDate},
			}
			responses, err := h.board.ListTopics(context.Background(), board.TopicQuery{UpcomingHours: hours})
			Expect(err).NotTo(HaveOccurred())
			if !visible {
				Expect(responses).To(BeEmpty())
				return
			}
			Expect(responses).To(HaveLen(1))
			Expect(responses[0].Upcoming).To(Equal(upcoming))
			if deferred {
				Expect(responses[0].Deferred).To(BeTrue())
			} else {
				Expect(responses[0].Deferred).To(BeFalse())
			}
			if deferDate == "" {
				Expect(responses[0].DeferDate).To(BeNil())
			} else {
				Expect(responses[0].DeferDate).NotTo(BeNil())
				Expect(*responses[0].DeferDate).To(Equal(deferDate))
			}
		},
		Entry("no defer date", "", 8, true, false, false),
		Entry("deferred in the past", "2020-01-01", 8, true, false, false),
		Entry("deferred far future", "2099-01-01", 8, true, false, true),
		Entry("deferred inside the window", "2026-10-05", 168, true, true, false),
		// Obsidian writes a date-time property with no offset; the row must
		// still be placed in the window rather than failing the whole list.
		Entry("Obsidian zone-less datetime inside the window", localNaive(baseTime.Add(2*time.Hour)), 8, true, true, false),
		// An unparseable value is shown as ordinary active work, never a 500.
		Entry("unparseable defer date is shown, not fatal", "not-a-date", 8, true, false, false),
	)

	It("carries the flag from the topic row onto the response", func() {
		// The write path sets the frontmatter field; this is the read half that
		// makes the card's flag control show it. Without it the two halves can
		// drift and every topic would render unflagged.
		h := newHarness()
		h.list.items["23 Topics"] = []ops.TaskListItem{
			{Name: "Flagged", Status: "in_progress", Flag: true},
			{Name: "Plain", Status: "in_progress"},
		}
		responses, err := h.board.ListTopics(context.Background(), board.TopicQuery{})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(2))
		byID := map[string]bool{}
		for _, response := range responses {
			byID[response.ID] = response.Flag
		}
		Expect(byID).To(Equal(map[string]bool{"Flagged": true, "Plain": false}))
	})

	It("renders the wrapper's state for a topic row and passes kind topic", func() {
		const managerID = "33333333-3333-3333-3333-333333333333"
		h := newHarness()
		h.list.items["23 Topics"] = []ops.TaskListItem{
			{Name: "Armed", Status: "in_progress", ClaudeSessionID: managerID},
		}
		h.rowStateSource.setResponse("topic", "Armed", wrapperapi.RowState{
			State:       "live",
			SessionType: "interactive",
			Pane:        "3",
		})
		h.build()

		responses, err := h.board.ListTopics(context.Background(), board.TopicQuery{})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].SessionState).To(HaveValue(Equal("live")))
		Expect(responses[0].SessionType).To(HaveValue(Equal("interactive")))
		Expect(responses[0].JumpPane).To(HaveValue(Equal("3")))
		calls := h.rowStateSource.callsCopy()
		Expect(calls).To(HaveLen(1))
		Expect(calls[0]).To(Equal([]wrapperapi.RowStateQuery{{
			Vault: vault.VaultName, Kind: "topic", Name: "Armed",
		}}))
	})

	It("renders the wrapper's closing state for a topic", func() {
		const managerID = "44444444-4444-4444-4444-444444444444"
		h := newHarness()
		h.list.items["23 Topics"] = []ops.TaskListItem{
			{Name: "Armed", Status: "in_progress", ClaudeSessionID: managerID},
		}
		h.rowStateSource.setResponse("topic", "Armed", wrapperapi.RowState{State: "closing"})
		h.build()

		responses, err := h.board.ListTopics(context.Background(), board.TopicQuery{})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].SessionState).To(HaveValue(Equal("closing")))
	})

	It("probes a shared topic session once, not once per row", func() {
		const managerID = "99999999-9999-9999-9999-999999999999"
		fresh := libtime.DateTime(baseTime.Add(time.Hour))
		h := newHarness()
		h.list.items["23 Topics"] = []ops.TaskListItem{
			{Name: "One", Status: "in_progress", ClaudeSessionID: managerID},
			{Name: "Two", Status: "in_progress", ClaudeSessionID: managerID},
		}
		h.rowStateSource.defaultState = "live"
		h.sessions = &fakeProbe{mtimes: map[string]*libtime.DateTime{managerID: &fresh}}
		h.build()

		responses, err := h.board.ListTopics(context.Background(), board.TopicQuery{})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(2))
		// The per-vault memo collapses both rows and both fields to one lookup.
		Expect(h.sessions.transcriptCalls.get()).To(Equal(1))
	})

	It("does not probe a completed topic", func() {
		const managerID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
		fresh := libtime.DateTime(baseTime.Add(time.Hour))
		h := newHarness()
		h.list.items["23 Topics"] = []ops.TaskListItem{
			{
				Name: "Done", Status: "completed", CompletedDate: "2026-10-04",
				ClaudeSessionID: managerID,
			},
		}
		h.sessions = &fakeProbe{mtimes: map[string]*libtime.DateTime{managerID: &fresh}}
		h.build()

		responses, err := h.board.ListTopics(context.Background(), board.TopicQuery{})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(h.sessions.transcriptCalls.get()).To(Equal(0))
	})

	It("leaves a topic with no session id unobserved and its session fields null", func() {
		h := newHarness()
		h.list.items["23 Topics"] = []ops.TaskListItem{
			{Name: "Plain", Status: "in_progress"},
		}
		responses, err := h.board.ListTopics(context.Background(), board.TopicQuery{})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].SessionState).To(BeNil())
		Expect(responses[0].SessionStateStale).To(BeNil())
		Expect(h.rowStateSource.callCount()).To(Equal(0))

		encoded, err := json.Marshal(responses)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(encoded)).To(ContainSubstring(`"session_state":null`))
	})

	It("ignores the retired manager_session_id on a topic", func() {
		const retiredID = "66666666-6666-6666-6666-666666666666"
		h := newHarness()
		h.list.items["23 Topics"] = []ops.TaskListItem{
			{Name: "Retired", Status: "in_progress"},
		}
		h.build()

		responses, err := h.board.ListTopics(context.Background(), board.TopicQuery{})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].SessionState).To(BeNil())
		Expect(h.rowStateSource.callCount()).To(Equal(0))
	})

	It("leaves topic session fields null when the wrapper refresh fails cold", func() {
		const managerID = "55555555-5555-5555-5555-555555555555"
		h := newHarness()
		h.list.items["23 Topics"] = []ops.TaskListItem{
			{Name: "Armed", Status: "in_progress", ClaudeSessionID: managerID},
		}
		h.rowStateSource.setErr(errors.New("wrapper down"))
		h.build()

		responses, err := h.board.ListTopics(context.Background(), board.TopicQuery{})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].SessionState).To(BeNil())
	})

	It("serves the topic payload field set", func() {
		h := newHarness()
		h.list.items["23 Topics"] = []ops.TaskListItem{
			{Name: "TopicOne", Status: "in_progress", Phase: "execution"},
		}
		responses, err := h.board.ListTopics(context.Background(), board.TopicQuery{})
		Expect(err).NotTo(HaveOccurred())

		encoded, err := json.Marshal(responses)
		Expect(err).NotTo(HaveOccurred())
		var rows []map[string]json.RawMessage
		Expect(json.Unmarshal(encoded, &rows)).To(Succeed())
		Expect(rows).NotTo(BeEmpty())

		fields := make([]string, 0, len(rows[0]))
		for field := range rows[0] {
			fields = append(fields, field)
		}
		sort.Strings(fields)
		Expect(fields).To(Equal([]string{
			"activity_date",
			"assignee",
			"blocked",
			"blockers",
			"claude_session_host",
			"claude_session_id",
			"claude_session_started",
			"completed_date",
			"defer_at",
			"defer_date",
			"deferred",
			"detachable",
			"flag",
			"flag_set_by",
			"flagged_state",
			"hold_reason",
			"id",
			"jira",
			"jump_pane",
			"location",
			"mode",
			"obsidian_url",
			"phase",
			"priority",
			"running",
			"running_set",
			"session_reason",
			"session_state",
			"session_state_stale",
			"session_type",
			"status",
			"title",
			"upcoming",
			"vault",
		}))
	})

	It("round-trips assignee, priority and the open blockers", func() {
		h := newHarness()
		h.setStatuses(map[string]string{"OpenTask": "in_progress"})
		h.list.items["23 Topics"] = []ops.TaskListItem{{
			Name:      "TopicOne",
			Status:    "in_progress",
			Assignee:  "alice",
			Priority:  2,
			BlockedBy: []string{"[[OpenTask]]"},
		}}

		responses, err := h.board.ListTopics(context.Background(), board.TopicQuery{})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))

		response := responses[0]
		Expect(response.Assignee).NotTo(BeNil())
		Expect(*response.Assignee).To(Equal("alice"))
		Expect(response.Priority).To(Equal(2))
		Expect(response.Blockers).To(Equal([]string{"OpenTask"}))
		Expect(response.Blocked).To(BeTrue())
	})

	It("excludes a completed blocker and reports only the open ones", func() {
		h := newHarness()
		h.setStatuses(map[string]string{
			"Done": "completed", "First": "in_progress", "Second": "todo",
		})
		h.list.items["23 Topics"] = []ops.TaskListItem{{
			Name:      "TopicOne",
			Status:    "in_progress",
			BlockedBy: []string{"[[First]]", "[[Second]]", "[[Done]]"},
		}}

		responses, err := h.board.ListTopics(context.Background(), board.TopicQuery{})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].Blockers).To(Equal([]string{"First", "Second"}))
		Expect(responses[0].Blocked).To(BeTrue())
	})

	It("serves an empty blockers list when every blocker is completed", func() {
		h := newHarness()
		h.setStatuses(map[string]string{"Done": "completed"})
		h.list.items["23 Topics"] = []ops.TaskListItem{{
			Name:      "TopicOne",
			Status:    "in_progress",
			BlockedBy: []string{"[[Done]]"},
		}}

		responses, err := h.board.ListTopics(context.Background(), board.TopicQuery{})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].Blockers).NotTo(BeNil())
		Expect(responses[0].Blockers).To(BeEmpty())
		Expect(responses[0].Blocked).To(BeFalse())
	})

	It("serves null for an unset assignee and priority with the keys present", func() {
		h := newHarness()
		h.list.items["23 Topics"] = []ops.TaskListItem{{
			Name:   "TopicOne",
			Status: "in_progress",
		}}

		responses, err := h.board.ListTopics(context.Background(), board.TopicQuery{})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].Assignee).To(BeNil())
		Expect(responses[0].Priority).To(BeNil())

		encoded, err := json.Marshal(responses)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(encoded)).To(ContainSubstring(`"assignee":null`))
		Expect(string(encoded)).To(ContainSubstring(`"priority":null`))
	})

	It("derives activity_date from the transcript when it is newer than the page", func() {
		const topicSessionID = "77777777-7777-7777-7777-777777777777"
		fresh := libtime.DateTime(baseTime.Add(time.Hour))
		h := newHarness()
		h.list.items["23 Topics"] = []ops.TaskListItem{{
			Name:            "TopicOne",
			Status:          "in_progress",
			ClaudeSessionID: topicSessionID,
			ModifiedDate:    "2026-10-04T11:00:00Z",
		}}
		h.sessions = &fakeProbe{
			mtimes: map[string]*libtime.DateTime{topicSessionID: &fresh},
		}
		h.build()

		responses, err := h.board.ListTopics(context.Background(), board.TopicQuery{})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].ActivityDate).NotTo(BeNil())
		Expect(*responses[0].ActivityDate).To(Equal("2026-10-04T13:00:00Z"))
	})

	It("derives activity_date from the page mtime when it has no session", func() {
		h := newHarness()
		h.list.items["23 Topics"] = []ops.TaskListItem{{
			Name:         "TopicOne",
			Status:       "in_progress",
			ModifiedDate: "2026-10-04T11:00:00Z",
		}}

		responses, err := h.board.ListTopics(context.Background(), board.TopicQuery{})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].ActivityDate).NotTo(BeNil())
		Expect(*responses[0].ActivityDate).To(Equal("2026-10-04T11:00:00Z"))
	})

	It("contributes nothing for a vault without a topics folder", func() {
		h := newHarness()
		noTopics := vault
		noTopics.TopicsFolder = ""
		service := board.New(board.Deps{
			Vaults:          fakeVaults{vaults: []board.Vault{noTopics}},
			Ops:             fakeOps{list: *h.list, show: *h.show},
			Launch:          h.launch,
			Clock:           libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime { return libtime.DateTime(baseTime) }),
			TranscriptProbe: h.sessions.TranscriptMtime,
			Index:           h.index,
		})
		responses, err := service.ListTopics(context.Background(), board.TopicQuery{})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(BeEmpty())
	})

	It("keeps only live topics when SessionLive is set", func() {
		const (
			liveID  = "cccccccc-cccc-cccc-cccc-cccccccccccc"
			quietID = "dddddddd-dddd-dddd-dddd-dddddddddddd"
		)
		stale := libtime.DateTime(baseTime.Add(-time.Hour))
		h := newHarness()
		h.list.items["23 Topics"] = []ops.TaskListItem{
			{Name: "Live", Status: "in_progress", ClaudeSessionID: liveID},
			{Name: "Quiet", Status: "in_progress", ClaudeSessionID: quietID},
			{Name: "None", Status: "in_progress"},
		}
		h.rowStateSource.setResponse("topic", "Live", wrapperapi.RowState{State: "live"})
		h.rowStateSource.setResponse("topic", "Quiet", wrapperapi.RowState{State: "closing"})
		h.sessions = &fakeProbe{
			mtimes: map[string]*libtime.DateTime{quietID: &stale},
		}
		h.build()

		live, err := h.board.ListTopics(context.Background(), board.TopicQuery{
			SessionLive: true,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(live).To(HaveLen(1))
		Expect(live[0].ID).To(Equal("Live"))

		all, err := h.board.ListTopics(context.Background(), board.TopicQuery{})
		Expect(err).NotTo(HaveOccurred())
		Expect(all).To(HaveLen(3))
	})
})

// topicAPIServer serves the four vault-api endpoints ShowTopic reads, so the
// spec exercises the real client rather than a fake: the page body, the topic
// row's status, and the goal/task name sets.
func topicAPIServer(content, status string) *httptest.Server {
	mux := http.NewServeMux()
	writeJSON := func(w http.ResponseWriter, body any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body)
	}
	mux.HandleFunc("GET /api/v1/pages/23 Topics/TopicOne.md", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"vault": "personal", "path": "23 Topics/TopicOne.md", "name": "TopicOne",
			"content": content, "links": map[string]string{}, "embeds": map[string]string{},
		})
	})
	mux.HandleFunc("GET /api/v1/topics", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"items": []map[string]any{
			{"id": "TopicOne", "title": "TopicOne", "status": status, "vault": "personal"},
		}})
	})
	mux.HandleFunc("GET /api/v1/goals", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"items": []map[string]any{
			{"id": "GoalOne", "title": "GoalOne", "status": "in_progress", "vault": "personal"},
		}})
	})
	mux.HandleFunc("GET /api/v1/tasks", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"items": []map[string]any{
			{"id": "TaskOne", "title": "TaskOne", "status": "todo", "vault": "personal"},
		}})
	})
	return httptest.NewServer(mux)
}

// useTopicAPI points the board at a real vault-api client backed by srv and
// loads the source from it, so ShowTopic reads the page and the name sets the
// same way it does in production.
func useTopicAPI(h *harness, srv *httptest.Server) {
	h.source = vaultapi.NewSource(
		vaultapi.New(vaultapi.Config{BaseURL: srv.URL}),
		libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime { return libtime.DateTime(baseTime) }),
	)
	h.build()
	Expect(h.source.Refresh(context.Background())).To(Succeed())
}

var _ = Describe("ShowTopic", func() {
	It("classifies the ## Goals entries against goals and tasks", func() {
		srv := topicAPIServer(
			"# T\n\n## Goals\n- [[GoalOne]]\n- [[TaskOne]]\n- [[Missing]]\n\n## Notes\n- [[Ignored]]\n",
			"in_progress",
		)
		defer srv.Close()
		h := newHarness()
		useTopicAPI(h, srv)

		response, err := h.board.ShowTopic(context.Background(), "personal", "TopicOne")
		Expect(err).NotTo(HaveOccurred())
		Expect(response.Goals).To(Equal([]string{"GoalOne"}))
		Expect(response.Tasks).To(Equal([]string{"TaskOne"}))
		Expect(response.Unresolved).To(Equal([]string{"Missing"}))
		Expect(response.Status).To(Equal("in_progress"))
	})

	It("defaults the status to unknown", func() {
		srv := topicAPIServer("", "")
		defer srv.Close()
		h := newHarness()
		useTopicAPI(h, srv)

		response, err := h.board.ShowTopic(context.Background(), "personal", "TopicOne")
		Expect(err).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal("unknown"))
	})

	It("rejects an unknown vault", func() {
		h := newHarness()
		_, err := h.board.ShowTopic(context.Background(), "Nope", "TopicOne")
		Expect(err).To(HaveOccurred())
		var unknown board.UnknownVaultError
		Expect(errors.As(err, &unknown)).To(BeTrue())
		Expect(unknown.Error()).To(Equal("Unknown vault: Nope"))
	})
})

var _ = Describe("date-time rendering", func() {
	// dateTimeString is reached from three call sites: TaskResponse.ModifiedDate
	// and TaskResponse.ActivityDate in tasks.go, and GoalResponse.ActivityDate in
	// goals.go. The table below exercises all three through the public entry
	// points, never by exporting or re-implementing the helper.
	DescribeTable("renders with Python's microsecond precision",
		func(modifiedDate, expected string) {
			h := newHarness(item("Task", func(i *ops.TaskListItem) { i.ModifiedDate = modifiedDate }))
			responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
			Expect(err).NotTo(HaveOccurred())
			Expect(responses).To(HaveLen(1))
			Expect(responses[0].ModifiedDate).NotTo(BeNil())
			Expect(*responses[0].ModifiedDate).To(Equal(expected))
			Expect(responses[0].ActivityDate).NotTo(BeNil())
			Expect(*responses[0].ActivityDate).To(Equal(expected))
		},
		Entry("whole second", "2026-10-04T12:00:00Z", "2026-10-04T12:00:00Z"),
		Entry("500 nanoseconds has a zero microsecond component",
			"2026-10-04T12:00:00.000000500Z", "2026-10-04T12:00:00Z"),
		Entry("three fractional digits", "2026-10-04T12:00:00.123Z",
			"2026-10-04T12:00:00.123000Z"),
		Entry("eight fractional digits", "2026-10-04T12:00:00.12345678Z",
			"2026-10-04T12:00:00.123456Z"),
		Entry("nine fractional digits", "2026-10-04T12:00:00.123456789Z",
			"2026-10-04T12:00:00.123456Z"),
	)

	It("renders a goal's ActivityDate the same way", func() {
		h := newHarness()
		h.list.items["23 Goals"] = []ops.TaskListItem{
			{Name: "Goal", Status: "in_progress", ModifiedDate: "2026-10-04T12:00:00.123456789Z"},
		}
		responses, err := h.board.ListGoals(context.Background(), board.GoalQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].ActivityDate).NotTo(BeNil())
		Expect(*responses[0].ActivityDate).To(Equal("2026-10-04T12:00:00.123456Z"))
	})
})

var _ = Describe("ListAssignees", func() {
	// assigneesServer serves GET /api/v1/assignees with the given body.
	assigneesServer := func(body string) *httptest.Server {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			Expect(r.URL.Path).To(Equal("/api/v1/assignees"))
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		}))
		DeferCleanup(server.Close)
		return server
	}

	It("sorts the endpoint's names case-insensitively and flags unassigned work", func() {
		h := newHarness()
		h.useAssigneesAPI(assigneesServer(
			`{"named":["bob","Alice"],"has_unassigned":true}`,
		))
		response, err := h.board.ListAssignees(context.Background(), nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(response.Named).To(Equal([]string{"Alice", "bob"}))
		Expect(response.HasUnassigned).To(BeTrue())
	})

	It("includes a name only the endpoint returns, not the snapshot", func() {
		// No snapshot row carries api-only, so a snapshot walk would miss it.
		h := newHarness(item("A", func(i *ops.TaskListItem) { i.Assignee = "snapshot-only" }))
		h.useAssigneesAPI(assigneesServer(
			`{"named":["api-only"],"has_unassigned":false}`,
		))
		response, err := h.board.ListAssignees(context.Background(), nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(response.Named).To(Equal([]string{"api-only"}))
		Expect(response.HasUnassigned).To(BeFalse())
	})

	It("includes names present only on completed and aborted rows", func() {
		// The filtered poll no longer holds completed/aborted rows; the endpoint's
		// index does.
		h := newHarness()
		h.useAssigneesAPI(assigneesServer(
			`{"named":["completed-person","aborted-person"],"has_unassigned":false}`,
		))
		response, err := h.board.ListAssignees(context.Background(), nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(response.Named).To(Equal([]string{"aborted-person", "completed-person"}))
	})

	It("sends the selected vault's VaultName, not its display name", func() {
		var gotVaults []string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotVaults = r.URL.Query()["vault"]
			_, _ = w.Write([]byte(`{"named":[],"has_unassigned":false}`))
		}))
		DeferCleanup(server.Close)

		h := newHarness()
		h.useAssigneesAPI(server)
		_, err := h.board.ListAssignees(context.Background(), []string{"personal"})
		Expect(err).NotTo(HaveOccurred())
		// vault.Name is "personal"; vault-api keys on "Personal" (VaultName).
		Expect(gotVaults).To(Equal([]string{"Personal"}))
	})

	It("shows an optimistic assignee write before any poll", func() {
		h := newHarness()
		h.useAssigneesAPI(assigneesServer(
			`{"named":["alice"],"has_unassigned":false}`,
		))
		name := "bob"
		h.source.RecordPending(
			vault.VaultName, vaultapi.KindTask, "A", vaultapi.PendingFields{Assignee: &name},
		)
		response, err := h.board.ListAssignees(context.Background(), nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(response.Named).To(Equal([]string{"alice", "bob"}))
	})

	It("returns nothing when a non-empty filter matches no configured vault", func() {
		called := false
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
			_, _ = w.Write([]byte(`{"named":["everyone"],"has_unassigned":false}`))
		}))
		DeferCleanup(server.Close)

		h := newHarness()
		h.useAssigneesAPI(server)
		response, err := h.board.ListAssignees(context.Background(), []string{"no-such-vault"})
		Expect(err).NotTo(HaveOccurred())
		Expect(response.Named).To(BeEmpty())
		Expect(response.HasUnassigned).To(BeFalse())
		// The endpoint must not be asked at all: an empty vault slice sends no
		// filter, which would return every vault's assignees.
		Expect(called).To(BeFalse())
	})

	It("returns an error when the endpoint answers 5xx", func() {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		DeferCleanup(server.Close)

		h := newHarness()
		h.useAssigneesAPI(server)
		_, err := h.board.ListAssignees(context.Background(), nil)
		Expect(err).To(HaveOccurred())
	})

	It("returns an error when the endpoint rejects the vault filter, without widening", func() {
		calls := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			w.WriteHeader(http.StatusBadRequest)
		}))
		DeferCleanup(server.Close)

		h := newHarness()
		h.useAssigneesAPI(server)
		_, err := h.board.ListAssignees(context.Background(), []string{"personal"})
		Expect(err).To(HaveOccurred())
		// No unfiltered retry: that would widen the dropdown to every vault.
		Expect(calls).To(Equal(1))
	})
})

var _ = Describe("ListTasks open_questions", func() {
	// questions is a real Open Questions section, so the assertions below are
	// made against storage.ParseOpenQuestions rather than against a hand-built
	// slice the test itself typed.
	const questions = `# Task One

## Open Questions

- Which vault?
- Answered already → **personal**

## Notes

- not a question
`

	It("serialises [] for a task with no Open Questions section", func() {
		h := newHarness(item("TaskOne"))
		h.usePages(page("TaskOne", "# Task One\n\n## Notes\n\n- nothing\n"))

		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].OpenQuestions).NotTo(BeNil())
		Expect(responses[0].OpenQuestions).To(BeEmpty())

		encoded, err := json.Marshal(responses[0])
		Expect(err).NotTo(HaveOccurred())
		Expect(string(encoded)).To(ContainSubstring(`"open_questions":[]`))
	})

	It("maps the parsed section items in section order", func() {
		h := newHarness(item("TaskOne"))
		h.usePages(page("TaskOne", questions))

		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		// Marker and Line are dropped, and the answered item is included with
		// its question text — its answer is deliberately not exposed.
		Expect(responses[0].OpenQuestions).To(Equal([]domain.OpenQuestion{
			{Index: 1, Text: "Which vault?"},
			{Index: 2, Text: "Answered already"},
		}))

		encoded, err := json.Marshal(responses[0])
		Expect(err).NotTo(HaveOccurred())
		Expect(string(encoded)).To(ContainSubstring(
			`"open_questions":[{"index":1,"text":"Which vault?"},` +
				`{"index":2,"text":"Answered already"}]`,
		))
	})

})

var _ = Describe("ListTasks jira", func() {
	// The value is carried verbatim, never parsed or normalised on the Go side:
	// in the vaults it is as often a full browse URL as a bare key, and the
	// frontend's extractJiraIssue finds the key in either.
	for _, testCase := range []struct {
		name        string
		frontmatter map[string]any
		expected    string
		present     bool
	}{
		{
			name:        "a bare key",
			frontmatter: map[string]any{"status": "todo", "jira": "BRO-22339"},
			expected:    "BRO-22339",
			present:     true,
		},
		{
			name: "a full browse URL",
			frontmatter: map[string]any{
				"status": "todo",
				"jira":   "https://seibertgroup.atlassian.net/browse/BRO-22339",
			},
			expected: "https://seibertgroup.atlassian.net/browse/BRO-22339",
			present:  true,
		},
		{
			name:        "no jira key",
			frontmatter: map[string]any{"status": "todo"},
		},
	} {
		It("carries "+testCase.name+" from the task page", func() {
			h := newHarness(item("TaskOne"))
			h.usePages(pageWithFrontmatter("TaskOne", testCase.frontmatter, ""))

			responses, err := h.board.ListTasks(
				context.Background(), board.TaskQuery{UpcomingHours: 8},
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(responses).To(HaveLen(1))
			if !testCase.present {
				Expect(responses[0].Jira).To(BeNil())
				return
			}
			Expect(responses[0].Jira).NotTo(BeNil())
			Expect(*responses[0].Jira).To(Equal(testCase.expected))
		})
	}

})

var _ = Describe("session state fields", func() {
	const liveID = "11111111-1111-1111-1111-111111111111"

	It("leaves location null even when the wrapper reports live", func() {
		h := newHarness(item("Live", func(i *ops.TaskListItem) { i.ClaudeSessionID = liveID }))
		h.rowStateSource.setResponse("task", "Live", wrapperapi.RowState{State: "live"})
		h.build()

		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].SessionState).To(HaveValue(Equal("live")))
		Expect(responses[0].Location).To(BeNil())
	})

	It("renders location null in the body for a live task", func() {
		h := newHarness(item("Live", func(i *ops.TaskListItem) { i.ClaudeSessionID = liveID }))
		h.rowStateSource.setResponse("task", "Live", wrapperapi.RowState{State: "live"})
		h.build()

		body, err := h.board.ListTasksBody(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(string(body.Identity)).To(ContainSubstring(`"location":null`))
	})

	It("carries session_type and jump_pane from the wrapper on tasks, goals and topics", func() {
		live := item("Live", func(i *ops.TaskListItem) { i.ClaudeSessionID = liveID })
		h := newHarness(live, item("Human"))
		h.list.items["23 Goals"] = []ops.TaskListItem{live, item("Human")}
		h.list.items["23 Topics"] = []ops.TaskListItem{live, item("Human")}
		for _, kind := range []string{"task", "goal", "topic"} {
			h.rowStateSource.setResponse(kind, "Live", wrapperapi.RowState{
				State:       "live",
				SessionType: "headless",
				Pane:        "5",
				Dtach:       true,
			})
		}
		h.build()

		type fields struct {
			sessionType *string
			jumpPane    *string
			detachable  bool
		}
		got := map[string]fields{}
		tasks, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		for _, response := range tasks {
			got["task "+response.ID] = fields{response.SessionType, response.JumpPane, response.Detachable}
		}
		goals, err := h.board.ListGoals(context.Background(), board.GoalQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		for _, response := range goals {
			got["goal "+response.ID] = fields{response.SessionType, response.JumpPane, response.Detachable}
		}
		topics, err := h.board.ListTopics(context.Background(), board.TopicQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		for _, response := range topics {
			got["topic "+response.ID] = fields{response.SessionType, response.JumpPane, response.Detachable}
		}
		Expect(got).To(HaveLen(6))
		for _, kind := range []string{"task", "goal", "topic"} {
			Expect(got[kind+" Live"].sessionType).To(HaveValue(Equal("headless")), kind)
			Expect(got[kind+" Live"].jumpPane).To(HaveValue(Equal("5")), kind)
			Expect(got[kind+" Live"].detachable).To(BeTrue(), kind)
			Expect(got[kind+" Human"].detachable).To(BeFalse(), kind)
			Expect(got[kind+" Human"].sessionType).To(BeNil(), kind)
			Expect(got[kind+" Human"].jumpPane).To(BeNil(), kind)
		}
	})

	It("makes no additional wrapper call on a warm task read", func() {
		h := newHarness(item("Live", func(i *ops.TaskListItem) { i.ClaudeSessionID = liveID }))
		h.rowStateSource.setResponse("task", "Live", wrapperapi.RowState{State: "live"})
		h.build()

		_, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		after := h.rowStateSource.callCount()
		Expect(after).To(Equal(2))

		_, err = h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(h.rowStateSource.callCount()).To(Equal(after))
	})

	It("renders a live goal's wrapper session_type and pane in JSON", func() {
		h := newHarness()
		h.list.items["23 Goals"] = []ops.TaskListItem{{
			Name: "Goal", Status: "in_progress", ClaudeSessionID: liveID,
		}}
		h.rowStateSource.setResponse("goal", "Goal", wrapperapi.RowState{
			State:       "live",
			SessionType: "interactive",
			Pane:        "4",
		})
		h.build()

		responses, err := h.board.ListGoals(context.Background(), board.GoalQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].SessionState).To(HaveValue(Equal("live")))
		Expect(responses[0].SessionType).To(HaveValue(Equal("interactive")))
		Expect(responses[0].JumpPane).To(HaveValue(Equal("4")))
		Expect(responses[0].Location).To(BeNil())

		encoded, err := json.Marshal(responses[0])
		Expect(err).NotTo(HaveOccurred())
		Expect(string(encoded)).To(ContainSubstring(`"session_type":"interactive"`))
		Expect(string(encoded)).To(ContainSubstring(`"jump_pane":"4"`))
	})
})

var _ = Describe("mode payload", func() {
	// decodeRows marshals the responses and decodes them back into raw key/value
	// maps: the criterion is the key always present and null when the page
	// declares none, and a struct assertion cannot tell a missing key from a
	// null one.
	decodeRows := func(responses any) []map[string]json.RawMessage {
		encoded, err := json.Marshal(responses)
		Expect(err).NotTo(HaveOccurred())
		var rows []map[string]json.RawMessage
		Expect(json.Unmarshal(encoded, &rows)).To(Succeed())
		Expect(rows).NotTo(BeEmpty())
		return rows
	}

	It("serves the task's own mode, and null when the page declares none", func() {
		h := newHarness(item("WithMode"), item("NoMode"), item("EmptyMode"))
		h.usePages(
			pageWithFrontmatter("WithMode", map[string]any{"mode": "headless"}, ""),
			pageWithFrontmatter("NoMode", map[string]any{}, ""),
			pageWithFrontmatter("EmptyMode", map[string]any{"mode": ""}, ""),
		)

		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())

		rows := decodeRows(responses)
		byID := map[string]map[string]json.RawMessage{}
		for _, row := range rows {
			var id string
			Expect(json.Unmarshal(row["id"], &id)).To(Succeed())
			byID[id] = row
		}

		Expect(byID).To(HaveKey("WithMode"))
		Expect(byID["WithMode"]).To(HaveKey("mode"))
		Expect(string(byID["WithMode"]["mode"])).To(Equal(`"headless"`))

		Expect(byID).To(HaveKey("NoMode"))
		Expect(byID["NoMode"]).To(HaveKey("mode"))
		Expect(string(byID["NoMode"]["mode"])).To(Equal("null"))

		Expect(byID).To(HaveKey("EmptyMode"))
		Expect(string(byID["EmptyMode"]["mode"])).To(Equal("null"))
	})

	It("serves the goal's own mode", func() {
		h := newHarness()
		h.list.items["23 Goals"] = []ops.TaskListItem{
			{Name: "WithMode", Status: "in_progress"},
			{Name: "NoMode", Status: "in_progress"},
		}
		h.usePages(
			pageWithFrontmatter("WithMode", map[string]any{"mode": "headless"}, ""),
			pageWithFrontmatter("NoMode", map[string]any{}, ""),
		)

		responses, err := h.board.ListGoals(context.Background(), board.GoalQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())

		rows := decodeRows(responses)
		byID := map[string]map[string]json.RawMessage{}
		for _, row := range rows {
			var id string
			Expect(json.Unmarshal(row["id"], &id)).To(Succeed())
			byID[id] = row
		}

		Expect(string(byID["WithMode"]["mode"])).To(Equal(`"headless"`))
		Expect(string(byID["NoMode"]["mode"])).To(Equal("null"))
	})

	It("serves the topic's own mode", func() {
		h := newHarness()
		h.list.items["23 Topics"] = []ops.TaskListItem{
			{Name: "WithMode", Status: "in_progress"},
			{Name: "NoMode", Status: "in_progress"},
		}
		h.usePages(
			pageWithFrontmatter("WithMode", map[string]any{"mode": "interactive"}, ""),
			pageWithFrontmatter("NoMode", map[string]any{}, ""),
		)

		responses, err := h.board.ListTopics(context.Background(), board.TopicQuery{})
		Expect(err).NotTo(HaveOccurred())

		rows := decodeRows(responses)
		byID := map[string]map[string]json.RawMessage{}
		for _, row := range rows {
			var id string
			Expect(json.Unmarshal(row["id"], &id)).To(Succeed())
			byID[id] = row
		}

		Expect(string(byID["WithMode"]["mode"])).To(Equal(`"interactive"`))
		Expect(string(byID["NoMode"]["mode"])).To(Equal("null"))
	})
})

var _ = Describe("ListTasks aborted", func() {
	// abortedServer serves one canned body and counts the task fetches, so a
	// spec can prove the aborted status is fetched only on demand.
	abortedServer := func(body string, status int) (*httptest.Server, func() int) {
		var mu sync.Mutex
		calls := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			mu.Lock()
			calls++
			mu.Unlock()
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}))
		return server, func() int {
			mu.Lock()
			defer mu.Unlock()
			return calls
		}
	}

	It("fetches aborted on demand and derives its rows", func() {
		server, _ := abortedServer(`{"items":[{
			"id":"Aborted",
			"title":"Aborted",
			"vault":"Personal",
			"status":"aborted",
			"jira":"JIRA-1",
			"mode":"interactive",
			"role":"owner",
			"open_questions":[{"index":1,"text":"Why?"}]
		}]}`, http.StatusOK)
		DeferCleanup(server.Close)

		h := newHarness()
		h.source = vaultapi.NewSource(
			vaultapi.New(vaultapi.Config{BaseURL: server.URL}),
			libtime.NewCurrentDateTime(),
		)
		h.build()

		responses, err := h.board.ListTasks(context.Background(), board.TaskQuery{
			Statuses: []string{"aborted"}, UpcomingHours: 8,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].ID).To(Equal("Aborted"))
		Expect(responses[0].Status).To(Equal("aborted"))
		Expect(responses[0].Jira).NotTo(BeNil())
		Expect(*responses[0].Jira).To(Equal("JIRA-1"))
		Expect(responses[0].Mode).NotTo(BeNil())
		Expect(*responses[0].Mode).To(Equal("interactive"))
		Expect(responses[0].OpenQuestions).To(HaveLen(1))
	})

	It("does not fetch aborted for the default view", func() {
		server, calls := abortedServer(`{"items":[]}`, http.StatusOK)
		DeferCleanup(server.Close)

		h := newHarness()
		h.source = vaultapi.NewSource(
			vaultapi.New(vaultapi.Config{BaseURL: server.URL}),
			libtime.NewCurrentDateTime(),
		)
		h.build()

		_, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(calls()).To(Equal(0))
	})

	It("returns the fetch error when the aborted fetch fails", func() {
		server, _ := abortedServer(`{"error":"boom"}`, http.StatusInternalServerError)
		DeferCleanup(server.Close)

		h := newHarness()
		h.source = vaultapi.NewSource(
			vaultapi.New(vaultapi.Config{BaseURL: server.URL}),
			libtime.NewCurrentDateTime(),
		)
		h.build()

		_, err := h.board.ListTasks(context.Background(), board.TaskQuery{
			Statuses: []string{"aborted"}, UpcomingHours: 8,
		})
		Expect(err).To(HaveOccurred())
	})
})

// sourceOpsProvider builds the vault-cli list operation the board reads through
// from the vault-api source, so a spec exercises the real poll cache instead of
// a hand-written item list.
type sourceOpsProvider struct {
	source *vaultapi.Source
}

func (s sourceOpsProvider) List(v board.Vault) ops.ListOperation {
	return vaultapi.NewListOperation(
		s.source, v.VaultName, v.TasksFolder, v.GoalsFolder, v.TopicsFolder,
	)
}

func (s sourceOpsProvider) TopicShow(_ board.Vault) ops.EntityShowOperation {
	return fakeShow{}
}

// filteredTaskServer serves GET /api/v1/tasks honouring the status union and the
// updated_since window, so a spec sees what vault-api would return rather than a
// fake that ignores the query.
func filteredTaskServer(tasks []vaultapi.Task) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/tasks":
			statuses := r.URL.Query()["status"]
			var since time.Time
			if value := r.URL.Query().Get("updated_since"); value != "" {
				since, _ = time.Parse(time.RFC3339, value)
			}
			items := make([]vaultapi.Task, 0, len(tasks))
			for _, task := range tasks {
				if len(statuses) > 0 && !containsString(statuses, task.Status) {
					continue
				}
				if !since.IsZero() {
					updated, err := time.Parse(time.RFC3339, task.UpdatedAt)
					if err != nil || updated.Before(since) {
						continue
					}
				}
				items = append(items, task)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items":  items,
				"vaults": []string{vault.VaultName},
			})
		case "/api/v1/goals", "/api/v1/topics":
			_, _ = w.Write([]byte(`{"items":[]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

// sourceBackedBoard builds a board whose list operation reads the vault-api
// source's poll cache, with the source also supplying the revision signal.
func sourceBackedBoard(source *vaultapi.Source) board.Board {
	return board.New(board.Deps{
		Vaults: fakeVaults{vaults: []board.Vault{vault}},
		Ops:    sourceOpsProvider{source: source},
		Launch: launchregistry.NewRegistry(),
		Clock:  libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime { return libtime.DateTime(baseTime) }),
		Index:  source,
		Source: source,
	})
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

var _ = Describe("ListTasks per-status counts", func() {
	statuses := []string{"todo", "next", "in_progress", "hold", "backlog", "aborted"}

	seed := func() []vaultapi.Task {
		tasks := make([]vaultapi.Task, 0, len(statuses))
		for _, status := range statuses {
			tasks = append(tasks, vaultapi.Task{
				ID: status, Title: status, Vault: vault.VaultName, Status: status,
			})
		}
		return tasks
	}

	countByStatus := func(responses []api.TaskResponse) map[string]int {
		counts := map[string]int{}
		for _, response := range responses {
			counts[response.Status]++
		}
		return counts
	}

	It("returns one row per seeded default status including backlog", func() {
		server := filteredTaskServer(seed())
		DeferCleanup(server.Close)

		source := vaultapi.NewSource(
			vaultapi.New(vaultapi.Config{BaseURL: server.URL}),
			libtime.NewCurrentDateTime(),
		)
		Expect(source.Refresh(context.Background())).To(Succeed())

		responses, err := sourceBackedBoard(source).ListTasks(
			context.Background(),
			board.TaskQuery{
				Statuses:      []string{"todo", "next", "in_progress", "hold", "backlog"},
				UpcomingHours: 8,
			},
		)
		Expect(err).NotTo(HaveOccurred())

		counts := countByStatus(responses)
		Expect(counts).To(Equal(map[string]int{
			"todo": 1, "next": 1, "in_progress": 1, "hold": 1, "backlog": 1,
		}))
	})

	It("still renders the aborted rows after two polls", func() {
		server := filteredTaskServer(seed())
		DeferCleanup(server.Close)

		source := vaultapi.NewSource(
			vaultapi.New(vaultapi.Config{BaseURL: server.URL}),
			libtime.NewCurrentDateTime(),
		)
		Expect(source.Refresh(context.Background())).To(Succeed())
		service := sourceBackedBoard(source)

		responses, err := service.ListTasks(context.Background(), board.TaskQuery{
			Statuses: []string{"aborted"}, UpcomingHours: 8,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(countByStatus(responses)).To(Equal(map[string]int{"aborted": 1}))

		Expect(source.Refresh(context.Background())).To(Succeed())
		Expect(source.Refresh(context.Background())).To(Succeed())

		responses, err = service.ListTasks(context.Background(), board.TaskQuery{
			Statuses: []string{"aborted"}, UpcomingHours: 8,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(countByStatus(responses)).To(Equal(map[string]int{"aborted": 1}))
	})
})

var _ = Describe("ListTasks absent blocker", func() {
	It("treats a blocker completed before the window as resolved", func() {
		old := time.Now().Add(-9 * time.Hour).UTC().Format(time.RFC3339)
		server := filteredTaskServer([]vaultapi.Task{
			{ID: "Blocker", Title: "Blocker", Vault: vault.VaultName, Status: "completed", UpdatedAt: old},
			{
				ID: "Blocked", Title: "Blocked", Vault: vault.VaultName, Status: "todo",
				BlockedBy: []string{"[[Blocker]]"},
			},
		})
		DeferCleanup(server.Close)

		source := vaultapi.NewSource(
			vaultapi.New(vaultapi.Config{BaseURL: server.URL}),
			libtime.NewCurrentDateTime(),
		)
		Expect(source.Refresh(context.Background())).To(Succeed())

		responses, err := sourceBackedBoard(source).ListTasks(
			context.Background(),
			board.TaskQuery{
				Statuses:      []string{"todo", "next", "in_progress", "hold", "backlog"},
				UpcomingHours: 8,
			},
		)
		Expect(err).NotTo(HaveOccurred())

		var blocked *api.TaskResponse
		for i := range responses {
			if responses[i].ID == "Blocked" {
				blocked = &responses[i]
			}
		}
		Expect(blocked).NotTo(BeNil())
		Expect(blocked.Blockers).To(BeEmpty())
		Expect(blocked.Blocked).To(BeFalse())
	})
})

var _ = Describe("finished rows skip the transcript probe", func() {
	It("probes only the rows whose session can still move the board", func() {
		h := newHarness(
			item("Done", func(i *ops.TaskListItem) {
				i.Status = "completed"
				i.ClaudeSessionID = "dddddddd-dddd-4ddd-8ddd-dddddddddd01"
				i.CompletedDate = baseTime.Format(time.RFC3339)
			}),
			item("Aborted", func(i *ops.TaskListItem) {
				i.Status = "aborted"
				i.ClaudeSessionID = "dddddddd-dddd-4ddd-8ddd-dddddddddd02"
			}),
			item("Held", func(i *ops.TaskListItem) {
				i.Status = "hold"
				i.ClaudeSessionID = "dddddddd-dddd-4ddd-8ddd-dddddddddd03"
			}),
			item("Open", func(i *ops.TaskListItem) {
				i.Status = "in_progress"
				i.ClaudeSessionID = "dddddddd-dddd-4ddd-8ddd-dddddddddd04"
			}),
			// A second row on the same session: the build memoizes per session id,
			// so this row costs no second probe.
			item("OpenAgain", func(i *ops.TaskListItem) {
				i.Status = "in_progress"
				i.ClaudeSessionID = "dddddddd-dddd-4ddd-8ddd-dddddddddd04"
			}),
		)
		h.sessions = &fakeProbe{}
		h.build()

		_, err := h.board.ListTasksBody(context.Background(), board.TaskQuery{
			Statuses: []string{"completed", "aborted", "hold", "in_progress"},
		})
		Expect(err).NotTo(HaveOccurred())
		// Two open sessions (s-hold, s-open) across three open rows, and no probe
		// at all for the completed and aborted rows. A vault that keeps its
		// history made the per-row probe the whole cost of a list request.
		Expect(h.sessions.transcriptCalls.get()).To(Equal(2))
	})

	It("skips the transcript probe for a finished row and uses its cached answer", func() {
		h := newHarness(
			item("Done", func(i *ops.TaskListItem) {
				i.Status = "completed"
				i.ClaudeSessionID = "dddddddd-dddd-4ddd-8ddd-dddddddddd01"
				i.CompletedDate = baseTime.Format(time.RFC3339)
			}),
		)
		h.sessions = &fakeProbe{}
		h.build()

		responses, err := h.board.ListTasks(
			context.Background(),
			board.TaskQuery{Statuses: []string{"completed"}},
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(responses).To(HaveLen(1))
		Expect(responses[0].SessionState).To(HaveValue(Equal("no session")))
		Expect(h.sessions.transcriptCalls.get()).To(BeZero())
		Expect(h.rowStateSource.callCount()).To(Equal(2))
	})
})

var _ = Describe("row-state cache overlay", func() {
	const liveID = "11111111-1111-1111-1111-111111111111"

	It("renders session_state_stale false when fresh and true when stale for all kinds", func() {
		live := item("Live", func(i *ops.TaskListItem) { i.ClaudeSessionID = liveID })
		h := newHarness(live)
		h.list.items["23 Goals"] = []ops.TaskListItem{live}
		h.list.items["23 Topics"] = []ops.TaskListItem{live}
		for _, kind := range []string{"task", "goal", "topic"} {
			h.rowStateSource.setResponse(kind, "Live", wrapperapi.RowState{State: "live"})
		}
		h.build()

		tasks, err := h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(tasks).To(HaveLen(1))
		Expect(tasks[0].SessionStateStale).To(HaveValue(BeFalse()))
		goals, err := h.board.ListGoals(context.Background(), board.GoalQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(goals).To(HaveLen(1))
		Expect(goals[0].SessionStateStale).To(HaveValue(BeFalse()))
		topics, err := h.board.ListTopics(context.Background(), board.TopicQuery{})
		Expect(err).NotTo(HaveOccurred())
		Expect(topics).To(HaveLen(1))
		Expect(topics[0].SessionStateStale).To(HaveValue(BeFalse()))

		h.rowStateSource.setErr(errors.New("wrapper down"))
		Expect(h.rowStates.Update(context.Background())).To(HaveOccurred())

		tasks, err = h.board.ListTasks(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(tasks[0].SessionStateStale).To(HaveValue(BeTrue()))
		Expect(tasks[0].SessionState).To(HaveValue(Equal("live")))
		goals, err = h.board.ListGoals(context.Background(), board.GoalQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(goals[0].SessionStateStale).To(HaveValue(BeTrue()))
		topics, err = h.board.ListTopics(context.Background(), board.TopicQuery{})
		Expect(err).NotTo(HaveOccurred())
		Expect(topics[0].SessionStateStale).To(HaveValue(BeTrue()))
	})

	It("invalidates a held ListTasksBody when the cache generation changes", func() {
		h := newHarness(item("Live", func(i *ops.TaskListItem) { i.ClaudeSessionID = liveID }))
		h.rowStateSource.setResponse("task", "Live", wrapperapi.RowState{State: "live"})
		h.build()

		first, err := h.board.ListTasksBody(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(string(first.Identity)).To(ContainSubstring(`"session_state":"live"`))

		h.rowStateSource.setResponse("task", "Live", wrapperapi.RowState{State: "closing"})
		Expect(h.rowStates.Update(context.Background())).To(Succeed())

		second, err := h.board.ListTasksBody(context.Background(), board.TaskQuery{UpcomingHours: 8})
		Expect(err).NotTo(HaveOccurred())
		Expect(string(second.Identity)).To(ContainSubstring(`"session_state":"closing"`))
	})
})

var _ = Describe("RunningRead", func() {
	mode := "interactive"
	source := vaultapi.NewSourceFromData(
		[]vaultapi.Task{
			{
				ID: "task-id", Title: "TaskTitle", Vault: vault.VaultName,
				Running: true, RunningSet: true, Mode: &mode,
			},
			{Title: "NoModeTask", Vault: vault.VaultName, Running: false, RunningSet: true},
		},
		[]vaultapi.Goal{{
			ID: "goal-id", Title: "GoalTitle", Vault: vault.VaultName,
			Running: true, RunningSet: true, Mode: "headless",
		}},
		[]vaultapi.Topic{{
			Title: "TopicTitle", Vault: vault.VaultName,
			Running: false, RunningSet: true,
		}},
		nil,
	)
	h := newHarness()
	h.source = source
	h.build()

	It("matches a task by ID and returns its mode", func() {
		result, err := h.board.RunningRead(context.Background(), "personal", "task", "task-id")
		Expect(err).NotTo(HaveOccurred())
		Expect(result).To(Equal(api.RunningReadResponse{
			Running: true, RunningSet: true, Mode: "interactive",
		}))
	})

	It("falls back to the task title", func() {
		result, err := h.board.RunningRead(context.Background(), "personal", "task", "TaskTitle")
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Running).To(BeTrue())
		Expect(result.Mode).To(Equal("interactive"))
	})

	It("reports an empty mode when the task has none", func() {
		result, err := h.board.RunningRead(context.Background(), "personal", "task", "NoModeTask")
		Expect(err).NotTo(HaveOccurred())
		Expect(result).To(Equal(api.RunningReadResponse{
			Running: false, RunningSet: true, Mode: "",
		}))
	})

	It("reads a goal by ID and a topic by title", func() {
		goal, err := h.board.RunningRead(context.Background(), "personal", "goal", "goal-id")
		Expect(err).NotTo(HaveOccurred())
		Expect(goal).To(Equal(api.RunningReadResponse{
			Running: true, RunningSet: true, Mode: "headless",
		}))
		topic, err := h.board.RunningRead(context.Background(), "personal", "topic", "TopicTitle")
		Expect(err).NotTo(HaveOccurred())
		Expect(topic).To(Equal(api.RunningReadResponse{
			Running: false, RunningSet: true, Mode: "",
		}))
	})

	It("rejects an unknown vault", func() {
		_, err := h.board.RunningRead(context.Background(), "Nope", "task", "task-id")
		Expect(err).To(HaveOccurred())
		var unknown board.UnknownVaultError
		Expect(errors.As(err, &unknown)).To(BeTrue())
	})

	It("reports a missing row as RowNotFoundError", func() {
		_, err := h.board.RunningRead(context.Background(), "personal", "task", "Missing")
		Expect(err).To(HaveOccurred())
		var notFound board.RowNotFoundError
		Expect(errors.As(err, &notFound)).To(BeTrue())
	})
})
