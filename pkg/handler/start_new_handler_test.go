// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/handler"
)

var _ = Describe("Run routes with expected_session_id", func() {
	It("dispatches to StartNewGoal when the body carries expected_session_id", func() {
		var gotExpected string
		fake := &fakeMutations{
			startNewGoal: func(
				_ context.Context, _, _, expected string,
			) (api.SessionResponse, error) {
				gotExpected = expected
				return api.SessionResponse{SessionID: "new-session"}, nil
			},
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(
			http.MethodPost,
			"/api/goals/g-1/run?vault=v",
			strings.NewReader(`{"expected_session_id":"old-session"}`),
		)
		handler.NewRunGoalHandler(fake).ServeHTTP(rec, req)
		Expect(rec.Code).To(Equal(http.StatusOK))
		Expect(gotExpected).To(Equal("old-session"))
	})

	It("dispatches to StartNewTask when the body carries expected_session_id", func() {
		var gotExpected string
		fake := &fakeMutations{
			startNewTask: func(
				_ context.Context, _, _, expected string,
			) (api.SessionResponse, error) {
				gotExpected = expected
				return api.SessionResponse{SessionID: "new-session"}, nil
			},
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(
			http.MethodPost,
			"/api/tasks/t-1/run?vault=v",
			strings.NewReader(`{"expected_session_id":"old-task-session"}`),
		)
		handler.NewRunTaskHandler(fake).ServeHTTP(rec, req)
		Expect(rec.Code).To(Equal(http.StatusOK))
		Expect(gotExpected).To(Equal("old-task-session"))
	})

	It("keeps a plain Run when the body is empty", func() {
		called := false
		fake := &fakeMutations{
			runGoal: func(context.Context, string, string) (api.SessionResponse, error) {
				called = true
				return api.SessionResponse{}, nil
			},
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/goals/g-1/run?vault=v", nil)
		handler.NewRunGoalHandler(fake).ServeHTTP(rec, req)
		Expect(rec.Code).To(Equal(http.StatusOK))
		Expect(called).To(BeTrue())
	})
})
