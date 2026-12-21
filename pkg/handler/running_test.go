// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/gorilla/mux"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/api"
	"github.com/bborbe/vault-ui/pkg/handler"
)

var _ = Describe("the running route", func() {
	It("writes the requested running value and answers 202", func() {
		var gotReq api.UpdateRunningRequest
		recorder := doRequest(
			handler.NewRunningHandler(&fakeMutations{
				updateRunning: func(
					_ context.Context, _, _ string, req api.UpdateRunningRequest,
				) (api.RunningUpdateResponse, error) {
					gotReq = req
					return api.RunningUpdateResponse{
						Status: "success", TaskID: "TaskOne", Running: false, RunningSet: true,
					}, nil
				},
			}, "task"), http.MethodPatch, "/api/tasks/TaskOne/running?vault=personal",
			`{"running":false}`,
		)
		Expect(recorder.Code).To(Equal(http.StatusAccepted))
		Expect(recorder.Body.String()).To(ContainSubstring(`"running":false`))
		Expect(recorder.Body.String()).To(ContainSubstring(`"running_set":true`))
		Expect(gotReq.Running).NotTo(BeNil())
		Expect(*gotReq.Running).To(BeFalse())
		Expect(gotReq.Kind).To(Equal("task"))
	})

	It("reads the route's own path var and overrides a client-supplied kind", func() {
		var gotKind, gotID string
		router := mux.NewRouter()
		router.Methods(http.MethodPatch).Path("/api/goals/{goal_id}/running").
			Handler(handler.NewRunningHandler(&fakeMutations{
				updateRunning: func(
					_ context.Context, _, id string, req api.UpdateRunningRequest,
				) (api.RunningUpdateResponse, error) {
					gotKind, gotID = req.Kind, id
					return api.RunningUpdateResponse{
						Status: "success", TaskID: id, Running: true, RunningSet: true,
					}, nil
				},
			}, "goal"))
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(
			http.MethodPatch, "/api/goals/GoalOne/running?vault=personal",
			strings.NewReader(`{"kind":"task","running":true}`),
		)
		request.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(recorder, request)
		Expect(recorder.Code).To(Equal(http.StatusAccepted))
		Expect(gotKind).To(Equal("goal"))
		Expect(gotID).To(Equal("GoalOne"))
	})
})
