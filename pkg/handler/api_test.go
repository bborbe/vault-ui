// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing/fstest"

	"github.com/gorilla/mux"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/board"
	"github.com/bborbe/vault-ui/pkg/events"
	"github.com/bborbe/vault-ui/pkg/handler"
	"github.com/bborbe/vault-ui/pkg/mutations"
	"github.com/bborbe/vault-ui/pkg/pageview"
	"github.com/bborbe/vault-ui/pkg/vaultapi"
)

// stubVaultsProvider returns no vaults; the page routes are not exercised by
// the API router specs, so the page service only needs to satisfy the signature.
type stubVaultsProvider struct{}

func (stubVaultsProvider) Vaults(context.Context) ([]board.Vault, error) { return nil, nil }

// stubPageSource returns no page data for the same reason.
type stubPageSource struct{}

func (stubPageSource) Page(
	context.Context, string, string,
) (*vaultapi.Page, error) {
	return nil, nil
}

func (stubPageSource) Backlinks(
	context.Context, string, string,
) ([]vaultapi.Backlink, error) {
	return nil, nil
}

// newStubPageService returns a page service over the empty stubs above.
func newStubPageService() pageview.Service {
	return pageview.NewService(stubVaultsProvider{}, stubPageSource{})
}

type fakeBoard struct {
	vaults      []api.VaultResponse
	assignees   api.AssigneesResponse
	tasks       []api.TaskResponse
	taskBody    board.TaskListBody
	goals       []api.GoalResponse
	topics      []api.TopicResponse
	topic       api.TopicDetailResponse
	runningRead api.RunningReadResponse
	err         error

	// unavailableVaults is what the source-status route reports as
	// unavailable_vaults.
	unavailableVaults []string
	// indexingVaults is what the same route reports as indexing_vaults.
	indexingVaults []string
	// degraded is what the source-status route reports as degraded.
	degraded bool
	// pendingWrites is what the pending-writes route reports.
	pendingWrites []api.PendingWriteResponse

	gotVaults       []string
	gotTaskQuery    board.TaskQuery
	gotGoalQuery    board.GoalQuery
	gotTopicQuery   board.TopicQuery
	gotTopicVault   string
	gotTopicID      string
	gotRunningVault string
	gotRunningKind  string
	gotRunningID    string
}

func (f *fakeBoard) ListVaults(_ context.Context) ([]api.VaultResponse, error) {
	return f.vaults, f.err
}

func (f *fakeBoard) SourceUnavailable() bool { return false }

func (f *fakeBoard) SourceDegraded() bool { return f.degraded }

func (f *fakeBoard) SourceStarting() bool { return false }

func (f *fakeBoard) SourceUnavailableVaults() []string { return f.unavailableVaults }

func (f *fakeBoard) SourceIndexingVaults() []string { return f.indexingVaults }

func (f *fakeBoard) PendingWrites(context.Context) ([]api.PendingWriteResponse, error) {
	return f.pendingWrites, f.err
}

func (f *fakeBoard) ListAssignees(_ context.Context, vaults []string) (api.AssigneesResponse, error) {
	f.gotVaults = vaults
	return f.assignees, f.err
}

func (f *fakeBoard) ListTasks(_ context.Context, query board.TaskQuery) ([]api.TaskResponse, error) {
	f.gotTaskQuery = query
	return f.tasks, f.err
}

func (f *fakeBoard) ListTasksBody(
	_ context.Context, query board.TaskQuery,
) (board.TaskListBody, error) {
	f.gotTaskQuery = query
	if f.err != nil {
		return board.TaskListBody{}, f.err
	}
	return f.taskBody, nil
}

func (f *fakeBoard) ListGoals(_ context.Context, query board.GoalQuery) ([]api.GoalResponse, error) {
	f.gotGoalQuery = query
	return f.goals, f.err
}

func (f *fakeBoard) ListTopics(
	_ context.Context, query board.TopicQuery,
) ([]api.TopicResponse, error) {
	f.gotTopicQuery = query
	return f.topics, f.err
}

func (f *fakeBoard) ShowTopic(
	_ context.Context,
	vault, topicID string,
) (api.TopicDetailResponse, error) {
	f.gotTopicVault = vault
	f.gotTopicID = topicID
	return f.topic, f.err
}

func (f *fakeBoard) RunningRead(
	_ context.Context, vault, kind, id string,
) (api.RunningReadResponse, error) {
	f.gotRunningVault = vault
	f.gotRunningKind = kind
	f.gotRunningID = id
	return f.runningRead, f.err
}

func newRouter(fake *fakeBoard) http.Handler {
	return newRouterWithMutations(fake, &fakeMutations{})
}

// newRouterWithMutations builds the full router with the given mutation service.
func newRouterWithMutations(fake *fakeBoard, m mutations.Service) http.Handler {
	staticFS := fstest.MapFS{
		"index.html": {Data: []byte("<html>index</html>")},
		"app.js":     {Data: []byte("console.log('app')")},
		"style.css":  {Data: []byte("body{}")},
	}
	return handler.CreateHTTPRouter(
		fake, m, staticFS, events.NewHub(), newStubPageService(), nil, nil,
	)
}

func doGet(router http.Handler, target string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, target, nil))
	return recorder
}

func decodeDetail(body io.Reader) string {
	var detail api.DetailResponse
	_ = json.NewDecoder(body).Decode(&detail)
	return detail.Detail
}

var _ = Describe("API router", func() {
	var fake *fakeBoard
	var router http.Handler

	BeforeEach(func() {
		fake = &fakeBoard{
			vaults:    []api.VaultResponse{},
			tasks:     []api.TaskResponse{},
			taskBody:  board.TaskListBody{Identity: []byte("[]"), Gzipped: []byte("[]")},
			goals:     []api.GoalResponse{},
			topics:    []api.TopicResponse{},
			assignees: api.AssigneesResponse{Named: []string{}},
		}
		router = newRouter(fake)
	})

	DescribeTable("serves the read routes",
		func(target string, status int, assert func(*httptest.ResponseRecorder)) {
			recorder := doGet(router, target)
			Expect(recorder.Code).To(Equal(status))
			assert(recorder)
		},
		Entry("vaults", "/api/vaults", http.StatusOK, func(r *httptest.ResponseRecorder) {
			Expect(r.Body.String()).To(Equal("[]"))
		}),
		Entry("assignees", "/api/assignees", http.StatusOK, func(r *httptest.ResponseRecorder) {
			Expect(r.Body.String()).To(ContainSubstring("has_unassigned"))
		}),
		Entry("tasks", "/api/tasks", http.StatusOK, func(r *httptest.ResponseRecorder) {
			Expect(r.Body.String()).To(Equal("[]"))
		}),
		Entry("goals", "/api/goals", http.StatusOK, func(r *httptest.ResponseRecorder) {
			Expect(r.Body.String()).To(Equal("[]"))
		}),
		Entry("topics", "/api/topics", http.StatusOK, func(r *httptest.ResponseRecorder) {
			Expect(r.Body.String()).To(Equal("[]"))
		}),
		Entry("topic detail", "/api/topics/TopicOne?vault=personal", http.StatusOK,
			func(r *httptest.ResponseRecorder) {
				Expect(r.Body.String()).To(ContainSubstring("unresolved"))
			}),
		Entry("pending writes", "/api/pending-writes", http.StatusOK,
			func(r *httptest.ResponseRecorder) {
				Expect(r.Body.String()).To(ContainSubstring("pending_writes"))
			}),
	)

	It("registers the task resume-command route", func() {
		var gotVault, gotTaskID string
		routerWithMutations := newRouterWithMutations(fake, &fakeMutations{
			resumeTaskCommand: func(
				_ context.Context, vault, taskID string,
			) (api.SessionResponse, error) {
				gotVault, gotTaskID = vault, taskID
				return api.SessionResponse{
					SessionID: "sess-1",
					Command:   "/s/cc-private-claude --resume sess-1",
					TaskTitle: taskID,
				}, nil
			},
		})

		recorder := doGet(routerWithMutations, "/api/tasks/TaskOne/resume-command?vault=personal")

		Expect(recorder.Code).To(Equal(http.StatusOK))
		Expect(gotVault).To(Equal("personal"))
		Expect(gotTaskID).To(Equal("TaskOne"))
		Expect(recorder.Body.String()).
			To(ContainSubstring("/s/cc-private-claude --resume sess-1"))
	})

	It("passes the repeated vault query values through", func() {
		doGet(router, "/api/assignees?vault=a&vault=b")
		Expect(fake.gotVaults).To(Equal([]string{"a", "b"}))
	})

	It("passes every task query parameter through", func() {
		doGet(router, "/api/tasks?vault=a&status=x&phase=y&assignee=z&goal=g&upcoming_hours=12&session_live=true")
		Expect(fake.gotTaskQuery.Vaults).To(Equal([]string{"a"}))
		Expect(fake.gotTaskQuery.Statuses).To(Equal([]string{"x"}))
		Expect(fake.gotTaskQuery.Phases).To(Equal([]string{"y"}))
		Expect(fake.gotTaskQuery.Assignees).To(Equal([]string{"z"}))
		Expect(fake.gotTaskQuery.Goals).To(Equal([]string{"g"}))
		Expect(fake.gotTaskQuery.UpcomingHours).To(Equal(12))
		Expect(fake.gotTaskQuery.SessionLive).To(BeTrue())
	})

	It("passes the session_live filter through to the goals query", func() {
		doGet(router, "/api/goals?session_live=true")
		Expect(fake.gotGoalQuery.SessionLive).To(BeTrue())
	})

	It("passes the vault and session_live filter through to the topics query", func() {
		doGet(router, "/api/topics?vault=personal&session_live=true")
		Expect(fake.gotTopicQuery.Vaults).To(Equal([]string{"personal"}))
		Expect(fake.gotTopicQuery.SessionLive).To(BeTrue())
	})

	It("defaults upcoming_hours to 8", func() {
		doGet(router, "/api/tasks")
		Expect(fake.gotTaskQuery.UpcomingHours).To(Equal(8))
		Expect(fake.gotTaskQuery.SessionLive).To(BeFalse())
	})

	DescribeTable("rejects an invalid upcoming_hours with the FastAPI body",
		func(query, expectedType string) {
			recorder := doGet(router, "/api/tasks?upcoming_hours="+query)
			Expect(recorder.Code).To(Equal(http.StatusUnprocessableEntity))
			Expect(recorder.Body.String()).To(ContainSubstring(expectedType))
		},
		Entry("too large", "200", "less_than_equal"),
		Entry("negative", "-1", "greater_than_equal"),
		Entry("not a number", "abc", "int_parsing"),
	)

	It("requires vault on the topic detail route", func() {
		recorder := doGet(router, "/api/topics/TopicOne")
		Expect(recorder.Code).To(Equal(http.StatusUnprocessableEntity))
		Expect(recorder.Body.String()).To(ContainSubstring(`"type":"missing"`))
		Expect(recorder.Body.String()).To(ContainSubstring(`["query","vault"]`))
	})

	It("maps an unknown vault to 404 with the Python detail", func() {
		fake.err = board.UnknownVaultError{Vault: "Nope"}
		recorder := doGet(router, "/api/topics/TopicOne?vault=Nope")
		Expect(recorder.Code).To(Equal(http.StatusNotFound))
		Expect(decodeDetail(recorder.Body)).To(Equal("Unknown vault: Nope"))
	})

	It("maps a topic-not-found to 404", func() {
		fake.err = board.TopicNotFoundError{TopicID: "Missing"}
		recorder := doGet(router, "/api/topics/Missing?vault=personal")
		Expect(recorder.Code).To(Equal(http.StatusNotFound))
		Expect(decodeDetail(recorder.Body)).To(Equal("Topic not found: Missing"))
	})

	It("maps any other board failure to 500", func() {
		fake.err = errors.New("storage exploded")
		recorder := doGet(router, "/api/tasks")
		Expect(recorder.Code).To(Equal(http.StatusInternalServerError))
		Expect(decodeDetail(recorder.Body)).To(Equal("storage exploded"))
	})

	It("answers an unknown route with the FastAPI 404 body", func() {
		recorder := doGet(router, "/api/nope")
		Expect(recorder.Code).To(Equal(http.StatusNotFound))
		Expect(recorder.Body.String()).To(Equal(`{"detail":"Not Found"}`))
	})

	It("passes the topic id from the path", func() {
		doGet(router, "/api/topics/SomeTopic?vault=personal")
		Expect(fake.gotTopicID).To(Equal("SomeTopic"))
		Expect(fake.gotTopicVault).To(Equal("personal"))
	})

	Describe("the running read-back route", func() {
		It("serves one row's running state and mode", func() {
			fake.runningRead = api.RunningReadResponse{
				Running: true, RunningSet: true, Mode: "interactive", FlagSetBy: "operator",
			}
			recorder := doGet(router, "/api/tasks/TaskOne/running?vault=personal")
			Expect(recorder.Code).To(Equal(http.StatusOK))
			Expect(recorder.Body.String()).
				To(Equal(`{"running":true,"running_set":true,"mode":"interactive","flag_set_by":"operator"}`))
			Expect(fake.gotRunningVault).To(Equal("personal"))
			Expect(fake.gotRunningKind).To(Equal("task"))
			Expect(fake.gotRunningID).To(Equal("TaskOne"))
		})

		It("reads goals and topics through their own routes", func() {
			doGet(router, "/api/goals/GoalOne/running?vault=personal")
			Expect(fake.gotRunningKind).To(Equal("goal"))
			Expect(fake.gotRunningID).To(Equal("GoalOne"))
			doGet(router, "/api/topics/TopicOne/running?vault=personal")
			Expect(fake.gotRunningKind).To(Equal("topic"))
			Expect(fake.gotRunningID).To(Equal("TopicOne"))
		})

		It("says when a write to the row has not been applied yet", func() {
			var got []string
			pending := handler.NewRunningReadHandler(fake, &fakeMutations{
				writePending: func(vault, kind, itemID string) bool {
					got = []string{vault, kind, itemID}
					return true
				},
			}, "goal")
			withID := mux.NewRouter()
			withID.Path("/api/goals/{goal_id}/running").Handler(pending)
			recorder := doGet(withID, "/api/goals/GoalOne/running?vault=personal")
			Expect(recorder.Body.String()).To(ContainSubstring(`"write_pending":true`))
			Expect(got).To(Equal([]string{"personal", "goal", "GoalOne"}))
		})

		It("requires vault with 422", func() {
			recorder := doGet(router, "/api/tasks/TaskOne/running")
			Expect(recorder.Code).To(Equal(http.StatusUnprocessableEntity))
			Expect(recorder.Body.String()).To(ContainSubstring(`"type":"missing"`))
			Expect(recorder.Body.String()).To(ContainSubstring(`["query","vault"]`))
		})

		It("maps an unknown vault to 404", func() {
			fake.err = board.UnknownVaultError{Vault: "Nope"}
			recorder := doGet(router, "/api/tasks/TaskOne/running?vault=Nope")
			Expect(recorder.Code).To(Equal(http.StatusNotFound))
			Expect(decodeDetail(recorder.Body)).To(Equal("Unknown vault: Nope"))
		})

		It("maps a missing row to 404", func() {
			fake.err = board.RowNotFoundError{Kind: "task", ID: "Missing"}
			recorder := doGet(router, "/api/tasks/Missing/running?vault=personal")
			Expect(recorder.Code).To(Equal(http.StatusNotFound))
			Expect(decodeDetail(recorder.Body)).To(Equal("Row not found: Missing"))
		})
	})
})

var _ = Describe("Static serving", func() {
	var router http.Handler

	BeforeEach(func() {
		router = newRouter(&fakeBoard{})
	})

	DescribeTable("serves the frozen assets",
		func(target, expected string) {
			recorder := doGet(router, target)
			Expect(recorder.Code).To(Equal(http.StatusOK))
			Expect(recorder.Body.String()).To(Equal(expected))
		},
		Entry("index at root", "/", "<html>index</html>"),
		Entry("index explicit", "/index.html", "<html>index</html>"),
		Entry("app.js", "/app.js", "console.log('app')"),
		Entry("style.css", "/style.css", "body{}"),
	)

	It("ignores the cache-busting query string", func() {
		versioned := doGet(router, "/app.js?v=123")
		plain := doGet(router, "/app.js")
		Expect(versioned.Body.String()).To(Equal(plain.Body.String()))
	})

	DescribeTable("refuses path traversal",
		func(target string) {
			recorder := doGet(router, target)
			Expect(recorder.Code).To(Equal(http.StatusNotFound))
			Expect(recorder.Body.String()).To(Equal(`{"detail":"Not Found"}`))
		},
		Entry("parent", "/../config.yaml"),
		Entry("encoded parent", "/%2e%2e/config.yaml"),
		Entry("nested parent", "/static/../../config.yaml"),
	)

	It("refuses a missing asset", func() {
		recorder := doGet(router, "/missing.txt")
		Expect(recorder.Code).To(Equal(http.StatusNotFound))
	})
})
