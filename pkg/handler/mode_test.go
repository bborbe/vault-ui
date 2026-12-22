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

var _ = Describe("the mode route", func() {
	It("writes the requested mode value and answers 202", func() {
		var gotReq api.UpdateModeRequest
		recorder := doRequest(
			handler.NewModeHandler(&fakeMutations{
				updateMode: func(
					_ context.Context, _, _ string, req api.UpdateModeRequest,
				) (api.ModeUpdateResponse, error) {
					gotReq = req
					return api.ModeUpdateResponse{
						Status: "success", TaskID: "TaskOne", Mode: "interactive",
					}, nil
				},
			}, "task"), http.MethodPatch, "/api/tasks/TaskOne/mode?vault=personal",
			`{"mode":"interactive"}`,
		)
		Expect(recorder.Code).To(Equal(http.StatusAccepted))
		Expect(recorder.Body.String()).To(ContainSubstring(`"mode":"interactive"`))
		Expect(gotReq.Mode).To(Equal("interactive"))
		Expect(gotReq.Kind).To(Equal("task"))
	})

	It("reads the route's own path var and overrides a client-supplied kind", func() {
		var gotKind, gotID, gotMode string
		router := mux.NewRouter()
		router.Methods(http.MethodPatch).Path("/api/goals/{goal_id}/mode").
			Handler(handler.NewModeHandler(&fakeMutations{
				updateMode: func(
					_ context.Context, _, id string, req api.UpdateModeRequest,
				) (api.ModeUpdateResponse, error) {
					gotKind, gotID, gotMode = req.Kind, id, req.Mode
					return api.ModeUpdateResponse{
						Status: "success", TaskID: id, Mode: req.Mode,
					}, nil
				},
			}, "goal"))
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(
			http.MethodPatch, "/api/goals/GoalOne/mode?vault=personal",
			strings.NewReader(`{"kind":"task","mode":"headless"}`),
		)
		request.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(recorder, request)
		Expect(recorder.Code).To(Equal(http.StatusAccepted))
		Expect(gotKind).To(Equal("goal"))
		Expect(gotID).To(Equal("GoalOne"))
		Expect(gotMode).To(Equal("headless"))
	})
})
