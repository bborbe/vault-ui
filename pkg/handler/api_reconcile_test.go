// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing/fstest"

	"github.com/gorilla/mux"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/bborbe/vault-ui/pkg/events"
	"github.com/bborbe/vault-ui/pkg/handler"
	"github.com/bborbe/vault-ui/pkg/reconcile"
)

var _ = Describe("reconcile routes", func() {
	var (
		wrapperBody   string
		wrapperStatus int
		received      map[string]any
		wrapper       *httptest.Server
	)

	newRouter := func(baseURL string) http.Handler {
		return handler.CreateHTTPRouter(
			&fakeBoard{}, &fakeMutations{},
			fstest.MapFS{"index.html": {Data: []byte("<html></html>")}},
			events.NewHub(), newStubPageService(),
			reconcile.NewClient(baseURL, nil), nil,
		)
	}
	post := func(router http.Handler, target string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, target, nil))
		return recorder
	}
	postBody := func(router http.Handler, target, body string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(recorder, request)
		return recorder
	}

	BeforeEach(func() {
		wrapperStatus = http.StatusOK
		wrapperBody = `{"vault":"v","kind":"task","name":"T","running":true,"running_set":true,"session_id":"s1","action":"open","result":"opened","detail":"created session s1"}`
		received = nil
		wrapper = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			Expect(r.URL.Path).To(Equal("/api/1.0/reconcile"))
			body, _ := io.ReadAll(r.Body)
			Expect(json.Unmarshal(body, &received)).To(Succeed())
			w.WriteHeader(wrapperStatus)
			_, _ = w.Write([]byte(wrapperBody))
		}))
	})
	AfterEach(func() { wrapper.Close() })

	DescribeTable("posts the row and returns the wrapper answer verbatim with 200",
		func(path, kind, name string) {
			recorder := post(newRouter(wrapper.URL), path+"?vault=v")
			Expect(recorder.Code).To(Equal(http.StatusOK))
			Expect(received).To(Equal(map[string]any{"vault": "v", "kind": kind, "name": name}))
			var got reconcile.Response
			Expect(json.Unmarshal(recorder.Body.Bytes(), &got)).To(Succeed())
			Expect(got.Result).To(Equal("opened"))
			Expect(got.SessionID).To(Equal("s1"))
		},
		Entry("task", "/api/tasks/My%20Task/reconcile", "task", "My Task"),
		Entry("goal", "/api/goals/My%20Goal/reconcile", "goal", "My Goal"),
		Entry("topic", "/api/topics/My%20Topic/reconcile", "topic", "My Topic"),
	)

	It("returns a refusal verbatim with 200", func() {
		wrapperBody = `{"vault":"v","kind":"task","name":"T","running":false,"running_set":true,"session_id":"s1","action":"close","result":"refused:busy-target","detail":"busy"}`
		recorder := post(newRouter(wrapper.URL), "/api/tasks/T/reconcile?vault=v")
		Expect(recorder.Code).To(Equal(http.StatusOK))
		var got reconcile.Response
		Expect(json.Unmarshal(recorder.Body.Bytes(), &got)).To(Succeed())
		Expect(got.Result).To(Equal("refused:busy-target"))
	})

	It("forwards the one-shot now flag from the JSON body", func() {
		recorder := postBody(newRouter(wrapper.URL), "/api/tasks/T/reconcile?vault=v", `{"now":true}`)
		Expect(recorder.Code).To(Equal(http.StatusOK))
		Expect(received).To(Equal(map[string]any{
			"vault": "v", "kind": "task", "name": "T", "now": true,
		}))
	})

	It("omits now when the body carries none", func() {
		recorder := postBody(newRouter(wrapper.URL), "/api/tasks/T/reconcile?vault=v", `{}`)
		Expect(recorder.Code).To(Equal(http.StatusOK))
		Expect(received).NotTo(HaveKey("now"))
	})

	It("rejects a malformed JSON body with 422 and calls no wrapper", func() {
		recorder := postBody(newRouter(wrapper.URL), "/api/tasks/T/reconcile?vault=v", `nope`)
		Expect(recorder.Code).To(Equal(http.StatusUnprocessableEntity))
		Expect(received).To(BeNil())
	})

	It("answers 502 when the wrapper is unreachable", func() {
		url := wrapper.URL
		wrapper.Close()
		recorder := post(newRouter(url), "/api/tasks/T/reconcile?vault=v")
		Expect(recorder.Code).To(Equal(http.StatusBadGateway))
		Expect(decodeDetail(recorder.Body)).To(ContainSubstring("claude-wrapper unreachable"))
	})

	It("answers 502 when the wrapper errors", func() {
		wrapperStatus = http.StatusInternalServerError
		wrapperBody = `boom`
		recorder := post(newRouter(wrapper.URL), "/api/tasks/T/reconcile?vault=v")
		Expect(recorder.Code).To(Equal(http.StatusBadGateway))
	})

	It("requires the vault query parameter", func() {
		recorder := post(newRouter(wrapper.URL), "/api/tasks/T/reconcile")
		Expect(recorder.Code).To(Equal(http.StatusUnprocessableEntity))
	})

	It("rejects a cross-origin request with 403", func() {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/tasks/T/reconcile?vault=v", nil)
		request.Header.Set("Origin", "http://evil.example")
		newRouter(wrapper.URL).ServeHTTP(recorder, request)
		Expect(recorder.Code).To(Equal(http.StatusForbidden))
		Expect(received).To(BeNil())
	})

	It("rejects an empty id with 400", func() {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/tasks//reconcile?vault=v", nil)
		request = mux.SetURLVars(request, map[string]string{"task_id": ""})
		handler.NewReconcileHandler(
			reconcile.NewClient(wrapper.URL, nil), "task", "task_id", nil, nil,
		).ServeHTTP(recorder, request)
		Expect(recorder.Code).To(Equal(http.StatusBadRequest))
	})

	Describe("force-stop routes", func() {
		DescribeTable("posts the row with now true and returns the wrapper answer verbatim with 200",
			func(path, kind, name string) {
				wrapperBody = `{"vault":"v","kind":"` + kind + `","name":"` + name + `","running":false,"running_set":true,"session_id":"s1","action":"close","result":"closed","detail":"forced","forced":true}`
				recorder := post(newRouter(wrapper.URL), path+"?vault=v")
				Expect(recorder.Code).To(Equal(http.StatusOK))
				Expect(received).To(Equal(map[string]any{
					"vault": "v", "kind": kind, "name": name, "now": true,
				}))
				var got reconcile.Response
				Expect(json.Unmarshal(recorder.Body.Bytes(), &got)).To(Succeed())
				Expect(got.Result).To(Equal("closed"))
				Expect(got.Forced).To(BeTrue())
			},
			Entry("task", "/api/tasks/My%20Task/force-stop", "task", "My Task"),
			Entry("goal", "/api/goals/My%20Goal/force-stop", "goal", "My Goal"),
			Entry("topic", "/api/topics/My%20Topic/force-stop", "topic", "My Topic"),
		)

		It("answers 502 when the wrapper is unreachable", func() {
			url := wrapper.URL
			wrapper.Close()
			recorder := post(newRouter(url), "/api/tasks/T/force-stop?vault=v")
			Expect(recorder.Code).To(Equal(http.StatusBadGateway))
			Expect(decodeDetail(recorder.Body)).To(ContainSubstring("claude-wrapper unreachable"))
		})

		It("rejects a cross-origin request with 403", func() {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, "/api/tasks/T/force-stop?vault=v", nil)
			request.Header.Set("Origin", "http://evil.example")
			newRouter(wrapper.URL).ServeHTTP(recorder, request)
			Expect(recorder.Code).To(Equal(http.StatusForbidden))
			Expect(received).To(BeNil())
		})

		It("requires the vault query parameter", func() {
			recorder := post(newRouter(wrapper.URL), "/api/tasks/T/force-stop")
			Expect(recorder.Code).To(Equal(http.StatusUnprocessableEntity))
		})
	})
})
