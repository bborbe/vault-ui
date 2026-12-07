// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/gorilla/mux"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/handler"
	"github.com/bborbe/vault-ui/pkg/mutations"
)

// doRequest issues a request against a single handler with the given body.
func doRequest(
	handler http.Handler, method, target, body string,
) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)
	return recorder
}

var _ = Describe("Mutation handlers", func() {
	Describe("required vault query parameter", func() {
		DescribeTable("422s every task and goal route without vault",
			func(handler http.Handler, method, target string) {
				recorder := doRequest(handler, method, target, "{}")
				Expect(recorder.Code).To(Equal(http.StatusUnprocessableEntity))
				Expect(recorder.Body.String()).To(ContainSubstring(`["query","vault"]`))
			},
			Entry("run task", handler.NewRunTaskHandler(&fakeMutations{}),
				http.MethodPost, "/api/tasks/TaskOne/run"),
			Entry("jump task", handler.NewJumpTaskHandler(&fakeMutations{}),
				http.MethodPost, "/api/tasks/TaskOne/jump"),
			Entry("jump goal", handler.NewJumpGoalHandler(&fakeMutations{}),
				http.MethodPost, "/api/goals/GoalOne/jump"),
			Entry("jump topic", handler.NewJumpTopicHandler(&fakeMutations{}),
				http.MethodPost, "/api/topics/TopicOne/jump"),
			Entry("take-over task", handler.NewTakeOverTaskHandler(&fakeMutations{}),
				http.MethodPost, "/api/tasks/TaskOne/take-over"),
			Entry("resume task command", handler.NewResumeTaskCommandHandler(&fakeMutations{}),
				http.MethodGet, "/api/tasks/TaskOne/resume-command"),
			Entry("run goal", handler.NewRunGoalHandler(&fakeMutations{}),
				http.MethodPost, "/api/goals/GoalOne/run"),
			Entry("take-over goal", handler.NewTakeOverGoalHandler(&fakeMutations{}),
				http.MethodPost, "/api/goals/GoalOne/take-over"),
			Entry("run topic", handler.NewRunTopicHandler(&fakeMutations{}),
				http.MethodPost, "/api/topics/TopicOne/run"),
			Entry("take-over topic", handler.NewTakeOverTopicHandler(&fakeMutations{}),
				http.MethodPost, "/api/topics/TopicOne/take-over"),
			Entry("execute task command", handler.NewExecuteTaskCommandHandler(&fakeMutations{}),
				http.MethodPost, "/api/tasks/TaskOne/execute-command"),
			Entry("assign task", handler.NewAssignTaskHandler(&fakeMutations{}),
				http.MethodPatch, "/api/tasks/TaskOne/assign-to-me"),
			Entry("task phase", handler.NewPhaseHandler(&fakeMutations{}, "task"),
				http.MethodPatch, "/api/tasks/TaskOne/phase"),
			Entry("goal phase", handler.NewPhaseHandler(&fakeMutations{}, "goal"),
				http.MethodPatch, "/api/goals/GoalOne/phase"),
			Entry("topic status", handler.NewTopicStatusHandler(&fakeMutations{}),
				http.MethodPatch, "/api/topics/TopicOne/status"),
			Entry("execute topic command", handler.NewExecuteTopicCommandHandler(&fakeMutations{}),
				http.MethodPost, "/api/topics/TopicOne/execute-command"),
			Entry("assign topic", handler.NewAssignTopicHandler(&fakeMutations{}),
				http.MethodPatch, "/api/topics/TopicOne/assign-to-me"),
			Entry("clear topic session", handler.NewClearTopicSessionHandler(&fakeMutations{}),
				http.MethodDelete, "/api/topics/TopicOne/session"),
			Entry("topic phase", handler.NewPhaseHandler(&fakeMutations{}, "topic"),
				http.MethodPatch, "/api/topics/TopicOne/phase"),
			Entry("task flag", handler.NewFlagHandler(&fakeMutations{}, "task"),
				http.MethodPatch, "/api/tasks/TaskOne/flag"),
			Entry("goal flag", handler.NewFlagHandler(&fakeMutations{}, "goal"),
				http.MethodPatch, "/api/goals/GoalOne/flag"),
			Entry("topic flag", handler.NewFlagHandler(&fakeMutations{}, "topic"),
				http.MethodPatch, "/api/topics/TopicOne/flag"),
			Entry("task status", handler.NewTaskStatusHandler(&fakeMutations{}),
				http.MethodPatch, "/api/tasks/TaskOne/status"),
			Entry("goal status", handler.NewGoalStatusHandler(&fakeMutations{}),
				http.MethodPatch, "/api/goals/GoalOne/status"),
			Entry("goal execute command", handler.NewExecuteGoalCommandHandler(&fakeMutations{}),
				http.MethodPost, "/api/goals/GoalOne/execute-command"),
			Entry("assign goal", handler.NewAssignGoalHandler(&fakeMutations{}),
				http.MethodPatch, "/api/goals/GoalOne/assign-to-me"),
			Entry("clear task session", handler.NewClearTaskSessionHandler(&fakeMutations{}),
				http.MethodDelete, "/api/tasks/TaskOne/session"),
			Entry("clear goal session", handler.NewClearGoalSessionHandler(&fakeMutations{}),
				http.MethodDelete, "/api/goals/GoalOne/session"),
			Entry("set task session", handler.NewSetTaskSessionHandler(&fakeMutations{}),
				http.MethodPatch, "/api/tasks/TaskOne/session"),
		)
	})

	It("422s an out-of-enum status before any vault operation", func() {
		called := false
		recorder := doRequest(
			handler.NewTaskStatusHandler(&fakeMutations{
				updateTaskStatus: func(
					context.Context, string, string, api.UpdateStatusRequest,
				) (api.StatusUpdateResponse, error) {
					called = true
					return api.StatusUpdateResponse{}, nil
				},
			}), http.MethodPatch, "/api/tasks/TaskOne/status?vault=personal",
			`{"status":"bogus"}`,
		)
		Expect(recorder.Code).To(Equal(http.StatusUnprocessableEntity))
		Expect(recorder.Body.String()).To(ContainSubstring("literal_error"))
		Expect(called).To(BeFalse())
	})

	It("propagates a mutation HTTPError verbatim", func() {
		recorder := doRequest(
			handler.NewTaskStatusHandler(&fakeMutations{
				updateTaskStatus: func(
					context.Context, string, string, api.UpdateStatusRequest,
				) (api.StatusUpdateResponse, error) {
					return api.StatusUpdateResponse{}, &mutations.HTTPError{
						Status: http.StatusBadRequest, Detail: "task_id must not start with '-'",
					}
				},
			}), http.MethodPatch, "/api/tasks/-bad/status?vault=personal",
			`{"status":"backlog"}`,
		)
		Expect(recorder.Code).To(Equal(http.StatusBadRequest))
		Expect(recorder.Body.String()).To(ContainSubstring("must not start with"))
	})

	It("200s the resolved resume command for a task with a session", func() {
		recorder := doRequest(
			handler.NewResumeTaskCommandHandler(&fakeMutations{
				resumeTaskCommand: func(
					_ context.Context, _, _ string,
				) (api.SessionResponse, error) {
					return api.SessionResponse{
						SessionID:  "sess-1",
						Command:    "/s/cc-private-claude --resume sess-1",
						WorkingDir: "/vaults/personal",
						TaskTitle:  "Task One",
					}, nil
				},
			}), http.MethodGet, "/api/tasks/TaskOne/resume-command?vault=personal", "",
		)
		Expect(recorder.Code).To(Equal(http.StatusOK))
		Expect(recorder.Body.String()).
			To(ContainSubstring("/s/cc-private-claude --resume sess-1"))
	})

	It("propagates the 400 for a task with no session", func() {
		recorder := doRequest(
			handler.NewResumeTaskCommandHandler(&fakeMutations{
				resumeTaskCommand: func(
					context.Context, string, string,
				) (api.SessionResponse, error) {
					return api.SessionResponse{}, &mutations.HTTPError{
						Status: http.StatusBadRequest,
						Detail: "Task has no Claude session to resume: TaskOne",
					}
				},
			}), http.MethodGet, "/api/tasks/TaskOne/resume-command?vault=personal", "",
		)
		Expect(recorder.Code).To(Equal(http.StatusBadRequest))
		Expect(recorder.Body.String()).To(ContainSubstring("no Claude session"))
	})

	It("204s a successful jump", func() {
		recorder := doRequest(
			handler.NewJumpTaskHandler(&fakeMutations{
				jumpTask: func(_ context.Context, _, _ string, _ bool) error { return nil },
			}), http.MethodPost, "/api/tasks/TaskOne/jump?vault=personal", "",
		)
		Expect(recorder.Code).To(Equal(http.StatusNoContent))
		Expect(recorder.Body.String()).To(BeEmpty())
	})

	It("204s a successful goal jump", func() {
		recorder := doRequest(
			handler.NewJumpGoalHandler(&fakeMutations{
				jumpGoal: func(_ context.Context, _, _ string, _ bool) error { return nil },
			}), http.MethodPost, "/api/goals/GoalOne/jump?vault=personal", "",
		)
		Expect(recorder.Code).To(Equal(http.StatusNoContent))
		Expect(recorder.Body.String()).To(BeEmpty())
	})

	It("204s a successful topic jump", func() {
		recorder := doRequest(
			handler.NewJumpTopicHandler(&fakeMutations{
				jumpTopic: func(_ context.Context, _, _ string, _ bool) error { return nil },
			}), http.MethodPost, "/api/topics/TopicOne/jump?vault=personal", "",
		)
		Expect(recorder.Code).To(Equal(http.StatusNoContent))
		Expect(recorder.Body.String()).To(BeEmpty())
	})

	It("passes the same-origin verdict to the jump service", func() {
		var gotSameOrigin bool
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(
			http.MethodPost, "/api/tasks/TaskOne/jump?vault=personal", nil,
		)
		request.Header.Set("Origin", "http://evil.example")
		handler.NewJumpTaskHandler(&fakeMutations{
			jumpTask: func(_ context.Context, _, _ string, sameOrigin bool) error {
				gotSameOrigin = sameOrigin
				return &mutations.HTTPError{Status: http.StatusForbidden, Detail: "cross-origin"}
			},
		}).ServeHTTP(recorder, request)
		Expect(gotSameOrigin).To(BeFalse())
		Expect(recorder.Code).To(Equal(http.StatusForbidden))
	})

	It("writes the flag body", func() {
		recorder := doRequest(
			handler.NewFlagHandler(&fakeMutations{
				updateFlag: func(
					_ context.Context, _, _ string, req api.UpdateFlagRequest,
				) (api.FlagUpdateResponse, error) {
					return api.FlagUpdateResponse{Status: "success", TaskID: "TaskOne", Flag: true}, nil
				},
			}, "task"), http.MethodPatch, "/api/tasks/TaskOne/flag?vault=personal", `{}`,
		)
		Expect(recorder.Code).To(Equal(http.StatusAccepted))
		Expect(recorder.Body.String()).To(ContainSubstring(`"flag":true`))
	})

	It("reads the route's own path var and overrides a client-supplied kind", func() {
		// The route pattern is what supplies the id, and the kind must come from
		// the route — never from the body, which a client controls.
		var gotKind, gotID string
		router := mux.NewRouter()
		router.Methods(http.MethodPatch).Path("/api/goals/{goal_id}/flag").
			Handler(handler.NewFlagHandler(&fakeMutations{
				updateFlag: func(
					_ context.Context, _, id string, req api.UpdateFlagRequest,
				) (api.FlagUpdateResponse, error) {
					gotKind, gotID = req.Kind, id
					return api.FlagUpdateResponse{Status: "success", TaskID: id, Flag: true}, nil
				},
			}, "goal"))
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(
			http.MethodPatch, "/api/goals/GoalOne/flag?vault=personal",
			strings.NewReader(`{"kind":"task","flag":true}`),
		)
		request.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(recorder, request)
		Expect(recorder.Code).To(Equal(http.StatusAccepted))
		Expect(gotKind).To(Equal("goal"))
		Expect(gotID).To(Equal("GoalOne"))
	})

	It("reads topic_id on the topic flag route", func() {
		var gotKind, gotID string
		router := mux.NewRouter()
		router.Methods(http.MethodPatch).Path("/api/topics/{topic_id}/flag").
			Handler(handler.NewFlagHandler(&fakeMutations{
				updateFlag: func(
					_ context.Context, _, id string, req api.UpdateFlagRequest,
				) (api.FlagUpdateResponse, error) {
					gotKind, gotID = req.Kind, id
					return api.FlagUpdateResponse{Status: "success", TaskID: id, Flag: true}, nil
				},
			}, "topic"))
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(
			http.MethodPatch, "/api/topics/TopicOne/flag?vault=personal",
			strings.NewReader(`{"flag":true}`),
		)
		request.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(recorder, request)
		Expect(recorder.Code).To(Equal(http.StatusAccepted))
		Expect(gotKind).To(Equal("topic"))
		Expect(gotID).To(Equal("TopicOne"))
	})

	It("writes the assign-to-me body", func() {
		recorder := doRequest(
			handler.NewAssignTaskHandler(&fakeMutations{
				assignTaskToMe: func(_ context.Context, _, _ string) (api.AssignResponse, error) {
					return api.AssignResponse{
						Status: "success", TaskID: "TaskOne", Assignee: "fixtureuser",
					}, nil
				},
			}), http.MethodPatch, "/api/tasks/TaskOne/assign-to-me?vault=personal", "",
		)
		Expect(recorder.Code).To(Equal(http.StatusAccepted))
		Expect(recorder.Body.String()).To(ContainSubstring(`"assignee":"fixtureuser"`))
	})

	It("writes the session-clear body", func() {
		recorder := doRequest(
			handler.NewClearTaskSessionHandler(&fakeMutations{
				clearTaskSession: func(
					_ context.Context, _, _ string,
				) (api.SessionClearResponse, error) {
					return api.SessionClearResponse{Status: "success", TaskID: "TaskOne"}, nil
				},
			}), http.MethodDelete, "/api/tasks/TaskOne/session?vault=personal", "",
		)
		Expect(recorder.Code).To(Equal(http.StatusAccepted))
		Expect(recorder.Body.String()).To(ContainSubstring(`"status":"success"`))
	})

	It("writes the config-reload body", func() {
		recorder := doRequest(
			handler.NewConfigReloadHandler(&fakeMutations{
				reloadConfig: func(context.Context) (api.ConfigReloadResponse, error) {
					return api.ConfigReloadResponse{
						Vaults: []string{"personal"}, Watchers: []string{"personal"},
					}, nil
				},
			}), http.MethodPost, "/api/config/reload", "",
		)
		Expect(recorder.Code).To(Equal(http.StatusOK))
		Expect(recorder.Body.String()).To(ContainSubstring(`"watchers":["personal"]`))
	})
})

var _ = Describe("Mutation handler success paths", func() {
	emptySession := api.SessionResponse{
		SessionID: "s", Command: "c", WorkingDir: "w", TaskTitle: "t",
	}
	DescribeTable("200s the mutating routes",
		func(handler http.Handler, method, target, body string, want int) {
			recorder := doRequest(handler, method, target, body)
			Expect(recorder.Code).To(Equal(want))
		},
		Entry("run task", handler.NewRunTaskHandler(&fakeMutations{
			runTask: func(context.Context, string, string) (api.SessionResponse, error) {
				return emptySession, nil
			},
		}), http.MethodPost, "/api/tasks/TaskOne/run?vault=personal", "", http.StatusOK),
		Entry("take-over task", handler.NewTakeOverTaskHandler(&fakeMutations{
			takeOverTask: func(context.Context, string, string) (api.SessionResponse, error) {
				return emptySession, nil
			},
		}), http.MethodPost, "/api/tasks/TaskOne/take-over?vault=personal", "", http.StatusOK),
		Entry("run goal", handler.NewRunGoalHandler(&fakeMutations{
			runGoal: func(context.Context, string, string) (api.SessionResponse, error) {
				return emptySession, nil
			},
		}), http.MethodPost, "/api/goals/GoalOne/run?vault=personal", "", http.StatusOK),
		Entry("take-over goal", handler.NewTakeOverGoalHandler(&fakeMutations{
			takeOverGoal: func(context.Context, string, string) (api.SessionResponse, error) {
				return emptySession, nil
			},
		}), http.MethodPost, "/api/goals/GoalOne/take-over?vault=personal", "", http.StatusOK),
		Entry("run topic", handler.NewRunTopicHandler(&fakeMutations{
			runTopic: func(context.Context, string, string) (api.SessionResponse, error) {
				return emptySession, nil
			},
		}), http.MethodPost, "/api/topics/TopicOne/run?vault=personal", "", http.StatusOK),
		Entry("take-over topic", handler.NewTakeOverTopicHandler(&fakeMutations{
			takeOverTopic: func(context.Context, string, string) (api.SessionResponse, error) {
				return emptySession, nil
			},
		}), http.MethodPost, "/api/topics/TopicOne/take-over?vault=personal", "", http.StatusOK),
		Entry("execute task command", handler.NewExecuteTaskCommandHandler(&fakeMutations{
			executeTaskCommand: func(
				context.Context, string, string, api.ExecuteCommandRequest,
			) (api.SessionResponse, error) {
				return emptySession, nil
			},
		}), http.MethodPost, "/api/tasks/TaskOne/execute-command?vault=personal",
			`{"command":"complete-task"}`, http.StatusOK),
		Entry("goal execute command", handler.NewExecuteGoalCommandHandler(&fakeMutations{
			executeGoalCommand: func(
				context.Context, string, string, api.ExecuteCommandRequest,
			) (api.GoalCommandResponse, error) {
				return api.GoalCommandResponse{Status: "success"}, nil
			},
		}), http.MethodPost, "/api/goals/GoalOne/execute-command?vault=personal",
			`{"command":"complete-goal"}`, http.StatusOK),
	)

	DescribeTable("202s the queued routes",
		func(handler http.Handler, method, target, body string, want int) {
			recorder := doRequest(handler, method, target, body)
			Expect(recorder.Code).To(Equal(want))
		},
		Entry("task phase", handler.NewPhaseHandler(&fakeMutations{
			updatePhase: func(
				context.Context, string, string, string, api.UpdatePhaseRequest,
			) (api.PhaseUpdateResponse, error) {
				return api.PhaseUpdateResponse{Status: "success"}, nil
			},
		}, "task"), http.MethodPatch, "/api/tasks/TaskOne/phase?vault=personal",
			`{"phase":"execution"}`, http.StatusAccepted),
		Entry("goal phase", handler.NewPhaseHandler(&fakeMutations{
			updatePhase: func(
				context.Context, string, string, string, api.UpdatePhaseRequest,
			) (api.PhaseUpdateResponse, error) {
				return api.PhaseUpdateResponse{Status: "success"}, nil
			},
		}, "goal"), http.MethodPatch, "/api/goals/GoalOne/phase?vault=personal",
			`{"phase":"execution"}`, http.StatusAccepted),
		Entry("topic phase", handler.NewPhaseHandler(&fakeMutations{
			updatePhase: func(
				context.Context, string, string, string, api.UpdatePhaseRequest,
			) (api.PhaseUpdateResponse, error) {
				return api.PhaseUpdateResponse{Status: "success"}, nil
			},
		}, "topic"), http.MethodPatch, "/api/topics/TopicOne/phase?vault=personal",
			`{"phase":"execution"}`, http.StatusAccepted),
		Entry("goal status", handler.NewGoalStatusHandler(&fakeMutations{
			updateGoalStatus: func(
				context.Context, string, string, api.UpdateStatusRequest,
			) (api.StatusUpdateResponse, error) {
				return api.StatusUpdateResponse{Status: "success"}, nil
			},
		}), http.MethodPatch, "/api/goals/GoalOne/status?vault=personal",
			`{"status":"hold"}`, http.StatusAccepted),
		Entry("assign goal", handler.NewAssignGoalHandler(&fakeMutations{
			assignGoalToMe: func(context.Context, string, string) (api.AssignResponse, error) {
				return api.AssignResponse{Status: "success"}, nil
			},
		}), http.MethodPatch, "/api/goals/GoalOne/assign-to-me?vault=personal", "",
			http.StatusAccepted),
		Entry("clear goal session", handler.NewClearGoalSessionHandler(&fakeMutations{
			clearGoalSession: func(context.Context, string, string) (api.SessionClearResponse, error) {
				return api.SessionClearResponse{Status: "success"}, nil
			},
		}), http.MethodDelete, "/api/goals/GoalOne/session?vault=personal", "",
			http.StatusAccepted),
		Entry("set task session", handler.NewSetTaskSessionHandler(&fakeMutations{
			setTaskSession: func(
				context.Context, string, string, api.UpdateSessionRequest,
			) (api.SessionSetResponse, error) {
				return api.SessionSetResponse{Status: "success"}, nil
			},
		}), http.MethodPatch, "/api/tasks/TaskOne/session?vault=personal",
			`{"claude_session_id":"x"}`, http.StatusAccepted),
	)

	It("500s an unclassified service error", func() {
		recorder := doRequest(
			handler.NewFlagHandler(&fakeMutations{
				updateFlag: func(
					context.Context, string, string, api.UpdateFlagRequest,
				) (api.FlagUpdateResponse, error) {
					return api.FlagUpdateResponse{}, errors.New("boom")
				},
			}, "task"), http.MethodPatch, "/api/tasks/TaskOne/flag?vault=personal", `{}`,
		)
		Expect(recorder.Code).To(Equal(http.StatusInternalServerError))
	})

	It("422s a malformed body", func() {
		recorder := doRequest(
			handler.NewFlagHandler(&fakeMutations{
				updateFlag: func(
					context.Context, string, string, api.UpdateFlagRequest,
				) (api.FlagUpdateResponse, error) {
					return api.FlagUpdateResponse{}, nil
				},
			}, "task"), http.MethodPatch, "/api/tasks/TaskOne/flag?vault=personal", `{`,
		)
		Expect(recorder.Code).To(Equal(http.StatusUnprocessableEntity))
	})
})
