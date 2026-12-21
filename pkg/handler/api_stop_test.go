// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing/fstest"

	"github.com/gorilla/mux"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/events"
	"github.com/bborbe/vault-ui/pkg/handler"
	"github.com/bborbe/vault-ui/pkg/stop"
)

var _ = Describe("stop routes", func() {
	var wrapperBody string
	var wrapperStatus int
	var received map[string]any
	var wrapper *httptest.Server

	newRouter := func(baseURL string) http.Handler {
		return handler.CreateHTTPRouter(
			&fakeBoard{}, &fakeMutations{},
			fstest.MapFS{"index.html": {Data: []byte("<html></html>")}},
			events.NewHub(), newStubPageService(),
			stop.NewClient(baseURL, nil), nil,
		)
	}
	post := func(router http.Handler, target string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, target, nil))
		return recorder
	}

	BeforeEach(func() {
		wrapperStatus = http.StatusOK
		received = nil
		wrapper = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			Expect(r.URL.Path).To(Equal("/api/1.0/stop"))
			body, _ := io.ReadAll(r.Body)
			Expect(json.Unmarshal(body, &received)).To(Succeed())
			w.WriteHeader(wrapperStatus)
			_, _ = w.Write([]byte(wrapperBody))
		}))
	})
	AfterEach(func() { wrapper.Close() })

	DescribeTable("closed",
		func(path, kind, name string) {
			wrapperBody = `{"vault":"v","kind":"` + kind + `","name":"` + name + `","session_id":"s1","result":"closed","detail":"","steps":[]}`
			recorder := post(newRouter(wrapper.URL), path+"?vault=v")
			Expect(recorder.Code).To(Equal(http.StatusOK))
			Expect(received).To(Equal(map[string]any{"vault": "v", "kind": kind, "name": name}))
			var got stop.Response
			Expect(json.Unmarshal(recorder.Body.Bytes(), &got)).To(Succeed())
			Expect(got.Result).To(Equal("closed"))
			Expect(got.SessionID).To(Equal("s1"))
		},
		Entry("task", "/api/tasks/My%20Task/stop", "task", "My Task"),
		Entry("goal", "/api/goals/My%20Goal/stop", "goal", "My Goal"),
		Entry("topic", "/api/topics/My%20Topic/stop", "topic", "My Topic"),
	)

	DescribeTable("force-stop sends force true to the wrapper",
		func(path, kind, name string) {
			wrapperBody = `{"vault":"v","kind":"` + kind + `","name":"` + name + `","session_id":"s1","result":"closed","detail":"","steps":[]}`
			recorder := post(newRouter(wrapper.URL), path+"?vault=v")
			Expect(recorder.Code).To(Equal(http.StatusOK))
			Expect(received).To(Equal(map[string]any{
				"vault": "v", "kind": kind, "name": name, "force": true,
			}))
			var got stop.Response
			Expect(json.Unmarshal(recorder.Body.Bytes(), &got)).To(Succeed())
			Expect(got.Result).To(Equal("closed"))
		},
		Entry("task", "/api/tasks/My%20Task/force-stop", "task", "My Task"),
		Entry("goal", "/api/goals/My%20Goal/force-stop", "goal", "My Goal"),
		Entry("topic", "/api/topics/My%20Topic/force-stop", "topic", "My Topic"),
	)

	It("returns a force-stop refusal verbatim with 200", func() {
		wrapperBody = `{"vault":"v","kind":"task","name":"T","session_id":"s1","result":"refused:identity-unproven","detail":"pid cannot be proven","steps":[]}`
		recorder := post(newRouter(wrapper.URL), "/api/tasks/T/force-stop?vault=v")
		Expect(recorder.Code).To(Equal(http.StatusOK))
		var got stop.Response
		Expect(json.Unmarshal(recorder.Body.Bytes(), &got)).To(Succeed())
		Expect(got.Result).To(Equal("refused:identity-unproven"))
	})

	It("returns a refusal verbatim with 200", func() {
		wrapperBody = `{"vault":"v","kind":"task","name":"T","session_id":"s1","result":"refused:dirty-worktree","detail":"dirty","steps":[{"step":"close","ok":false,"output":"x"}]}`
		recorder := post(newRouter(wrapper.URL), "/api/tasks/T/stop?vault=v")
		Expect(recorder.Code).To(Equal(http.StatusOK))
		var got stop.Response
		Expect(json.Unmarshal(recorder.Body.Bytes(), &got)).To(Succeed())
		Expect(got.Result).To(Equal("refused:dirty-worktree"))
		Expect(got.Steps).To(HaveLen(1))
	})

	It("answers 502 with a detail when the wrapper is unreachable", func() {
		url := wrapper.URL
		wrapper.Close()
		recorder := post(newRouter(url), "/api/tasks/T/stop?vault=v")
		Expect(recorder.Code).To(Equal(http.StatusBadGateway))
		Expect(decodeDetail(recorder.Body)).To(ContainSubstring("claude-wrapper unreachable"))
	})

	It("answers 502 when the wrapper errors", func() {
		wrapperStatus = http.StatusInternalServerError
		wrapperBody = `boom`
		recorder := post(newRouter(wrapper.URL), "/api/tasks/T/stop?vault=v")
		Expect(recorder.Code).To(Equal(http.StatusBadGateway))
	})

	It("requires the vault query parameter", func() {
		recorder := post(newRouter(wrapper.URL), "/api/tasks/T/stop")
		Expect(recorder.Code).To(Equal(http.StatusUnprocessableEntity))
	})

	It("rejects a cross-origin request with 403", func() {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/tasks/T/stop?vault=v", nil)
		request.Header.Set("Origin", "http://evil.example")
		newRouter(wrapper.URL).ServeHTTP(recorder, request)
		Expect(recorder.Code).To(Equal(http.StatusForbidden))
		Expect(received).To(BeNil())
	})

	It("rejects an empty id with 400", func() {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/tasks//stop?vault=v", nil)
		request = mux.SetURLVars(request, map[string]string{"task_id": ""})
		handler.NewStopHandler(stop.NewClient(wrapper.URL, nil), "task", "task_id").
			ServeHTTP(recorder, request)
		Expect(recorder.Code).To(Equal(http.StatusBadRequest))
		Expect(received).To(BeNil())
	})

	It("rejects a dash-prefixed id with 400", func() {
		recorder := post(newRouter(wrapper.URL), "/api/tasks/-rf/stop?vault=v")
		Expect(recorder.Code).To(Equal(http.StatusBadRequest))
	})
})
