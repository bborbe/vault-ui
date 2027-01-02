// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vaultapi

import (
	"context"
	stderrors "errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	libtime "github.com/bborbe/time"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault/pkg/ops"
)

// testClock is a fixed clock for the poll's completed-status lookback.
func testClock() libtime.CurrentDateTimeGetter {
	return libtime.CurrentDateTimeGetterFunc(func() libtime.DateTime {
		return libtime.DateTime(time.Date(2026, time.December, 2, 12, 0, 0, 0, time.UTC))
	})
}

// newTestSource builds a polling Source with the fixed test clock.
func newTestSource(client Client) *Source {
	return NewSource(client, testClock())
}

func TestVaultAPI(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "VaultAPI Suite")
}

// fakeClient serves one mutable task list; the poll reads all three lists.
type fakeClient struct {
	tasks  []Task
	goals  []Goal
	topics []Topic
}

func (f *fakeClient) BaseURL() string { return "http://127.0.0.1:1" }

func (f *fakeClient) ListTaskEnvelope(_ context.Context, _ url.Values) (taskList, error) {
	return taskList{Items: f.tasks}, nil
}

func (f *fakeClient) ListTasks(_ context.Context, _ url.Values) ([]Task, error) {
	return f.tasks, nil
}

func (f *fakeClient) ListAssignees(_ context.Context, _ []string) (AssigneeList, error) {
	return AssigneeList{}, nil
}

func (f *fakeClient) ListGoals(_ context.Context) ([]Goal, error) { return f.goals, nil }

func (f *fakeClient) ListTopics(_ context.Context) ([]Topic, error) { return f.topics, nil }

func (f *fakeClient) Folders(_ context.Context, _ string) (Folders, error) {
	return Folders{}, nil
}

func (f *fakeClient) Page(_ context.Context, _ string, _ string) (*Page, error) {
	return nil, nil
}

func (f *fakeClient) Document(
	_ context.Context, _ string, _ DocumentKind, _ string,
) (*EntityDocument, error) {
	return nil, nil
}

func (f *fakeClient) Backlinks(_ context.Context, _ string, _ string) ([]Backlink, error) {
	return nil, nil
}

// failingClient fails every list read.
type failingClient struct{}

func (f *failingClient) BaseURL() string { return "http://127.0.0.1:1" }

func (f *failingClient) ListTaskEnvelope(_ context.Context, _ url.Values) (taskList, error) {
	return taskList{}, stderrors.New("vault-api unreachable")
}

func (f *failingClient) ListTasks(_ context.Context, _ url.Values) ([]Task, error) {
	return nil, stderrors.New("vault-api unreachable")
}

func (f *failingClient) ListAssignees(_ context.Context, _ []string) (AssigneeList, error) {
	return AssigneeList{}, stderrors.New("vault-api unreachable")
}

func (f *failingClient) ListGoals(_ context.Context) ([]Goal, error) {
	return nil, stderrors.New("vault-api unreachable")
}

func (f *failingClient) ListTopics(_ context.Context) ([]Topic, error) {
	return nil, stderrors.New("vault-api unreachable")
}

func (f *failingClient) Folders(_ context.Context, _ string) (Folders, error) {
	return Folders{}, stderrors.New("vault-api unreachable")
}

func (f *failingClient) Page(_ context.Context, _ string, _ string) (*Page, error) {
	return nil, stderrors.New("vault-api unreachable")
}

func (f *failingClient) Document(
	_ context.Context, _ string, _ DocumentKind, _ string,
) (*EntityDocument, error) {
	return nil, stderrors.New("vault-api unreachable")
}

func (f *failingClient) Backlinks(_ context.Context, _ string, _ string) ([]Backlink, error) {
	return nil, stderrors.New("vault-api unreachable")
}

// recordingClient records the query of every task fetch, so a spec can prove
// the poll issues only filtered queries.
type recordingClient struct {
	fakeClient
	queries []url.Values
}

func (r *recordingClient) ListTaskEnvelope(
	_ context.Context,
	query url.Values,
) (taskList, error) {
	r.queries = append(r.queries, query)
	return taskList{Items: r.tasks}, nil
}

// queryClient answers the default-status and completed-status queries with
// distinct slices, so a spec can exercise the merge.
type queryClient struct {
	fakeClient
	open      []Task
	completed []Task
}

func (q *queryClient) ListTaskEnvelope(
	_ context.Context,
	query url.Values,
) (taskList, error) {
	statuses := query["status"]
	if len(statuses) == 1 && statuses[0] == "completed" {
		return taskList{Items: q.completed}, nil
	}
	return taskList{Items: q.open}, nil
}

// completedFailingClient fails only the completed-status query.
type completedFailingClient struct {
	fakeClient
}

func (c *completedFailingClient) ListTaskEnvelope(
	_ context.Context,
	query url.Values,
) (taskList, error) {
	statuses := query["status"]
	if len(statuses) == 1 && statuses[0] == "completed" {
		return taskList{}, stderrors.New("completed query failed")
	}
	return taskList{Items: c.tasks}, nil
}

var _ = Describe("Source filtered poll", func() {
	It("issues exactly two filtered task queries and no unfiltered call", func() {
		client := &recordingClient{fakeClient: fakeClient{
			tasks: []Task{{Title: "A", Vault: "personal", Status: "todo"}},
		}}
		source := newTestSource(client)
		Expect(source.poll(context.Background())).To(Succeed())

		Expect(client.queries).To(HaveLen(2))
		Expect(client.queries[0]["status"]).To(Equal(
			[]string{"todo", "next", "in_progress", "hold", "backlog"},
		))
		Expect(client.queries[1]["status"]).To(Equal([]string{"completed"}))
		Expect(client.queries[1].Get("updated_since")).NotTo(BeEmpty())
		_, err := time.Parse(time.RFC3339, client.queries[1].Get("updated_since"))
		Expect(err).NotTo(HaveOccurred())
		for _, query := range client.queries {
			Expect(query.Get("fields")).To(Equal(pollTaskFields))
			Expect(query).NotTo(BeEmpty(), "no unfiltered task query")
		}
	})

	It("merges the two slices, letting the newer updated_at win", func() {
		client := &queryClient{
			open: []Task{{
				ID: "same", Title: "Same", Vault: "personal",
				Status: "in_progress", UpdatedAt: "2026-12-02T09:00:00Z",
			}},
			completed: []Task{{
				ID: "same", Title: "Same", Vault: "personal",
				Status: "completed", UpdatedAt: "2026-12-02T10:00:00Z",
			}},
		}
		source := newTestSource(client)
		Expect(source.poll(context.Background())).To(Succeed())

		tasks := source.Tasks("personal")
		Expect(tasks).To(HaveLen(1))
		Expect(tasks[0].Status).To(Equal("completed"))
	})

	It("keeps the reopened default row when it is newer than the completed one", func() {
		client := &queryClient{
			open: []Task{{
				ID: "same", Title: "Same", Vault: "personal",
				Status: "in_progress", UpdatedAt: "2026-12-02T11:00:00Z",
			}},
			completed: []Task{{
				ID: "same", Title: "Same", Vault: "personal",
				Status: "completed", UpdatedAt: "2026-12-02T10:00:00Z",
			}},
		}
		source := newTestSource(client)
		Expect(source.poll(context.Background())).To(Succeed())

		tasks := source.Tasks("personal")
		Expect(tasks).To(HaveLen(1))
		Expect(tasks[0].Status).To(Equal("in_progress"))
	})

	It("dedupes by title when the id is empty", func() {
		client := &queryClient{
			open: []Task{{
				Title: "ByTitle", Vault: "personal",
				Status: "todo", UpdatedAt: "2026-12-02T09:00:00Z",
			}},
			completed: []Task{{
				Title: "ByTitle", Vault: "personal",
				Status: "completed", UpdatedAt: "2026-12-02T10:00:00Z",
			}},
		}
		source := newTestSource(client)
		Expect(source.poll(context.Background())).To(Succeed())

		tasks := source.Tasks("personal")
		Expect(tasks).To(HaveLen(1))
		Expect(tasks[0].Status).To(Equal("completed"))
	})

	It("keeps the last-good rows when the completed query fails", func() {
		source := NewSourceFromData(
			[]Task{{Title: "Kept", Vault: "personal"}}, nil, nil, nil,
		)
		source.client = &completedFailingClient{}
		Expect(source.Refresh(context.Background())).To(HaveOccurred())
		Expect(source.loadFailed()).To(BeTrue())
		Expect(source.Tasks("personal")).To(HaveLen(1))
	})
})

var _ = Describe("Source.TasksForStatus", func() {
	It("fetches aborted on demand and filters to the vault", func() {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			Expect(r.URL.Query()["status"]).To(Equal([]string{"aborted"}))
			Expect(r.URL.Query().Get("vault")).To(Equal("personal"))
			Expect(r.URL.Query().Get("fields")).To(Equal(pollTaskFields))
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"items":[
				{"id":"A","title":"A","vault":"Personal","status":"aborted"},
				{"id":"B","title":"B","vault":"work","status":"aborted"}
			]}`))
		}))
		DeferCleanup(server.Close)

		source := newTestSource(New(Config{BaseURL: server.URL}))
		tasks, err := source.TasksForStatus(context.Background(), "personal", "aborted")
		Expect(err).NotTo(HaveOccurred())
		Expect(tasks).To(HaveLen(1))
		Expect(tasks[0].Title).To(Equal("A"))
	})

	It("returns the cached rows for a status the poll already carries", func() {
		source := NewSourceFromData(
			[]Task{{Title: "A", Vault: "personal", Status: "todo"}}, nil, nil, nil,
		)
		tasks, err := source.TasksForStatus(context.Background(), "personal", "todo")
		Expect(err).NotTo(HaveOccurred())
		Expect(tasks).To(HaveLen(1))
	})

	It("returns the fetch error", func() {
		source := newTestSource(&failingClient{})
		_, err := source.TasksForStatus(context.Background(), "personal", "aborted")
		Expect(err).To(HaveOccurred())
	})
})

var _ = Describe("Source.Assignees", func() {
	It("fails closed when the vault filter is rejected, without widening", func() {
		var calls int
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			Expect(r.URL.Query()["vault"]).To(Equal([]string{"personal"}))
			w.WriteHeader(http.StatusBadRequest)
		}))
		DeferCleanup(server.Close)

		source := newTestSource(New(Config{BaseURL: server.URL}))
		_, _, err := source.Assignees(context.Background(), []string{"personal"})
		Expect(err).To(HaveOccurred())
		// No unfiltered retry: that would widen the dropdown to every vault.
		Expect(calls).To(Equal(1))
	})

	It("merges a pending assignee write before any poll", func() {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"named":["alice"],"has_unassigned":false}`))
		}))
		DeferCleanup(server.Close)

		source := newTestSource(New(Config{BaseURL: server.URL}))
		source.RecordPending("personal", KindTask, "A", PendingFields{Assignee: strptr("bob")})

		named, hasUnassigned, err := source.Assignees(context.Background(), []string{"personal"})
		Expect(err).NotTo(HaveOccurred())
		Expect(named).To(ConsistOf("alice", "bob"))
		Expect(hasUnassigned).To(BeFalse())
	})

	It("reports a pending clear as unassigned", func() {
		source := NewSourceFromData(nil, nil, nil, nil)
		source.RecordPending("personal", KindTask, "A", PendingFields{Assignee: strptr("")})

		named, hasUnassigned, err := source.Assignees(context.Background(), []string{"personal"})
		Expect(err).NotTo(HaveOccurred())
		Expect(named).To(BeEmpty())
		Expect(hasUnassigned).To(BeTrue())
	})
})

var _ = Describe("Source", func() {
	It("Refresh polls synchronously so a read after it sees the new rows", func() {
		client := &fakeClient{tasks: []Task{{Title: "First", Vault: "personal"}}}
		source := newTestSource(client)
		Expect(source.Refresh(context.Background())).To(Succeed())
		Expect(source.Tasks("personal")).To(HaveLen(1))

		client.tasks = append(client.tasks, Task{Title: "Second", Vault: "personal"})
		Expect(source.Refresh(context.Background())).To(Succeed())
		Expect(source.Tasks("personal")).To(HaveLen(2))
	})

	It("Refresh returns the fetch error and keeps the last-good rows", func() {
		source := NewSourceFromData([]Task{{Title: "Kept", Vault: "personal"}}, nil, nil, nil)
		source.client = &failingClient{}
		Expect(source.Refresh(context.Background())).To(HaveOccurred())
		Expect(source.loadFailed()).To(BeTrue())
		Expect(source.Tasks("personal")).To(HaveLen(1))
	})

	It("Refresh is a no-op for a source with no client", func() {
		source := NewSourceFromData(nil, nil, nil, nil)
		Expect(source.Refresh(context.Background())).To(Succeed())
	})

	It("records unavailability on a failed poll", func() {
		source := newTestSource(&failingClient{})
		source.poll(context.Background())
		Expect(source.Unavailable()).To(BeTrue())
		Expect(source.Tasks("personal")).To(BeEmpty())
	})
})

// strptr returns a pointer to s, for the nullable task fields.
func strptr(s string) *string { return &s }

var _ = Describe("Source per-vault revisions", func() {
	// polledSource polls once and returns the source, so each spec starts from
	// a published set of rows.
	polledSource := func(tasks []Task) *Source {
		source := newTestSource(&fakeClient{tasks: tasks})
		Expect(source.poll(context.Background())).To(Succeed())
		return source
	}

	It("advances only the session revision when updated_at and claude_session_id move", func() {
		client := &fakeClient{tasks: []Task{{
			Title:           "A",
			Vault:           "personal",
			Status:          "todo",
			UpdatedAt:       "2026-12-01T10:00:00Z",
			ClaudeSessionID: strptr("session-1"),
		}}}
		source := newTestSource(client)
		Expect(source.poll(context.Background())).To(Succeed())
		page := source.Revision("personal")
		session := source.SessionRevision("personal")

		client.tasks[0].UpdatedAt = "2026-12-02T10:00:00Z"
		client.tasks[0].ClaudeSessionID = strptr("session-2")
		Expect(source.poll(context.Background())).To(Succeed())

		Expect(source.Revision("personal")).To(Equal(page))
		Expect(source.SessionRevision("personal")).To(BeNumerically(">", session))
	})

	It("advances the page revision and not the session revision when a page field moves", func() {
		client := &fakeClient{tasks: []Task{{
			Title:           "A",
			Vault:           "personal",
			Status:          "todo",
			UpdatedAt:       "2026-12-01T10:00:00Z",
			ClaudeSessionID: strptr("session-1"),
		}}}
		source := newTestSource(client)
		Expect(source.poll(context.Background())).To(Succeed())
		page := source.Revision("personal")
		session := source.SessionRevision("personal")

		client.tasks[0].Status = "in_progress"
		Expect(source.poll(context.Background())).To(Succeed())

		Expect(source.Revision("personal")).To(BeNumerically(">", page))
		Expect(source.SessionRevision("personal")).To(Equal(session))
	})

	It("keeps another vault's revisions put when one vault changes", func() {
		client := &fakeClient{tasks: []Task{
			{Title: "A", Vault: "personal", Status: "todo"},
			{Title: "B", Vault: "work", Status: "todo"},
		}}
		source := newTestSource(client)
		Expect(source.poll(context.Background())).To(Succeed())
		page := source.Revision("personal")
		session := source.SessionRevision("personal")

		client.tasks[1].Status = "in_progress"
		Expect(source.poll(context.Background())).To(Succeed())

		Expect(source.Revision("personal")).To(Equal(page))
		Expect(source.SessionRevision("personal")).To(Equal(session))
		Expect(source.Revision("work")).To(BeNumerically(">", uint64(0)))
	})

	It("folds a goal change into the page revision", func() {
		client := &fakeClient{
			tasks: []Task{{Title: "A", Vault: "personal", Status: "todo"}},
			goals: []Goal{{Title: "G", Vault: "personal", Status: "in_progress"}},
		}
		source := newTestSource(client)
		Expect(source.poll(context.Background())).To(Succeed())
		page := source.Revision("personal")
		session := source.SessionRevision("personal")

		client.goals[0].Status = "completed"
		Expect(source.poll(context.Background())).To(Succeed())

		Expect(source.Revision("personal")).To(BeNumerically(">", page))
		Expect(source.SessionRevision("personal")).To(Equal(session))
	})

	It("moves only the written vault's revision when a write is recorded", func() {
		source := polledSource([]Task{
			{Title: "A", Vault: "personal", Status: "todo"},
			{Title: "B", Vault: "work", Status: "todo"},
		})
		personal := source.Revision("personal")
		work := source.Revision("work")

		source.RecordPending("personal", KindTask, "A", PendingFields{Flag: boolPtr(true)})

		// The written vault must rebuild so the overlay value is published; the
		// other vault must not, or every write would rebuild every selected vault.
		Expect(source.Revision("personal")).To(BeNumerically(">", personal))
		Expect(source.Revision("work")).To(Equal(work))
	})

	It("returns the volatile fields with the pending write applied", func() {
		source := NewSourceFromData([]Task{{
			Title:     "A",
			Vault:     "personal",
			UpdatedAt: "2026-12-01T10:00:00Z",
		}}, nil, nil, nil)
		source.RecordPending("personal", KindTask, "A", PendingFields{
			ClaudeSessionID: strptr("session-written"),
		})

		fields := source.TaskVolatile("personal")
		Expect(fields).To(HaveLen(1))
		Expect(fields[0].Title).To(Equal("A"))
		Expect(fields[0].UpdatedAt).To(Equal("2026-12-01T10:00:00Z"))
		Expect(fields[0].ClaudeSessionID).To(Equal("session-written"))
	})

	It("moves the session host with the session revision, not the page revision", func() {
		client := &fakeClient{tasks: []Task{{
			Title:             "A",
			Vault:             "personal",
			Status:            "todo",
			ClaudeSessionID:   strptr("session-1"),
			ClaudeSessionHost: strptr("burn"),
		}}}
		source := newTestSource(client)
		Expect(source.poll(context.Background())).To(Succeed())
		page := source.Revision("personal")
		session := source.SessionRevision("personal")
		Expect(source.TaskVolatile("personal")[0].ClaudeSessionHost).To(Equal("burn"))

		client.tasks[0].ClaudeSessionID = strptr("session-2")
		client.tasks[0].ClaudeSessionHost = strptr("k8s/nukedev")
		Expect(source.poll(context.Background())).To(Succeed())

		Expect(source.Revision("personal")).To(Equal(page))
		Expect(source.SessionRevision("personal")).To(BeNumerically(">", session))
		Expect(source.TaskVolatile("personal")[0].ClaudeSessionHost).To(Equal("k8s/nukedev"))
	})

	It("drops the host of the previous session while a replaced id is pending", func() {
		source := NewSourceFromData([]Task{{
			Title:             "A",
			Vault:             "personal",
			ClaudeSessionID:   strptr("session-1"),
			ClaudeSessionHost: strptr("burn"),
		}}, nil, nil, nil)
		source.RecordPending("personal", KindTask, "A", PendingFields{
			ClaudeSessionID: strptr("session-2"),
		})

		fields := source.TaskVolatile("personal")
		Expect(fields[0].ClaudeSessionID).To(Equal("session-2"))
		Expect(fields[0].ClaudeSessionHost).To(BeEmpty())
	})

	It("matches the vault name case-insensitively", func() {
		source := polledSource([]Task{{Title: "A", Vault: "personal"}})
		Expect(source.Revision("Personal")).To(Equal(source.Revision("personal")))
		Expect(source.SessionRevision("PERSONAL")).To(Equal(source.SessionRevision("personal")))
	})

	It("advances a vault's revision once when its items disappear", func() {
		client := &fakeClient{tasks: []Task{{Title: "A", Vault: "personal", Status: "todo"}}}
		source := newTestSource(client)
		Expect(source.poll(context.Background())).To(Succeed())
		page := source.Revision("personal")

		client.tasks = nil
		Expect(source.poll(context.Background())).To(Succeed())
		Expect(source.Revision("personal")).To(BeNumerically(">", page))

		gone := source.Revision("personal")
		Expect(source.poll(context.Background())).To(Succeed())
		Expect(source.Revision("personal")).To(Equal(gone))
	})
})

var _ = Describe("Source coverage set", func() {
	// pollingSource drives the real client against an httptest body, so the
	// `json:"vaults"` tag is exercised by a real response rather than a
	// hand-built taskList — the warnings-count failure mode in reverse.
	pollingSource := func(tasksBody string) *Source {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/api/v1/tasks" {
				_, _ = w.Write([]byte(tasksBody))
				return
			}
			_, _ = w.Write([]byte(`{"items":[]}`))
		}))
		DeferCleanup(server.Close)
		return newTestSource(New(Config{BaseURL: server.URL}))
	}

	It("populates IndexedVaults from a body carrying vaults", func() {
		source := pollingSource(`{"items":[],"vaults":["personal","work"]}`)
		Expect(source.poll(context.Background())).To(Succeed())
		Expect(source.IndexedVaults()).To(Equal([]string{"personal", "work"}))
	})

	It("leaves IndexedVaults nil when the body omits vaults", func() {
		source := pollingSource(`{"items":[]}`)
		Expect(source.poll(context.Background())).To(Succeed())
		Expect(source.IndexedVaults()).To(BeNil())
	})

	It("keeps an empty coverage set non-nil", func() {
		source := pollingSource(`{"items":[],"vaults":[]}`)
		Expect(source.poll(context.Background())).To(Succeed())
		Expect(source.IndexedVaults()).NotTo(BeNil())
		Expect(source.IndexedVaults()).To(BeEmpty())
	})

	It("returns a copy the caller cannot mutate", func() {
		source := pollingSource(`{"items":[],"vaults":["personal"]}`)
		Expect(source.poll(context.Background())).To(Succeed())
		first := source.IndexedVaults()
		first[0] = "mutated"
		Expect(source.IndexedVaults()).To(Equal([]string{"personal"}))
	})
})

var _ = Describe("NewListOperation", func() {
	// One operation serves every kind; the folder argument picks the list. A
	// version that always read the task list served goals and topics from tasks.
	newOperation := func() ops.ListOperation {
		source := NewSourceFromData(
			[]Task{{Title: "Task A", Status: "in_progress", Vault: "personal"}},
			[]Goal{{Title: "Goal A", Status: "in_progress", Vault: "personal"}},
			[]Topic{{Title: "Topic A", Status: "in_progress", Assignee: "ben", Vault: "personal"}},
			nil,
		)
		return NewListOperation(source, "personal", "25 Tasks", "24 Goals", "23 Topics")
	}

	It("returns tasks, goals and topics by folder", func() {
		for folder, expected := range map[string]string{
			"25 Tasks":  "Task A",
			"24 Goals":  "Goal A",
			"23 Topics": "Topic A",
		} {
			items, err := newOperation().Execute(
				context.Background(), "/vault", "personal", folder, nil, true, "", "", false,
			)
			Expect(err).NotTo(HaveOccurred())
			Expect(items).To(HaveLen(1), folder)
			Expect(items[0].Name).To(Equal(expected), folder)
		}
	})

	It("carries a topic's assignee", func() {
		items, err := newOperation().Execute(
			context.Background(), "/vault", "personal", "23 Topics", nil, true, "", "", false,
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(items[0].Assignee).To(Equal("ben"))
	})

	It("refuses a folder that is none of the three", func() {
		_, err := newOperation().Execute(
			context.Background(), "/vault", "personal", "99 Elsewhere", nil, true, "", "", false,
		)
		Expect(err).To(HaveOccurred())
	})
})

var _ = Describe("Source.PendingWrites", func() {
	var (
		clock  libtime.CurrentDateTime
		client *fakeClient
		source *Source
	)
	BeforeEach(func() {
		clock = libtime.NewCurrentDateTime()
		clock.SetNow(libtime.DateTime(time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)))
		client = &fakeClient{
			tasks:  []Task{{Title: "T", Vault: "v", Status: "next"}},
			goals:  []Goal{{Title: "G", Vault: "v", Status: "next"}},
			topics: []Topic{{Title: "P", Vault: "v", Status: "next"}},
		}
		source = NewSource(client, clock)
		Expect(source.poll(context.Background())).To(Succeed())
	})
	advance := func(d time.Duration) {
		clock.SetNow(libtime.DateTime(clock.Now().Time().Add(d)))
	}

	It("reports a recorded write while the raw row disagrees, for every kind", func() {
		source.RecordPending("v", KindTask, "T", PendingFields{Status: strPtr("in_progress")})
		source.RecordPending("v", KindGoal, "G", PendingFields{Flag: boolPtr(true)})
		source.RecordPending("v", KindTopic, "P", PendingFields{Phase: strPtr("execution")})

		Expect(source.PendingWrites()).To(Equal([]PendingWrite{
			{Vault: "v", Kind: KindGoal, ID: "G"},
			{Vault: "v", Kind: KindTask, ID: "T"},
			{Vault: "v", Kind: KindTopic, ID: "P"},
		}))
		// The read does not consume the entries.
		Expect(source.pending.Len()).To(Equal(3))
		Expect(source.pending.Apply("v", KindTask, "T", OverlayValues{Status: "next"}).Status).
			To(Equal("in_progress"))
	})

	It("stops reporting once the agreeing row change is applied, with no list read in between", func() {
		source.RecordPending("v", KindTask, "T", PendingFields{Status: strPtr("in_progress")})
		Expect(source.PendingWrites()).To(HaveLen(1))

		Expect(source.ApplyRowChange(context.Background(), RowChange{
			Vault: "v",
			Kind:  KindTask,
			ID:    "T",
			Item:  []byte(`{"title":"T","vault":"v","status":"in_progress"}`),
		})).To(Succeed())

		Expect(source.PendingWrites()).To(BeEmpty())
		// The overlay entry is still there: the raw row alone decided it.
		Expect(source.pending.Len()).To(Equal(1))
	})

	It("stops reporting goals and topics once their agreeing row change is applied", func() {
		source.RecordPending("v", KindGoal, "G", PendingFields{Flag: boolPtr(true)})
		source.RecordPending("v", KindTopic, "P", PendingFields{Phase: strPtr("execution")})
		Expect(source.PendingWrites()).To(HaveLen(2))

		Expect(source.ApplyRowChange(context.Background(), RowChange{
			Vault: "v",
			Kind:  KindGoal,
			ID:    "G",
			Item:  []byte(`{"title":"G","vault":"v","flag":true}`),
		})).To(Succeed())
		Expect(source.ApplyRowChange(context.Background(), RowChange{
			Vault: "v",
			Kind:  KindTopic,
			ID:    "P",
			Item:  []byte(`{"title":"P","vault":"v","phase":"execution"}`),
		})).To(Succeed())

		Expect(source.PendingWrites()).To(BeEmpty())
	})

	It("does not report a write whose raw row is missing", func() {
		source.RecordPending("v", KindTask, "Missing", PendingFields{Flag: boolPtr(true)})
		Expect(source.PendingWrites()).To(BeEmpty())
	})

	It("does not report a write after its TTL", func() {
		source.RecordPending("v", KindTask, "T", PendingFields{Status: strPtr("in_progress")})
		advance(DefaultPendingTTL)
		Expect(source.PendingWrites()).To(BeEmpty())
	})

	It("still reports a write during an outage longer than the TTL", func() {
		source.RecordPending("v", KindTask, "T", PendingFields{Status: strPtr("in_progress")})
		source.setStreamDown(true)
		advance(10 * DefaultPendingTTL)
		Expect(source.PendingWrites()).To(HaveLen(1))
	})
})
